# TEST REPORT — 03-auth-ldap-requests

## Run T1 — 2026-11-28 20:20 — PASS (with minor findings)

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Unit + vet | `make test` (+ uncached `scripts/go.sh test -count=1 -v ./...`) | 14 pkgs / 55 top-level tests | 0 | 0 | 0 | ~1 min |
| E2E, default stack (static only) | `make up && make e2e` | 12 | 0 | 0 | 0 | 34 s |
| E2E, fresh LDAP bring-up, run 1 | samba + volumes removed, `make up-ldap && make e2e` | 19 (12 + 7 LDAP) | 0 | 0 | 0 | 49 s |
| E2E, LDAP, run 2 (repeatability) | `make e2e` | 19 | 0 | 0 | 0 | 50 s |
| E2E, LDAP, run 3 (with added asserts) | `make e2e` | 19 | 0 | 0 | 0 | 47 s |
| Security: gateway isolation | `docker inspect`, `nc` from frontend/backend/directory nets | all as expected | 0 | – | – | – |
| Security: dependency boundary | `go list -deps ./cmd/airlock-{ssh,web}-gateway` + `internal/depcheck` | clean | 0 | – | – | – |
| Security: secrets in git / logs / APIs | `git ls-files`, value grep of `.secrets/*` over git, service logs, audit log, admin APIs | clean | 0 | – | – | – |
| Security: cookie isolation probe | `test-logs/cookie_probe.py` | 24 | 0 | – | – | ~10 s |
| SSH banners (UX §2.1) | `test-logs/ssh_probe.py` | 11 cases as specified | 0 | – | – | ~15 s |
| LDAP input edge cases | `test-logs/edge_probe.py` | 23 | 1 (F1) | – | – | ~10 s |
| UI vs approved screenshots | Playwright 1.65 + cached chrome-headless-shell, `test-logs/ui_capture.py` | 21 states compared | 0 functional, cosmetic deviations (F4) | – | – | ~1.5 min |

Environment: Docker 29.9.2, Compose 5.6.1 (Docker Desktop/WSL), project `airlock`; Samba 4.17.12 (images/samba-ad), PostgreSQL 17.12, OpenSSH client 9.6p1, Python 3.12.3. Go via `scripts/go.sh` (golang:1.27-alpine). Code under test: `644f1c0` (code identical to `5083dc3`; later commits are docs); final E2E run on `19764e1` (Tester asserts). Config `config/airlock.ldap.jsonc` (LDAPS, own CA via `auth-sim-ca`), default `config/airlock.jsonc` for the static run. Fresh directory provisioning took ~13 s until `samba` was healthy.

Acceptance criteria (roadmap B, LDAP/static/request parts): directory login web + SSH ✓ · `ldap` + `oidc` both → start-up error ✓ (`auth: configure at most one external provider (ldap or oidc), not both (Q39)`) · static account not loggable via LDAP ✓ · disabled AD / wrong password / unknown user rejected and audited ✓ · request → approve → login → session ✓ · local admin works with Samba stopped ✓ · no credential reaches the gateways ✓ · `make test` / `make e2e` green ✓ · new deps in Arch §10.2 ✓.

### Failures (most severe first)

No blocker or major failures. Four minor findings.

#### F1: NUL byte in the login name makes the Core return 500 — severity: minor
- Test: `test-logs/edge_probe.py` (case `'carol.jensen\x00'`)
- Repro: `curl -s -H 'Content-Type: application/json' -d '{"username":"carol.jensen\u0000","password":"x"}' http://localhost:8080/login`
- Expected vs actual: expected 401 *Wrong username or password.* (reason `unknown_user`/`invalid_username`); actual 401 from the gateway with `{"error":"Airlock is not reachable right now. Try again in a moment.","code":"internal"}` (the form login shows the amber "not reachable" box). The Core answers 500.
- Log excerpt: `"level":"ERROR","msg":"internal error","component":"core","error":"pq: invalid byte sequence for encoding \"UTF8\": 0x00 (22021)"` then `POST /v1/web/login status 500`
- Suspected cause: `internal/core/auth/set.go:56-64` — `Set.Password` only trims/lower-cases and checks the length before `s.Accounts.Account(ctx, name)` hits PostgreSQL; NUL (and invalid UTF-8) can't be bound as `text`. Same path for SSH password logins and static-only mode, so probably pre-existing in v1.
- Suggested fix: in `Set.Password` (or `NormalizeLogin`) treat names that are not valid UTF-8 or contain control characters as unknown (`dummy verify` + `fail(ErrInvalid, "", "unknown_user")`), before any DB or LDAP call. Unit test in `set_test.go`.

#### F2: Local account names are enumerable via web login timing in LDAP mode — severity: minor
- Test: ad-hoc timing probe (15 JSON logins each, wrong password)
- Repro: time `POST /login` with a wrong password for `alice` (local), `carol.jensen` (AD) and `nobody.x1` (unknown).
- Expected vs actual: comparable response times; actual medians: local user 22.1 ms, existing AD user 11.5 ms, unknown user 10.3 ms. Local accounts pay an argon2 verify, the unknown-name path goes to LDAP (search fails) with no dummy argon2, so a ~2× gap reveals which local accounts exist. (The LDAP existing-vs-unknown gap noted in HANDOVER "Known issues" is only ~1 ms here.)
- Suspected cause: `internal/core/auth/set.go:69-78` — dummy `VerifyPassword` runs only when no external provider is configured.
- Suggested fix: run `VerifyPassword(dummyHash, password)` on the external path too when the name has no account (or pad web login failures to a fixed minimum like the SSH gateway's 500 ms). Low impact: local accounts are few and admin-known; add to the security-review list.

#### F3: Re-provisioning only the simulated AD is undocumented and the obvious command fails — severity: minor
- Test: scope item 3 (fresh LDAP bring-up)
- Repro: `docker compose --profile auth-sim rm -sf samba && docker volume rm airlock_samba-data airlock_samba-etc airlock_auth-sim-ca`
- Expected vs actual: all three volumes removed; actual `Error response from daemon: remove airlock_auth-sim-ca: volume is in use` — the Core mounts `auth-sim-ca` in both modes (compose.yaml core volumes). Worked after `docker compose rm -sf core` too (the Core is recreated by `make up-ldap`; sessions are not affected).
- Suspected cause: `compose.yaml` core `volumes: - auth-sim-ca:/auth-sim:ro` (intended), no documented "reset the directory" procedure.
- Suggested fix: README "LDAP mode" note or a `make reset-ldap` target: `rm -sf samba core`, remove the three volumes, `make up-ldap`. Mention that a re-provisioned DC has a new CA and the Core reads `ca_file` only at start (so the Core must be restarted after re-provisioning).

#### F4: Cosmetic deviations from the approved screenshots — severity: minor
Compared at 1440×900 (and 1024×768 for login, request, admin-requests); side-by-side images in `test-logs/cmp/`. Layout, texts, states, badge, tabs, dialogs, banner, provider column, *Signs in with*, provider panel and step-up all match. Deviations:
- `login-disabled`: the error box uses the ✕ icon; the mockup uses a "ban" (⊘) icon for *This account is disabled.*
- `request-expired`: the amber line *Your previous request expired.* uses a ⚠ icon; mockup uses an hourglass.
- `login-down`: the amber text wraps onto two lines inside the 380 px card and is amber-coloured (mockup: one line, neutral text with amber border).
- All states: field labels are upper-case small caps (*USERNAME*, *REASON (OPTIONAL)*, *NOTE TO RICK (OPTIONAL)*) vs sentence case in the mockup — the app-wide `.field` style, probably acceptable.
- `admin-approve`: role checkboxes are alphabetical (`admin`, `image-custom`, `user`); the mockup shows `user` first (it is pre-checked correctly).
- `admin-users`: extra columns *Sessions*, *Keys*, *Home* kept next to *Provider* — documented decision in HANDOVER, listed only for completeness.

### Flaky tests
- None. No check failed in any run, so no re-runs were needed.

### Fixes applied by Tester
- None (no trivial fixes needed).

### Tests added
- `scripts/e2e/ldap_checks.py::request_approve` (commit `19764e1`) — asserts that a request token sent as `airlock_session` gets 401 on `/api/me`, `/api/sessions`, `/api/keys`, `/api/admin/info`, and that a web session token sent as `airlock_request` gets 401 on `/request/state`. Check count stays 19.
- Probes kept in the git-ignored `test-logs/` (not committed): `cookie_probe.py` (24 cookie/CSRF/logout checks), `ssh_probe.py`, `edge_probe.py`, `ui_capture.py` + `cmp.py`.

### Verified (details)
- **Gateways:** `ssh-gateway` mounts only `api-secret` (ro) + `ssh-hostkey`; `web-gateway` only `api-secret` (ro); both env vars are only `AIRLOCK_CORE_URL`, `AIRLOCK_CORE_SECRET_FILE` (+ host key path); both only on `airlock_frontend`. No `.secrets`, no `auth-sim-ca`. `directory` network is `internal=true` with only `core` + `samba`; `samba:636` / `dc1.corp.airlock.test` unreachable (and unresolvable) from `frontend` and `backend`; no internet from `directory`. Samba publishes no ports. `auth-sim-ca` holds only `ca.pem` (no CA key).
- **Dependencies:** gateways link no `go-ldap`, `asn1-ber`, `ntlmssp`, `uuid`; the Core does. `TestGatewaysDoNotImportCoreOnlyPackages` passes.
- **Secrets:** `git ls-files .secrets` = `.gitkeep` only (all history too); no `.secrets/*` value found in tracked files, service logs (`core`, gateways, `samba`), the audit file or `/api/admin/{info,providers/check,users}`, `/api/me`; configs reference only `*_file` paths; the two "PRIVATE KEY" hits in git are fake test strings (`sshkeys_test.go`, `e2e.py`).
- **Cookies:** request cookie `HttpOnly; SameSite=Strict; Max-Age=1800`; request token → 401 on 9 `/api/*` routes under either cookie name; `/` with only a request cookie → `/login`; `/ws/attach` with a request token → in-band `{"type":"error","text":"not logged in"}` and close; session token → 401 on `/request/state` and `/request/submit`; `/request` without request cookie → `/login`; submit without CSRF header → 403; bad JSON → 400; forged token → 401; token dead after `/logout`.
- **Admin APIs:** a non-admin gets 403 on access-requests list/counts/approve/reject, `providers/check`, `POST /admin/users`.
- **SSH banners:** exact UX §2.1 texts for no account (also with UPN and upper-case login, also at default LogLevel), Airlock-disabled account (*Airlock: this account is disabled.*); nothing extra for wrong password, unknown user, AD-disabled `mallory`, `admin` + AD password. Pending/rejected/unreachable banners covered by the E2E.
- **LDAP input:** `*`, `dave*`, filter-injection strings, `*@corp…` UPN, empty and blank passwords, service account DN/name, `administrator`, `krbtgt`, `guest`, 300-char names → generic *Wrong username or password.* with the right audit reason; leading/trailing spaces are trimmed (login works); mixed-case `sAMAccountName` maps to the lower-case name.
- **Config:** `ldap` + `oidc` → start-up error (above); plain `ldap://` without `start_tls`/`insecure` → clear start-up error.
- **Key login for LDAP accounts:** works (web step-up with the AD password, key added, `ssh -i` OK).

### Suggestions
- **Design question for the human (security):** an LDAP account whose AD account is **disabled or deleted** keeps logging in over SSH **with keys** (verified: `samba-tool user disable` → key login still succeeds; only an Airlock disable blocks it) and keeps existing web sessions (up to 12 h). This follows Arch §3.1 ("never contacts the external provider"), but it means AD offboarding doesn't revoke Airlock access. Options: periodic directory sync that disables Airlock accounts, a directory check on key login with a short cache, or document it for admins.
- Directory users whose `sAMAccountName` is not a valid Airlock username (`9tst…`, `tst$…`, `tst sp…`) get *Wrong username or password.* even with the right password (audit reason `invalid_username`), so they can't request access and don't know why. Consider the request page or a clearer message, or document the username rule for AD admins.
- The LDAP E2E deletes the Airlock account `dave.olsen` (and its home) at start and end, and leaves two access-request history rows per run (`e2e.req…` approved, `e2e.rej…` rejected) that pile up in the admin tabs of the dev stack. Consider a dedicated random user instead of `dave.olsen`, and a note in README.
- Core logs client-cancelled requests as `ERROR internal error: context canceled` with status 500 (seen when the admin page navigates while `/v1/admin/access-requests` is in flight) and a provider outage (503) as `ERROR internal error`. Consider 499/WARN for cancellations and WARN for `provider_unavailable`.
- A config with only `auth.oidc` passes `config.Load` and is refused in `cmd/airlock-core/main.go:229` only after the DB is opened; refusing during validation would fail faster (moot once 04 lands).
- The admin *Login & keys* status shows the raw Go error (`unreachable: dial tcp: lookup dc1.corp.airlock.test on 127.0.0.11:53: no such host`). Fine for admins; maybe shorten.
- Audit `login.failure` stores the raw login as typed (up to the 8 KiB body limit); consider truncating to e.g. 256 chars.
- Leftover from the Implementer's dev loop (not created by the Tester, left untouched): Airlock account `e2e.reqc1b64d` (provider ldap, directory user already deleted).

### Not tested
- Request page **approved** state and the amber *Expires* (≤ 7 days) in the admin table were not captured visually (approved is covered via `/request/state` in the E2E; amber is a CSS class in `admin.js`).
- 30-day expiry job timing: the expired state was produced by setting `expires_at` in the past for a Tester-created request (psql); the expiry run itself (`access.expired`, *Expired* tab, *by system*, old reason pre-filled) was verified.
- StartTLS, LDAP failover and unknown-CA paths against Samba (covered only by unit tests with the fake LDAP server).
- OIDC parts (work item 04).

### Cleanup / state left
- Stack left running in LDAP mode (`make up-ldap`), all services healthy. Samba was re-provisioned (new domain + CA) as requested; `airlock_samba-data`, `airlock_samba-etc`, `airlock_auth-sim-ca` were recreated.
- All Tester-created directory users (`tst.*`) and Airlock users (`tstadm*`, `tstdis*`, `tstnon*`, `tst.*`) deleted; 0 pending requests. Access-request history rows for `tst.*` remain (1 approved, 1 expired, 2 rejected) because there is no delete API.
- Temporary containers (`alpine:3` probes, core config probe) were `--rm`. Playwright venv in `/tmp/pwvenv` (outside the repo).
