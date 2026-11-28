# PLAN — 03-auth-ldap-requests

> Written before coding. Author: Implementer · Date: 2026-11-28 · Approval: [PROMPT.md](PROMPT.md) (the prompt is the approval)

## Goal

Roadmap stage B, first half (v2): the Core runs `static` + at most one external provider, with a working **LDAP (Active Directory) provider** for web and SSH, **access requests** end to end (Core, both gateways, web UI, admin UI), the SSH auth banners, an opt-in `auth-sim` compose profile with a seeded Samba AD DC, and E2E checks in LDAP mode.

## Context read

- `AGENTS.md`, `.github/agents/implementer.agent.md`, `tester.agent.md`, skills `work-item`, `dual-docs`
- `docs/roadmap/B-auth-providers.md` v0.3 (B1, B2, B4, B5, Decisions Q35–Q39, acceptance criteria)
- `docs/02-ux-flows.md` v0.7 §2.1, §2.8, §3.1, §5
- `docs/03-architecture.md` v0.6 §1, §3, §3.1, §8, §9, §10.2, §10.3
- `docs/04-open-questions.md` v0.9 (Q2, Q3, Q27, Q35–Q39, Q44)
- `mockups/web/auth/APPROVED.md` + `round-02/screenshots/` (login, request-*, stepup, admin-*)
- `work/02-auth-mockups/HANDOVER.md`, `work/01-airlock-v1-poc/HANDOVER.md`, `TEST-REPORT.md`

## Scope

- [ ] **Config** (`internal/core/config`): `server.web_url`; `auth.ldap` and `auth.oidc` (OIDC only parsed/validated as "present" in 03, implemented in 04); both → start-up error; LDAP validation (URLs, TLS mode, `insecure`, secret **files**, `display_name`, filters with `{user}`, attribute mapping, timeout). The `auth` section is bootstrap-only: a hot reload that changes it is logged and ignored until restart. Unit tests.
- [ ] **Usernames with dots** (`carol.jensen`): username regex becomes `^[a-z][a-z0-9._-]{0,31}$` (no leading/trailing/double dot); `quota.user.<u>.<f>` keys parse usernames with dots. Logins are lower-cased before lookup.
- [ ] **Provider set** (`internal/core/auth`): `Store` (accounts, identity lookup, public key check for every provider), `Static` (password), `LDAP` (password), `Set` (routing per Q39). Typed failures with an audit `reason`.
- [ ] **LDAP provider** on vendored `github.com/go-ldap/ldap/v3`: search-then-bind, LDAPS/StartTLS, CA file, `insecure` for plain `ldap://`, multiple URLs (failover), AD filter + optional UPN login, `userAccountControl` bit 2, attribute mapping (username, display name, email), dial/op timeouts, reachability check. Unit tests against an in-process fake LDAP server on a loopback socket (written with the vendored `go-asn1-ber`).
- [ ] **Migration 0002**: `users.email`; `access_requests`; `request_sessions` (limited web sessions).
- [ ] **Core**: login routing for SSH password, web login and web re-auth; `auth.provider_mismatch`; login events with provider and reason; access requests (user side with a request token; admin side list/counts/approve/reject; pre-create external users); expiry job (30 days) in the reconciler; one open request per (provider, username) + 7-day cooldown; audit events.
- [ ] **SSH gateway**: banners via `ssh.BannerError` (texts from UX §2.1), canonical username from the Core, key login unchanged.
- [ ] **Web gateway + UI**: login error states, `/request` page (form, sent, pending, rejected, expired, + approved), admin *Access requests* (tabs, badge, approve/reject dialogs, empty state), *Users & roles* (provider column, banner, *Add user* with "Signs in with", Reset password disabled for external), *Login & keys* read-only provider view + reachability, step-up modal texts (password for local + LDAP).
- [ ] **auth-sim** profile: `images/samba-ad/` (Debian + Samba AD DC, own CA with SANs, LDAPS), seeded users/groups; `config/airlock.ldap.jsonc`; `make up-ldap`.
- [ ] **E2E** (`scripts/e2e/e2e.py`): auto-detects the external provider from `/admin/info` and adds the LDAP checks.
- [ ] **Docs**: Arch §3/§3.1/§9/§10.2 (+ summary), UX if needed, README, roadmap stage file status, HANDOVER/SUMMARY.

## Out of scope

- OIDC, OIDC step-up, OIDC E2E, SAML note → work item 04.
- **Keycloak** in the `auth-sim` profile → work item 04 (nothing in 03 uses it; it lands together with the OIDC provider that needs it). See "Plan changes" in HANDOVER.
- Group → role mapping, reading groups at login (allowed but not needed; the seeded nested group is for manual checks and later work).
- Email/SNMP notifications (Q37 backlog), directory UIDs (Q38).
- Account migration between providers.

## Approach / steps

### 1. Config

```jsonc
"server": { "web_url": "http://localhost:8080" },
"auth": {
  "ldap": {
    "display_name": "Active Directory",
    "urls": ["ldaps://dc1.corp.airlock.test:636"],
    "start_tls": false,            // ldap:// + StartTLS
    "insecure": false,             // plain ldap:// without TLS (dev only)
    "ca_file": "/auth-sim/ca.pem",
    "bind_dn": "CN=svc-airlock,CN=Users,DC=corp,DC=airlock,DC=test",
    "bind_password_file": "/secrets/ldap_bind_password",
    "base_dn": "DC=corp,DC=airlock,DC=test",
    "user_filter": "(&(objectClass=user)(sAMAccountName={user}))",   // default
    "upn_login": true,             // logins with '@' use upn_filter
    "upn_filter": "(&(objectClass=user)(userPrincipalName={user}))", // default
    "active_directory": true,      // check userAccountControl (default true)
    "attributes": { "username": "sAMAccountName", "display_name": "displayName", "email": "mail" },
    "timeout": "5s"
  }
}
```

### 2. Login routing (Q39) — `auth.Set.Password(login, pw)`

```
login → lower-case → account?
  yes, provider=static       → argon2 check                        → OK | wrong_password | account_disabled(after correct pw)
  yes, provider=<external>   → external.CheckPassword(login)       → OK | wrong_password | directory_account_disabled | unavailable
                               (canonical name must equal the account) 
  yes, provider=oidc         → ErrUseKey (SSH banner "use an SSH key")
  yes, provider not configured → wrong (reason provider_not_configured)
  no                          → external configured? CheckPassword  → canonical name
                               canonical has account? same provider → that account; other provider → ErrMismatch (audit auth.provider_mismatch)
                               none → ErrNoAccount (+ external identity → access request flow)
                             → no external: dummy argon2 verify, wrong (unknown_user)
```

The disabled-directory-account case returns the generic error (Q44); the reason is audited.

### 3. Access requests

Tables (`0002_auth.sql`): `access_requests(id, provider, username, display_name, email, reason, status, created_at, expires_at, decided_at, decided_by, decision_note, roles)` with a partial unique index on `(provider, username) WHERE status='pending'`; `request_sessions(token_hash, provider, username, display_name, email, expires_at, ip, client)` with a 30-minute TTL.

- Web login without an account → Core returns `kind: "request"` + a request token → web gateway sets cookie `airlock_request` and redirects to `/request`. That token only works on `/v1/access/me` (GET state, POST submit, POST logout); it never resolves to a user.
- State = latest request of (provider, username): none · pending · rejected (retry from decided + 7 d) · expired · approved. A rejection older than 7 days shows the form again.
- Admin: `GET /v1/admin/access-requests?status=…` (+ counts), `GET /v1/admin/access-requests/counts`, `POST …/{id}/approve {roles}`, `POST …/{id}/reject {note}`; `POST /v1/admin/users` gets `provider`.
- Expiry: `UPDATE … WHERE status='pending' AND expires_at <= now()` every reconciler pass and before reads; audit `access.expired`.
- Audit: `access.requested`, `access.approved`, `access.rejected`, `access.expired`, `user.created` (approve and admin create), `auth.provider_mismatch`, `login.no_account`, `login.failure` with `provider` + `reason`.

### 4. SSH gateway

The Core answers a failed `/v1/auth/password` with a code and `details.banner`; the gateway returns `&ssh.BannerError{Message: banner}` after the 500 ms delay. The successful identity's canonical username is used as the acting user for the connection.

### 5. auth-sim

`images/samba-ad/Dockerfile` (debian:bookworm-slim + samba, openssl), entrypoint provisions once (`--use-xattrs=no`, `--dns-backend=NONE`), creates a CA + server cert with SANs, enables LDAPS, seeds users from `./.secrets` (`ad_admin_password`, `ldap_bind_password`, `ad_user_password`, generated by `secrets-init`), exports `ca.pem` into the `auth-sim-ca` volume. Compose service `samba` (profile `auth-sim`, network `directory` shared with the Core, health check). Core config file chosen with `AIRLOCK_CONFIG_FILE` (default `airlock.jsonc`). Make targets `up-ldap`, `e2e` unchanged (auto-detect).

Seeded directory: `dave.olsen` (enabled, gets an Airlock account), `carol.jensen` (enabled, no account), `mallory` (disabled), `admin` (collides with the local admin), `svc-airlock` (service account), groups `airlock-users` ⊃ `airlock-dba` (nested). The E2E creates its own random directory users with `samba-tool` so runs are repeatable.

## Test strategy

- **Unit (Implementer, `make test`):** config validation (both providers, TLS rules, secret files, defaults, usernames with dots); quota keys with dots; `auth.Set` routing with fake accounts and a fake external provider (every branch incl. mismatch and UPN); LDAP provider against an in-process fake LDAP server (search-then-bind, filter escaping, disabled account, multiple results, wrong password, StartTLS/LDAPS with a test CA, unreachable server, reachability check); access-request state rules (pure functions: state from latest request, cooldown, reason length); depcheck (gateways must not link go-ldap).
- **Delegated to Tester:** `make e2e` on the default stack (static only) and with `make up-ldap` (LDAP mode, Samba); bring-up from a clean `.secrets`; UI states against the approved screenshots; security checks (no credential reaches the gateways, no secrets in git).

## Risks

- Samba AD DC in a container: provisioning time, xattrs (mitigated with `--use-xattrs=no`), TLS certificate SANs (own CA). Health check + bounded waits.
- OpenSSH prints auth banners only at `LogLevel` ≥ INFO; the E2E banner checks must not use `LogLevel=ERROR`.
- go-ldap version vs Go 1.27 toolchain; vendoring needs network in the go container.

## Open questions / decisions needed

- None blocking. Implementation decisions are logged in HANDOVER.md ("Decisions made", "Design changes").
