# 05-auth-provisioning — the short version

> For the human. Details: [HANDOVER.md](HANDOVER.md) · Tests: [TEST-REPORT.md](TEST-REPORT.md)

## What happened
- You remembered SCIM *after* we shipped auth. Classic. Stage B is open again (B7–B9), and here's what it gained:
- **Auto-provisioning:** *Off* / *Everyone the IdP/AD accepts* / *By rules*. Rules are checked in order, the first match wins, and each rule gives its own roles.
  - LDAP rule types: group (nested groups work), filter, OU.
  - OIDC rule types: any token claim (`groups`, Entra `roles`, `realm_access.roles`, …) or e-mail domain.
- **Access requests can be switched off.** People who don't match then read *You don't have access to Airlock. Ask an administrator.*
- **SCIM 2.0** at `/scim/v2`, written with the standard library and no new dependencies:
  - Users and groups, plus a **group → roles** mapping.
  - Leavers lose web logins, running sessions *and* SSH keys immediately.
  - DELETE keeps the home until an admin deletes the account.
- **Directory sync** (LDAP): every 15 minutes, people disabled or removed in AD get disabled in Airlock too. A guard refuses runs that would disable more than max(5, 10 %) of the accounts, in case someone typos `base_dn`.
- **UPN mapping** (`carol@corp.example` → `carol`), and honest messages for directory names Airlock can't use.
- **Sign-out also signs you out at the IdP** (`idp_logout`).
- **SAML:** officially dropped (Q48).

## What it looks like
```mermaid
flowchart TD
  OK[valid AD / IdP person, no account] --> AP{auto-provisioning}
  AP -->|rule matches| ACC[account + rule roles → signed in]
  AP -->|no| RQ{access requests on?}
  RQ -->|yes| REQ[Request access page]
  RQ -->|no| NO[Ask an administrator]
  SCIM[IdP SCIM connector] -->|joiners, movers, leavers| ACC2[Airlock accounts]
  SYNC[directory sync, 15 min] -->|AD leavers| ACC2
```

## Testing
- Default 12/12, LDAP 27/27, OIDC 34/34 (twice), plus 86 SCIM security probes.
- ⚠️ **T1 found a real security bug** (older than this item, from 03): Go's Unicode lower-casing let the AD user `e2e.kİx` (Turkish dotted İ) sign into the account `e2e.kix`. **Fixed**: only A–Z are folded now. Names with characters like that now get *can't be used in Airlock* instead of slipping into someone else's account.
- Also fixed:
  - Audit entries are bounded to 256 characters.
  - SCIM rejects garbage `active` values.
  - `root`, `nobody` and friends can no longer be Airlock usernames.
- Re-check run T2: ✅ **pass** (LDAP 28/28, OIDC 34/34, every fix verified).
- The first Tester got stuck on an approval prompt for the browser that you never saw, and a second one finished the job. So there are **no UI screenshots yet**.

## Things you need to decide / look at
- **Look at the new panel yourself:** *Admin › Login & keys › Provisioning* (`make up-ldap` or `make up-oidc`). The plan promised you screenshots and the robots couldn't open a browser.
- **Backlog (your call when):**
  - Web login brute-force throttling.
  - Ending sessions when an *admin* disables someone.
  - Re-syncing roles from LDAP/OIDC groups on every sign-in. Today rules apply once; SCIM accounts follow their groups all the time.

## What's next
- Stage B is ✅ again. Next up: F (users UI at scale) gets a lot more interesting, now that accounts can arrive by the hundred.
