# 02-auth-mockups — the short version

> For the human. Full details: [HANDOVER.md](HANDOVER.md).

## What happened
- **Stage B is officially v2** and in progress. Roadmap, stage file, open questions and architecture all say so.
- Your answers went into the docs as decisions: `go-ldap`, Samba AD + Keycloak, 30-day request expiry, Airlock UIDs, unique usernames.
- ⚠️ **One external provider at a time:** local accounts + **LDAP or OIDC**, never both.
- Round 01: you picked **variant A (Classic card)**. Variant B's split screen has been escorted out of the building.
- Round 02: A again, but on a word diet. **Approved** ✅ ([APPROVED.md](../../mockups/web/auth/APPROVED.md)). No "break-glass", no SSH hints on the login page, error messages are one line, admin pages lost their lecture paragraphs.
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

- UX doc is now v0.7 (login, request access, step-up, admin pages). Your silence on the 5 questions became **Q44**. Silence is consent; that's how it works here.

## Things you need to decide / look at
- Nothing for this item: it's done. 🎉
- Give an implementer agent [`work/03-auth-ldap-requests/PROMPT.md`](../03-auth-ldap-requests/PROMPT.md).
- Reminder: your local edit to `config/airlock.jsonc` is still uncommitted. The implementer will edit that file too, so commit or stash it first.

## What's next
- `03-auth-ldap-requests`: LDAP + access requests + Samba AD/Keycloak `auth-sim` + E2E.
- `04-auth-oidc`: OIDC + step-up + the SAML note.
