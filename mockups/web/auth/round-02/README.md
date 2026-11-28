# auth — round 02

**Surface:** web (+ SSH message texts) · **Designer:** Web Designer role (main agent) · **Date:** 2026-11-28 · **Work item:** [work/02-auth-mockups](../../../../work/02-auth-mockups/)

## Brief

Same brief as [round 01](../round-01/README.md). The human picked **variant A (Classic card)** and asked for one more round to adjust it. One file: [auth.html](auth.html), with every state in LDAP mode and OIDC mode (`#state` or `#state@oidc`).

## Changes since round 01

| Feedback (round 01) | Change in round 02 |
|---|---|
| Variant A chosen | Variant B dropped. `auth.html` starts from `round-01/variant-a.html`. |
| Don't call local accounts "break-glass" | The OIDC-mode disclosure says **Local account**. The users table says **Local** instead of `static` and drops the *break-glass* note. Login & keys says **Local accounts**. |
| No SSH key information on the login screen | Removed both login footers (the `ssh …` hint in LDAP mode and "SSH uses keys…" in OIDC mode). The request-sent page no longer mentions SSH either. |
| Too much text | Cut everywhere, see below. |

What was cut:

- **Login:** the provider chip, the username hint, and the "sent to Entra ID and back / MFA" line are gone. Errors are one line each: *Wrong username or password.* · *This account is disabled.* · *Can't reach Active Directory. Try again later.* · *Sign-in with Entra ID failed. Try again.* · *This Entra ID account can't sign in to Airlock.* No sub-texts or ref codes; the details go to the audit log.
- **Request access:** the heading is *You don't have access to Airlock yet*, with no sub-line. The identity box no longer has a "signed in with" row. *Reason (optional)*. No character counter and no footer. Sent: *Request sent — You can sign in once an admin approves it.* Pending: *Waiting for an admin — Requested 26 Nov.* Rejected: *Your request was rejected — You can request again from 6 Dec.* plus the admin's note. Expired: one line above the form.
- **Step-up:** *Sign in again to add an SSH key.* / *Enter your password to add an SSH key.* The popup state shows only *Waiting for Entra ID…*. After confirming, the key field just appears (no banner).
- **Admin:** no lead paragraphs on Access requests or Users & roles. The empty state shows *No pending requests* and *＋ Add user*. The approve dialog has identity, roles and Cancel/Approve (no hints). The reject dialog has *Note to Carol (optional)* and Cancel/Reject. *Add user* has the hint *Must match the AD username.* only. Login & keys says *Set in the config file.*

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| auth.html | Variant A from round 01 with the feedback applied | — (refinement round) |

## SSH message texts (trimmed in the same spirit)

Shown with `ssh.BannerError` before *Permission denied*:

| Case | Text |
|------|------|
| Wrong password / unknown user | nothing extra (no account enumeration) |
| Password OK, no Airlock account | `Airlock: you don't have access yet. Request it at https://airlock.example.com/` |
| Request pending | `Airlock: your access request is waiting for an admin.` |
| Request rejected | `Airlock: your access request was rejected.` |
| Account disabled | `Airlock: this account is disabled.` |
| Directory unreachable | `Airlock: can't reach Active Directory. Try again later.` |
| OIDC mode, password tried | `Airlock: use an SSH key. Add one at https://airlock.example.com/` |

## Open questions (carried from round 01, unanswered)

Proposed defaults in **bold**. If you approve without comment, these go into `APPROVED.md` as they are.

1. Disabled **AD** account: AD refuses the bind whatever the password, so **show *Wrong username or password.*** and record the reason in the audit log. *This account is disabled.* only appears when an Airlock admin disabled the account.
2. Rejection note to the user: **keep (optional)**.
3. Local account in OIDC mode: **folded under "Local account"** (as shown).
4. Step-up lifetime: **5 minutes**.
5. Adding OIDC users in advance: **type the exact username** (Entra ID can't be searched).

## How to view

```bash
xdg-open mockups/web/auth/round-02/index.html
```

Screenshots (headless Chromium, 1440×900, plus 1024×768 for `login`, `login-oidc`, `request` and `admin-requests`) are in [screenshots/](screenshots/) as `auth-<state>[-oidc][-1024].png`. No JavaScript errors.
