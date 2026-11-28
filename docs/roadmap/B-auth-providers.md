# Stage B — Auth providers

> Status: **Draft v0.1** · Stage status: **planned, next (v2)** · Index: [README.md](README.md)

## Goal

Let users log in with their corporate identity: **LDAP (Active Directory first, generic LDAP supported) for web and SSH**, and **OIDC for web** (PingFederate, Microsoft Entra ID, Keycloak). Unknown users can **request access**, and admins approve or reject requests. SAML is researched, not implemented.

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

### B1 Provider chain

- Several providers configured at once, in order. Example: `static` (break-glass admin) then `ldap`, with `oidc` for the web.
- Every user record keeps its `provider`. A login is only checked against the user's own provider once the user exists; before that, the chain decides who owns the username (see Q39).
- The provider list is **config-file only** (bootstrap-like, like `runtime` and `storage`), because it contains secrets (bind password file, client secret file). The admin UI shows it read-only.

### B2 LDAP provider (web + SSH)

- Password authentication by **search, then bind**: a service account binds and searches for the user (configurable base DN and filter, AD default `(&(objectClass=user)(sAMAccountName={user}))`), then the Core binds as the found DN with the given password.
- Transport: **LDAPS** or **StartTLS** only; plain LDAP is rejected unless an explicit `insecure` flag is set (dev only). A custom CA bundle file can be configured.
- AD specifics: `sAMAccountName` and/or `userPrincipalName` as the login name, disabled accounts (`userAccountControl` bit 2) rejected, nested groups through `LDAP_MATCHING_RULE_IN_CHAIN` (`1.2.840.113556.1.4.1941`) when groups are read.
- Attributes mapped into the Airlock user: username, display name, email, and optionally `uidNumber`/`gidNumber` (Q38).
- **SSH:** password login over SSH is checked against LDAP when the user's provider is `ldap` (Q2d). Public key login keeps working through the Core's key store (Q27), whichever provider the user comes from.
- Failed binds are audited like static password failures (and get the same 500 ms delay in the SSH gateway).

### B3 OIDC provider (web only)

- Authorization code flow with **PKCE** and `state`/`nonce`, against PingFederate, Entra ID and Keycloak. Discovery from `/.well-known/openid-configuration`; JWKS cached and refreshed on unknown `kid`.
- ID token verification: signature (RS256, ES256 at minimum), `iss`, `aud`, `exp`, `iat`, `nonce`. Username taken from a configurable claim (`preferred_username`, `upn`, `email`, …).
- The web gateway handles the redirect endpoints (`/login/oidc/start`, `/login/oidc/callback`); the Core does the token exchange and verification, because the client secret is a Core-only credential (trust boundary, Arch §1). Exact split is decided in the work item.
- The login page shows a "Sign in with <name>" button per configured OIDC provider, and the username/password form when a password provider exists.
- The fresh-login step-up for adding SSH keys (Q27) must work for OIDC users: re-run the redirect with `prompt=login` / `max_age=0`, or an equivalent. To be designed.
- SSH for OIDC users: self-service keys only (Q2a). They add keys in the web after an OIDC login.

### B4 Access requests

- A user who authenticates successfully with an external provider but has **no Airlock account** sees a **"Request access"** page (web) or a clear message (SSH: "no access yet, request it in the web UI at …").
- The request records username, display name, email, provider, time and an optional reason from the user.
- Admins see pending requests in the admin UI and **approve** (choosing roles) or **reject**. Approval creates the user; the next login works.
- Admins can also **pre-create** users for an external provider (username + roles, no password), so those users can log in at once.
- Everything is audited (`access.requested`, `access.approved`, `access.rejected`, `user.created`).
- Details (notification, default role, expiry of stale requests, rate limit) are Q37.

### B5 Auth simulation in the dev stack

- An opt-in compose profile (`docker compose --profile auth-sim up`) adds the simulated directory and IdP, seeded with test users and groups, so the default stack stays light.
- The E2E suite gets checks for LDAP web login, LDAP SSH password login, OIDC web login, the access-request flow, and the rejection cases (wrong password, disabled account, unknown user, expired token).
- Unit tests use in-process fakes (a fake LDAP server over `net.Pipe` or a loopback socket, a fake OIDC issuer with `httptest`).
- The choice of simulator is Q36. Options considered:

| Option | Pros | Cons |
|--------|------|------|
| Keycloak + OpenLDAP | One IdP covers OIDC and SAML (and can federate LDAP); standard LDAP schema | OpenLDAP (`slapd`, `cn=config`) is fiddly to seed, and well-maintained images are scarce; not AD-like |
| Keycloak + glauth or lldap | Lightweight LDAP, seeded from a file, starts in seconds | No AD schema (`sAMAccountName`, `userAccountControl`, nested groups with the matching-rule OID), so AD-specific bugs stay hidden |
| Dex + glauth | Smallest footprint and fastest start | No SAML; Dex is a broker (static users) and doesn't behave like PingFederate or Entra |
| Samba AD DC + Keycloak | Closest to production AD: UPN / `sAMAccountName`, `memberOf`, nested groups, disabled accounts, LDAPS | Heaviest: Samba provisioning is slower and more fragile in containers; Keycloak needs about 0.5–1 GB RAM and 20–40 s to start |

Suggestion recorded for the human: Samba AD DC + Keycloak behind the `auth-sim` profile, with in-process fakes for fast unit tests.

### B6 SAML research (no implementation)

- Short written evaluation, inside the B work item: what SAML adds over OIDC for PingFederate and Entra (both support OIDC), the XML signature risks (signature wrapping, canonicalization) and the dependency cost (`crewjam/saml`, `russellhaering/goxmldsig`) against Arch §10.2.
- Outcome: a recommendation to implement SAML later, or to drop it.

## Out of scope

- SAML implementation (B6 is research only).
- MFA in Airlock itself (Q3). With OIDC, MFA is the IdP's business; the doc notes that for web logins.
- SSH device-code flow (Q2b) and short-lived SSH certificates (Q2c).
- Mapping IdP/LDAP groups to Airlock roles automatically (stays in the backlog; access requests are the chosen route). Reading groups is allowed if it helps Q39 or later work.
- Importing SSH keys from LDAP (`sshPublicKey`) or the IdP (Arch §3.1, not in v1).
- The large-scale users UI (stage F). B adds only the minimum admin UI: pending requests list, approve/reject, pre-create, and a provider column.

## Dependencies

- None on other stages. F builds on B's access requests and provider column.
- Dependency policy: LDAP needs either our own minimal client (BER encoding, bind, search, StartTLS) or a vendored `github.com/go-ldap/ldap/v3` (+ `github.com/go-asn1-ber/asn1-ber`). OIDC is feasible with the standard library (`net/http`, `crypto/rsa`, `crypto/ecdsa`, `encoding/json`), so no OIDC library is planned.

## Mockups / research needed

- **Web mockups (small round):** login page with SSO buttons, the "Request access" page and its confirmation, the admin "Access requests" list. Reuse the approved style in `mockups/web/user-main/APPROVED.md`.
- **SSH:** the message text for "authenticated but no access" and for LDAP password failures (no TUI mockup round needed).
- Research: LDAP client choice (Q35), simulator choice (Q36), SAML (B6).

## Open questions

| # | Question |
|---|----------|
| Q2 | SSH with SSO: (d) LDAP password over SSH comes into scope in B; (b) and (c) stay later. |
| Q3 | MFA: for OIDC logins it is delegated to the IdP; SSH stays keys or LDAP password. |
| Q35 | LDAP client: our own minimal client or vendored `go-ldap/ldap/v3`? |
| Q36 | Which auth simulator for the dev stack (table in B5)? |
| Q37 | Access requests: who is notified and how, the default role offered on approval, expiry of stale requests, rate limiting. |
| Q38 | UID/GID for directory users: AD/LDAP `uidNumber`/`gidNumber` when present, or always Airlock's `user_uid_seq`? Matters for home ownership and files shared with other systems. |
| Q39 | Username collisions and linking across providers (a static `admin` and an AD `admin`; the same person via LDAP and OIDC); how the local break-glass admin is protected. |

## Acceptance criteria

- With `--profile auth-sim`: a directory user logs in to the web and over SSH with their directory password; an OIDC user logs in to the web and adds an SSH key, then logs in over SSH with that key.
- A disabled directory account, a wrong password and an unknown user are rejected and audited.
- An authenticated user with no account can request access; an admin approves it with roles; the user then logs in and starts a session.
- The static break-glass admin still logs in when LDAP and the IdP are down.
- No new credential reaches the gateways: bind passwords and client secrets are read by the Core only.
- `make test` and `make e2e` (including the new auth checks) pass. Any new dependency is justified in Arch §10.2.

## Candidate work items

1. Web mockup round: login with SSO, request access, admin access requests.
2. Provider chain + LDAP provider + access requests (Core, both gateways) + simulator profile + E2E.
3. OIDC provider + step-up for key adds + E2E.
4. SAML research note (can be part of item 3).
