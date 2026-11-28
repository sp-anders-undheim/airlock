You are the **Implementer** for Airlock ([.github/agents/implementer.agent.md](../../.github/agents/implementer.agent.md)). Follow [AGENTS.md](../../AGENTS.md), the `work-item` skill and the `dual-docs` skill.

## Mission

Implement roadmap **stage B — Auth providers (version v2)**: LDAP (Active Directory first) for web and SSH, OIDC for the web, access requests, the approved web UI, an opt-in `auth-sim` dev stack (Samba AD DC + Keycloak) and E2E checks. SAML is research only.

The work is split into **two work items, done in order**:

| # | Directory | Goal |
|---|-----------|------|
| 1 | `work/03-auth-ldap-requests/` (this directory) | Provider config (static + one external), LDAP provider, access requests (DB, Core, both gateways, web UI, admin UI), SSH auth banners, `auth-sim` compose profile, E2E in LDAP mode |
| 2 | `work/04-auth-oidc/` (create it when 03 is done) | OIDC provider (web), OIDC step-up for SSH key adds, OIDC E2E, SAML research note (B6) |

The design is **decided and approved**. Work on your own until the Definition of Done is met for both items. Only stop to ask the human if you hit something that contradicts the design docs or needs a new dependency beyond the ones listed below.

## Read first (in this order)

1. [AGENTS.md](../../AGENTS.md), especially §6.1 (bounded commands with timeouts, no huge heredocs, small output).
2. The stage file: [docs/roadmap/B-auth-providers.md](../../docs/roadmap/B-auth-providers.md) (v0.3). Scope B1–B6, the **Decisions** table (Q35–Q39) and the acceptance criteria.
3. Design docs (full versions are the source of truth):
   - [docs/02-ux-flows.md](../../docs/02-ux-flows.md) v0.7: §2.1 (SSH login and texts), §2.8 (SSH keys, step-up per provider), §3.1 (web login and request access), §5 (admin)
   - [docs/03-architecture.md](../../docs/03-architecture.md): §1 (trust boundary), §3 and §3.1 (providers, keys, step-up marker), §9 (config precedence), §10.2 (dependency policy), §10.3 (packaging)
   - [docs/04-open-questions.md](../../docs/04-open-questions.md): Decided Q2, Q3, Q27, Q35–Q39, **Q44**
4. The approved web design: [mockups/web/auth/APPROVED.md](../../mockups/web/auth/APPROVED.md). It points to `round-02/auth.html` (open states with the URL hash, `@oidc` for OIDC mode) and `round-02/screenshots/`. **Copy behaviour, layout and the exact texts, never the mockup code.** The **minimal-text rule** applies to every auth screen. Never show the word "break-glass" in the UI; say *Local account* / *Local*.
5. The latest related handovers: [work/02-auth-mockups/HANDOVER.md](../02-auth-mockups/HANDOVER.md) and [work/01-airlock-v1-poc/HANDOVER.md](../01-airlock-v1-poc/HANDOVER.md) (architecture as built, file map, how to run, known gotchas). Skim `work/01-airlock-v1-poc/TEST-REPORT.md`.

## Decisions you must follow (summary; the docs have the details)

- **Provider set (Q39):** `static` is always on. **At most one external provider: `ldap` or `oidc`.** A config with both is a start-up error with a clear message. No account linking.
- **Ownership (Q39):** usernames are globally unique; `users.provider` decides which provider checks a login. An existing account is checked **only** against its own provider. An unknown username goes to the external provider. A different provider can never log in as an existing account; reject and audit `auth.provider_mismatch`. A local account is never checked against LDAP.
- **Provider config** is **config-file only** (bootstrap-like: read at start, not hot-reloaded, not editable in the UI), because it references secrets: bind password **file**, client secret **file**, CA bundle **file**. Only the Core reads them; the gateways never see credentials (Arch §1). Give each provider a `display_name` (e.g. "Active Directory", "Entra ID") that the UI and SSH texts use.
- **LDAP (B2):** search then bind (service account binds and searches; then bind as the found DN). LDAPS or StartTLS only; plain LDAP only with an explicit `insecure` flag (dev). Custom CA file. AD default filter `(&(objectClass=user)(sAMAccountName={user}))` with proper filter escaping; optional `userPrincipalName` login; reject disabled accounts (`userAccountControl` bit 2); attribute mapping for username, display name, email. A **disabled directory account** gets the generic *Wrong username or password.* and the real reason goes to the audit log (Q44). Failed binds are audited and get the SSH gateway's existing 500 ms delay.
- **LDAP client (Q35):** vendor `github.com/go-ldap/ldap/v3` and its transitive dependencies (`github.com/go-asn1-ber/asn1-ber`, `github.com/Azure/go-ntlmssp`, `github.com/google/uuid`, plus anything else `go mod vendor` pulls in). This is **pre-approved by the human**. Add every new module to the dependency table in Arch §10.2 with a one-line justification, and keep `internal/depcheck` (the gateway import boundary test) green. The gateways must not import the LDAP client.
- **OIDC (B3, work item 04):** standard library only (no OIDC/JWT library). Authorization code flow with **PKCE**, `state` and `nonce`; discovery from `/.well-known/openid-configuration`; JWKS cache, refreshed on an unknown `kid`; verify signature (RS256 and ES256 at least), `iss`, `aud`, `exp`, `iat`, `nonce`; username from a configurable claim (default `preferred_username`). The web gateway serves the redirect endpoints (`/login/oidc/start`, `/login/oidc/callback`); the **Core** does the token exchange and verification (the client secret is Core-only). Decide and document the exact split in `work/04-auth-oidc/PLAN.md`.
- **Step-up (Q27, Q44):** the existing 5-minute `web_sessions.fresh_until` marker (`freshWindow` in `internal/core/app/user.go`) stays. Local/LDAP users confirm with their password (`POST /v1/web/reauth` must check LDAP users against LDAP). OIDC users confirm with a **popup** to the IdP using `prompt=login` and `max_age=0` (verify `auth_time`), with a *Continue in this tab* full-redirect fallback. SSH-originated key adds need no step-up.
- **SSH for OIDC users:** keys only. A password attempt for an OIDC account gets the SSH banner `Airlock: use an SSH key. Add one at <web URL>`.
- **Access requests (B4, Q37):** created after a successful external authentication with no account. Fields: provider, username, display name, email, reason (optional, ≤ 500 chars), times, status (`pending`, `approved`, `rejected`, `expired`), decided_by, decision note. **One open request per (provider, username)**; a new request is allowed **7 days after a rejection**; pending requests **expire after 30 days** (`access.expired`). In-app notification only (nav badge + audit); no email/SNMP. Approve = choose roles (`user` pre-selected) → create the account with the request's provider. Reject = optional note shown to the person. Admins can also **pre-create** external users (username + roles, no password). Audit: `access.requested`, `access.approved`, `access.rejected`, `access.expired`, `user.created`, `auth.provider_mismatch`, plus the existing login events with provider and reason.
- **Request-access web session:** after a successful external auth without an account, the web gets a **short-lived, limited** session that can only read and submit its own request and sign out. It is not a normal web session.
- **UIDs (Q38):** always from `user_uid_seq`. Don't read `uidNumber`/`gidNumber`.
- **SSH texts (UX §2.1):** sent with `ssh.BannerError` (in the vendored `golang.org/x/crypto/ssh`). Wrong password or unknown user prints nothing extra. `<web URL>` is a new config value for the public web address; omit the URL from the text when it isn't set.
- **Simulator (Q36):** Samba AD DC + Keycloak, behind `docker compose --profile auth-sim`, so the default stack stays light. Seed test users and groups: an enabled user with an account, an enabled user **without** an account (for access requests), a disabled AD user, a user whose name collides with a local account (e.g. `admin`), and a nested group. Keycloak gets a realm for Airlock (it may federate the Samba directory so the same people exist in both). Building small dev images for Samba (e.g. from Debian with `samba`) under `images/` is fine; Airlock itself still never builds images. Secrets go to `./.secrets/` like the existing ones, never into git.
- **Config examples:** keep [config/airlock.jsonc](../../config/airlock.jsonc) working without the `auth-sim` profile (static only). Add the LDAP and OIDC variants as separate example files (e.g. `config/airlock.ldap.jsonc`, `config/airlock.oidc.jsonc`) or a documented override, so the E2E suite can run once per mode. The human may have an uncommitted local change in `config/airlock.jsonc`; don't overwrite it and don't commit it unless it's yours.

## Where things are today (v1)

- Provider interface and `Static`: `internal/core/auth/auth.go` (`Provider`, `Capabilities`, `AuthenticatePassword`, `AuthenticatePublicKey`, `Lookup`). `internal/core/app/app.go` holds a single `Auth auth.Provider`; it needs to become the provider set.
- Core routes: `internal/core/server/server.go` (`POST /v1/auth/password`, `/v1/auth/publickey`, `/v1/auth/result`, `/v1/web/login`, `/v1/web/reauth`, `/v1/keys`, `/v1/admin/users`, …). Web sessions and the step-up marker: `internal/core/app/user.go`.
- Schema: `internal/core/store/migrations/0001_init.sql` (`users.provider` defaults to `'static'`). Add a new numbered migration; never edit 0001.
- Config: `internal/core/config/config.go` (+ `config_test.go`), JSONC via `internal/jsonc`.
- SSH gateway auth: `internal/sshgw/server.go`. Web gateway: `internal/webgw/server.go` plus `internal/webgw/static/` (`login.html`, `js/login.js`, `js/admin.js`, `js/settings.js`, `css/airlock.css`; no build step, CSP without inline scripts).
- Dev stack: `compose.yaml`, `Makefile` (`make up`, `make test`, `make e2e`, `make creds`), `scripts/e2e.sh`, `scripts/e2e/e2e.py`, `scripts/e2e/sshdrive.py`.

## Work item 03: `work/03-auth-ldap-requests/`

Create `PLAN.md`, `STATUS.md`, `HANDOVER.md` and `SUMMARY.md` from the templates. Write `PLAN.md` **before coding**, but do **not** wait for approval: this prompt is the approval. Commit often with the prefix `[03-auth-ldap-requests]` and the Copilot `Co-authored-by` trailer.

Scope:

1. Config: provider section(s) with validation (static + at most one external; secret files; `display_name`; public web URL). Unit tests for the validation.
2. Provider set in the Core: routing by account ownership (Q39), `auth.provider_mismatch`, login events with provider and reason.
3. LDAP provider on go-ldap: search-then-bind, LDAPS/StartTLS, CA file, AD specifics, disabled-account handling, attribute mapping, connection timeouts, and a reachability check for the admin view. Unit tests against an **in-process fake LDAP server** (loopback socket); no network in `make test`.
4. Access requests: migration, Core API (user side: read and submit own request with the limited session; admin side: list by status with counts, approve with roles, reject with note, pre-create external users), expiry job (30 days), rate limits (one open request, 7-day cooldown), audit events. Unit tests.
5. Web UI, as in the approved mockups: login (LDAP mode), request-access pages (form, sent, pending, rejected, expired), admin *Access requests* page with nav badge and the approve/reject dialogs, Users & roles provider column + banner + *Add user* for external users (Reset password disabled for them), read-only provider view on *Login & keys*. Password step-up for LDAP users.
6. SSH gateway: LDAP password login, the SSH banner texts from UX §2.1, key login unchanged for every provider.
7. `auth-sim` compose profile (Samba AD DC + Keycloak), seeded; a Make target or documented command to start the stack in LDAP mode.
8. E2E (LDAP mode): directory user logs in on the web and over SSH with the AD password; wrong password, disabled AD account and unknown user are rejected and audited; a user without an account requests access, an admin approves with roles, the user logs in and starts a session; a rejected request shows the rejected page; a local account named like a directory user can't be logged into via LDAP; the local `admin` still logs in when Samba is stopped.
9. Docs: Arch §3 and §10.2 (dependencies), §9 if config rules change, README run instructions, and both `.summary.md` twins; bump `Status: Draft vX.Y`. Log every design change in `HANDOVER.md` under "Design changes".

## Work item 04: `work/04-auth-oidc/`

Start it only when 03 is `done`. Same rules and templates; prefix `[04-auth-oidc]`.

1. OIDC provider in the Core (stdlib only, see Decisions), plus config validation. Unit tests with a **fake issuer** on `httptest` (discovery, JWKS rotation and unknown `kid`, RS256 and ES256, bad `iss`/`aud`/`nonce`/`exp`, replayed `state`).
2. Web gateway redirect endpoints and the OIDC-mode login page (SSO button, folded *Local account* form, the error states from the APPROVED texts), and the request-access flow for OIDC identities.
3. OIDC step-up: popup with `prompt=login` and `max_age=0`, `auth_time` check, *Continue in this tab* fallback, setting the 5-minute fresh marker.
4. SSH: OIDC accounts are keys-only, with the banner text.
5. `auth-sim` in OIDC mode (Keycloak realm, client, test users), E2E in OIDC mode: an OIDC user logs in on the web, adds an SSH key after the step-up, then logs in over SSH with that key; the access request flow; an expired/invalid `state` is rejected; the local admin still logs in when Keycloak is down.
6. **SAML research note (B6)** in `work/04-auth-oidc/SAML-RESEARCH.md` (+ a short summary in `SUMMARY.md`): what SAML adds over OIDC for PingFederate and Entra ID, XML signature risks (signature wrapping, canonicalization), the dependency cost (`crewjam/saml`, `russellhaering/goxmldsig`) against Arch §10.2, and a recommendation (implement later or drop). No SAML code.
7. Docs as in 03. When both items are done, set stage B to `done` in [docs/roadmap/README.md](../../docs/roadmap/README.md) and the stage file (+ summaries).

## Testing

- You write and run **fast unit tests** (`make test`, which runs `go vet` and `go test` in a container) and keep them green before every commit.
- Delegate **heavy and E2E runs to the Tester** subagent ([.github/agents/tester.agent.md](../../.github/agents/tester.agent.md)): bringing up the stack with `--profile auth-sim`, `make e2e` in LDAP mode (03) and OIDC mode (04), and cross-component checks. Give it the work item path, what changed, the exact setup commands and what "done" looks like. It writes `TEST-REPORT.md` in the work item. Fix what it finds and run it again until there are no open blocking failures. If you can't start subagents, follow `tester.agent.md` yourself and keep noisy output in `work/<item>/test-logs/` (git-ignored).
- Every command that can hang gets a `timeout`. Samba provisioning and Keycloak start-up are slow: use health checks and generous but bounded timeouts.

## Definition of Done (each work item)

- The acceptance criteria in [docs/roadmap/B-auth-providers.md](../../docs/roadmap/B-auth-providers.md) that belong to the item are met and covered by E2E checks.
- `make test` passes; `make e2e` passes with the default stack (static only) **and** in the item's auth mode with `--profile auth-sim`.
- No credential reaches the gateways; secrets are only file references; nothing secret is committed.
- The UI matches `mockups/web/auth/APPROVED.md`, including the minimal texts. States that weren't mocked up follow the same style and are listed in `HANDOVER.md`.
- New dependencies are vendored and listed in Arch §10.2.
- `STATUS.md` is `done`, `HANDOVER.md` lets an agent with no context continue, `SUMMARY.md` is written for the human (short, light-hearted, mermaid where useful), and everything is committed.
