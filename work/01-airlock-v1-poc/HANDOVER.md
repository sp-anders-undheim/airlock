# HANDOVER — 01-airlock-v1-poc

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Airlock v1 is implemented as a local proof of concept on Docker Compose + Docker-in-Docker. `docker compose up -d --build`
brings up Postgres, DinD, a local registry, the Core, the SSH gateway (port 2222) and the web gateway (port 8080), seeds three
sample images, and creates demo users `admin`, `alice`, `bob` with passwords in `./.secrets/`. All P0 items and the P1 items
listed below work; unit tests (`make test`) and the 12-check E2E smoke test (`make e2e`) pass. The README has a manual test
checklist. Next step: the human tests by hand and decides the PoC defaults listed under "Decisions made (PoC defaults, pending the human)".

## Current state

See [STATUS.md](STATUS.md) for the checklist and [TEST-REPORT.md](TEST-REPORT.md) for the Tester's latest run.

| Area | State |
|------|-------|
| P0 1–13 (spine) | Done and covered by `make e2e` |
| P1 14 SSH Options, dialogs, colour fallback, ASCII fallback, too-small, resize, bracketed paste | Done |
| P1 15 SSH key self-service (SSH + web, fresh-login modal, validation, warnings, audit) | Done |
| P1 16 Web palette, avatar menu, meter, editor groups, DnD, sash, collapsible sidebar, hover card, context menu, idle/quota/MOTD/ended toasts, SVG icons | Done |
| P1 17 Web *All settings…* | Done (minimal design in the approved style) |
| P1 18 Admin UI (users & roles, login & keys, catalogue, quotas, stats, policy, MOTD, audit log; locked + shadowed values) | Done (not mocked up; working over pretty) |
| P1 19 Catalogue view, favourites, deprecated/EOL | Done |
| P1 20 Audit events to stdout, file and DB | Done |
| Outbound connection logging (stretch) | Not done |

Known gaps inside the P1 scope (small, listed for honesty):
- Image *logo* in the admin catalogue form (UX §5 mentions "description and logo"): not implemented.
- The reconciler does not delete local images whose tags reached end of life (Arch §2 mentions it); EOL tags are only
  blocked for new sessions and recreate.
- SSH TUI "image search when the catalogue is long" (a *not-mocked* state) is not implemented; the web picker has a filter.

## Architecture as built

```
browser ─HTTP/WS─▶ web-gateway ─┐                         ┌─ postgres            (network backend, internal)
ssh ─────SSH────▶ ssh-gateway ─┼─ HTTP + WS, Bearer secret ▶ core ┤
                               │   (network frontend)      └─ unix socket ─▶ dind ─▶ session containers
                                                              (volume dind-sock)       (network sessions + registry + demo-target)
```

Terminal path: gateway ⇄ own RFC 6455 WebSocket ⇄ Core (`GET /v1/sessions/{n}/attach`) ⇄ Docker **exec** of
`/airlock/airlock-init attach` (hijacked HTTP, stdout demuxed from Docker's 8-byte stream headers) ⇄ Unix socket
`/tmp/.airlock-<uid>/mux.sock` ⇄ the multiplexer in `airlock-init run` (PID 1) ⇄ PTY ⇄ bash/sh. The frames on the exec
stream and the socket are `internal/muxproto` (type byte + u32 length + payload: Data, Resize, Hello, Takeover, Exit,
Redraw). The WebSocket carries binary frames for terminal bytes and JSON text frames for control (`api.Control`:
resize, takeover, exit, ended, error).

One attachment at a time: when a client connects, the multiplexer sends `Takeover` to the old client and closes it.
The Core records the current attachment (`sessions.attach_id/attach_channel/attach_client/attach_ip/attached_at`)
before it connects; a relay that ends only marks the session detached if its `attach_id` is still current.

No session state in memory: sessions, attachments, starting progress (`sessions.steps` JSON), web logins
(`web_sessions`), prefs and settings are in Postgres. When the Core starts it marks every session detached and ends
sessions stuck in `starting` (reason `error`).

## What was built

| Path | Purpose |
|------|---------|
| `go.mod`, `go.sum`, `vendor/` | One module `airlock`, Go 1.27, vendored `golang.org/x/crypto` v0.59.0, `github.com/lib/pq` v1.12.3, `golang.org/x/sys` v0.50.0 (indirect, `cpu` only) |
| `cmd/airlock-core/main.go` | Core entry: `serve` (default), `healthcheck`, `gen-secrets DIR [APIDIR]` (used by the `secrets-init` compose service) |
| `cmd/airlock-ssh-gateway/main.go` | SSH gateway entry; `healthcheck` subcommand reads the SSH banner |
| `cmd/airlock-web-gateway/main.go` | Web gateway entry; `healthcheck` |
| `cmd/airlock-init/main.go` | `run` (PID 1), `attach`, `prepare-home DIR UID GID`, `install DIR` |
| `internal/jsonc` | String-aware `//` and `/* */` stripper + `Unmarshal` (unknown fields rejected, line numbers in errors) |
| `internal/ws` | Own RFC 6455 server (`Upgrade`) and client (`Dial`), framing, fragmentation, ping/pong, close, masking rules, UTF-8 check, `SameOrigin` |
| `internal/muxproto` | Core ⇄ airlock-init frame protocol |
| `internal/api` | JSON types shared by Core and clients (Session, Overview, Prefs, Catalogue, SSHKey, Control, header names, states/reasons) |
| `internal/coreclient` | Gateways' Core client (`Do`, `Raw` for the web proxy, `Attach` WebSocket), adds secret, request ID and actor headers |
| `internal/logx` | slog JSON setup, request IDs (`X-Request-ID`) middleware and context helpers |
| `internal/sshkeys` | Authoritative key validation (allow-list, RSA ≥ 2048, DSA/cert/options/private key rejection), titles |
| `internal/prefix` | Prefix key state machine (no timeout) + offered/blocked choices |
| `internal/tui` | Own TUI toolkit: cell grid → ANSI, themes from the approved design (`THEMES`/`style_spec`), 256→16→mono fallback, ASCII fallback, input parser with bracketed paste |
| `internal/sshgw/server.go` | SSH server (`x/crypto/ssh`), host key load/generate, auth through the Core, channel requests (pty, env, window-change, shell, exec; subsystem/forwarding rejected) |
| `internal/sshgw/ui.go`, `views.go`, `options.go` | Menu TUI: intro, Your sessions, new-session picker, name, custom image path, starting, options (appearance, detach key, SSH keys, limits, about), help, dialogs, notices, attach relay with prefix keys |
| `internal/sshgw/shortcuts.go` | `ls`, `ls --json`, `resume [N]`, `new IMAGE[:TAG] [NAME]`; exit codes 0/2/3 |
| `internal/webgw/server.go` | Web gateway: embedded static files, `/login`, `/logout`, page routes, `/api/*` allow-listed proxy to `/v1/*` (CSRF header required for non-GET), `/ws/attach/{n}` bridge, security headers (CSP without inline scripts) |
| `internal/webgw/static/` | `*.html` shells, `css/airlock.css` (6 themes with the SSH names), `js/common.js` (DOM helper, inline SVG icons, API, header, palette, menus, modals, toasts, MOTD, relaunch/newer dialog, re-auth modal, key pre-check), `js/home.js`, `js/workspace.js`, `js/settings.js`, `js/pages.js` (catalogue + help), `js/admin.js`, `js/login.js`, `vendor/` (xterm.js) |
| `internal/core/store` | Postgres open with retry + own migration runner (embedded `migrations/*.sql`, advisory lock, `schema_migrations`) |
| `internal/core/store/migrations/0001_init.sql` | Schema: users, roles, bootstrap_keys, ssh_keys, images, image_tags, favourites, volumes, sessions, prefs, settings, web_sessions, audit_events |
| `internal/core/config` | Config file model, validation, `Load`, `Watch` (3 s poll of content hash + SIGHUP) |
| `internal/core/settings` | Setting definitions, validation/normalisation, precedence `Resolve`, `DiffConfig`, `Snapshot` with quota resolution (user override > most generous role override > default) |
| `internal/core/auth` | `Provider` interface + `Static` (argon2id PHC hashes, public key lookup in `ssh_keys` and `bootstrap_keys`), permissions from roles |
| `internal/core/runtime` | `Driver` interface, labels; `docker/` own REST client (+ hijack, demux) and driver; `kubernetes/` stub |
| `internal/core/storage` | `Driver` interface; `DockerVolumes` (named volume per user, ownership helper, `/system/df` usage); `Kubernetes` stub |
| `internal/core/sessions` | Pure state machine, limit check, notice rule, reason texts, numbering |
| `internal/core/audit` | Audit sink: slog stdout + JSON-lines file + `audit_events` table |
| `internal/core/app` | Business logic: `app.go` (types, helpers), `configapply.go` (config → DB, Q7a release, startup recovery), `sessions.go` (create/launch/stop/relaunch/remove/rename/notice), `attach.go` (relay), `reconcile.go` (reconciler), `user.go` (overview, prefs, catalogue, favourites, keys, logins, web sessions), `admin.go` |
| `internal/core/server` | HTTP API (`/v1/...`), shared-secret check, actor resolution (`X-Airlock-User` from the SSH gateway or `X-Airlock-Web-Token` resolved by the Core), permissions |
| `internal/depcheck` | Test: gateways and init don't depend on `lib/pq`, `database/sql` or `internal/core/...`; init has no `x/*` or `net/http` |
| `Dockerfile` | Build stage `golang:1.27-alpine` (`CGO_ENABLED=0 -trimpath`, from `vendor/`); targets `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway` (distroless static nonroot), `airlock-init` (scratch) |
| `compose.yaml` | Services, networks, volumes, healthchecks and start order (see "Compose stack") |
| `config/airlock.jsonc` | Demo config: users, roles, three images, short idle timeout, MOTD, bob's 0.5 GiB home |
| `images/{base,net-tools,ansible,demo-target}/Dockerfile`, `images/seed.sh` | Sample images (contract C1–C9) and the seeding helper (`seed`, `publish IMAGE VERSION`) |
| `Makefile` | `up down ps logs creds test fmt e2e vendor publish reset`, all bounded with `timeout` |
| `scripts/go.sh` | Runs `go` in `golang:1.27-alpine` with a cache volume `airlock-go-cache` (`GO_TIMEOUT`, default 600 s) |
| `scripts/e2e.sh`, `scripts/e2e/e2e.py`, `scripts/e2e/sshdrive.py`, `scripts/e2e/askpass.sh` | E2E smoke test; `sshdrive.py` is a stdlib pty "expect" driver with a tiny VT100 renderer (`render()`) for TUI snapshots |

## How to run / test

```bash
docker compose up -d --build          # first run ~3–6 min; later runs seconds
docker compose ps -a                  # 6 services healthy, 3 helpers exited 0, demo-target up
make creds                            # demo passwords (./.secrets/*_password)
make test                             # go vet + unit tests in golang:1.27-alpine
make e2e                              # 12 E2E checks against the running stack (needs ssh + python3 on the host)
make publish IMAGE=base VERSION=1.2   # move base:latest to a new image ("newer image available")
make reset                            # wipe volumes and generated secrets
```

Unit tests cover: jsonc stripper, config parsing/validation, settings precedence/diff/validation/quota resolution,
SSH key validation, WebSocket framing + echo server/client + origin check, muxproto, prefix state machine, session
state machine/limits/notices/numbering, Docker client against a fake daemon on a Unix socket (pull progress + digest,
hardening of the create body, 404s, distribution digest, hijacked exec demux, `/system/df`, passwd upsert, ref split),
TUI parser/screen/fallbacks, dependency boundary.

To snapshot the TUI by hand: see `/tmp`-style scripts in the log of this session; in short
`from sshdrive import Session, render; s = Session("alice", cols=80, rows=24); ... print(render(raw, 80, 24))`.

## Compose stack

| Service | Image | Networks | Notes |
|---------|-------|----------|-------|
| `secrets-init` | airlock-core | none | `gen-secrets /secrets /api-secret`: demo passwords + DB password into bind mount `./.secrets` (owned by the dir owner, 0644), API secret into named volume `api-secret`. Never overwrites |
| `postgres` | postgres:17-alpine | backend | `POSTGRES_PASSWORD_FILE` |
| `init-bin` | airlock-init (scratch) | none | `install /out`: copies the static binary into volume `airlock-init-bin` |
| `dind` | docker:dind (privileged) | sessions | `dockerd --host=unix:///var/run/dind/docker.sock --group=65532 --insecure-registry=registry:5000`; socket in volume `dind-sock`; mounts `airlock-init-bin` read-only at `/airlock-init` |
| `registry` | registry:2 | sessions | delete enabled |
| `seed-images` | docker:cli | none | builds/pushes sample images through the socket; idempotent |
| `core` | airlock-core | backend, frontend | mounts config (ro), `.secrets` (ro), `api-secret` (ro), `dind-sock`, `audit-log` |
| `ssh-gateway` | airlock-ssh-gateway | frontend | port 2222, host key in volume `ssh-hostkey`, only `api-secret` |
| `web-gateway` | airlock-web-gateway | frontend | port 8080, only `api-secret` |
| `demo-target` | own (alpine + sshd) | sessions | alias `demo-target.airlock.internal`; `ssh demo@demo-target` (password `demo`) from sessions |

Start order via `depends_on` conditions: secrets-init → postgres; init-bin → dind; dind + registry → seed-images;
postgres + dind + seed-images → core; core → gateways.

## Decisions made

### PoC defaults, pending the human (do not move to "Decided" in 04-open-questions.md)

| Q | PoC default | Where in code |
|---|-------------|---------------|
| Q7a objects removed from the config file | Kept, become UI-managed, audit `config.object_released` | `app/configapply.go` `releaseObjects` |
| Q8 ended session retention | 7 days, admin setting `session.retention` (demo config sets `7d`, locked) | `settings`, `app/reconcile.go` `cleanupEnded` |
| Q22 theme scope | Per user in DB (`prefs`), shared by SSH and web; accents only affect SSH | `app/user.go` `UpdatePrefs` |
| Q23 palette shortcut | `Ctrl+Shift+Space`, `Ctrl+Shift+L` selectable in All settings › Keys | `common.js` `globalKeys`, `workspace.js` custom key handler |
| Q24 prefix in the web terminal | `Ctrl-g` always goes to the shell | web: no interception |
| Q25 landing page | Home screen | `webgw` `/login` redirects to `/` |
| Q26 closing a browser tab | Detach without a warning | no `beforeunload` |
| Q28 editor groups | Max 2 | `workspace.js` `split` |
| Q29 idle toast "Keep alive" | Opens the session in a tab | `common.js` `checkToasts` |
| Q30 font size | Only in All settings… | `settings.js` |
| Q31 toasts | Idle: first at ≤ min(30 min, 80 % of the timeout), reminder at ≤ min(5 min, 20 %); quota at 90 % and again at 98 %; stack cap 3 + "+N more" | `common.js` `checkToasts`, `layoutToasts` |
| Restart hint `Ctrl-g r` | Not added; no hint shown | tooltips |
| Internal API auth | Shared secret from a file (`Authorization: Bearer`), constant-time compare | `server.go` `authorized` |
| Default idle policy | Built-in default `idle-timeout` 8 h; demo config `5m` | `settings.defs`, `config/airlock.jsonc` |

### Implementation decisions (with reasons)

- **Terminal relay through Docker exec, not container attach.** Each attachment execs `airlock-init attach`, a dumb pipe
  to the multiplexer socket. This keeps PID 1's stdio free, makes takeover a multiplexer concern and allows a clean
  per-attachment stream. Exec runs with `Tty=false`, so the Core demultiplexes Docker's 8-byte headers.
- **Re-attach replays the last 64 KiB** of PTY output (trimmed to a line start). No terminal emulator in init (would be a
  large amount of code); full-screen programs get `SIGWINCH` on attach and redraw. The prefix bar in SSH is cleared with a
  resize "nudge" (rows-1 then rows) so shells redraw the prompt.
- **airlock-init injection:** the `init-bin` one-shot fills volume `airlock-init-bin`; DinD mounts it at `/airlock-init`;
  each session container bind-mounts that read-only at `/airlock` (entrypoint `/airlock/airlock-init run`).
- **passwd/group entries** are written with the Docker archive API (`PUT /containers/{id}/archive`) after create and before
  start. This requires a **writable root filesystem** (accepted for the PoC; Arch §4.1 says read-only "where the image
  allows it"). The login shell is `/bin/bash` if present, else `/bin/sh`.
- **Home ownership:** a new named volume is root-owned. On first use a short-lived helper container (same image as the
  session, user 0, `cap-drop ALL` + `cap-add CHOWN`, `no-new-privileges`, no network, 64 MiB, 16 PIDs) runs
  `airlock-init prepare-home /h UID GID` (chmod 0750, chown). `volumes.prepared` records it; the reconciler resets it if
  the volume disappears. Session mounts use **`VolumeOptions.NoCopy`**: without it Docker's copy-up copied the root-owned
  mountpoint's ownership onto the empty volume and undid the chown.
- **UIDs:** `users.uid` from sequence `user_uid_seq` starting at 10001; GID = UID.
- **Session numbers:** lowest free number among the user's records (ended ones included), kept across recreate.
- **Container names:** `airlock-<user>-<n>-g<generation>`; labels `airlock.managed`, `airlock.user`, `airlock.session-id`,
  `airlock.session-number`, `airlock.generation`. Helpers use `airlock.helper` and are not listed by the reconciler.
- **Restart/recreate with digests:** the session stores the digest from `RepoDigests` after the pull. "Newer available"
  compares with `GET /distribution/{repo:tag}/json` (registry digest without pulling). "Keep current" pulls/uses
  `repo@digest`. The reconciler checks catalogue tags every 60 s, **prefetches** moved tags (so restarts are fast and
  the version/published date are known) and flags running sessions (`newer_digest/newer_version/newer_created`).
- **Ended reasons from the reconciler:** container missing or stopped → `outage`, except `OOMKilled` → `error` ("the
  container exited (out of memory)"). After a DinD restart the leftover containers (stopped, restart policy `no`) are
  removed. `starting` sessions older than 20 min → `error`.
- **stop-on-disconnect:** applied immediately when the last attachment detaches (not on takeover), plus a reconciler
  sweep for sessions detached > 2 min (covers Core restarts and sessions never attached after start).
- **idle-timeout** measures from `detached_at` (set when a session starts or an attachment ends).
- **Config → DB:** the config file is reflected into the DB on every load (`settings.config_value`, objects with
  `managed_by='config'`). Effective value = `config_value ?? ui_value ?? default`; this gives locking and shadowing for
  free and lets changes be audited across restarts. Users' password files are re-hashed only when the stored hash doesn't
  verify. Bootstrap keys are replaced on every load and never listed.
- **Quota resolution:** user override, else the most generous role override, else the default. Keys:
  `quota.default.<f>`, `quota.role.<role>.<f>`, `quota.user.<user>.<f>`, `f ∈ {home_gib, cpus, memory_gib, max_sessions}`.
  "Resizing a home" = changing `home_gib` (the docker driver's `Resize` is a no-op; the soft quota uses the new value).
- **Soft quota:** `/system/df?type=volume` every 20 s; `used >= quota` blocks create and recreate (`home_full`); ≥ 90 %
  warns.
- **Web logins** live in `web_sessions` (token hash, 12 h). Adding a key from the web needs `fresh_until > now`; a login
  sets it to now + 5 min and `POST /v1/web/reauth` (the fresh-login modal) refreshes it. SSH-originated adds skip it.
- **SSH login audit:** password failures are audited by the Core; public key *probes* are not (clients offer several
  keys). After a successful handshake the gateway calls `/v1/auth/result`, which updates `last_used_at/ip` and writes
  `login.success` with the fingerprint.
- **SSH gateway hardening:** only `session` channels; `subsystem` (SFTP), port forwarding and global requests rejected;
  `MaxAuthTries 6`; 500 ms delay after a failed password.
- **Web gateway hardening:** `SameSite=Strict` HttpOnly cookie; non-GET `/api` calls need header `X-Airlock-CSRF: 1`;
  WebSocket upgrade checks `Origin` against `Host`; CSP `script-src 'self'` (no inline scripts or handlers), `frame-ancestors 'none'`.
  The `/api` proxy is allow-listed and never exposes `/v1/auth/*` or `/v1/web/login`.
- **Web layout** (open tabs, groups, ratio, collapsed sidebar) is browser-local (`localStorage` per user). This is UI
  state, not session state; sessions are always the Core's.
- **Session DNS in DinD:** Docker's embedded DNS doesn't forward single-label names, so `demo-target` didn't resolve.
  The config option `runtime.docker.dns_search` (demo: `airlock.internal`) sets the containers' search domain, and
  `demo-target` has the alias `demo-target.airlock.internal`.
- **Registry access control:** sessions can route to `registry:5000` through DinD's NAT, so the registry runs with
  htpasswd auth (user `airlock`). `secrets-init` generates `.secrets/registry_password` and writes the bcrypt htpasswd
  into volume `registry-auth` (mounted only into the registry). The Core sends `X-Registry-Auth` on pulls and
  `/distribution` lookups (config `registry.auth[]` with a `password_file`); the seeding helper does `docker login`.
  Sessions get 401 for both pull and push (E2E checks it). This needed `golang.org/x/crypto/bcrypt` (same module, Core
  only; the registry only accepts bcrypt htpasswd).
- **Short host names in sessions:** besides the search domain, session containers get DNS option `ndots:1`, because
  Docker writes `ndots:0` and musl (Alpine) then ignores the search domain.
- **SSH menu times** use the gateway's `TZ` (compose passes `${TZ:-UTC}`) and always print the zone (`15:04 UTC`).
- **Seeding in DinD:** BuildKit inside DinD can't reach the host DNS proxy that Docker writes as `ExtServers: host(...)`,
  so `seed.sh` pulls each `FROM` image with the daemon first.
- **Volumes owned by nonroot:** the Dockerfile pre-creates `/var/log/airlock` (core) and `/data` (ssh-gateway) owned by
  65532 so fresh named volumes inherit the owner (distroless has no shell to fix it at runtime).

### Dependencies (Arch §10.2)

| Module | Why | Maintainer |
|--------|-----|------------|
| `golang.org/x/crypto` v0.59.0 | `ssh` (server, key parsing), `argon2` (password hashing), `bcrypt` (only to write the registry's htpasswd in `gen-secrets`) | Go team |
| `github.com/lib/pq` v1.12.3 | Postgres driver for `database/sql` (Core only) | lib/pq maintainers |
| `golang.org/x/sys` v0.50.0 (indirect) | Only `x/sys/cpu`, imported by `x/crypto` (argon2/blake2b/chacha20) for CPU feature detection. Can't be avoided without dropping `x/crypto`. Airlock code doesn't import it; `airlock-init` uses `syscall` for its PTY ioctls | Go team |
| `@xterm/xterm` 6.0.0 (vendored static) | Terminal emulator in the browser | xterm.js team (MIT) |
| `@xterm/addon-fit` 0.11.0 (vendored static) | Fits the terminal to its container | xterm.js team (MIT) |

Vendored web files (from `https://cdn.jsdelivr.net/npm/...`, unmodified, licenses in `internal/webgw/static/vendor/LICENSE.*`):

| File | sha256 |
|------|--------|
| `xterm.js` (`@xterm/xterm@6.0.0/lib/xterm.js`) | `14903579ff54664cd72f8e8699e6961a6272c21863ec1c3b118cdc8af5d4a972` |
| `xterm.css` (`@xterm/xterm@6.0.0/css/xterm.css`) | `854a7c0fb70e8b1a083c16797ab827299fb18744f5ad34f227b48337e33293c6` |
| `addon-fit.js` (`@xterm/addon-fit@0.11.0/lib/addon-fit.js`) | `ba3ea256ce0620a0992a197d6c9baea64823fc93d8da07a9e366ca9943c18527` |

## Design changes

- `docs/03-architecture.md` + `.summary.md` → **v0.5**: §10.2 table records `golang.org/x/sys` (indirect, `cpu` only)
  and the pinned xterm.js/addon-fit versions; §10.3 records that the PoC uses a shared secret from a file for the
  internal API (pending decision; mTLS still the production candidate). No behavioural design change.
- No UX doc changes. Where the mockups show *stopped/Start/scratch/5 GiB*, the implementation follows the docs
  (*ended/Recreate*, no scratch, 10 GiB default) as instructed.

## Plan changes

- Tester run 1 (TEST-REPORT.md) found 3 major + 5 minor issues; all fixed: F1 `ndots:1` for sessions, F2 registry
  auth (above), F3 statistics query (aggregate in a CTE; query errors are now logged), F4 wrong password in the web
  re-auth modal returns 403 (and the UI only treats 401 `not_logged_in` as logged out), F5 SSH times show the zone and
  honour `TZ`, F6 menu click-away listener removed on Esc, F7 "just now ago"/"justnow" wording, F8 a web tab for a
  session removed elsewhere shows a "was removed" card. Run 2 passed; its cosmetic F9 ("published just now ago") is fixed too.
- None of substance otherwise. Added a DNS search domain option (`runtime.docker.dns_search`) and a `demo-target` service (optional
  in the brief) to make onward SSH testable. The API secret moved to its own named volume so the gateways never see the
  DB or user password files.

## Known issues / gotchas

- `compose.yaml` pins the project name `airlock`; a second checkout uses the same volumes.
- `make reset` regenerates the SSH host key → clients warn; `ssh-keygen -R "[localhost]:2222"`.
- DinD restart ends all sessions (by design); the reconciler notices within ~5–10 s.
- Distroless images have no shell: use `docker compose cp core:/var/log/airlock/audit.jsonl .` or the admin audit page.
- The demo idle timeout (5 min) also ends sessions while you read the README; change it in `config/airlock.jsonc`.
- Re-attach shows replayed output, not a pixel-perfect screen; `clear` fixes visual leftovers.
- `Ctrl-g ?`/unknown-key bars over SSH: the next key is forwarded to the shell and clears the bar.
- The Core's own HTTP request log is at debug level for GETs (set `AIRLOCK_LOG_LEVEL=debug`).
- Session containers can reach the published host ports (2222/8080) through the Docker host, like any client; they
  can't reach Postgres, the Core API or a Docker API.

## Not done (by design)

Kubernetes runtime and storage drivers (stubs return "not implemented"); LDAP, OIDC, SAML, MFA (Q3) and SSH+SSO options
b–d (Q2); SFTP/SCP to home (Q32); in-browser editor, file upload/download, snippets, share links (UX §3.4); shared
directories (UX §6); multiple storage pools (Q16, Q17); backups and offloading (Q11, Q33); network egress policy (Q4);
`NET_RAW` tools (Q21); extra idle conditions (Q20); SSH key expiry (Q34); opt-in root/sudo images (Q10); home expansion
requests (Q9); outbound connection logging (Arch §8, stretch); session recording; live admin session overview with kill
(only a simple admin *Stop* exists); maintenance mode; IdP group mapping; HA; all-in-one demo image; cosign signing; FIPS
mode; CI pipeline.

## Next steps

1. Human: run the README checklist; decide the PoC defaults above (Q7a, Q8, Q22–Q26, Q28–Q31, internal API auth).
2. Kubernetes runtime + storage drivers (`internal/core/runtime/kubernetes`, `storage.Kubernetes`): pods with
   `restartPolicy: Never`, RWX PVCs, exec over `v5.channel.k8s.io` (the `internal/ws` client can be reused).
3. Read-only root filesystem for images that allow it (needs passwd injection via a mounted file or nss_wrapper-like
   approach instead of the archive API) and tmpfs `/tmp`.
4. Outbound connection logging (conntrack/flow logs on the session network).
5. Remove EOL images from the runtime; image logos in the catalogue.
6. CI: `go vet`, unit tests, `govulncheck`, E2E on a runner with privileged Docker.

## References

- Design docs: `docs/01-overview.md`, `docs/02-ux-flows.md` (v0.6), `docs/03-architecture.md` (v0.5), `docs/04-open-questions.md` (v0.6)
- Mockups: `mockups/cli/ssh-main-menu/APPROVED.md` (round 02 D1), `mockups/web/user-main/APPROVED.md` (round 03)
- Prompt: `work/01-airlock-v1-poc/PROMPT.md`
