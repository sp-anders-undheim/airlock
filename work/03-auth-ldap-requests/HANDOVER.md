# HANDOVER — 03-auth-ldap-requests

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Roadmap stage B part 1 (v2) is implemented: the Core runs the **static provider + at most one external provider** (Q39), with a working **LDAP / Active Directory provider** (vendored `go-ldap/ldap/v3`, search-then-bind, LDAPS/StartTLS), **access requests** end to end (Core API, SSH banners, request-access web page, admin *Access requests*), provider-aware admin pages, an opt-in **`auth-sim` compose profile** with a seeded **Samba AD DC**, and **7 LDAP-mode E2E checks** (19/19). Tester run T1: **PASS** (unit, 12/12 default stack, 19/19 ×3 in LDAP mode from a fresh Samba, security checks clean) with 4 minor findings, F1–F3 fixed afterwards, F4 accepted. **Work item done.** Keycloak and OIDC are work item 04.

## Current state

See [STATUS.md](STATUS.md) (`done`) and [TEST-REPORT.md](TEST-REPORT.md) (run T1). Everything in [PLAN.md](PLAN.md) "Scope" is built.

Tester findings (T1) and what happened to them:

| # | Finding | Resolution |
|---|---------|------------|
| F1 | A NUL byte in the login name made the Core answer 500 (PostgreSQL can't bind it) | Fixed: `auth.plausibleLogin` rejects invalid UTF-8 and control characters (checked on the raw login, because `strings.ToLower` turns invalid bytes into U+FFFD) before any DB or LDAP call; `Store.Account` returns "no account" for them. Unit cases in `set_test.go` |
| F2 | Web login timing showed which **local** accounts exist in LDAP mode (argon2 only on local paths) | Mitigated: every password path now pays one argon2 verify (dummy hash on the external paths). The residual LDAP existing-vs-unknown gap (one bind, ~1 ms in the sim) remains, see "Known issues" |
| F3 | Re-provisioning only the simulated AD failed (`auth-sim-ca` volume in use by the Core) and was undocumented | `make reset-ldap` (removes samba + core and the three samba volumes, then `make up-ldap`); README make-target table |
| F4 | Small visual differences from the screenshots (icons, the amber *can't reach* line wraps, upper-case field labels, roles alphabetical) | Accepted: icons are placeholders in the mockups (APPROVED.md says use the existing SVG set); upper-case labels and alphabetical roles are the existing app style |
| Decision noted by the Tester | A user disabled or deleted in AD can still log in over **SSH with a key** until an admin disables them in Airlock | By design (Q27: key logins never ask the provider; Arch §3.1 "disable the user to cut access"). Raised to the human in SUMMARY.md; a possible later fix is a periodic directory sync that disables Airlock accounts whose directory entry is disabled or gone |

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/config/auth.go` | `AuthConfig` (`auth.ldap`, `auth.oidc`; both = start-up error), `LDAPConfig` validation + defaults (AD filter, UPN filter, attributes, 5 s timeout, `insecure`, StartTLS rules), `OIDCConfig` (validated only; implemented in 04), `SameAuth` |
| `internal/core/config/config.go` | `server.web_url`; `ValidUsername` now allows dots (`^[a-z][a-z0-9._-]{0,31}$`, no trailing/double dot) |
| `internal/core/settings/settings.go` | `quota.user.<user>.<field>` keys accept usernames with dots |
| `internal/core/auth/auth.go` | Errors (`ErrInvalid`, `ErrDisabled`, `ErrUnavailable`, `ErrNoAccount`, `ErrMismatch`, `ErrUseKey`) wrapped in `*Failure{Provider, Reason}`; `External`/`PasswordChecker` interfaces; `Store` (accounts, `Lookup`, public key auth for **every** provider); argon2id helpers |
| `internal/core/auth/set.go` | `Set.Password(login, pw)`: Q39 routing (existing account → its own provider only; unknown → external; success without account → `ErrNoAccount` + identity; name owned by another provider → `ErrMismatch`); `NormalizeLogin` (trim + lower-case); `ProviderName` ("Local" / display name) |
| `internal/core/auth/ldap.go` | LDAP provider: URL failover, LDAPS or StartTLS (TLS ≥ 1.2, CA file added to the system pool, ServerName from the URL or `tls_server_name`), service bind (password **file read on every login**), escaped filter search (size limit 2 → ambiguous), AD `userAccountControl` bit 2 → `directory_account_disabled`, user bind, attribute mapping, empty password refused before any bind, `Check()` reachability |
| `internal/core/auth/*_test.go` | In-process fake LDAP server on loopback (`ldapfake_test.go`: bind, search with and/or/not/eq/present filters, StartTLS, LDAPS, own test CA) and tests for search-then-bind, UPN, case, wrong password, unknown, disabled, ambiguous, filter injection, empty password, StartTLS + failover, unknown CA, wrong service password, unreachable; `set_test.go` covers every routing branch |
| `internal/core/store/migrations/0002_auth.sql` | `users.email`; `access_requests` (partial unique index: one pending per (provider, username)); `request_sessions` |
| `internal/core/app/login.go` | All login paths: `AuthPassword` (SSH), `AuthPublicKey`, `LoginResult`, `WebLogin` (normal or request session), `startWebSession`, `ResolveWebToken`, `WebReauth` (LDAP users checked against LDAP), `WebLogout`; `loginFailure` maps failures to HTTP codes, the approved web texts and SSH banners (in `details.banner`) and audits them; `syncExternal` refreshes display name and e-mail from the directory |
| `internal/core/app/access.go` | Request sessions (30 min), `deriveState` / `canSubmit` (pure, unit-tested), submit (advisory lock, ≤ 500 chars), `ExpireAccessRequests` (30 days; also deletes old request sessions; runs in the reconciler every ~20 s and before reads), admin list/counts/approve/reject |
| `internal/core/app/providers.go` | `Providers()` (admin view: static + external with user counts and the LDAP config — only file paths) and `ProviderCheck()` |
| `internal/core/app/admin.go` | Users list has `provider`, `provider_name`, `email`; `AdminCreateUser` takes `provider` (external users: no password; settles a pending request); password resets refused for external users |
| `internal/core/server/server.go` | New routes: `GET/POST /v1/access/me`, `POST /v1/access/logout` (request token header), `GET /v1/admin/access-requests[?status=]`, `GET /v1/admin/access-requests/counts`, `POST /v1/admin/access-requests/{id}/approve|reject`, `GET /v1/admin/providers/check`; `GET /v1/admin/info` has `providers` |
| `internal/api/api.go` | `Identity.ProviderName`, `Identity.Email`, `HeaderRequestToken`, `WebLoginResponse.Kind` (`session`/`request`), access request types |
| `internal/sshgw/server.go` | `loginError`: Core `details.banner` → `&ssh.BannerError{}`; canonical username from the Core is the connection's acting user (`Permissions.Extensions["user"]`) |
| `internal/webgw/server.go` | Cookie `airlock_request` (request session, 30 min), `GET /request`, `GET /request/state`, `POST /request/submit` (CSRF header), logout ends both kinds; login error texts from the Core (`disabled`, `provider_unavailable` → `level=warn`, `provider_mismatch`); Referrer-Policy `same-origin` |
| `internal/webgw/static/request.html`, `js/request.js` | Request-access page: form, sent, pending, rejected (note + retry date), expired (amber line + old reason), approved (not mocked) |
| `internal/webgw/static/js/admin.js` | *Access requests* (nav badge, tabs, table, approve/reject dialogs, empty state), *Users & roles* (provider tag column, amber banner, *Add user* with *Signs in with*, Reset password disabled for external), *Login & keys* (read-only providers + LDAP settings + live status) |
| `internal/webgw/static/js/common.js`, `settings.js`, `login.html`, `js/login.js`, `css/airlock.css` | Step-up modal texts, provider name in avatar/settings, SVG icons (`hand`, `hourglass`, `ban`, `inbox`, `checkc`), login message box, auth CSS |
| `internal/depcheck/depcheck_test.go` | Gateways must not link `go-ldap`, `go-asn1-ber`, `go-ntlmssp`; the Core must link go-ldap |
| `images/samba-ad/` | Dev-only Samba AD DC image (Debian bookworm, Samba 4.17): provisions `CORP.AIRLOCK.TEST` once, own CA + server cert with SANs, LDAPS, seeds users/groups, exports `ca.pem` |
| `compose.yaml` | `samba` service (profile `auth-sim`), internal network `directory` (core + samba), volumes `samba-data`, `samba-etc`, `auth-sim-ca` (mounted into the Core at `/auth-sim`), `AIRLOCK_CONFIG_FILE`, core `depends_on samba (required: false)` |
| `config/airlock.ldap.jsonc` | Demo config in LDAP mode; `config/airlock.jsonc` got `server.web_url` |
| `cmd/airlock-core/main.go` | Builds the provider set; refuses `auth.oidc` until 04; warns when a hot reload changes `auth`/`server`; `gen-secrets` creates `ad_admin_password`, `ldap_bind_password`, `ad_user_password` (with a `-7Qx` suffix for AD complexity) |
| `Makefile` | `make up-ldap`; `down`/`reset` include the profile; `creds` prints the AD user password |
| `scripts/e2e/ldap_checks.py`, `scripts/e2e/e2e.py` | E2E auto-detects LDAP mode (`/admin/info` providers) and runs 7 LDAP checks; samba must be healthy in LDAP mode |

## How to run / test

```bash
make test                                   # unit tests + vet (Go in a container)

# default stack (local accounts only)
make up && make e2e                         # 12 checks

# LDAP mode (simulated AD); first start provisions the domain (~1 min)
make up-ldap && make e2e                    # 12 + 7 checks
docker compose --profile auth-sim logs samba
make creds                                  # includes the AD users' password
make up                                     # switch the Core back to static only
make down / make reset                      # include the auth-sim profile
```

Manual checks: README "LDAP mode (Active Directory)". To inspect the directory:
`docker compose exec samba samba-tool user list`, `... samba-tool user show carol.jensen`.

Gotchas for running E2E: the LDAP checks create and delete random directory users (`e2e.req…`, `e2e.rej…`) with `samba-tool` through `docker compose exec`. They stop and start `samba` once (directory outage check). Auth banners are only visible with `ssh -o LogLevel=INFO` (default); the base E2E uses `LogLevel=ERROR`.

## Decisions made

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| Dots allowed in usernames (`carol.jensen`), max 32, no trailing or double dot | Map directory names to dot-free names | AD `sAMAccountName`s commonly contain dots; Docker volume/container names, passwd and labels accept them; quota keys were taught to parse them |
| Logins are lower-cased before lookup (`Admin` → `admin`) and the Core's canonical name becomes the SSH connection's acting user | Exact match | AD is case-insensitive; a UPN login must map to the account name; static usernames were already lower-case only |
| A successful external login whose canonical name belongs to an account of another provider → `ErrMismatch` (web: *This Active Directory account can't sign in to Airlock.*; audit `auth.provider_mismatch` + `login.failure`). An existing static account is never checked against LDAP, so typing `admin` + AD password is a plain wrong password | Check both | Q39 |
| Disabled **Airlock** accounts now get *This account is disabled.* on the web (403 `disabled`) and the SSH banner, after a correct password; key probes never get a banner | Generic text (v1 behaviour) | Approved texts (APPROVED.md `login-disabled`, Q44); a key probe only proves knowledge of a public key |
| Directory account disabled (`userAccountControl` & 2) is detected from the search result before the user bind; generic text, reason `directory_account_disabled` | Rely on AD's bind error `data 533` | Explicit, works for any AD, and the reason is audited (Q44) |
| Audit events: `login.failure` and `login.reauth_failure` carry `provider` + `reason` (`wrong_password`, `unknown_user`, `directory_account_disabled`, `account_disabled`, `ambiguous_user`, `unreachable`, `service_bind_failed`, `search_failed`, `bind_refused`, `empty_password`, `invalid_username`, `provider_not_configured`, `provider_mismatch`, `no_password`); `login.no_account` for an external login without account; `access.requested/approved/rejected/expired`; `user.created` (data `source`: `admin`, `access_request`, or `config`) | Keep `admin.user.created` | The brief lists `user.created`; config-created users already used it. **Changed:** the admin UI's user creation now emits `user.created` instead of `admin.user.created` (other admin events keep the `admin.` prefix) |
| Request-access session: own table `request_sessions`, own cookie `airlock_request` (HttpOnly, SameSite=Strict, 30 min), own Core routes `/v1/access/*` with header `X-Airlock-Request-Token`; it never resolves to a user | A flag on `web_sessions` | A request token can't be mistaken for a web session anywhere (`/api/*` needs `airlock_session`) |
| Request state is derived from the person's **latest** request: pending (until `expires_at`), expired, rejected (until decided + 7 days, then the form again), approved (only while the account exists; otherwise the form) | Keep counters | Q37 rules with history kept; `deriveState` is pure and unit-tested |
| An admin pre-creating an external user settles that person's pending request as approved (`access.approved`, `source: user_created`) | Leave it pending | Avoids an orphan pending request for someone who already has access |
| Bind password file is read on every login; CA file at start | Read both at start | Kubernetes Secret rotation works for the password; CA changes are rare and need a restart (the whole `auth` section is bootstrap-only) |
| `auth` and `server` sections are bootstrap-only: a hot reload that changes them logs a warning and is otherwise ignored | Hot reload | They reference secret files (Arch §9 "config-file only, bootstrap-like") |
| A Core with `auth.oidc` configured refuses to start in 03 ("not implemented yet, work item 04") | Silently ignore | Fail loudly rather than run without the configured provider |
| SSH banner when `server.web_url` is unset: the sentence without the URL (`Airlock: you don't have access yet.`, `Airlock: use an SSH key.`) | A placeholder text | Brief: "omit the URL from the text when it isn't set" |
| Display name and e-mail of LDAP accounts are refreshed from the directory on each successful password login | Only at creation | Keeps the admin view current; no other attributes are synced (Q38: no UIDs) |
| Reachability check is on demand (admin *Login & keys* opens → `GET /v1/admin/providers/check`): connect, service bind, base-object search, latency | Periodic background check | Cheap, no state; the admin page is the only consumer |
| `Referrer-Policy: same-origin` instead of `no-referrer` | Accept `Origin: null` in `/logout` | With `no-referrer`, browsers send `Origin: null` on form POSTs, so `/logout` refused **every** browser sign-out (pre-existing v1 bug, found while testing the request page's *Sign out*). Cross-site requests still get no referrer |
| Samba AD DC: xattrs (sysvol NT ACLs) in tdb (`vfs objects = dfs_samba4 acl_xattr xattr_tdb`, `posix:eadb`), `--dns-backend=NONE`, `server services = -dns` | `cap_add: SYS_ADMIN` / privileged | Runs as a normal container; Samba 4.17 has no `--use-xattrs` any more |
| AD dev secrets get a fixed `-7Qx` suffix | Retry until complex | AD password complexity needs 3 of 4 classes; the random alphabet has no symbols |
| Users & roles keeps the v1 columns *Sessions*, *Keys*, *Home* next to the new *Provider* column | Drop them to match the mockup exactly | The mockup focused on the provider column; removing working columns would be a regression |

Dependencies (Arch §10.2), all **pre-approved by the human (Q35)**, vendored with `make vendor`:

| Module | Version | Why | Maintainer |
|--------|---------|-----|------------|
| `github.com/go-ldap/ldap/v3` | v3.4.15 | LDAP client (search, bind, StartTLS, LDAPS, filter escaping); writing our own BER/LDAP client was rejected in Q35 | go-ldap maintainers (community, MIT) |
| `github.com/go-asn1-ber/asn1-ber` | v1.5.8 | BER encoding for LDAP (go-ldap dependency); also used by the fake LDAP server in unit tests | go-asn1-ber maintainers (MIT) |
| `github.com/Azure/go-ntlmssp` | v0.1.1 | NTLM bind support compiled into go-ldap (unused by Airlock; can't be dropped without forking) | Microsoft Azure (MIT) |
| `github.com/google/uuid` | v1.6.0 | Used by go-ldap's control/GUID helpers | Google (BSD-3) |

## Design changes

- `docs/03-architecture.md` (+ summary) v0.6 → v0.7: §3 provider set as built (Set, Store, LDAP; routing; failure reasons), §3.1 public key logins for every provider, §8 auth audit events, §9 `auth`/`server` bootstrap-only + `server.web_url`, §10.2 the four LDAP modules.
- `docs/02-ux-flows.md` (+ summary) v0.7 → v0.8: §2.1 banner without URL when `web_url` is unset, usernames may contain dots and logins are case-insensitive; §3.1 the approved state of the request page (not mocked).
- `docs/roadmap/B-auth-providers.md` (+ summary) v0.3 → v0.4: work item 03 done, Keycloak moved to 04.
- Audit event rename for admin user creation (`admin.user.created` → `user.created`), see "Decisions made".

## Plan changes

- **Keycloak moved to work item 04.** The brief listed "Samba AD DC + Keycloak" under 03 item 7; nothing in 03 uses Keycloak (OIDC is 04), so it lands together with the OIDC provider and its E2E. The `auth-sim` profile already exists; 04 adds the `keycloak` service to it.
- Added the Referrer-Policy fix (a pre-existing bug that blocked the new page's *Sign out*).

## States not mocked up (designed in the approved minimal style)

- Request page **approved** state (admin approved while the page was open): ✓ *You have access* · *Sign in again to start.* · **Sign in**.
- Admin *Access requests* tabs **Rejected / Expired / Approved**: the same table read-only with *Decided* (or *Expired*), *By* (`system` for expiry) and *Note* (rejected/expired) or *Roles* (approved); empty: *Nothing here.*
- Admin *Edit user* for external users: the existing modal (display name + roles), no password fields; *Reset password* is disabled with the tooltip *Password is managed in Active Directory*.
- Login page amber state for *Airlock is not reachable right now…* (Core down) uses the same warn box as *Can't reach Active Directory*.

## Known issues / gotchas

- go-ldap has no `context` support; every LDAP operation is bounded by `auth.ldap.timeout` (default 5 s) for dial and each request.
- Unknown-user vs wrong-password timing differs over LDAP (one bind fewer, ~1 ms in the sim); local vs external is equalised with a dummy argon2 verify (F2). The SSH gateway's fixed 500 ms delay covers SSH, the web has none. Acceptable for v2; note for a security review.
- Disabling a person in AD does not end their **key** logins; disable the Airlock account (see the Tester's decision note above).
- `make reset-ldap` re-provisions the simulated AD; a new domain has a new CA, which the Core only reads at start (the target recreates the Core).
- The directory search from the domain root returns AD referrals (continuation references); go-ldap ignores them (the demo `base_dn` is `CN=Users,…`).
- `make up` after `make up-ldap` leaves `samba` running (harmless); `make down` stops it.
- Rejected requests block a new request for 7 days, so the E2E creates fresh directory users per run (`samba-tool`).
- The step-up modal for LDAP users checks the directory; if the directory is down it says *Can't reach Active Directory. Try again later.*
- Config-file users are always static; `ApplyConfig` does not touch `users.provider`.

## Next steps

1. Work item `04-auth-oidc` (see `PROMPT.md` in this directory, section "Work item 04"): OIDC provider (stdlib), redirect endpoints, OIDC login page, popup step-up, Keycloak in `auth-sim`, OIDC E2E, SAML research note.

## References

- Design docs: `docs/roadmap/B-auth-providers.md`, `docs/02-ux-flows.md` §2.1/§2.8/§3.1/§5, `docs/03-architecture.md` §1/§3/§3.1/§8/§9/§10.2, `docs/04-open-questions.md` Q2, Q27, Q35–Q39, Q44
- Mockups: `mockups/web/auth/APPROVED.md` (round 02)
- Related work items: `work/01-airlock-v1-poc` (v1), `work/02-auth-mockups` (approved design)
