# 02-auth-mockups — the short version

> For the human. Full details: [HANDOVER.md](HANDOVER.md).

## What happened
- **Stage B is officially v2** and in progress. 🎉 Roadmap, stage file, open questions and architecture all say so now.
- Your answers went into the docs as decisions: `go-ldap`, Samba AD + Keycloak, 30-day request expiry, Airlock UIDs, unique usernames.
- ⚠️ **One external provider at a time:** `static` + **LDAP or OIDC**, never both. The login page now has exactly two "modes".
- Round 01 of the auth mockups is ready: **2 variants**, 21–22 states each, every state in LDAP mode and OIDC mode.
- No Go code was touched. Mockups first, as the house rules demand (and as you demanded, twice).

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

## The two contenders
- **A · Classic card:** today's login, but smarter. Break-glass folded away in OIDC mode. Admins get their own *Access requests* page with dialogs. Step-up via popup.
- **B · Split screen + inbox:** SSH cheat sheet on the left, AD/Local tabs, a progress stepper for requesters, request cards on *Users & roles* with one-click "Approve as user", an AD lookup when adding users. Step-up via full redirect with a countdown.

Open: `mockups/web/auth/round-01/index.html` (hover the yellow pill to switch states and modes).

## Things you need to decide / look at
- **Which variant** (or which bits of each), in chat or in [FEEDBACK.md](../../mockups/web/auth/round-01/FEEDBACK.md).
- The 5 questions in the [round README](../../mockups/web/auth/round-01/README.md): disabled AD accounts, rejection notes, break-glass visibility, step-up lifetime, adding OIDC users in advance.
- The SSH message texts (same README). They're short, which is more than can be said for this summary.
- Reminder: your local edit to `config/airlock.jsonc` (`docker.io/` in `registry.allow`) is still uncommitted. I left it alone.

## What's next
- Round 02 or approval → `APPROVED.md` → UX doc update.
- Then the real work: LDAP + access requests + `auth-sim`, then OIDC + step-up + the SAML note.
