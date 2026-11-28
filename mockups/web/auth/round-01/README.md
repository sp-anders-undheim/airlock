# auth — round 01

**Surface:** web (+ SSH message texts) · **Designer:** Web Designer role (main agent) · **Date:** 2026-11-28 · **Work item:** [work/02-auth-mockups](../../../../work/02-auth-mockups/)

## Brief

Roadmap stage **B (v2)** adds LDAP and OIDC sign-in, access requests and a little admin UI. Sources: [docs/roadmap/B-auth-providers.md](../../../../docs/roadmap/B-auth-providers.md) v0.2, [docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §2.1, §2.8 (fresh-login modal before adding a key), §3.1, §5; style from [user-main/APPROVED.md](../../user-main/APPROVED.md).

The human's decisions from 2026-11-28 shape this round:

- **Static + one external provider** (Q39). A deployment runs either in **LDAP mode** (static + Active Directory) or in **OIDC mode** (static + Entra ID). There is never more than one SSO button. Every state in both variants can be shown in both modes (`#state` or `#state@oidc`).
- Usernames are globally unique, one provider per account, no linking (Q39). That's why there's a *name conflict* error state.
- Access requests (Q37): in-app badge + audit, default role `user` pre-selected, expire after 30 days, one open request per person, retry 7 days after a rejection.
- UIDs from Airlock's own sequence (Q38), so there's no UID field anywhere.

Screens and states (both variants):

| Area | States |
|------|--------|
| Login | LDAP mode, OIDC mode, wrong password, Airlock account disabled, provider unreachable, OIDC callback error (expired / other tab), username owned by another provider |
| Request access | form, sent, still pending (next login), rejected (with admin note, retry date), expired (request again) |
| SSH key step-up (UX §2.8 "log in again") | LDAP: password modal · OIDC: A = popup, B = full redirect · confirmed: paste the key within 5 minutes |
| Admin | pending requests + nav badge, approve (roles, `user` pre-selected), reject (optional note), nobody waiting, Users with a provider column, add an external user in advance, read-only provider settings |

## Changes since previous round

First round.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| A · Classic card | Centred card like today's login. **One form** for AD and local accounts (the Core decides by account). In OIDC mode the break-glass form is **folded** under *Local account (break-glass)*. Access requests get their **own admin page** with a nav badge, tabs (Pending / Rejected / Expired / Approved) and approve/reject **dialogs**. Step-up opens a **popup** for the IdP, so the page and its state stay put. | Smallest change from v1 and the lowest learning curve. But one form hides *which* account you're using, and popups can be blocked (a "continue in this tab" fallback is shown). |
| B · Split screen + inbox | Split login: left half has the SSH cheat sheet for the current mode and the MOTD, right half the form. LDAP mode has **Corporate (AD) / Local tabs**; OIDC mode shows **SSO and the local form together**. Request access is a **4-step stepper** (Signed in → Request → Admin review → Access). Requests are an **inbox of cards on Users & roles** with role chips and **one-click "Approve as user"**, rejection inline. *Add user* is a **drawer with an AD lookup**. Step-up is a **full redirect** with a 5-minute countdown when you come back. | More explicit and more informative (users see where they are; admins act without dialogs). Costs: more screen, tabs add a click for local admins, and the redirect reloads the page (fine on the settings page; terminals in other tabs are untouched). The AD lookup and the *Test lookup* button are new ideas (marked as an exploration). |

## SSH message texts (no TUI round)

The SSH gateway can show text during authentication with `ssh.BannerError` (available in the vendored `golang.org/x/crypto`): the message is printed by the client before *Permission denied*. Proposed texts (LDAP mode unless noted):

| Case | What the user sees |
|------|--------------------|
| Wrong password / unknown user | Standard `Permission denied (publickey,password).` after the usual 500 ms delay. **No extra text**, so the response doesn't reveal whether the account exists. |
| Directory password correct, no Airlock account | `Airlock: you signed in as carol.jensen (Active Directory), but you don't have Airlock access yet.`<br>`Request it in the web UI: https://airlock.example.com/` |
| Request pending | `Airlock: your access request from 26 Nov is waiting for an admin. You can log in once it's approved.` |
| Request rejected | `Airlock: your access request was rejected on 29 Nov. See https://airlock.example.com/ for details.` |
| Airlock account disabled (password correct) | `Airlock: your account is disabled. Contact your Airlock admins.` |
| Directory unreachable | `Airlock: can't reach Active Directory right now. SSH key logins still work; try again in a few minutes.` |
| OIDC mode, password tried for an Entra ID account | `Airlock: password login isn't available for Entra ID accounts. Add an SSH key in the web UI: https://airlock.example.com/settings#ssh-keys` |

## Open questions for the human

1. **Disabled *directory* accounts:** AD refuses the bind for a disabled account no matter which password is given, so Airlock can't tell whether the password was right. Proposal: show the generic *Wrong username or password* and record the real reason (`directory account disabled`) in the audit log. *Your Airlock account is disabled* is only shown when the directory accepted the password and an admin disabled the account in Airlock. OK?
2. **Rejection note:** both variants let the admin add an optional note that the user sees on their request page. Keep it, or keep rejections silent?
3. **Break-glass visibility in OIDC mode:** folded away (A), or always visible but secondary (B)? A third option is a separate URL (`/login?local`) with no link on the login page at all.
4. **Step-up lifetime:** after confirming, how long can the user add keys? Both variants show **5 minutes** (Arch §3.1 only says "short-lived").
5. **Adding users in advance in OIDC mode:** Entra ID can't be searched from Airlock, so the admin must type the exact `preferred_username`. Is that good enough, or do we also need a "username claim" hint per deployment?

## How to view

```bash
xdg-open mockups/web/auth/round-01/index.html     # gallery, offline, no build
# or open a state directly, e.g. variant-b.html#admin-requests or variant-a.html#login@oidc
```

Screenshots (headless Chromium, 1440×900, plus 1024×768 for `login`, `login-oidc`, `request` and `admin-requests`) are in [screenshots/](screenshots/) as `variant-<x>-<state>[-oidc][-1024].png`. No JavaScript errors.

> Icons are placeholders (emoji/unicode). The implementation uses an icon pack / SVG icons, as in user-main.
