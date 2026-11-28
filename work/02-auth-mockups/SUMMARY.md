# 02-auth-mockups — the short version

> For the human. Full details: [HANDOVER.md](HANDOVER.md).

## What happened
- **Stage B is officially v2** and in progress. Roadmap, stage file, open questions and architecture all say so.
- Your answers went into the docs as decisions: `go-ldap`, Samba AD + Keycloak, 30-day request expiry, Airlock UIDs, unique usernames.
- ⚠️ **One external provider at a time:** local accounts + **LDAP or OIDC**, never both.
- Round 01: you picked **variant A (Classic card)**. Variant B's split screen has been escorted out of the building.
- Round 02: A again, but on a word diet. No "break-glass", no SSH hints on the login page, error messages are one line, admin pages lost their lecture paragraphs.
- Still no Go code. Mockups first, as agreed.

## The flow being designed
```mermaid
flowchart LR
  L[Login<br/>AD password or SSO] -->|has account| H[Home]
  L -->|no account| R[Request access]
  R --> Q{Admin}
  Q -->|approve + roles| H
  Q -->|reject + note| X[Rejected<br/>retry after 7 days]
  Q -->|30 days of silence| E[Expired]
```

Open: `mockups/web/auth/round-02/index.html` (hover the yellow pill to switch states and LDAP/OIDC mode).

## Things you need to decide / look at
- **Approve round 02, or list more tweaks.**
- The 5 open questions in the [round 02 README](../../mockups/web/auth/round-02/README.md) now have **defaults**. Approve without comment and they go in as they are (disabled AD account → generic error, rejection note kept, local account folded in OIDC mode, 5-minute step-up, OIDC users added by exact username).
- Reminder: your local edit to `config/airlock.jsonc` is still uncommitted. Still not touching it.

## What's next
- Approval → `APPROVED.md` → UX doc update.
- Then the real work: LDAP + access requests + `auth-sim`, then OIDC + step-up + the SAML note.
