# TEST REPORT — 01-airlock-v1-poc

## Run 2 — 2026-11-28 14:14–14:36 — PASS (one minor leftover, F9)

Confirmation run for the fixes in `a09d83e`.

### Summary

| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Clean bring-up (main repo) | `timeout 300 make reset`, then `timeout 1200 docker compose up -d --build` | all 10 services OK | 0 | 0 | 0 | 44 s (build cache warm) |
| Unit + vet | `make test` and `scripts/go.sh test -count=1 -v ./...` | 45 tests / 11 pkgs, vet clean | 0 | 0 | 0 | ~1 s |
| E2E | `make e2e` ×2 | 12/12 ×2 | 0 | 0 | 0 | ~27 s each |
| F1–F8 re-verification | manual: SSH pty driver, browser automation, curl | 8/8 fixed | 0 | 0 | 0 | ~15 min |
| README regression §1, 2, 5, 9, 11 | manual | 5/5 | 0 | 0 | 0 | ~10 min |

**Verdicts:** bring-up PASS · unit PASS · E2E PASS · F1–F8 PASS · regression PASS · new minor finding F9 (cosmetic).

Environment: as in Run 1 (Docker 29.9.2, Compose v5.6.1, `golang:1.27-alpine`, Python 3.12.3, OpenSSH 9.6p1, Chromium automation). Commit under test `a09d83e`. `config/airlock.jsonc` wasn't touched (`git diff --exit-code config/` clean).

Bring-up: `make reset` emptied `.secrets/`. `docker compose up -d --build` finished in 44 s with no manual steps and generated `.secrets/registry_password` (new). `docker compose ps -a`: postgres, dind, registry, core, ssh-gateway and web-gateway `(healthy)`; secrets-init, init-bin and seed-images `Exited (0)`; demo-target `Up`.

E2E: both runs 12/12. The isolation check now also asserts anonymous `POST`/`GET` to the registry return 401 from inside a session. I reviewed the new assertion: the tokens are built by the shell (`'POST=%''{http_code}'`), so it isn't vacuous. Logs: `test-logs/r2-e2e-1.log`, `r2-e2e-2.log`.

### F1–F8 re-verification

| # | Check | Result |
|---|-------|--------|
| F1 | Fresh alice `base:latest` session: `/etc/resolv.conf` has `search airlock.internal` and `options ndots:1`; `getent hosts demo-target` → `172.20.0.2 … demo-target`; `ping -c1 demo-target` OK; `ssh demo-target` reaches its sshd (`Permission denied (publickey,password,…)`). E2E ping assertion passes. | FIXED |
| F2 | From a session to the registry IP (172.20.0.4:5000): anonymous blob-upload `POST` 401, `GET /v2/_catalog` 401, guessed `-u airlock:airlock` 401. No registry variables in the session environment. The gateways mount only `api-secret` (and the SSH host key); registry credentials are only in `core` and the seeding helper. `make publish IMAGE=base VERSION=1.2` worked with auth (8 s), and the Core pulled 1.2 with auth on restart (see §5). | FIXED |
| F3 | `GET /api/admin/stats` → `per_image: [{image: base:latest, starts: 8, active: 2}, {image: net-tools:latest, starts: 5, active: 0}]`; the Admin › Statistics page shows the *Usage per image (last 30 days)* table filled. No ERROR/WARN in the Core log. | FIXED |
| F4 | Settings › SSH keys › New key, wrong password → the modal stays open with *Wrong password.*, URL unchanged; the correct password then opens *New SSH key*. | FIXED |
| F5 | The SSH takeover dialog shows "at 13:22 UTC" and the ended notice "at 13:32 UTC" (default `TZ=UTC`). With `TZ=Europe/Oslo docker compose up -d ssh-gateway` the notice showed "at 14:32 CET". Restored afterwards (`TZ=UTC` in the container). | FIXED |
| F6 | Avatar menu: open → Esc → click avatar opens it again (counts 1/0/1). The tab context menu Esc → avatar opens. Click-away closes. Clicking the avatar while open keeps it open (re-renders) instead of toggling; acceptable. | FIXED |
| F7 | Web home "last used 2m ago (ssh)", admin Users "Last login: just now"; `ssh alice@… ls` UPTIME `<1m`. Remaining spots: see F9. | FIXED (with F9) |
| F8 | A web tab on #2; #2 stopped and removed via the API → within ~5 s the tab shows "#2 was removed · It was removed from another window or over SSH. · Close tab". | FIXED |

### README regression

| § | Result | Notes |
|---|--------|-------|
| 1 | PASS | Intro, picker (base tags `latest = 1.1`, `1.0 ! deprecated, EOL 2027-03-31`), the *Starting #1 base:latest (demo)* screen with the steps (✓ Checking quota, ✓ Pulling, Preparing home, Starting container), shell prompt, `id` uid 10002(alice), `Ctrl-g` key bar, detach message, resume keeps `$DEMO`, `Ctrl-g ?` and `Ctrl-g x` bars, too-small screen at 50×15 and redraw. |
| 2 | PASS | Web login, *Resume #1* card, workspace replay, `$DEMO` from the web, SSH *Session taken over* dialog with zone, *Take it back* → the web tab shows `⇄ SSH` and the *Session taken over* card. |
| 5 | PASS | With registry auth: `make publish` OK; `newer_version 1.2` on the running session within ~30 s; SSH list *newer image*; `R` → confirm → newer dialog (1.1 vs 1.2 digests); Keep → `airlock/base 1.1`; Use newer → `airlock/base 1.2`. The dialog wording has F9. |
| 9 | PASS | bob: `fallocate -l 600M` allowed; after ~45 s `full: true` (117%), SSH footer `Home 0.6 / 0.5 GiB ██████████ ! 117% full`, SSH `n` → *Your home is full*, web API 409 `home_full`; after `rm` and ~40 s new sessions work again. The web banner/toast wasn't rechecked visually this run (same `/api/me` data as Run 1). |
| 11 | PASS | `docker compose restart ssh-gateway web-gateway`: the attached SSH client drops (exit 255), sessions stay `running`, `resume 1` returns to the same shell (`$GW` still set). `docker compose restart dind`: both running sessions end with `outage` within ~10 s, no leftover managed containers in DinD, the next SSH login shows *ended · outage … at 13:32 UTC*, Recreate works (`airlock/base 1.2`, pulled with registry auth). |

### Failures

#### F9: "just now ago" is still in the newer-image dialogs and the SSH tag list — severity: minor (cosmetic)
- Repro: right after `make publish IMAGE=base VERSION=1.2`, restart a running `base:latest` session over SSH (`s`, `R`, `y`) → *A newer base:latest is available (published just now ago).* A freshly published tag in the SSH picker shows the same pattern.
- Suspected cause: the F7 fix covered `home.js`/`admin.js`/`shortcuts.go` but not these places, which still append `" ago"` to `ago(...)`: `internal/sshgw/views.go:542` (newer dialog), `internal/sshgw/views.go:761` and `:764` (tag info in the picker), `internal/webgw/static/js/common.js:486` (web newer-image dialog).
- Suggested fix: use `A.since()` in common.js:486, and add an equivalent `since()` helper in `internal/sshgw` (return "just now" without " ago").

### Flaky tests
- None.

### Fixes applied by Tester
- None this run.

### Tests added
- None. E2E now covers registry access from a session (added by the Implementer in `a09d83e`).

### Suggestions
- One browser console 403 showed up right after a logout → admin login switch (13:34:04). It didn't reproduce: no ≥400 responses while visiting all admin pages, home and workspace. Probably a poll that was in flight during the logout; not worth chasing unless it shows up again.
- Each `docker compose up -d <service>` (e.g. the TZ check) re-runs the one-shot helpers secrets-init, init-bin and seed-images (all exit 0). That's harmless and idempotent; only worth knowing when reading `docker compose ps -a`.

### Not tested
- Run 1 sections 3, 4, 6, 7, 8 and 10 weren't repeated, except the parts touched by F3, F4, F6, F7 and F8 above.
- Cold first-build time (build cache still warm).

### State left behind
- Stack running from `/home/aundhe1m/linux-jumphost`, all services healthy, `ssh-gateway` back on `TZ=UTC`.
- alice: #1 running (recreated after the DinD test; it will idle out after 5 min), #2 ended (outage, notice seen). bob: ended session, home emptied. `base:latest` = 1.2 in the registry.

## Run 1 — 2026-11-28 13:07–14:10 — FAIL

### Summary

| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Clean-clone bring-up | `make reset`, `git clone` → `/tmp/airlock-clone`, `timeout 1200 docker compose up -d --build` | all 10 services OK | 0 | 0 | 0 | 41 s (build cache warm) |
| Unit + vet | `make test` and `scripts/go.sh test -count=1 -v ./...` | 45 tests / 11 pkgs, vet clean | 0 | 0 | 0 | ~1 s (cached toolchain) |
| E2E (original script, commit 52e41bb) | `make e2e` (clone ×1, main ×2) | 12/12 ×3 | 0 | 0 | 0 | 26–27 s each |
| E2E (after Tester fix 2dbfab2) | `make e2e` ×3 | 11/12 ×3 | 1 (F1) ×3 | 0 | 0 | 26 s each |
| README manual checklist §1–11 | SSH via `scripts/e2e/sshdrive.py` pty driver, web via browser automation + curl | 10 of 11 sections PASS; §10 statistics FAIL (F3) | see F1–F8 | 0 | parts, see *Not tested* | ~45 min |
| Security checks | in-session probes (126 host:port pairs), `docker inspect`, `netstat` in dind, binary scan | all required checks PASS | 1 extra finding (F2) | 0 | 0 | ~5 min |

**Verdicts:** bring-up PASS · unit PASS · E2E FAIL (F1, deterministic 3/3; the original 12/12 was a false pass) · manual PARTIAL (F3–F8) · security PASS for the required checks, plus finding F2.

Environment: Docker Engine 29.9.2, Docker Compose v5.6.1, `docker:dind` inside Compose project `airlock`, `golang:1.27-alpine` for unit tests, host Python 3.12.3, OpenSSH_9.6p1, Chromium via browser automation. Tested commit `52e41bb` (product code); `b34b7e9` (docs only) landed during the run; Tester fix `2dbfab2`. Demo config unchanged (`session.idle_timeout` 5m; config file restored byte-identical, `git diff --exit-code config/` clean).

Bring-up details: after `make reset` the clone came up with no manual steps in 41 s. `docker compose ps -a`: postgres, dind, registry, core, ssh-gateway, web-gateway `(healthy)`; secrets-init, init-bin, seed-images `Exited (0)`; demo-target `Up`. `.secrets/` was generated. The clone was torn down with `docker compose down -v`, deleted, and the stack brought back up from the main repo (41 s, all healthy). The README's "3 to 6 minutes" for a first run wasn't measured, because the Docker build cache was warm.

### Failures (most severe first)

#### F1: Short host names don't resolve in sessions (`ping demo-target` fails), hidden by a vacuous E2E assertion — severity: major
- Test: `scripts/e2e/e2e.py::network_isolation` (ping part); README §0 diagram "onward SSH to demo-target"
- Repro: `make e2e`, or: `ssh -t -p 2222 alice@localhost new base`, then `getent hosts demo-target; ping -c1 demo-target` → `ping: demo-target: Name has no usable address`. `nslookup demo-target` (busybox, applies search) and `getent hosts demo-target.airlock.internal` both work.
- Expected vs actual: expected `ping demo-target` to work from a session; it fails in every session (fresh and old, before and after a DinD restart).
- Log excerpt (full log: `test-logs/r5-e2e-fixed.log`, same in r6/r7):
  ```
  14:01:55 FAIL  network isolation: no Postgres, Core API or Docker API from a session (ping works): unprivileged ping to demo-target failed: ping -c1 -W3 demo-target >/dev/null && echo PING''OK; echo P1-$?
  E2E: 11 passed, 1 failed
  ```
  Session `/etc/resolv.conf`: `nameserver 127.0.0.11`, `search airlock.internal`, `options ndots:0`.
- Suspected cause: `internal/core/runtime/docker/driver.go:109` sets only `DnsSearch`. Docker copies `options ndots:0` from DinD's resolv.conf. With `ndots:0`, musl (Alpine images) never applies the search list, so `demo-target` is only tried as an absolute name. Docker's embedded DNS doesn't forward single-label names (see the comment at driver.go:24), so the lookup fails. glibc images would try the search list, musl ones don't.
- Proven fix: `docker run --network airlock-sessions --dns-search airlock.internal --dns-option ndots:1 registry:5000/airlock/base:1.2 getent hosts demo-target` → `172.19.0.2 demo-target.airlock.internal … demo-target`.
- Suggested fix: add `DNSOptions []string \`json:"DnsOptions,omitempty"\`` to HostConfig in `internal/core/runtime/docker/client.go:282` and set it to `["ndots:1"]` (or make it configurable next to `dns_search` in `config/airlock.jsonc:25`) in driver.go:109. E2E check 6 then passes as written.
- Why the original E2E passed: `shell()` returns the echoed command line plus output, so `"PINGOK" in out`, `"CLOSED-<port>" in out` and `"WRITABLE" in out` were always true. The Tester fixed this, see below. The CLOSED (isolation) and WRITABLE checks still pass for real after the fix.

#### F2: The image registry is writable from inside a session (no auth, reachable by IP) — severity: major (security; PoC-acceptable only if documented)
- Test: manual security probe (new, not in E2E)
- Repro: in any session run `curl -s http://172.19.0.3:5000/v2/_catalog` (registry container IP on the Compose `sessions` network; `docker inspect` the registry container to find it) → `{"repositories":["airlock/ansible","airlock/base","airlock/net-tools"]}`; `curl -s -o /dev/null -w '%{http_code}' -X POST http://172.19.0.3:5000/v2/airlock/base/blobs/uploads/` → `202`, so a push is accepted.
- Expected vs actual: session users shouldn't be able to modify approved images. Today any user can push to `registry:5000/airlock/base:latest`, and the next session of **every** user runs that image (cross-user supply-chain compromise).
- Log excerpt: `test-logs/r4-netprobe.log` (`OPEN-172.19.0.3:5000`) and the curl output above.
- Suspected cause: `compose.yaml:82-86`. `registry:2` has no auth and sits on the `sessions` network, which DinD NATs session traffic into. Session containers don't need the registry, only the DinD daemon does.
- Suggested fix (pick one): (a) a DinD `iptables` rule in `DOCKER-USER` that drops traffic from the `airlock-sessions` subnet (172.18.0.0/16 inside DinD) to the registry. (b) Put the registry on a network only the `dind` container is attached to, plus a drop rule from session subnets. (c) Run the registry read-only (`REGISTRY_STORAGE_MAINTENANCE_READONLY`) and seed or publish through an htpasswd-protected instance. In every case, add an E2E assertion that a blob-upload POST from a session fails. Also note: sessions can reach the host-published 8080 and 2222 via the bridge gateways (172.19.0.1, 172.20.0.1). That's the same as reaching them from outside, so it's probably fine, but it's worth a line in the docs.

#### F3: Admin › Statistics "usage per image" is always empty (SQL error swallowed) — severity: major (feature broken, silently)
- Test: README §10 Statistics
- Repro: start any session; as admin `GET /api/admin/stats` → `"per_image": []` while `sessions.running` is 1 and `audit_events` has 12 `session.create` rows.
- Log excerpt (query run in Postgres by hand):
  ```
  ERROR:  subquery uses ungrouped column "audit_events.data" from outer query
  LINE 1: ...) FROM sessions s WHERE s.image || ':' || s.tag = data->>'im...
  ```
- Suspected cause: `internal/core/app/admin.go:652-655`. The correlated subquery references `data->>'image'` in a GROUP BY query. `q()` at admin.go:625-629 returns an empty slice on error without logging it.
- Suggested fix: aggregate in a derived table first, e.g. `SELECT t.image, t.created, (SELECT count(*) FROM sessions s WHERE s.image||':'||s.tag = t.image AND s.state<>'ended') FROM (SELECT data->>'image' AS image, count(*) AS created FROM audit_events WHERE … GROUP BY 1) t ORDER BY 2 DESC`. Also make `q()` log the error (and ideally add a unit/integration test for the stats queries).

#### F4: A typo in the "Log in again" (re-auth) password sends the user to the login page — severity: minor
- Test: README §7 (web SSH keys, re-auth modal)
- Repro: Settings › SSH keys › New key, enter a wrong password, Continue → the browser navigates to `/login`. The session cookie is still valid (`GET /api/me` → 200 afterwards).
- Expected vs actual: an inline "Wrong password." in the modal; actual is a redirect to the login form.
- Suspected cause: `internal/core/app/user.go:451` returns HTTP 401 for a wrong re-auth password, and `internal/webgw/static/js/common.js:89` treats every 401 as "not logged in" (`location.href = '/login'`).
- Suggested fix: return 403 (`invalid_credentials`) from `WebReauth`, or exempt `/web/reauth` from the 401 redirect.

#### F5: SSH TUI shows times in UTC, while the web shows local time — severity: minor
- Repro: takeover dialog over SSH: "opened from the web at 12:17" (local 13:17); web: "01:17 PM". Ended notice: SSH "at 12:36", web "01:36 PM". Options › SSH keys "Last used 2026-11-28 12:35".
- Suspected cause: `internal/sshgw/options.go:605` (and the other `.Local()` formatters in `internal/sshgw/`) run in a container without `TZ`, so Local is UTC and no zone is shown.
- Suggested fix: pass `TZ` to `ssh-gateway` in `compose.yaml` (and ship tzdata or embed `time/tzdata`), or print the zone (`15:04 MST`), or use the user's timezone preference.

#### F6: Menus leave a stale one-shot document click listener: the avatar menu needs extra clicks after Esc — severity: minor
- Repro (web): open the avatar menu, press Esc, click the avatar → the menu opens and closes immediately. The same happens after toggling it closed with the avatar button. Measured: open=1, after Esc=0, re-click=0, again=0.
- Suspected cause: `internal/webgw/static/js/common.js:231` registers `document.addEventListener('click', A.closeMenu, {once:true})` on every `A.menu()`. Closing by Esc (`:341`), an item click (`stopPropagation`, `:223`) or re-opening doesn't remove it, so the next click anywhere closes the next menu.
- Suggested fix: in `A.closeMenu` call `document.removeEventListener('click', A.closeMenu)`, or ignore clicks whose target is inside the menu or its anchor.

#### F7: Wording glitches: "just now ago", "justnow" — severity: minor (cosmetic)
- `internal/webgw/static/js/home.js:42` (`'last used ' + A.ago(..) + ' ago'`) → "last used just now ago (web)". The admin Users table "Last login" shows "just now ago" too.
- `internal/sshgw/shortcuts.go:81` strips spaces from the uptime → `ssh … ls` prints `justnow`.
- Suggested fix: make `A.ago()` callers skip " ago" when the result is "just now"; in `ls`, map "just now" to `0m`.

#### F8: A web tab for a session removed from another client keeps showing Recreate/Remove — severity: minor
- Repro: open #2 in the web workspace, stop it, then remove it over SSH (`D`) → the web tab stays as "#2" with the ended card and Recreate/Remove buttons for a session that no longer exists.
- Suggested fix: close (or mark "removed") tabs whose session disappears from `/api/me`.

### Flaky tests
- None. Each E2E variant was run 3 times with identical results; F1 fails 3/3.

### Fixes applied by Tester
- `2dbfab2` — `scripts/e2e/e2e.py`: the `CLOSED-<port>`, `PINGOK` and `WRITABLE` tokens are now built by the shell (`$((port))`, `PING''OK`, `WRIT''ABLE`), so the echoed command line can't satisfy the assertions. 4 lines, test-side only. This exposed F1.

### Tests added
- None committed. Ad-hoc probes used during the run (not in the repo): the in-session TCP sweep over 7 names + all Compose/DinD IPs × ports 5432/7000/2375/2376/5000/8080/2222 (`test-logs/r4-netprobe.log`), and the registry push probe (F2). Suggest adding both to E2E check 6.

### Manual checklist walk-through (README §1–11)

| § | Result | Notes |
|---|--------|-------|
| 1 SSH intro, new, detach, resume | PASS | Intro, picker (base tags `latest = 1.1`, `1.0 ! deprecated, EOL 2027-03-31`; net-tools `0.9 ✗ end of life`), shell banner and prompt, uid 10002(alice), key bar, detach message with idle-timeout 5m, resume keeps `$DEMO` and replays output, `Ctrl-g ?` / `Ctrl-g x` bars, too-small screen at 50×15 and redraw. The *Starting …* step list wasn't caught over SSH (image local, too fast); it was seen on the web (§4). The key that dismisses the `Ctrl-g ?` bar is also passed to the shell (a stray space showed up later); possibly intended. |
| 2 Web takeover | PASS | Home card, Resume opens the tab with replay, SSH shows *Session taken over* (Chrome, IP); *Take it back* works both ways, the web tab shows `⇄ SSH`. Times differ by timezone (F5). |
| 3 Workspace | PASS with F6 | Palette sections and Esc; `Ctrl+Space` reaches the shell (`^@` in `cat -v`); New session modal: ★ favourite moves to top and persists; tags and EOL strike-through; Enter starts. Split right, sash resize (965→663 px), split buttons disabled at 2 groups, drag tab onto the other strip merges, drag over the right half shows *Split right · opens in a new group* and drop splits, hover card, context menu (Split disabled), 48 px rail, avatar menu items (F6), MOTD dismiss persists across reload, navigation away gives no warning and the session keeps running. |
| 4 Stop/recreate/restart/remove | PASS (F8) | Stop confirm → *ended · you stopped it*; SSH list `○ ended stopped …`; Recreate keeps `~/notes.txt`, `$DEMO` empty, `/tmp` fresh; Restart confirm → starting card with steps → new shell; SSH `S` confirm, `D` on running → *Only ended sessions can be removed*, `D` on ended → confirm → removed. |
| 5 Newer image | PASS | `make publish IMAGE=base VERSION=1.2` (8 s); `newer_version` 1.2 visible right away; SSH list *newer image*, web sidebar badge and `↑` on the tab; SSH `R` → Y/N confirm, then the newer dialog (1.1 vs 1.2 digests); Keep → `airlock/base 1.1`; Use newer → `airlock/base 1.2`. |
| 6 Idle timeout | PASS | 3 detached sessions; web toasts *stops in 3m…* with Keep alive / Let it stop; SSH intro *! #1 … stops in under a minute*; ended at +5m00–03s with `idle-timeout` / "idle for 5m (idle-timeout)"; SSH centred dialog (Enter/D/L); web home inline cards; L marks seen. |
| 7 SSH keys | PASS with F4 | Re-auth modal; private-key paste rejected with the right message (on a real single paste event); `ssh-dss` rejected; title pre-filled `me@laptop`; key login works and *last used … from 172.18.0.1*; SSH delete dialog shows *You're logged in with this key…*; SSH `N` with bracketed paste adds the key. |
| 8 Shortcuts | PASS (F7) | `ls` table (`justnow`), `ls --json` NDJSON, `resume`/`resume 1` messages and detach line, `new net-tools` ready, `resume 9` → exit 2 (`no session 9`, README says `#9`), limit → `session limit reached (3/3)` exit 3. |
| 9 Quotas | PASS | bob: 600M fallocate allowed; meter `Home 0.6 / 0.5 GiB ██████████ ! 117% full`; SSH `n` → *Your home is full* dialog; web 409 `home_full`, red banner on home, quota toast in workspace (no *Remind me at 98%*, as usage is already >98%); after `rm` and ~30 s new sessions work. |
| 10 Admin | PARTIAL (F3) | Users: carol create/disable (SSH 255, web refused)/enable/roles/reset password/delete OK, config users locked (UI disabled, API 409). Keys limit 2 → `SSH keys (2/2)`, *Key limit reached (2/2)*. Catalogue: config images locked; `tools` added, tag 1.0 deprecated with past EOL → `tools:1.0 reached its end of life … ` (409). Quotas: alice 1 GiB → `quota_bytes` 1073741824; bob locked (409). Stats: active list + admin Stop (`stopped by an admin`, notice set), logins chart data OK, **per-image empty (F3)**. Policy/MOTD locked. Audit log shows logins, session lifecycle incl. takeover, key, admin and setting events. Config lock/shadow: remove line → editable (`default`), UI `3d` (`ui`), line back → locked, `shadowed: 3d`, remove again → `3d` restored; each step wrote `setting.changed` with source. Test settings were reset afterwards. |
| 11 Restarts | PASS | Gateway restart while attached in the web: the session survived (`$GW` still set) and the tab reconnected; the *Connection lost — Reconnecting…* card wasn't observed (reconnect was faster than 300 ms polling). DinD restart: session ended with `outage`, notice on next SSH login, Recreate works (`airlock/base 1.2`), leftovers removed (E2E). |

### Security checks
- From inside a session (admin #1, after the gateway restart): 126 host:port probes over `postgres`, `core`, `dind`, `registry`, gateways, `airlock-dind-1`, all Compose container IPs, and the DinD/bridge gateway IPs × {5432, 7000, 2375, 2376, 5000, 8080, 2222}. **Postgres, Core API and Docker API were closed everywhere.** Open: `172.19.0.3:5000` (registry, F2), and `172.19.0.1`/`172.20.0.1` :8080/:2222 (host-published gateway ports).
- Session container (`docker inspect`, `test-logs/r4-inspect-admin.json`): `User 10001:10001`, `Privileged false`, `CapDrop [ALL]`, no CapAdd, `no-new-privileges:true`, `RestartPolicy no`, `NanoCpus 1e9`, `Memory 2 GiB` (= swap), `PidsLimit 512`, network `airlock-sessions` only, no port bindings, mounts: `/airlock` ro bind + home volume rw. In-session: `CapPrm/CapEff/CapBnd 0`, `NoNewPrivs 1`, Seccomp 2, cgroup `pids.max 512`, `memory.max 2147483648`, `cpu.max 100000 100000`.
- DinD: `dockerd --host=unix:///var/run/dind/docker.sock` only; `netstat -tln` shows only the embedded DNS on 127.0.0.11. **No TCP 2375/2376.**
- Gateways: `internal/depcheck` passes (unit tests). Cross-check: the exported `ssh-gateway` and `web-gateway` images contain 0 `lib/pq` strings; `core` contains 7.

### Suggestions
- Add the registry-push probe (F2) and a real ping or `ssh demo-target` check to E2E check 6, and assert that no `OPEN-` line appears at all.
- `shell()` in e2e.py could return only the text after the echoed command (e.g. by printing a start marker built with `$((…))`) so future assertions can't be vacuous again.
- Log errors in `admin.go` `q()`, and think about a small DB-backed test for the stats/audit SQL (F3 slipped through because there is no test against Postgres).
- `ERR_ABORTED` "requestFailed" events showed up in the browser for successful POST/PUT calls (favourites, stop, reauth, create image), which returned 204/201 when retried with curl. Probably harmless (fetch with no body read), but worth a look if a user reports spurious errors.
- A 403 is logged in the browser console on page load for non-admin users (bob's workspace) and once on the admin page. Probably an admin-only fetch made unconditionally; harmless, but noisy.
- README tweaks: §8 says `no session #9` (actual `no session 9`); §5 SSH `R` has a Y/N confirm before the newer-image dialog; §3 "the other group is dimmed" was hard to see in screenshots.
- `make publish` re-runs `init-bin` (dependency of `seed-images`). That's harmless, but `docker compose ps -a` then shows a fresh `Exited (0)` time.

### Not tested
- Cold first build time (README "3 to 6 minutes"): the build cache was warm, so the bring-up took 41 s.
- Visual details that need a human eye: inactive group dimming, tab insertion marker during a real mouse drag (DnD was exercised with synthetic HTML5 drag events), the *Connection lost — Reconnecting…* card, palette ↑/↓ navigation (only open/Esc and content were checked), the workspace toast variant of the ended notice, Quotas/Statistics/Policy/MOTD/Audit page rendering (verified via the same JSON API the pages use).
- Web *Remove* button on an ended session (removal tested via SSH `D` and the API).
- §7 second warning (*This is your last way to log in over SSH…* for a user without a password); this needs a passwordless user and wasn't set up.
- Real clipboard paste in the browser (emulated with a single `insertFromPaste` input event; Playwright's `insertText` splits multi-line text into several input events, which clears the private-key warning; real paste doesn't).

### State left behind
- Stack running from `/home/aundhe1m/linux-jumphost`, all services healthy, DinD freshly restarted by the last E2E run. `/tmp/airlock-clone` deleted (its volumes removed with `down -v`).
- Test data cleaned up: `e2e` and `carol` users deleted, `tools` image removed, alice's test keys and favourite removed, admin UI settings cleared (no shadowed values), `config/airlock.jsonc` byte-identical.
- Left on purpose: ended sessions in users' lists (alice, bob, admin) and bob's home volume, `registry:5000/airlock/base:1.2` (now `latest`, from README §5), one abandoned blob upload in the registry from the F2 probe.
