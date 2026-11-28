# Stage B — Auth providers (the short version)

> Status: **Draft v0.6** · Human edition · 🚧 **In progress again (v2): provisioning** · Full version: [B-auth-providers.md](B-auth-providers.md)

## What you get
- **LDAP (AD first)** for web *and* SSH. Your AD password works in `ssh`, finally.
- **OIDC** for the web: PingFederate, Entra ID, Keycloak.
- ⚠️ **One external provider at a time:** `static` (break-glass) + **either** LDAP **or** OIDC. Both at once = config error. No account linking.
- **Request access** page for people who exist in AD/IdP but not in Airlock. Admins approve (and pick roles) or reject.
- Admins can still **pre-create** users.
- **Provisioning (B7–B9, work item 05, because you remembered):** auto-provisioning (all, or rules with roles), a switch to turn access requests off, **SCIM** (users + groups → roles, leavers lose access at once), an **LDAP directory sync** for leavers, UPN username mapping, and sign-out at the IdP.
- **SAML:** research only. PingFederate and Entra both speak OIDC, and XML signatures are a known footgun. Verdict: **don't build it** (decided, Q48); a SAML-only IdP goes through an OIDC broker ([note](../../work/04-auth-oidc/SAML-RESEARCH.md)).

```mermaid
sequenceDiagram
  actor U as User
  participant W as Web gateway
  participant C as Core
  participant I as LDAP or IdP
  U->>W: log in (password or "Sign in with …")
  W->>C: check credentials / OIDC callback
  C->>I: bind + search / token exchange
  I-->>C: ok + attributes
  alt has an Airlock account (same provider)
    C-->>W: web session
  else no account yet
    C-->>W: "Request access" page
    Note over C: admin approves → user created
  end
```

## SSH for directory and SSO users
- LDAP deployments: **password or keys**.
- OIDC deployments: **keys only**, added in the web after logging in (same as v1).
- Device code and SSH certificates: still later (Q2).

## Decided (2026-11-28, by you, in one form — very efficient)
- **Q35:** vendor `go-ldap/ldap/v3`. Nobody wants to hand-roll BER.
- **Q36:** **Samba AD DC + Keycloak** behind `docker compose --profile auth-sim`. Your laptop fan only spins when you ask it to.
- **Q37:** access requests: in-app badge + audit only (email/SNMP later), default role `user`, expire after 30 days, one open request per person, retry 7 days after a rejection.
- **Q38:** UIDs always from Airlock's own sequence.
- **Q39:** usernames are globally unique, one provider per account. An AD `admin` can never become the static `admin`.

## Work items
1. 🎨 `work/02-auth-mockups`: web mockups. ✅ **Approved** ([APPROVED.md](../../mockups/web/auth/APPROVED.md)): variant A, on a strict word diet.
2. `work/03-auth-ldap-requests`: LDAP + access requests + `auth-sim` (Samba AD) + E2E. ✅ **Done** ([summary](../../work/03-auth-ldap-requests/SUMMARY.md)).
3. `work/04-auth-oidc`: OIDC + step-up for key adds + Keycloak + SAML note. ✅ **Done** ([summary](../../work/04-auth-oidc/SUMMARY.md)).

## Not in B
- SAML implementation, MFA inside Airlock, automatic group → role mapping, importing SSH keys from AD, migrating users between providers.
- The big users UI (that's F).

## Things you need to decide / look at
- Confirm the SAML verdict (drop it; broker if ever needed).
- Disabling someone in AD doesn't stop their SSH **key** logins (by design, Q27); see [03's summary](../../work/03-auth-ldap-requests/SUMMARY.md).
