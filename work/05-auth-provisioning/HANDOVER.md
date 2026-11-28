# HANDOVER — 05-auth-provisioning

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Roadmap stage B was extended with provisioning (B7–B9; human decision D1). The following is built:
- **Auto-provisioning** of valid LDAP/OIDC users: modes `off`/`all`/ordered `rules`, each rule with its own roles.
- A switch that turns **access requests off**.
- A standard-library **SCIM 2.0** service provider: Users, Groups, and a group → roles mapping. Deactivation ends web logins and running sessions; DELETE is a soft delete.
- An **LDAP directory sync** for leavers, with a mass-disable guard.
- **UPN username mapping** (`strip_domains`) and a clear message for unusable directory names.
- **OIDC RP-initiated logout**.
- **Hygiene** fixes from the 03/04 test reports.
- An admin **Provisioning** panel.
- E2E checks: default 12, LDAP 27, OIDC 34.

Tester run T1 failed on one major security finding: Unicode case folding merged two identities into one account (F1). That and two minor findings were fixed in `574a8de`, and reserved system usernames were added in `296cbcb`. T2 (re-verification) is described in [TEST-REPORT.md](TEST-REPORT.md).

## Current state

- See [STATUS.md](STATUS.md) and [TEST-REPORT.md](TEST-REPORT.md). Everything in [PLAN.md](PLAN.md) "Scope" is built.
- UI screenshots (P7) were **not** taken. The first Tester session hung on a tool-approval prompt (Playwright) and was cancelled; the second ran without a browser by instruction. D3 said "review screenshots at the end", so a browser check of the new admin panel is still open (see Next steps).

Tester findings:

| Run | # | Finding | Resolution |
|-----|---|---------|------------|
| T1 | F1 (major, security) | `strings.ToLower` maps `İ` → `i` and the Kelvin sign → `k`, so the AD user `e2e.kİx` logged into the existing account `e2e.kix`. The same applied to SCIM `userName` and SCIM filters. Pre-existing since 03 | `config.ASCIILower` folds only A–Z. It is used in `auth.NormalizeLogin`, `UsernameMapping.Map`, SCIM `userName eq` matching, and the `internal/core/scim` filter (its own `asciiLower`). Such names stay as typed and are invalid usernames, so they get `bad_username` after a successful authentication. Unit tests in `set_test.go`, `config_test.go`, `scim/filter_test.go` |
| T1 | F2 (minor) | `login.failure` kept the full raw login in the audit `user` field | `loginEvent` truncates `user` to 256 bytes (rune-safe `truncate`) |
| T1 | F3 (minor) | SCIM PATCH with a non-boolean `active`, or removing `active`/`userName`, answered 200 | `checkUserRes`: 400 `invalidValue` (PATCH, PUT, POST) |
| T1 | suggestion | SCIM accepted `root`/`nobody`, and a session would then rewrite the container's passwd entry of that name | `config.ValidUsername` rejects reserved system account names and `systemd-*` (`296cbcb`) |
| T1 | Tester fixes | lower-case `bearer` refused; SCIM content type; 413 for big bodies; test-side fixes | `8a07e52`, `b7a05f8`, `f9e1d17`, `0eb5cb3`, `3ad1ddb` |

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/store/migrations/0004_provisioning.sql` | New `users` columns: `scim_id`, `external_id`, `scim_username`, `disabled_by` (admin\|scim\|directory), `deprovisioned_at`, `roles_from_scim`. Tables `scim_groups` and `scim_group_members`; `web_sessions.id_token_hint`; `ldap_sync_runs` |
| `internal/core/settings/settings.go`, `auth.go` | Kinds `bool` and `json` (per-key validators). Keys: `auth.auto_provision` (`AutoProvision{Mode, Roles, Rules}`; `Rule` has exactly one matcher out of `ldap_group`, `ldap_filter`, `ldap_ou`, `claim`+`values`, `email_domain`, plus `roles`; strict decoding; ≤ 50 rules), `auth.access_requests`, `scim.group_roles`, `auth.ldap_sync.interval` (`"0"` = off). Snapshot getters `AutoProvision()`, `GroupRoles()`, `Bool()` |
| `internal/core/config/auth.go`, `config.go` | `auth.scim.token_file` (needs an external provider); `username_mapping.strip_domains` for LDAP/OIDC (`UsernameMapping.Map`); `auth.oidc.idp_logout`, `post_logout_redirect_url`; `ASCIILower`; reserved usernames |
| `internal/core/auth/auth.go`, `set.go` | `ErrBadUsername` (authenticated, but the name is unusable; returns the identity). `ExternalIdentity` gains `RawUsername`, `DN`, `Claims`, `EmailVerified`, `IDToken` (memory only) |
| `internal/core/auth/ldap.go`, `ldapdir.go` | Mapped username and DN in the identity. `Session()` = service-account connection; `Matches(dn, filter)` (base-object search); `GroupFilter` (AD in-chain rule, else `memberOf=`); `DNUnder`; `Lookup(names)` (chunked OR filters, also `name@domain` for each strip domain) |
| `internal/core/auth/oidc.go` | Mapped username, claims, `email_verified` and the raw token in the identity; `end_session_endpoint`; `EndSessionURL` |
| `internal/core/app/provision.go` | Pure `decideProvision` (rule order, provider filtering, claim lookup including dotted paths, Entra overage note, e-mail domain with `email_verified`, lazy LDAP session). `autoProvision` (create account, `user.created` source `auto_provision`, settle pending request, `existingRoles`). `accessRequestsOn`, `noAccessError` |
| `internal/core/app/login.go`, `oidc.go`, `access.go` | `provisionOrNil` in `AuthPassword`, `WebLogin`, `OIDCCallback`; `no_access` and `bad_username` errors; request state `closed`, submit `requests_off`; `startWebSession(…, idTokenHint)`; `WebLogout` returns the IdP logout URL; audit truncation |
| `internal/core/app/deactivate.go` | `deactivate(source, reason)`: disable, delete web sessions, end running sessions with reason `admin` and detail *account deactivated (source)*. `reactivate` only re-enables accounts disabled by the same source |
| `internal/core/app/scim.go` | SCIM Users/Groups on top of `internal/core/scim`: `SCIMAuth` (token file read per request, SHA-256 + constant time); visibility limited to the external provider's accounts (`scimEnsureIDs` assigns ids lazily); create/adopt/re-activate; `scimApply` (attributes + active transitions); soft delete; groups; `mappedRoles` / `recomputeGroupRoles` / `recomputeAllGroupRoles`; `scimStatus` |
| `internal/core/scim/` | Protocol package (standard library, no airlock imports): filter parser/matcher (ASCII-only case folding), `SimpleEq`, PATCH parser/engine with Entra/Okta quirks (atomic, works on a copy), errors, `ListResponse`, `Page`, discovery documents; table tests + fuzz-safe |
| `internal/core/app/dirsync.go` | `planSync` (pure), `syncGuardLimit` = max(5, n/10), `maybeSyncDirectory` (reconciler, interval measured from the last `ldap_sync_runs` row), `DirectorySyncNow`, advisory lock, runs table |
| `internal/core/app/provisioning_view.go`, `admin.go`, `reconcile.go` | Admin view `GET /v1/admin/provisioning`. Users list fields `disabled_by`, `deprovisioned_at`, `roles_from_scim`; 409 `managed_by_scim` / `roles_from_scim`; admin disable sets `disabled_by='admin'`. `settingChanged` recomputes group roles. The reconciler runs the sync and the role recompute |
| `internal/core/server/server.go`, `scim.go` | `/v1/scim/*` routes (SCIM content type, errors, 413, `Location`, `WWW-Authenticate`), `/v1/admin/provisioning[/ldap-sync]`, settings permissions (`auth.*`, `scim.*` → `admin:users`), logout returns `{logout_url}`, 499/WARN for cancelled requests, WARN for 503 |
| `internal/api/api.go` | `HeaderSCIMToken` (`X-Airlock-SCIM-Token`), `AccessClosed` |
| `internal/webgw/server.go`, `oidc.go` | `scimProxy` (`/scim/v2/*` → Core; bearer → header; ≤ 1 MiB; never logs the token); logout via the continue page for an IdP URL (CSP `form-action` blocks a 303); `no_access`/`bad_username` texts passed through |
| `internal/webgw/static/js/admin.js`, `request.js` | Provisioning panel (mode, rule table + dialog, default roles, requests switch, SCIM status + mapping editor, directory sync runs + *Run now*); user tags/locks; request page `closed` |
| `cmd/airlock-core/main.go` | gen-secrets `scim_token`; start-up check of the token file |
| `config/airlock.oidc.jsonc`, `airlock.ldap.jsonc` | OIDC: `scim`, `idp_logout`. LDAP: `strip_domains`. Commented examples for the settings |
| `images/keycloak/seed.sh` | `groups` claim mapper, groups `airlock-ops` (olivia.oidc) and `airlock-admins`, post-logout redirect URI |
| `scripts/e2e/provisioning_checks.py`, `scim_checks.py`, `oidc_checks.py`, `ldap_checks.py`, `e2e.py` | New checks (see TEST-REPORT "Tests added") and hygiene |

No new dependencies.

## How to run / test

```bash
make test
make up && make e2e            # 12
make up-ldap && make e2e       # 27 (12 + 7 LDAP + 8 provisioning)
make up-oidc && make e2e       # 34 (12 + 8 OIDC + 4 provisioning + 10 SCIM)
T=$(cat .secrets/scim_token); curl -H "Authorization: Bearer $T" http://localhost:8080/scim/v2/Users
```

Manual: README "Provisioning: auto-provisioning, SCIM, directory sync".

## Decisions made

All human decisions are in PLAN.md (H1–H18, D1–D4) and are recorded as Q45–Q48 in `docs/04-open-questions.md`. Implementation decisions:

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| Gateway passes the SCIM token in `X-Airlock-SCIM-Token` | Forward `Authorization` | That header already carries the gateway's Core secret |
| SCIM role default for new accounts = the `auth.auto_provision` roles | A separate setting | One "default roles" concept |
| Leaving all mapped groups → default roles (and unlocked) | Keep the last roles / empty roles | Avoids stale admin roles; removing app access is the IdP's `active=false` |
| SCIM echoes the IdP's original `userName` (`scim_username`) | Echo the mapped name | Keeps Entra's matching stable when `strip_domains` shortens names |
| Existing accounts of the provider are adopted by POST or PATCH | 409 | Okta POSTs without a lookup; accounts approved before SCIM was enabled |
| `deactivate` ends sessions with reason `admin` + detail | A new reason | No new UX text needed for the ended-session notice |
| Directory sync interval measured from the last DB run | In-memory timer | Survives Core restarts; multiple Cores share it (advisory lock) |
| A directory outage during rule evaluation fails the login | Fall through to requests | Otherwise people would be sent to the request flow by mistake |
| RP logout through the same-origin continue page | 303 | `form-action 'self'` CSP blocks cross-origin redirects after a form POST |
| ASCII-only case folding everywhere | Unicode folding | F1 |
| Reserved system usernames | Allow | passwd upsert by name in sessions |
| `scimLast` (last SCIM request) kept in memory | DB | Display only; per Core instance |

## Design changes

- `docs/03-architecture.md` (+ summary) v0.8 → v0.9: §3.2 Provisioning (new), §3 ASCII-only folding, §8 audit events, §9 provisioning settings and bootstrap keys, §10.2 SAML dropped and a SCIM row.
- `docs/02-ux-flows.md` (+ summary) v0.9 → v0.10: §2.1 new SSH banners, §3.1 provisioning states and IdP sign-out, §5 Provisioning panel and user tags.
- `docs/04-open-questions.md` (+ summary) v0.10 → v0.11: Q45–Q48 decided. Backlog: role re-sync on every sign-in, end sessions on admin disable, web brute-force throttling.
- `docs/roadmap/B-auth-providers.md` (+ summary) v0.5 → v0.6 and `docs/roadmap/README.md` (+ summary) v0.3 → v0.4: B7–B9; stage B back to in-progress (set to done when this item is closed).
- `README.md`: provisioning section.

## Plan changes

- Added `users.scim_username` and `users.roles_from_scim` (not in P8) for the userName echo and the role lock.
- Added reserved usernames and ASCII-only folding (Tester findings).
- The E2E checks were written by the Tester (two sessions) rather than the Implementer, to keep the Implementer's context small.

## Known issues / gotchas

- The UI panel hasn't been screenshot-checked in a browser (see Current state).
- SCIM is only tested with Entra/Okta-style requests, not with real tenants. Entra group overage is unit-tested only.
- Directory sync for a **deleted** entry and the guard are unit-tested only.
- Rules apply once; a person later removed from the matching LDAP/OIDC group keeps their roles (backlog Q45). SCIM accounts follow their groups continuously.
- An **admin** disable does not end running sessions (H17, backlog); SCIM and the sync do.
- Directory names with non-ASCII letters can't be Airlock usernames (by design after F1). They get the *can't be used* message.
- `POST /Groups` with unknown member ids silently drops them (Tester suggestion; not changed).
- `scim_groups.display_name` is unique case-insensitively (`lower()` in the index).

## Next steps

1. Read the T2 result in TEST-REPORT.md. If it passes: set STATUS to `done`, set stage B to `done` in `docs/roadmap/B-auth-providers.md` (+ summary) and `docs/roadmap/README.md` (+ summary), and commit.
2. A browser check of the Provisioning panel, the tags and the request page `closed` state (D3), when a browser tool can run without approval prompts.
3. Backlog candidates: web login throttling, ending sessions on admin disable, role re-sync on sign-in, a reserved-name policy for groups, and a diagnostic for unknown SCIM member ids.

## References

- `work/05-auth-provisioning/PLAN.md` (H1–H18, D1–D4), `docs/03-architecture.md` §3.2, `docs/04-open-questions.md` Q45–Q48
- RFC 7643/7644 (SCIM), OpenID Connect RP-Initiated Logout 1.0, MS docs on Entra SCIM behaviour and group overage
- Previous items: `work/03-auth-ldap-requests`, `work/04-auth-oidc`
