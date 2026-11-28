You are the **Implementer** for Airlock ([.github/agents/implementer.agent.md](../../.github/agents/implementer.agent.md)). Follow [AGENTS.md](../../AGENTS.md), the `work-item` skill and the `dual-docs` skill.

## Mission

Build **Airlock v1** in one go, as a **local proof of concept that runs on Docker Compose with Docker-in-Docker (DinD)**. When you are done, the human must be able to run:

```bash
docker compose up -d --build
```

Then they must be able to log in over **SSH** and in the **browser**, start sessions from a curated image catalogue, detach a session and resume it from SSH or the web, manage SSH keys and use the **admin UI**. The human will test it by hand afterwards, so the delivery must be complete, working and documented.

This is a **one-shot** task. Work on your own until the Definition of Done at the bottom of this file is met. **Do not stop to ask the human questions.** Where the design is still open, use the PoC defaults in [§ Open questions: PoC defaults](#open-questions-poc-defaults) and record what you chose.

## Read first (in this order)

1. [AGENTS.md](../../AGENTS.md), especially §6.1 (keep commands bounded, no huge heredocs, always use timeouts).
2. The design docs, full versions. They are the source of truth; the `*.summary.md` files are for humans:
   - [docs/01-overview.md](../../docs/01-overview.md)
   - [docs/02-ux-flows.md](../../docs/02-ux-flows.md)
   - [docs/03-architecture.md](../../docs/03-architecture.md)
   - [docs/04-open-questions.md](../../docs/04-open-questions.md)
3. The approved designs. Copy their behaviour and layout, **never** the mockup code:
   - SSH TUI: [mockups/cli/ssh-main-menu/APPROVED.md](../../mockups/cli/ssh-main-menu/APPROVED.md), which points to `round-02/variant-d1/` (`main.py`, `snapshots/`, `themes.html`). To see the screens, run it with `timeout 30 python3 … --snapshot <name>`.
   - Web: [mockups/web/user-main/APPROVED.md](../../mockups/web/user-main/APPROVED.md), which points to `round-03/home.html`, `round-03/workspace.html` and `round-03/screenshots/`.
4. Where the mockups show **"stopped", "Start", scratch or a 5 GiB home**, the docs win. Sessions **end** and can be **recreated**, there is no scratch volume, and home is **10 GiB** by default.

## Work item

Use **`work/01-airlock-v1-poc/`**, the directory this file is in. Create `PLAN.md`, `STATUS.md`, `HANDOVER.md` and `SUMMARY.md` from the templates. Write `PLAN.md` before you start coding, but do **not** wait for approval; this prompt is the approval. Commit often, with the prefix `[01-airlock-v1-poc]` and the Copilot `Co-authored-by` trailer.

## Verified environment (checked on 2026-11-28)

| Item | State |
|------|-------|
| Docker Engine | 29.9.2, overlayfs, cgroup v2. The user is in the `docker` group, so no sudo is needed. |
| Docker Compose / buildx | v5.6.1 / v0.38.1 |
| **Go on the host** | **Not installed.** Build and test inside containers (`golang:1.27-alpine`), or install Go yourself if you prefer. Every `make` and README command must work with only Docker installed. |
| Go version | Use **Go 1.27** (the current stable release is 1.27.4). `golang.org/x/crypto` v0.59.0 **requires Go 1.26 or newer**, so Go 1.24 fails. |
| Vendoring | `go mod tidy && go mod vendor` with `x/crypto` and `lib/pq` builds fine with `CGO_ENABLED=0 -trimpath` in `golang:1.27-alpine`. It pulls in `golang.org/x/sys` as an indirect dependency. |
| DinD | `docker:dind` (privileged) starts, pulls from Docker Hub and runs containers with `--user 1000:1000 --cap-drop ALL --security-opt no-new-privileges`. Unprivileged **ping works** in such a container, and so does DNS. |
| Local registry | `registry:2` together with dind started with `--insecure-registry=registry:5000`: a push, delete and pull round trip works. |
| Base image | `gcr.io/distroless/static-debian12:nonroot` works for a static Go binary. |
| xterm.js | `https://cdn.jsdelivr.net/npm/@xterm/xterm/...` is reachable. **There's no node or npm on the host**, so download the dist files with `curl`, vendor them, and record the version and sha256. |
| Host ports | 2222, 8080, 8443, 5432, 5000 and 2375 are free. Python 3.12, the OpenSSH client, curl, make and git are available. |

## Scope

### In scope (Airlock v1, DinD only)

Everything the design docs mark as **decided** or **v1**, except the items under "Out of scope". The list is in priority order. If something has to slip, take it from the bottom of the list, never from the top.

**P0: the spine (must work end to end)**

1. **Repo skeleton:** one Go module with `cmd/airlock-core`, `cmd/airlock-ssh-gateway`, `cmd/airlock-web-gateway` and `cmd/airlock-init`, and shared code in `internal/`. Vendored dependencies: `x/crypto` and `lib/pq`, plus `x/sys` only if it's really needed, in which case justify it and add it to the §10.2 table. The gateways must **not** import the Postgres driver or the runtime clients. Add a test or a `go list -deps` check that enforces this.
2. **Config:** a JSON-with-comments file, parsed with Airlock's own string-aware comment stripper. Env vars are for bootstrap only. Hot reload when the file changes and on `SIGHUP`. Follow the precedence rules in Arch §9: the config file wins and locks the setting, a UI value is kept as "shadowed", and every change writes an audit event.
3. **State store:** PostgreSQL with Airlock's own embedded SQL migrations (no migration library).
4. **Core API** for the gateways, authenticated with a **shared secret** read from a secret file. Request IDs are carried across components and appear in the logs (`log/slog`, JSON).
5. **Auth:** a `static` provider behind the `AuthProvider` interface. Users come from the config file and from the admin UI. Passwords are hashed with `x/crypto` (argon2id or bcrypt), and public key login works. Roles and permissions are managed inside Airlock.
6. **Runtime driver interface** and the **Docker driver**: Airlock's own REST client over a Unix socket, including hijacked attach and exec streams, with no Docker SDK. It pulls by tag and records the **digest**. It creates containers with restart policy `no`, a non-root UID, `cap-drop ALL`, `no-new-privileges`, CPU, memory and PID limits, and labels so sessions can be found again.
7. **Storage driver interface** and the **docker storage driver**: one named volume `airlock-home-<user>` per user that records its pool (one pool, `main`). Soft quota: the Core measures usage, warns the user and blocks new sessions when home is full.
8. **airlock-init**: a static PID 1 inside every session. It sets up the user environment: `HOME=/home/<user>`, the passwd entry, the prompt `alice@ansible:latest #1 ~ $`, and `HISTFILE` in home with `history -a`. It runs Airlock's **own persistent terminal multiplexer**, so the shell survives a detach and a re-attach from SSH or the web. One attachment at a time: a takeover disconnects the old one with a message. Window resize works.
9. **Session lifecycle** (UX §1, Arch §5.1): `starting → running (attached/detached) → ended`. Stop, Restart, Recreate (with "newer image available: use newer / keep current (digest)"), Remove, the session limit (default 3; ended sessions don't count), the ended reasons, and the ended-session notice shown once.
10. **Reconciler** in the Core: the idle policy (`stop-on-disconnect` / `idle-timeout` / `keep-running`), ending sessions whose container is gone (reason `outage`), removing leftover containers after a DinD restart, and cleaning up ended sessions after the retention period.
11. **SSH gateway** (`x/crypto/ssh`): password and public key auth through the Core, and a persistent host key (on a volume). The intro screen, Your sessions, and the New session flow (image → tag → name → Starting… with steps and pull progress → shell). Prefix detach `Ctrl-g q`, plus `Ctrl-g Ctrl-g`, `Ctrl-g l` and `Ctrl-g ?`, with raw input. The non-interactive shortcuts `ls` (with `--json` for NDJSON), `resume [N]` and `new IMAGE[:TAG]`, with the exit codes from the approved design.
12. **Web gateway**: a login page (static users), the home screen, and the terminal workspace with xterm.js over Airlock's **own RFC 6455 WebSocket** implementation. Tabs, Detach, Restart, Stop, Recreate, Remove, the takeover card, and the starting and pull-error cards. The web assets are embedded with `embed`: vanilla HTML, CSS and JS, no build step.
13. **Compose stack, Dockerfiles, sample images and README** (see "Deliverables").

**P1: the full approved UX**

14. SSH: Options (Appearance with themes and Rich/Muted accents, including the agreed tweaks; Detach key with the blocked keys; SSH keys; Limits & policy; About), all dialogs, colour fallback (256 → 16 colours → `NO_COLOR`/Monochrome), the ASCII fallback, "terminal too small" below 60×18, redraw on resize, and bracketed paste.
15. **SSH key self-service** (UX §2.8, Arch §3.1), in both SSH and the web: New and Delete only. The Core validates authoritatively: an explicit key type allow-list, RSA of at least 2048 bits, and rejecting DSA, certificates, options and private keys (with the specified message). The title is taken from the key comment. Max 10 keys, a duplicate check per user, last used time and IP, the web **fresh login modal** before adding, the two delete warnings, and audit events. Bootstrap keys defined in the config file work for login but aren't listed.
16. Web: the command palette (`Ctrl+Shift+Space`), the avatar menu, the home storage meter, editor groups (split right and down, max 2, move tab, resize sash), drag and drop, the collapsible sidebar, the tab hover card and right-click menu, the idle and quota toasts, the MOTD toast, and real **SVG icons**. Write the icons inline yourself; no icon library dependency.
17. The web **All settings…** page. It hasn't been mocked up, so design a minimal version in the same style: Appearance (the same theme names as SSH), Terminal (font size), Keys (palette shortcut, detach prefix), SSH keys and Account (sign out everywhere).
18. **Admin UI** (web only, UX §5). It hasn't been mocked up either, so design it in the same visual style; working matters more than pretty. Pages:
    - Users & roles: create, disable and delete users, assign roles, reset passwords.
    - Login & keys: the max number of keys per user.
    - Image catalogue: add an image or tag, set a description, approve, deprecate with an end-of-life date, optionally restrict to roles.
    - Quotas: home size, CPU/RAM and max sessions, as defaults with per-user and per-role overrides, including resizing a home.
    - Statistics: active sessions, usage per image, storage usage, logins over time.
    - Session policy: the idle policy and timeout, and the retention period.
    - MOTD.

    Items managed by the config file are shown **locked** ("Managed by config"), and shadowed values are greyed out.
19. The user's image catalogue view, favourites (listed first in SSH and the web), and deprecated and end-of-life tags (flagged, and blocked for new sessions after their end-of-life date).
20. Audit events (UX and Arch §8, except outbound connections) as structured JSON to stdout and to a file. That output stands in for the SIEM forwarder in the PoC.

### Out of scope (pinned, later, or not for a DinD PoC)

Do **not** build these. Keep the interfaces so they can be added later, and list them in `HANDOVER.md` under "Not done (by design)":

- The **Kubernetes runtime driver and the `kubernetes` storage driver**, which are the production path. The interfaces must let them drop in later; a stub that returns "not implemented" is fine.
- LDAP, OIDC and SAML auth, MFA (Q3), and SSH + SSO options b, c and d (Q2).
- SFTP/SCP to home (Q32), the in-browser editor, and file upload and download, snippets and share links (UX §3.4).
- Shared directories (nice to have, UX §6), multiple storage pools (Q16, Q17), and backups and offloading (Q11, Q33).
- The network egress policy (Q4), `NET_RAW` tools (Q21), extra idle conditions (Q20), SSH key expiry (Q34), opt-in root/sudo images (Q10) and the home expansion request flow (Q9).
- **Outbound connection logging** (Arch §8), which needs conntrack or flow logs on the session network. Only attempt it as a stretch goal once everything else is done.
- Session recording, a live admin session overview with kill, maintenance mode, IdP group mapping, HA, the all-in-one demo image, cosign signing, FIPS mode and a CI pipeline.

### Open questions: PoC defaults

Use these defaults so you never get blocked. Record each one in `HANDOVER.md` under "Decisions made (PoC defaults, pending the human)". **Don't** move them to the "Decided" table in `04-open-questions.md`; the human decides after testing.

| Q | PoC default |
|---|-------------|
| Q7a objects removed from the config file | Keep them; they become UI-managed (with an audit event). |
| Q8 ended session retention | 7 days, as an admin setting. |
| Q22 theme scope | Per user, stored in the DB and shared by SSH and the web. |
| Q23 palette shortcut | `Ctrl+Shift+Space`, with `Ctrl+Shift+L` selectable in settings. |
| Q24 prefix in the web terminal | `Ctrl-g` always goes to the shell. |
| Q25 landing page | The home screen. |
| Q26 closing a browser tab | Detach without a warning. |
| Q28 editor groups | Max 2. |
| Q29 idle toast "Keep alive" | Opens the session in a tab (attaching resets the idle timer). |
| Q30 font size | Only in All settings…. |
| Q31 toasts | Remind again for idle at 5 min left and for quota at 98 %. Stack cap of 3 plus "+N more". |
| Restart hint `Ctrl-g r` | Don't add the key; drop the hint. |
| Internal API auth | A shared secret read from a file. |
| Default idle policy | `idle-timeout` of 8 h, but the **demo config** uses short values (for example 5 min) so the human can see it happen. Document how to change it. |

If you run into something that isn't covered here and really blocks you, pick the simplest option that fits the docs and record it the same way.

## Deliverables

### 1. Go application

The four binaries above, with fast unit tests (`go test ./...`) for:

- the config parser and the precedence rules
- SSH key validation
- WebSocket framing
- the prefix key state machine
- the session state machine and limits
- the Docker client (against a fake HTTP server)
- the dependency boundary check

### 2. Dockerfiles

A multi-stage build; one Dockerfile with one target per component is fine. Build stage `golang:1.27-alpine` with `CGO_ENABLED=0 -trimpath`, built from `vendor/`. Final stage `distroless/static:nonroot` or `scratch`. Images: `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway` and `airlock-init`.

### 3. Docker Compose (`compose.yaml` at the repo root, the main build and run tool)

Services: `postgres`, `dind`, `registry`, `core`, `ssh-gateway` (port **2222**) and `web-gateway` (port **8080**), plus one-shot helpers as needed (for example `seed-images` and `init-bin`). `docker compose up -d --build` must bring up a working stack from a clean clone with no manual steps. Use healthchecks and `depends_on` conditions so services start in the right order. Use named volumes for the Postgres data, the SSH host key and the DinD storage.

**Security requirements for the stack (test them):**

- **Only the Core can reach the Docker API.** Expose DinD's API on a **Unix socket in a shared volume that is mounted only into the Core** (and the seeding helper), **not** on TCP. Otherwise a session container could reach `dind:2375` through its default gateway and get root on the whole stack.
- **Session containers must not reach Postgres, the Core API or the Docker API.** Put DinD on a network without Postgres or the Core on it; the Core talks to DinD over the socket only. The gateways reach only the Core, and only the Core reaches Postgres.
- Prove it in the E2E test: from inside a session, connections to the Postgres port, the Core API port and port 2375 must fail.

**Sample tooling images.** These stand in for the external image pipeline (G9, C7); Airlock itself never builds images.

- Add an `images/` directory with 2 or 3 small sample images that follow the image contract (C1–C9, including the labels and a `ping` without file capabilities), for example `airlock/base`, `airlock/ansible` and `airlock/net-tools`.
- A seeding helper builds them and pushes them to `registry:5000`. At least one image gets **two tags**, so the "newer image available" flow can be tested.
- Document a command that **publishes a newer `latest`** later, for example `docker compose run --rm seed-images publish base 1.2`.
- Optionally, add a small `demo-target` SSH server on the session network so the human can test onward SSH from a session.

**airlock-init injection:** your choice. One simple option is a shared volume that a one-shot service fills from the `airlock-init` image, which DinD then bind-mounts read-only into every session container. Record the choice.

**Known DinD gotchas to handle (record how you handled them):**

- A new named volume is owned by root, but `/home/<user>` must be owned by the user's UID. One way: a short-lived root helper container with only `CAP_CHOWN` when the volume is created.
- Writing the passwd entry conflicts with a read-only root filesystem (Arch §4.1 says read-only only "where the image allows it"). A writable root filesystem is acceptable for the PoC if you record it.
- Soft quota: measure volume usage through the Docker API (`/system/df`), warn the user and block new sessions when home is full.

**Demo data in the config file** (`config/airlock.jsonc` or similar, mounted into the Core): an admin user, two normal users (for example `alice` and `bob`), the sample images in the catalogue, and short demo timeouts. Passwords come from **secret files** generated on the first run, or from a git-ignored `.env`. **Never commit real secrets.** Print or document where the demo credentials can be found.

### 4. Makefile (a thin wrapper that only needs Docker)

`make up`, `make down`, `make logs`, `make test` (unit tests in a Go container), `make e2e`, `make vendor` and `make reset` (wipes the volumes). Every target must have a timeout or otherwise be bounded.

### 5. E2E smoke test

`scripts/e2e.sh` or a Go test program, run against the live Compose stack. At minimum it checks that:

- the stack comes up healthy
- SSH password login works
- `ssh -p 2222 alice@localhost ls --json` works
- `new base` creates a session, and a command inside it runs as the right non-root UID with home mounted
- a file written to home survives Stop + Recreate, and a file in `/tmp` doesn't
- detach and resume keeps the same shell (for example, an env var set before the detach is still set)
- a web login plus a WebSocket attach to the same session triggers a takeover
- the session limit is enforced
- after adding an SSH key (through the Core API or the web), key login works
- the network isolation checks above pass
- a gateway restart (`docker compose restart ssh-gateway web-gateway`) does **not** end sessions
- a DinD restart **does** end them, with reason `outage`

Hand the heavy test run to the **Tester** subagent, which writes `work/01-airlock-v1-poc/TEST-REPORT.md`. Raw logs go to `work/01-airlock-v1-poc/test-logs/`, which is git-ignored.

### 6. README.md for the human

Replace or extend the root README. It covers:

- What this PoC is and isn't (DinD is for dev and the PoC only; Kubernetes comes later).
- Prerequisites: Docker and Compose only, no Go needed.
- Build and run: one command, how long the first run takes, and how to check the stack is healthy.
- Where the demo credentials are, and how to reset everything.
- A step-by-step **manual test checklist** with the expected result of each step:
  - SSH login and the intro screen; a new session from SSH; detach with `Ctrl-g q` and resume
  - opening the same session on the web and seeing the takeover
  - the web workspace: tabs, split, palette, toasts
  - stop, restart, recreate and remove
  - "newer image available": publish a new tag, then restart
  - an idle timeout ending a session, and the ended-session notice
  - SSH keys: add one on the web with the fresh login, log in with it, see the delete warnings
  - the non-interactive shortcuts
  - quotas: fill home, see the warning and the blocked new session
  - the admin UI: users, catalogue, deprecating a tag, quotas, policy, stats, a config-locked setting
  - where the audit log is
  - a gateway restart keeps sessions; a DinD restart ends them
- How to change the config (hot reload), and where the logs and audit events are.
- Troubleshooting: ports in use, DinD needs privileged mode, the first pull is slow, how to wipe the state.
- Known limitations, and what was deliberately left out.

### 7. Docs and handover

- `HANDOVER.md` (detailed, for the next AI) and `SUMMARY.md` (short and light-hearted, for the human), following the skills.
- If reality forces a design change, update the full doc **and** its `.summary.md`, bump the version line, and log the change under "Design changes" in `HANDOVER.md` (AGENTS.md §4). Update the §10.2 dependency table if you add anything.

## Rules that must not be broken

- Users never get a shell on the host. Session containers run **no SSH server**.
- Session containers run with a non-root UID, all capabilities dropped, `no-new-privileges`, restart policy `no` and CPU, memory and PID limits.
- Airlock never builds images; it only pulls them. The seeding helper stands in for the external pipeline and is not part of Airlock.
- The gateways and the Core keep **no session state in memory**, and sessions survive gateway restarts.
- Only the Core holds the DB and runtime credentials. The gateways never import the DB driver or the runtime clients.
- No new third-party dependencies beyond `x/crypto` and `lib/pq` (plus `x/sys` if justified) and the vendored xterm.js and its fit addon. No TUI framework, no WebSocket library, no Docker SDK, no YAML, no JS framework and no build step.
- No secrets committed. `.gitignore` covers generated secrets, `test-logs/` and build output.
- Bounded commands only (AGENTS.md §6.1): timeouts everywhere, no giant heredocs, small output.

## Definition of Done

- [ ] `docker compose up -d --build` from a clean clone brings up a healthy stack with no manual steps.
- [ ] `make test` (the unit tests) passes, and `go vet ./...` is clean.
- [ ] The E2E smoke test passes against the live stack, and the Tester's `TEST-REPORT.md` has no open blocking failures.
- [ ] All P0 items work end to end. P1 items are done, or each missing one is listed in `HANDOVER.md` and `SUMMARY.md` with the reason.
- [ ] You (or the Tester) have walked through the README's manual test checklist once, and every step behaves as described.
- [ ] `PLAN.md`, `STATUS.md` (state `done` or `testing`), `HANDOVER.md`, `SUMMARY.md` and any changed design docs (with their summaries) are committed.
- [ ] The working tree is clean and all work is committed to `main`.
