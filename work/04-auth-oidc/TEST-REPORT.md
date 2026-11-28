# TEST REPORT — 04-auth-oidc

## Run T2 — 2026-11-28 22:01–22:10 — PASS (focused re-check of F1–F3)

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| F1 open redirect, Chromium | `test-logs/t2_redirect_probe.py` (Playwright 1.65, chrome-headless-shell 1255) | 42 (21 payloads × 2 paths) | 0 | 0 | 0 | ~2 min |
| E2E OIDC mode | `make e2e` | 19 | 0 | 0 | 0 | ~75 s |
| F2 Keycloak restart | 3 SSO sign-ins, then immediately `stop`/`start keycloak`, ×2 | 2 | 0 | 0 | 0 | ~1 min |

Environment: same host as T1; commit `97d0ae4` (stack rebuilt by the Implementer, `make up-oidc`); Keycloak `StopTimeout` = 30 s. The default and LDAP suites were not re-run (out of scope).

### Results
- **F1 fixed.** Payloads (as encoded in `return=`): `/%5Cevil.example`, `%09`, `%0A`, `%0D`, `//`, `https://`, `///`, `\\`, `/%252F%252F` (double-encoded), literal `/%2F%2F`, U+3000, U+00A0, U+2028, U+200B (zero-width), space, `/.\`, `javascript:`, `/;url=//evil.example` (meta refresh), `/'//evil.example`, plus the legitimate `/settings#sshkeys-new`.
  - Failed step-up path (no session): 0 off-site requests; rejected values go to `/settings#sshkeys`, which redirects to `/login`. The message is now *Sign in first.* (F3 fixed, also asserted by the new E2E check).
  - Successful step-up path (signed-in OIDC user, re-authentication at Keycloak, `fresh` true afterwards): 0 off-site requests; rejected values land on `/settings#sshkeys`.
  - Values that pass `localpath.Valid` stay same-origin paths: `/%2F%2Fevil.example` (double-encoded input), `/%E2%80%8B/evil.example` (zero-width space, percent-encoded by the browser), `/;url=/evil.example`, `/'/evil.example`. Harmless (404 or SPA fallback on this origin).
  - `/settings#sshkeys-new` still works (the settings page opens *New key* and rewrites the hash to `#sshkeys`, as designed).
- **E2E:** 19/19, "auth mode: static + oidc", including the new check *the step-up return path can't be turned into an open redirect*.
- **F2:** seeded users (`admin`, `nora.noacct`, `olivia.oidc`) survived both restarts, each started within ~0.1 s of three sign-ins. Caveat: `docker compose stop keycloak` finished in ~0.7 s with exit code 143 (graceful SIGTERM), as in T1. The new `stop_grace_period: 30s` was therefore not exercised, and T1's losses happened without a SIGKILL. Two clean rounds are weak evidence against T1's 2/3 rate. The 5 s pause in `oidc_checks.py::idp_down` (`2878079`) is still in place. If it recurs, a re-seed after start or a Postgres DB for Keycloak (T1 F2 suggestions) remains the robust fix.
- **F4:** accepted as cosmetic by the Implementer (app-wide modal style). Not re-checked.

### Fixes applied by Tester
- None.

### Tests added
- None committed. Probe: `test-logs/t2_redirect_probe.py` (git-ignored).

### Not tested
- Default and LDAP suites (unchanged scope, green in T1). Unit tests (`internal/localpath` tests) were not re-run by the Tester.

### Environment left behind
- Stack in OIDC mode, all services healthy. Keycloak users: seed only. Throwaway `tst.redir*` (Keycloak + Airlock) deleted. The 6 `nora.noacct` sign-ins created unsubmitted request sessions only. `/tmp/pwvenv` removed.

## Run T1 — 2026-11-28 20:49–21:55 — FAIL (1 major security finding; all suites green after a test-side fix)

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Unit + vet | `make test`, then `scripts/go.sh test -count=1 -v ./...` | 59 tests / 14 pkgs | 0 | 0 | 0 | ~1 min |
| E2E default (static) | `make up && make e2e` | 12 | 0 | 0 | 0 | 29 s |
| E2E LDAP (regression 03) | `make up-ldap && make e2e` | 19 | 0 | 0 | 0 | 51 s |
| E2E OIDC, fresh Keycloak, before fix | `make reset-oidc && make e2e` (×3 fresh, + 1 repeat each for the first two) | 17, 14, 18, 18, 17 | 1, 4, 0, 0, 1 | 1 (IdP down; F2) | 0 | ~70 s each |
| E2E OIDC, fresh Keycloak, after fix `2878079` | `make reset-oidc && make e2e && make e2e`, then `make reset-oidc && make e2e` | 18, 18, 18 | 0 | 0 | 0 | ~70 s each |
| Security checks | probes in `test-logs/` (see below) | 6 of 7 areas OK | 1 (open redirect; F1) | – | – | – |
| UI vs approved OIDC screenshots | Playwright 1.65 + cached chrome-headless-shell 1255, `test-logs/ui_capture.py` | 8 states | 0 functional, cosmetic only (F4) | – | `login-down@oidc`, admin views | ~6 min (waits 5 min for `fresh` to expire) |

Environment: Docker 29.9.2, Compose v5.6.1 (WSL), Keycloak 26.4.7 (`start-dev`, H2), Go tests in `golang:1.27-alpine`, commit `f402189` (+ tester fix `2878079`). Stack project `airlock`; `make reset` was **not** run; only `airlock_keycloak-data` was re-created (by `make reset-oidc`, 8 times).

Auth mode lines: static run `auth mode: static only`; LDAP `static + ldap`; OIDC `static + oidc`.

### Failures (most severe first)

#### F1: Open redirect through the OIDC "done" page (`return` parameter) — severity: major (security)
- Test: manual probes `test-logs/redirect_probe.py` (Python browser stand-in) and `test-logs/redirect_browser_probe.py` (headless Chromium).
- Repro (no login needed): open `http://localhost:8080/login/oidc/start?purpose=stepup&return=/%5Cevil.example` in a browser. Same with `return=/%09/evil.example` or `return=/%0A/evil.example`.
- Repro (signed-in OIDC user, after a successful step-up): `/login/oidc/start?purpose=stepup&return=/%09/evil.example`, then sign in at the IdP. The done page carries `data-next="/<TAB>/evil.example"`.
- Expected vs actual: expected a local path (`/settings#sshkeys`); actual: Chromium navigates to `http://evil.example/` (both `location.replace(d.next)` in `oidc-done.js` and the `<meta http-equiv="refresh">` fallback). Browsers treat `\` as `/` and strip TAB/LF in URLs, so `/\host` and `/\t/host` become `//host`.
- What is fine: `return=//evil.example`, `https://evil.example`, `javascript:…`, `\\evil.example` → `/settings#sshkeys` (step-up) or `/` (login; the login purpose ignores `return`). `/%5Cevil.example` (still percent-encoded) stays a local path.
- Log excerpt (`test-logs/T5-redirect-browser.log`):
  ```
  '/\\evil.example' -> offsite requests: ['http://evil.example/'] final url: chrome-error://chromewebdata/
  '/\t/evil.example' -> offsite requests: ['http://evil.example/'] final url: chrome-error://chromewebdata/
  '/\n/evil.example' -> offsite requests: ['http://evil.example/'] final url: chrome-error://chromewebdata/
  '//evil.example' -> offsite requests: [] final url: http://localhost:8080/login#sshkeys
  ```
  Step-up with a session (`test-logs/T5-redirect.log`): `'/\t/evil.example'` → done page `ok=true`, next contains the TAB (urllib refused to follow: "URL can't contain control characters. '/\t/evil.example'").
- Suspected cause:
  1. `internal/webgw/oidc.go:70` — on a failed step-up start the gateway passes the **raw** `return` query value to `oidcDone`, and `oidcDone` (`internal/webgw/oidc.go:142`) only rejects values not starting with `/` or starting with `//`. `/\…`, `/\t/…`, `/\n/…` pass.
  2. `internal/core/app/oidc.go:58` `validReturn` rejects `\`, CR and LF but not TAB (or other control characters), so a successful step-up returns `/\t/evil.example` from the Core.
- Suggested fix: one strict validator used by both the Core (`validReturn`) and the gateway (`oidcDone`): must start with `/`, must not start with `//` or `/\`, no `\` anywhere, no byte < 0x20 or 0x7F; optionally `url.Parse` and require empty scheme and host. In `oidcStart`'s error path don't echo the raw `return` at all (use `/settings#sshkeys`). Add unit tests with the payloads above and one E2E assertion (`/login/oidc/start?purpose=stepup&return=/%5Cevil.example` → `data-next` is local).

#### F2: Keycloak (auth-sim) loses its users when stopped right after sign-ins → flaky "IdP down" E2E check — severity: minor (dev/E2E only)
- Test: `scripts/e2e/oidc_checks.py::idp_down` ("OIDC: the local admin still logs in when Keycloak is down; SSO shows 'can't reach'").
- Repro: `make reset-oidc && make e2e` (2 of 3 fresh runs failed). The check stops Keycloak ~0.1 s after the previous check's sign-ins, starts it again and signs in as `olivia.oidc`.
- Expected vs actual: sign-in works after the restart; actual: Keycloak logs `LOGIN_ERROR … error="user_not_found" … username="olivia.oidc"`; `kc.sh get users -r airlock` returns `[ ]`. The realm `airlock` (same realm ID) and client `airlock` survived, **all users** (seeded `olivia.oidc`, `nora.noacct`, `admin` and E2E users) were gone. A second `make e2e` on the same stack then failed 4 checks (cascade: the seed users no longer exist).
- Log excerpt (`test-logs/T4-keycloak.log`, `T4c-keycloak.log`):
  ```
  20:04:57,868 INFO  [io.quarkus] (Shutdown thread) Keycloak stopped in 0.042s
  20:05:04,792 INFO  [io.quarkus] (main) Keycloak 26.4.7 on JVM … started in 4.972s
  20:05:12,494 WARN  [org.keycloak.events] type="LOGIN_ERROR", realmName="airlock", … error="user_not_found", … username="olivia.oidc"
  ```
- Not reproduced in 10 probe runs where at least ~1–3 s passed between the last sign-in and the stop (`kc_persist_probe.py` ×2, `oidc_only_probe.py` ×5, `full_e2e_probe.py` ×3 — the latter is the full `make e2e` with a user listing before the stop) nor in an idle-then-restart probe. Shutdown is graceful (exit code 143, Java is PID 1).
- Suspected cause: Keycloak `start-dev` with its embedded H2 file database (`/opt/keycloak/data/h2/keycloakdb.mv.db`) not persisting a consistent state when the JVM stops immediately after writes (sign-ins write user sessions); root cause not confirmed. Not an Airlock product defect, but it also hits the human's dev stack: after `docker compose restart keycloak` the IdP may have no users until the next `make up-oidc` (which re-runs the idempotent seed).
- Fix applied (test-side, `2878079`): wait 5 s before stopping Keycloak in `idp_down`. After it: 3/3 fresh-volume `make e2e` runs 18/18.
- Suggested follow-up (Implementer): make the simulator robust instead of relying on the pause, e.g. re-run `keycloak-seed` after Keycloak (re)starts (have the E2E run `docker compose --profile auth-sim run --rm keycloak-seed` after `start keycloak`, and/or document it in the README), or give Keycloak a real database (a `keycloak` DB in the existing Postgres, `KC_DB=postgres`).

#### F3: Step-up started without an OIDC web session says "Wrong username or password." — severity: minor
- Repro: `curl 'http://localhost:8080/login/oidc/start?purpose=stepup'` (no session cookie) → done page `data-ok="false" data-msg="Wrong username or password."`.
- Expected vs actual: the Core answers 403 `stepup_not_allowed` "Sign in first."; the gateway's `loginMessage` (`internal/webgw/server.go:170-181`) maps every non-5xx error that isn't `disabled`/`provider_mismatch`/`provider_unavailable` to "Wrong username or password.". Reachable in practice when the web session expired and the user clicks *Continue in this tab*: the settings page then shows the step-up alert with a misleading text.
- Suggested fix: in `oidcStart`'s step-up error path use the Core's message for `stepup_not_allowed` (or a fixed "Your session has expired. Sign in again.").

#### F4: Cosmetic deviations from the approved OIDC screenshots — severity: minor (cosmetic)
- `stepup@oidc` / `stepup-wait@oidc`: the modal sits near the top (y≈110) instead of vertically centred; the *Popup blocked? Continue in this tab* hint is left of the buttons instead of below them; the waiting state keeps an empty body band. Texts and buttons match.
- `login-conflict@oidc`: error icon ✕ instead of ⊘. Colours/typography (theme, uppercase field labels) differ as already noted for 03 (03 F4).
- Screenshots: `test-logs/ui/*.png` (1440×900).

### Flaky tests
- `oidc_checks.py::idp_down` — 2/3 fresh-volume runs failed before the fix, 0/3 after (F2). Cause is in the simulator (Keycloak/H2), not in Airlock.

### Fixes applied by Tester
- `2878079` — `scripts/e2e/oidc_checks.py`: `time.sleep(5)` before stopping Keycloak in the IdP-down check (test-side timing, 3 lines incl. comment). Root cause reported as F2.

### Tests added
- None committed. Throwaway probes kept in `test-logs/` (git-ignored): `redirect_probe.py`, `redirect_browser_probe.py`, `ui_capture.py`, `popup_probe.py`, `kc_persist_probe.py`, `oidc_only_probe.py`, `full_e2e_probe.py`. The F1 assertion should become a unit test + E2E check together with the fix.

### Security checks (scope 5)
| Check | Result |
|-------|--------|
| Gateways' networks | web-gateway and ssh-gateway only on `airlock_frontend`; not on `directory`/`idp`. From their network namespace `keycloak` doesn't resolve and both Keycloak IPs are unreachable. Core: `backend`, `directory`, `frontend`; Keycloak: `directory`, `idp`. |
| Gateways' mounts/env | Only the `api-secret` volume (contains only `core_api_secret`) and, for SSH, the host-key volume; env has no secret values. `docker export` of both gateway containers: 0 occurrences of the OIDC client secret. |
| Client secret / tokens in APIs | `/login/info` = `{"display_name":"Keycloak","external":"oidc"}`; `/api/admin/settings`, `/api/admin/providers/check`, `/api/me`: no client secret, no `eyJ`. The Core's callback answer to the gateway carries only the Airlock session/request token and `return_to`. |
| Binding cookie | `Set-Cookie: airlock_oidc=…; Path=/login/oidc; Max-Age=600; HttpOnly; SameSite=Lax`; cleared (`Max-Age=0`) on the callback. No `Secure` on http://localhost (same `SecureCookie` switch as the session cookie). |
| Open redirect | **FAIL** — F1. Login purpose and `//`/`https://` payloads are fine. |
| Tokens/codes in logs | After 11 OIDC sign-ins/step-ups (20 code + state values captured): 0 hits for `eyJ`, the code/state values or the client secret in the core, web-gateway and ssh-gateway logs (`docker compose logs --since 2h`) and in `audit.jsonl` (2370 lines). |
| Secrets in git | All 11 `.secrets/*` values searched across all 114 commits: 0 hits; only `.secrets/.gitkeep` is tracked. |

### UI spot checks (scope 6)
- Matched (content/placement): `login@oidc` (*Sign in with Keycloak* + folded *Local account*), `login-local@oidc`, `login-wrong@oidc` (error inside the opened section), `login-oidcerr@oidc` (*Sign-in with Keycloak failed. Try again.* above the button), `login-conflict@oidc` (*This Keycloak account can't sign in to Airlock.*), `stepup@oidc`, `stepup-wait@oidc` (*Waiting for Keycloak…* + Cancel). Deviations: F4.
- Popup step-up in Chromium: *Continue with Keycloak* opens the popup (Keycloak re-auth page, password only). After the IdP sign-in the opener received `{type:'airlock-stepup', ok:true}`, the opener's `popup.closed` was `true` (the popup **closed itself**), the modal disappeared and *New SSH key* opened within ~1.5 s. (Playwright's own close event for the popup lagged in chrome-headless-shell; the page-side `popup.closed` is authoritative.) *Continue in this tab* was not re-tested (the Implementer did it by hand).
- Sign-in counts as the step-up: right after an SSO sign-in *New key* opens without the modal; after 5 min (`fresh` false) the modal appears, as designed.

### Suggestions
- Add unit tests for `validReturn` / `oidcDone` with `/\`, TAB, LF, `%5C`, and an E2E open-redirect assertion (F1).
- `oidc_checks.py::idp_down`: after `start keycloak`, re-run the seed so later runs never depend on H2 surviving (F2).
- `scripts/e2e/e2e.py` leaves `/tmp/airlock-e2e-*` directories behind (one per run); a `shutil.rmtree` at the end would keep `/tmp` clean.

### Not tested
- `login-down@oidc` UI state and admin views (`admin-provider@oidc`, `admin-precreate@oidc`): the admin views need the generated admin password in a browser tool (not allowed); `login-down` needs Keycloak stopped (covered functionally by the E2E check).
- *Continue in this tab* step-up path in a real browser (done by the Implementer; E2E covers the server side).
- `Secure` cookie flags behind TLS (`SecureCookie=true`): no TLS front end in the dev stack.
- Real IdPs (Entra ID, PingFederate): only Keycloak.

### Environment left behind
- Stack running in OIDC mode (`make reset-oidc` was the last start), all services healthy; Keycloak users: `admin`, `nora.noacct`, `olivia.oidc` (seed only); Airlock users: `admin`, `alice`, `anders`, `bob`. All throwaway identities (`tst.*`, `e2e.*`) deleted. `samba` keeps running (shared `auth-sim` profile). Playwright venv in `/tmp/pwvenv` removed.
