# Stage B — Auth providers (the short version)

> Status: **Draft v0.1** · Human edition · 🎯 Next up (v2) · Full version: [B-auth-providers.md](B-auth-providers.md)

## What you get
- **LDAP (AD first)** for web *and* SSH. Your AD password works in `ssh`, finally.
- **OIDC** for the web: PingFederate, Entra ID, Keycloak.
- **Request access** page for people who exist in AD but not in Airlock. Admins approve (and pick roles) or reject.
- Admins can still **pre-create** users.
- **SAML:** research only. PingFederate and Entra both speak OIDC, and XML signatures are a known footgun.

```mermaid
sequenceDiagram
  actor U as User
  participant W as Web gateway
  participant C as Core
  participant I as LDAP / IdP
  U->>W: log in (password or "Sign in with …")
  W->>C: check credentials / OIDC callback
  C->>I: bind + search / token exchange
  I-->>C: ok + attributes
  alt has an Airlock account
    C-->>W: web session
  else no account yet
    C-->>W: "Request access" page
    Note over C: admin approves → user created
  end
```

## SSH for directory and SSO users
- LDAP users: **password or keys**.
- OIDC users: **keys only**, added in the web after logging in (same as v1).
- Device code and SSH certificates: still later (Q2).

## Testing without a real AD
An opt-in `auth-sim` compose profile with a fake directory + IdP. Options:

| Option | 👍 | 👎 |
|--------|----|----|
| Keycloak + OpenLDAP | OIDC + SAML in one | OpenLDAP config pain, not AD-like |
| Keycloak + glauth/lldap | Light, quick | Hides AD quirks |
| Dex + glauth | Tiny | No SAML, not Ping-like |
| **Samba AD DC + Keycloak** | **Behaves like real AD** | Heavy, slower to start |

Suggestion: **Samba AD DC + Keycloak**, opt-in only, so your laptop fan only spins when you ask it to.

## Not in B
- SAML implementation, MFA inside Airlock, automatic group → role mapping, importing SSH keys from AD.
- The big users UI (that's F).

## Things you need to decide / look at
- **Q35:** LDAP: write our own small client, or vendor `go-ldap`? (Evaluated during B.)
- **Q36:** which simulator (table above).
- **Q37:** access requests: who gets notified, default role, do stale requests expire?
- **Q38:** UIDs: use AD `uidNumber` when there is one, or always Airlock's own?
- **Q39:** what if a static `admin` and an AD `admin` both exist? And how do we keep break-glass safe?
