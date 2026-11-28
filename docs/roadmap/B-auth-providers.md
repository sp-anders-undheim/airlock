# Stage B — Auth providers

> Status: **Draft v0.6** · Stage status: **in-progress (v2)** · Index: [README.md](README.md)
>
> v0.6 (2026-11-28): stage **extended** with provisioning (human decision D1 in [`work/05-auth-provisioning`](../../work/05-auth-provisioning/PLAN.md)): B7 auto-provisioning, access-request switch and SCIM, B8 directory sync, B9 username mapping and RP-initiated logout. SAML decided: dropped (Q48). Q45–Q47 decided.
>
> v0.2 (2026-11-28): stage started as **v2**. The human decided Q35–Q39 (see [Decisions](#decisions)); B1 changed from "chain of several providers" to **static + at most one external provider**. Work items: [`work/02-auth-mockups`](../../work/02-auth-mockups/) (web mockup round), then LDAP and OIDC implementation items.
>
> v0.5 (2026-11-28): work item **04 done** (OIDC provider, redirect endpoints, popup step-up, Keycloak in `auth-sim`, OIDC E2E) and the B6 SAML note: **recommendation: drop SAML**, federate SAML-only IdPs through an OIDC broker (pending the human). **Stage B done.**
>
> v0.4 (2026-11-28): work item **03 done** (provider set, LDAP, access requests, `auth-sim` with Samba AD DC, LDAP-mode E2E). Keycloak moved to work item 04, where OIDC uses it.
>
> v0.3 (2026-11-28): web mockups **approved** ([mockups/web/auth/APPROVED.md](../../mockups/web/auth/APPROVED.md)); UX doc v0.7 updated; Q44 decided; implementation prompt in [`work/03-auth-ldap-requests/PROMPT.md`](../../work/03-auth-ldap-requests/PROMPT.md).

## Goal

Let users log in with their corporate identity: **LDAP (Active Directory first, generic LDAP supported) for web and SSH**, and **OIDC for web** (PingFederate, Microsoft Entra ID, Keycloak). A deployment uses one of them at a time, next to the static break-glass users. Unknown users can **request access**, and admins approve or reject requests. SAML is researched, not implemented.

## Why

- G5 (pluggable authentication) is the last v1 goal still limited to static users.
- A real rollout needs corporate identities: nobody wants to manage 40–160 static passwords.
- The SSH-with-SSO problem (Q2) already has a v1 answer (self-service keys, Q27). LDAP adds a second route (Q2d) for users who don't have keys yet.

## Current state (v1)

- `internal/core/auth/auth.go`: `Provider` interface (`Name`, `Capabilities{Password, PublicKey, …}`, `AuthenticatePassword`, `AuthenticatePublicKey`, `Lookup`) and one implementation, `Static` (argon2id hashes in `users.password_hash`, keys in `ssh_keys` and `bootstrap_keys`).
- `users.provider` already exists (default `'static'`); `users.uid` is allocated from `user_uid_seq` (from 10001).
- Web login is a form post: `webgw` `POST /login` → Core `POST /v1/web/login` → `web_sessions` token cookie. There's no redirect flow yet.
- The SSH gateway asks the Core to check passwords and public keys; the gateways never see credential stores.

## In scope

### B1 Provider set: static + one external provider

- **Decided (human, 2026-11-28):** a deployment has the `static` provider (break-glass admin, local users) plus **at most one external provider**, either `ldap` **or** `oidc`. Configuring both is a config validation error. There is no chain of external providers and no account linking between providers.
- Every user record keeps its `provider`. Usernames are **globally unique** (Q39): once an account exists, logins are only checked against that account's provider. Another provider can never log in as that account or claim its name; such attempts are rejected and audited (`auth.provider_mismatch`). Static accounts are therefore never shadowed by a directory or IdP account of the same name.
- Unknown usernames (no account yet) are checked against the external provider only. A successful external authentication without an account leads to the access request flow (B4).
- The provider configuration is **config-file only** (bootstrap-like, like `runtime` and `storage`), because it contains secrets (bind password file, client secret file). The admin UI shows it read-only.
- Switching the external provider (e.g. LDAP → OIDC) is an operator action; existing accounts of the old provider keep their `provider` value and can no longer log in until an admin migrates or deletes them. Migration tooling is out of scope for B.

### B2 LDAP provider (web + SSH)

- Password authentication by **search, then bind**: a service account binds and searches for the user (configurable base DN and filter, AD default `(&(objectClass=user)(sAMAccountName={user}))`), then the Core binds as the found DN with the given password.
- Transport: **LDAPS** or **StartTLS** only; plain LDAP is rejected unless an explicit `insecure` flag is set (dev only). A custom CA bundle file can be configured.
- AD specifics: `sAMAccountName` and/or `userPrincipalName` as the login name, disabled accounts (`userAccountControl` bit 2) rejected, nested groups through `LDAP_MATCHING_RULE_IN_CHAIN` (`1.2.840.113556.1.4.1941`) when groups are read.
- Attributes mapped into the Airlock user: username, display name and email. UIDs are **always allocated from Airlock's `user_uid_seq`** (Q38); directory `uidNumber`/`gidNumber` are not used in B.
- Client: vendored `github.com/go-ldap/ldap/v3` (Q35), listed in Arch §10.2 when it is added.
- **SSH:** password login over SSH is checked against LDAP when the user's provider is `ldap` (Q2d). Public key login keeps working through the Core's key store (Q27), whichever provider the user comes from.
- Failed binds are audited like static password failures (and get the same 500 ms delay in the SSH gateway).

### B3 OIDC provider (web only)

- Authorization code flow with **PKCE** and `state`/`nonce`, against PingFederate, Entra ID and Keycloak. Discovery from `/.well-known/openid-configuration`; JWKS cached and refreshed on unknown `kid`.
- ID token verification: signature (RS256, ES256 at minimum), `iss`, `aud`, `exp`, `iat`, `nonce`. Username taken from a configurable claim (`preferred_username`, `upn`, `email`, …).
- The web gateway handles the redirect endpoints (`/login/oidc/start`, `/login/oidc/callback`); the Core does the token exchange and verification, because the client secret is a Core-only credential (trust boundary, Arch §1). Exact split is decided in the work item.
- The login page shows a "Sign in with <name>" button when the OIDC provider is configured. The static password form stays available for break-glass and local users; how prominent it is gets decided in the mockup round (`mockups/web/auth/`).
- The fresh-login step-up for adding SSH keys (Q27) must work for OIDC users: re-run the redirect with `prompt=login` / `max_age=0`, or an equivalent. To be designed.
- SSH for OIDC users: self-service keys only (Q2a). They add keys in the web after an OIDC login.

### B4 Access requests

- A user who authenticates successfully with an external provider but has **no Airlock account** sees a **"Request access"** page (web) or a clear message (SSH: "no access yet, request it in the web UI at …").
- The request records username, display name, email, provider, time and an optional reason from the user.
- Admins see pending requests in the admin UI and **approve** (choosing roles) or **reject**. Approval creates the user; the next login works.
- Admins can also **pre-create** users for an external provider (username + roles, no password), so those users can log in at once.
- Everything is audited (`access.requested`, `access.approved`, `access.rejected`, `user.created`).
- Details decided in Q37 (human, 2026-11-28):
  - **Notification:** in-app only: a pending count badge on the admin navigation, plus the audit event. Email and SNMP notifications are backlog items for later.
  - **Default role:** the approve dialog pre-selects the default `user` role; the admin can change it.
  - **Expiry:** pending requests expire after **30 days** (`access.expired` audit event).
  - **Rate limit:** at most **one open request per (provider, username)**. After a rejection the user can request again after **7 days**.

### B5 Auth simulation in the dev stack

- An opt-in compose profile (`docker compose --profile auth-sim up`) adds the simulated directory and IdP, seeded with test users and groups, so the default stack stays light.
- The E2E suite gets checks for LDAP web login, LDAP SSH password login, OIDC web login, the access-request flow, and the rejection cases (wrong password, disabled account, unknown user, expired token).
- Unit tests use in-process fakes (a fake LDAP server over `net.Pipe` or a loopback socket, a fake OIDC issuer with `httptest`).
- Because only one external provider is configured at a time (B1), the E2E suite runs the auth checks twice: once with an LDAP config and once with an OIDC config.
- **Simulator decided (Q36, human, 2026-11-28): Samba AD DC + Keycloak** behind the `auth-sim` profile, with in-process fakes for fast unit tests. Keycloak may federate the Samba directory so the same test users exist for OIDC; settled in the implementation work item. Options that were considered:

| Option | Pros | Cons |
|--------|------|------|
| Keycloak + OpenLDAP | One IdP covers OIDC and SAML (and can federate LDAP); standard LDAP schema | OpenLDAP (`slapd`, `cn=config`) is fiddly to seed, and well-maintained images are scarce; not AD-like |
| Keycloak + glauth or lldap | Lightweight LDAP, seeded from a file, starts in seconds | No AD schema (`sAMAccountName`, `userAccountControl`, nested groups with the matching-rule OID), so AD-specific bugs stay hidden |
| Dex + glauth | Smallest footprint and fastest start | No SAML; Dex is a broker (static users) and doesn't behave like PingFederate or Entra |
| Samba AD DC + Keycloak | Closest to production AD: UPN / `sAMAccountName`, `memberOf`, nested groups, disabled accounts, LDAPS | Heaviest: Samba provisioning is slower and more fragile in containers; Keycloak needs about 0.5–1 GB RAM and 20–40 s to start |

### B6 SAML research (no implementation)

- Short written evaluation, inside the B work item: what SAML adds over OIDC for PingFederate and Entra (both support OIDC), the XML signature risks (signature wrapping, canonicalization) and the dependency cost (`crewjam/saml`, `russellhaering/goxmldsig`) against Arch §10.2.
- Outcome: a recommendation to implement SAML later, or to drop it.

### B7 Provisioning: auto-provisioning, access-request switch, SCIM

Added in v0.6 (work item 05; Q45, Q46). Details: [Arch §3.2](../03-architecture.md#32-provisioning-stage-b7b9-work-item-05).

- **Auto-provisioning** (`auth.auto_provision` setting): `off` / `all` / ordered `rules`, first match wins, each rule with its roles. LDAP: group DN (nested), LDAP filter, OU/subtree. OIDC: claim + values, e-mail domain. Applied at account creation only.
- **Access-request switch** (`auth.access_requests`): off → *You don't have access to Airlock. Ask an administrator.*
- **SCIM 2.0** service provider at `/scim/v2` (web gateway relays, Core checks the bearer token from a file): Users and Groups, *group → roles* mapping (`scim.group_roles`), deactivation ends web logins and running sessions, DELETE is a soft delete.

### B8 Directory sync

- The reconciler checks every LDAP account against the directory (`auth.ldap_sync.interval`, default 15 min): missing or AD-disabled → disabled and sessions ended; re-enabled when active again (only if the sync disabled it). Guard: max(5, 10 %) disables per run. Closes the "disabled in AD, SSH key still works" gap (Q47).

### B9 Username mapping and RP-initiated logout

- `username_mapping.strip_domains` maps UPN-style names (`carol@corp.example` → `carol`) for LDAP, OIDC and SCIM; authenticated people with unusable names get a clear message.
- `auth.oidc.idp_logout`: *Sign out* also ends the IdP session (OpenID Connect RP-Initiated Logout).

## Out of scope

- SAML implementation (B6 is research only; dropped for good, Q48).
- MFA in Airlock itself (Q3). With OIDC, MFA is the IdP's business; the doc notes that for web logins.
- SSH device-code flow (Q2b) and short-lived SSH certificates (Q2c).
- Re-syncing roles from IdP/LDAP groups on every sign-in (backlog). Since B7, groups decide roles **at account creation** (auto-provisioning rules) and **continuously for SCIM accounts** (group → roles mapping).
- Importing SSH keys from LDAP (`sshPublicKey`) or the IdP (Arch §3.1, not in v1).
- The large-scale users UI (stage F). B adds only the minimum admin UI: pending requests list, approve/reject, pre-create, and a provider column.

## Dependencies

- None on other stages. F builds on B's access requests and provider column.
- Dependency policy: LDAP uses a vendored `github.com/go-ldap/ldap/v3` (Q35, decided) with its transitive dependencies (`github.com/go-asn1-ber/asn1-ber`, `github.com/Azure/go-ntlmssp`, `github.com/google/uuid`), each justified in Arch §10.2 when vendored. OIDC is feasible with the standard library (`net/http`, `crypto/rsa`, `crypto/ecdsa`, `encoding/json`), so no OIDC library is planned.

## Mockups / research needed

- **Web mockups:** `mockups/web/auth/` (work item `02-auth-mockups`, 2 variants per round): login in LDAP mode and OIDC mode with error states, request access and its confirmation/pending/rejected pages, the OIDC fresh-login step-up before adding an SSH key, admin access requests (badge, approve dialog, reject, pre-create) and the provider column in Users. Reuse the approved style in `mockups/web/user-main/APPROVED.md`.
- **SSH:** the message text for "authenticated but no access" and for LDAP password failures (written in the round README; no TUI mockup round needed).
- Research: SAML (B6).

## Open questions

| # | Question |
|---|----------|
| Q2 | SSH with SSO: (d) LDAP password over SSH comes into scope in B; (b) and (c) stay later. |
| Q3 | MFA: for OIDC logins it is delegated to the IdP; SSH stays keys or LDAP password. |

## Decisions

Decided by the human on 2026-11-28 and moved to the *Decided* table in [04-open-questions.md](../04-open-questions.md).

| # | Decision |
|---|----------|
| Q35 | Vendor `github.com/go-ldap/ldap/v3` (and its transitive dependencies) instead of writing our own LDAP client. |
| Q36 | Samba AD DC + Keycloak behind the opt-in `auth-sim` compose profile; in-process fakes for unit tests. |
| Q37 | In-app notification only (admin nav badge + audit); email/SNMP later. Approval pre-selects the default `user` role. Pending requests expire after 30 days. One open request per (provider, username); re-request 7 days after a rejection. |
| Q38 | UIDs always come from Airlock's `user_uid_seq`. Using directory `uidNumber`/`gidNumber` is a possible later opt-in (backlog). |
| Q39 | Usernames are globally unique; each account belongs to exactly one provider; other providers can neither log in as it nor claim its name (rejected and audited), so static break-glass accounts can't be shadowed. **Only one external provider (LDAP or OIDC) is configured at a time**, next to `static`; no linking between providers. |

## Acceptance criteria

- With `--profile auth-sim` and an LDAP config: a directory user logs in to the web and over SSH with their directory password. With an OIDC config: an OIDC user logs in to the web and adds an SSH key, then logs in over SSH with that key.
- A config with both `ldap` and `oidc` is rejected at startup with a clear error.
- A static account can't be logged into through the external provider, even with the same username.
- A disabled directory account, a wrong password and an unknown user are rejected and audited.
- An authenticated user with no account can request access; an admin approves it with roles; the user then logs in and starts a session.
- The static break-glass admin still logs in when LDAP and the IdP are down.
- No new credential reaches the gateways: bind passwords and client secrets are read by the Core only.
- `make test` and `make e2e` (including the new auth checks) pass. Any new dependency is justified in Arch §10.2.
- (B7–B9) With auto-provisioning rules, a matching directory/IdP user gets an account with the rule's roles at first sign-in; with requests off, others get the no-access text. A SCIM client creates, deactivates (sessions end, SSH keys stop) and soft-deletes accounts and maps groups to roles; static names can't be claimed. The directory sync disables an AD-disabled user's account and re-enables it later. All covered by E2E.

## Work items

1. **`work/02-auth-mockups`** (done 2026-11-28): web mockup rounds in `mockups/web/auth/`, approved round 02.
2. **`work/03-auth-ldap-requests`** (done 2026-11-28): provider set + LDAP provider + access requests (Core, both gateways) + `auth-sim` profile with the Samba AD DC + LDAP-mode E2E.
3. **`work/04-auth-oidc`** (done 2026-11-28): OIDC provider + step-up for key adds + Keycloak in `auth-sim` + OIDC E2E.
4. SAML research note: [work/04-auth-oidc/SAML-RESEARCH.md](../../work/04-auth-oidc/SAML-RESEARCH.md) (part of item 3). Recommendation accepted by the human: don't implement; use an OIDC broker for SAML-only IdPs (Q48).
5. **`work/05-auth-provisioning`** (in progress): B7–B9 (auto-provisioning, access-request switch, SCIM, directory sync, username mapping, RP-initiated logout) + E2E in LDAP and OIDC mode.
