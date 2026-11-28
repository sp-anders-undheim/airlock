# TEST REPORT — 05-auth-provisioning

## Run T1 — 2026-11-28 22:55–23:55 — FAIL (1 major security finding, 2 minor; all suites green)

Run T1 was started by a Tester session that got stuck on a tool-approval prompt and was cancelled; this session took it over (its uncommitted E2E scripts were committed as-is first, `22a1bde`) and finished it. No browser/Playwright, no package installs.

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Unit + vet | `make test` | 16 pkgs ok | 0 | 0 | 0 (no-test pkgs) | ~1 min |
| E2E default stack | `make up && make e2e` | 12 | 0 | 0 | 0 | 29 s |
| E2E LDAP mode | `make up-ldap && make e2e` | 27 (12 base + 7 LDAP + 8 PROV/LDAP) | 0 | 0 | 0 | 61 s |
| E2E OIDC mode, run 1 | `make up-oidc && make e2e` | 34 (12 base + 8 OIDC + 4 PROV/OIDC + 10 SCIM) | 0 | 0 | 0 | 2 min 16 s |
| E2E OIDC mode, run 2 | `make e2e` | 34 | 0 | 0 | 0 | 2 min 17 s |
| SCIM security probe 1 | `test-logs/scim_probe.py` (filters, paging, path traversal, immutable attrs, odd userNames, token variants) | 68 | 0 | – | – | ~20 s |
| SCIM security probe 2 | `test-logs/scim_probe2.py` (odd PATCH values, groups, methods, token in logs/audit file) | 18 | 0 (1 finding, see F3) | – | – | ~15 s |
| Unicode username probe (LDAP) | `test-logs/unicode_probe.py` | – | 1 (F1) | – | – | 5 s |

First attempts that failed for test-side reasons (fixed, then green, see "Fixes applied"): default 11/12 (health check right after `make up`), LDAP 19/27 (8 PROV/LDAP checks: AD users with the same CN).

Environment: Docker 29.9.2, Compose 5.6.1, DinD runtime; Postgres 17, Samba AD DC (`airlock-samba-ad:dev`), Keycloak 26.4; Python 3.12.3. Code under test: `bfb4931` + Tester commits up to `3ad1ddb` (stacks rebuilt with `--build` after `8a07e52`). OIDC mode uses `config/airlock.oidc.jsonc` (SCIM on, token `.secrets/scim_token`).

### Failures (most severe first)

#### F1: Unicode case folding maps a different directory/IdP identity onto an existing account — severity: major (security)
- Test: `test-logs/unicode_probe.py` (LDAP mode); SCIM side seen in `test-logs/T1-scim-probe-2.log` (`POST userName 'alİce' -> 409 uniqueness`, i.e. it was mapped to `alice`).
- Repro (LDAP mode):
  1. `docker compose exec -T samba samba-tool user create e2e.kixNNN <ad_pw> --use-username-as-cn`; admin creates the Airlock account `e2e.kixNNN` (provider ldap).
  2. `samba-tool user create e2e.kİxNNN <other_pw> --use-username-as-cn` (U+0130 instead of `i`). Samba accepts it as a separate user.
  3. Web login with `e2e.kİxNNN` / `<other_pw>`.
- Expected vs actual: expected *Your Active Directory username … can't be used in Airlock* (invalid username). Actual: signed in as **`e2e.kixNNN`**, another person's account (`RESULT: 'e2e.kİx8e45f5' (own password) signed in as Airlock account 'e2e.kix8e45f5'`).
- Suspected cause: `internal/core/config/auth.go:143-144` `UsernameMapping.Map` (and `internal/core/auth/set.go:30` `NormalizeLogin`) use `strings.ToLower`, which in Go folds U+0130 `İ` → `i` and U+212A `K` (Kelvin) → `k`; the folded name then passes `ValidUsername`. Accounts are matched by username only. Same path for OIDC usernames (`auth/oidc.go:324`), LDAP SSH password logins and the SCIM `userName` (`app/scim.go:315`: a SCIM `alİce`-style userName would be **adopted** onto an existing OIDC account). Pre-existing since 03 (`NormalizeLogin`), but `Map` is the new single place for it. Keycloak itself lower-cases with Java rules (`İ` → `i̇`), so the Keycloak demo isn't affected; AD/Samba and other IdPs are.
- Suggested fix: in `Map`/`NormalizeLogin`, reject (or leave unmapped so `ValidUsername` fails) any name containing non-ASCII bytes before lower-casing, or lower-case ASCII `A–Z` only. Add unit cases for `İ`, `K` (U+212A), `ſ`. Then re-run `unicode_probe.py`.

#### F2: `login.failure` still stores the full raw login in the `user` field — severity: minor
- Test: manual probe (web form, OIDC mode).
- Repro: `POST /login` with `username=zz` + 1000×`x`, any password; `GET /api/admin/audit?type=login.failure`.
- Expected vs actual: P6 says the raw login is truncated to 256 characters. Actual: `user` has 1002 characters; only `data.login` (set when the mapped name differs) is truncated.
- Suspected cause: `internal/core/app/login.go:46` `user := auth.NormalizeLogin(login)` is emitted untruncated at `login.go:103` (same for the SSH path, `login.go:205`, `ev.Username`).
- Suggested fix: `truncate(user, maxAuditLogin)` for the event's `User` in `loginFailure` and `LoginResult` (failure branch), or inside `loginEvent`.

#### F3: SCIM PATCH silently ignores invalid `active` values — severity: minor
- Test: `test-logs/scim_probe2.py`.
- Repro: `PATCH /scim/v2/Users/<id>` with `{"op":"replace","path":"active","value":"notabool"}` (also `0`, `null`, and `{"op":"remove","path":"active"}`, `{"op":"remove","path":"userName"}`).
- Expected vs actual: RFC 7644 §3.12 expects 400 `invalidValue` (removing the required `userName` → 400 `mutability`/`invalidValue`). Actual: 200, account unchanged (stays active). Fail-safe for access, but a client that sends `active: 0`/`"no"` to deprovision gets a success response while the person keeps access.
- Suspected cause: `internal/core/scim/patch.go:336-356` `normalize` only converts recognised boolean strings; the result is not type-checked afterwards and `extractUser` ignores non-bool `active`.
- Suggested fix: after applying the PATCH/PUT, reject a non-boolean `active` and a missing `userName` with 400 `invalidValue`.

### Flaky tests
- None. Both OIDC runs, the LDAP run and the dev re-run of the PROV/LDAP checks passed on the first try after the test-side fixes.

### Fixes applied by Tester
- `22a1bde` — committed the cancelled session's work as-is: `provisioning_checks.py`, `scim_checks.py`, E2E hygiene (tmp dir removed via `atexit`, random LDAP directory user instead of `dave.olsen`, `keycloak-seed` re-run after the Keycloak restart, RP-logout check in `oidc_checks.py`).
- `b7a05f8`, `f9e1d17` (previous Tester session) — SCIM responses as `application/scim+json`; 413 (not 502) for SCIM bodies over 1 MiB.
- `8a07e52` — product: `internal/webgw/server.go` scimProxy matched `"Bearer "` case-sensitively, so a lower-case `bearer` scheme (allowed by RFC 7235 §2.1; seen in some SCIM clients) got 401. Now `strings.EqualFold` on the scheme (3 lines).
- `0eb5cb3` — test: `e2e.py` health check failed when run right after `make up` (`web-gateway starting`); it now waits up to 120 s while any service is `starting`.
- `3ad1ddb` — test: `provisioning_checks.py` created AD users with `--given-name=Prov --surname=Test`, so every user got the CN `Prov Test` and the 2nd create failed; now `--use-username-as-cn`.

### Tests added
- `scripts/e2e/provisioning_checks.py` — PROV/LDAP: mode `all` (web + SSH password, audit `source: auto_provision`); pending request approved on auto-provisioning; `ldap_group` rule with nested membership (`airlock-dba` in `airlock-users`, roles `user,image-custom`); `ldap_filter`; `ldap_ou` (lower-case DN); no match + requests off (no-access text, SSH banner without URL, request page `closed`, submit 403 `requests_off`); unusable directory username (text + banner, only with the right password); directory sync (AD disable → `disabled_by=directory`, web session gone, key login refused, running session ended; AD enable + *Run now* → re-enabled). PROV/OIDC: `claim` rule (`groups` ∋ `airlock-admins` via `kc.sh` → admin,user; other group → request page); `email_domain` (unverified e-mail never matches); requests off → `/login` with the no-access text; invalid `preferred_username` text. Settings reset to defaults and all throwaway AD/Keycloak/Airlock users removed in `finally`.
- `scripts/e2e/scim_checks.py` — 401 without/with a wrong token, with a session cookie, with `Basic`, with a truncated token; lower-case `bearer` accepted; `scim.auth_failure` audited without the token; discovery; POST/409/filter/paging + SSO without a request; group → roles (locked for admins), Entra `members[value eq …]` and Okta value-array removals; Entra `Replace active "False"` (web session, key login, running session) and reactivation; admin rename 409 `managed_by_scim`; id/meta/userName immutable; soft DELETE (GET 404, `deprovisioned_at`) and re-POST; static names 409 and invisible; adoption (PATCH after lookup, POST); 413 / invalidSyntax / invalidFilter / 404.
- `scripts/e2e/oidc_checks.py::rp_logout` — continue page `data-next` = Keycloak `…/protocol/openid-connect/logout?` with `id_token_hint`, `client_id`, `post_logout_redirect_uri=<web>/login`; following it ends the Keycloak session.

### Security probe results (no findings beyond F1–F3)
- Token never in `docker compose logs core web-gateway ssh-gateway` (254 KB scanned) nor in the audit file (`T1-audit-snapshot-2.jsonl`, 1 MB, 28 `scim.auth_failure` events: `{"client":…,"token_sent":false|true}`, channel `scim`).
- 21 malformed/injection/huge filters (10 KB values, 5000-deep parentheses, 3000 `or`s, NUL, unterminated strings) → 400 `invalidFilter` or 200 with 0 results; never 500.
- Paging with negative/non-numeric/huge `startIndex`/`count` → 200, clamped.
- Path traversal through the gateway (`..`, `%2e%2e`, `%2f`, `%5c`, `%00`, `/scim/v2/../../v1/admin/users`) → 404 or a Go mux 307 to a cleaned path outside `/scim/v2` (404 there); nothing reaches `/v1/admin` or `/api`.
- PATCH `id`/`meta`/`meta.created` (with and without path) → 400 `mutability`; PUT with another `userName` → 400 `mutability`; PUT with another `id` in the body is ignored; 5000 operations → 400.
- Odd userNames: `Admin`/`ALICE`/` alice ` → 409; `alice@idp…`, `../etc`, 40 chars, empty → 400 `invalidValue`.
- Wrong methods on SCIM routes → 405; `Content-Type: text/plain` accepted (lenient, fine).

### Suggestions
- SCIM accepts the userNames `root` and `nobody` (201); a session would then upsert the container's `root`/`nobody` passwd entries with the user's UID (`runtime/docker/driver.go:160`). Pre-existing for every provider; consider a reserved-name list in `ValidUsername` (root, nobody, daemon, bin, sys, …).
- SCIM `POST /Groups` with unknown or malformed member ids returns 201 and silently drops them; RFC-wise a 400 `invalidValue` (or at least an audit entry) would help diagnose IdP mapping problems.
- `/scim/v2/../x` yields a 307 from the Go mux before `scimProxy`'s `..` check; harmless, but a 404 would be cleaner.
- E2E has no case for directory sync on a **deleted** AD entry (`directory_missing`) or for the sync guard (`max(5, 10 %)`); both are unit-tested only.
- `login.failure` via SSH with a very long username wasn't reachable with `BatchMode` (no password attempt); worth a unit test with F2's fix.

### Not tested
- UI screenshots of the Provisioning panel, tags and login/request states (P7, D3): skipped in this run by instruction (no browser/Playwright).
- Real Entra ID / Okta / PingOne tenants (only Entra/Okta-style requests from the E2E client).
- OIDC group overage (`_claim_names`) end to end (Keycloak can't produce it; unit-tested).
- `make test` without cache in this session (cached results; the cancelled session's `T1-unit-nocache.log` was green).

### Environment left behind
- Stack in OIDC mode (`make up-oidc`), all services healthy; settings `auth.auto_provision`, `auth.access_requests`, `scim.group_roles` at their defaults.
- Airlock accounts: `admin`, `alice`, `anders`, `bob`. Deleted: the probe accounts `root`, `nobody`, `tstsec93a2`, and the leftovers of earlier smoke tests `sam.scim` (README demo, deprovisioned) and the empty SCIM group `Airlock Admins`. Keycloak users: seed only (`admin`, `nora.noacct`, `olivia.oidc`). Samba: no `e2e*` users or containers.
- Old `/tmp/airlock-e2e-*` directories (21, from earlier sessions) removed; the new runs leave none.
