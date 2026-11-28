# auth — APPROVED

**Approved:** [round 02](round-02/) · [auth.html](round-02/auth.html) · 2026-11-28 · approved by the human in chat ("This is perfect, I approve")
**Feedback:** [round-02/FEEDBACK.md](round-02/FEEDBACK.md), [round-01/FEEDBACK.md](round-01/FEEDBACK.md)
**Lineage:** round 01 variant A (*Classic card*) → round 02 (same layout, much less text, no "break-glass" wording, no SSH hints on the login page). Variant B (*Split screen + inbox*) was rejected.

Open it: `xdg-open mockups/web/auth/round-02/index.html` (offline, no build). Every state is reachable through the yellow **Mockup state** pill (bottom-left) or the URL hash, e.g. `auth.html#admin-approve`. Append **`@oidc`** for OIDC mode (`auth.html#login@oidc`); without it the page is in LDAP mode. Reference screenshots: [round-02/screenshots/](round-02/screenshots/) as `auth-<state>[-oidc][-1024].png` (1440×900, plus 1024×768 for `login`, `login-oidc`, `request`, `admin-requests`).

> The mockups are throwaway. Copy the behaviour, layout and **texts**, never the code. The yellow pill is mockup-only. Icons are placeholders (emoji); use the existing SVG icon set in `internal/webgw/static`.

## Context (decided before the round)

- A deployment runs **local (static) accounts + at most one external provider**: LDAP mode (static + `ldap`) **or** OIDC mode (static + `oidc`). Never both (Q39). So the login page has exactly two layouts and never more than one SSO button.
- Usernames are globally unique; each account belongs to one provider; no linking (Q39).
- Access requests: in-app badge + audit, default role `user` pre-selected, 30-day expiry, one open request per (provider, username), re-request 7 days after a rejection (Q37).
- UIDs always from Airlock's sequence (Q38): no UID field in any UI.

## Style rule from the feedback (applies to all auth UI)

**Minimal text.** One-line messages, no explanatory sub-texts, no lead paragraphs on admin pages, no hints about SSH on the login page, no reference codes in user-facing errors (the details go to the audit log). Never use the word "break-glass" in the UI; say **Local account** / **Local**. When in doubt, cut.

## What was approved

### Login (`#login`, `#login@oidc`, `#login-local@oidc`)

| Mode | Layout |
|------|--------|
| LDAP | Centred card (380 px): logo *Airlock*, sub-line *Sign in to your sessions*, **Username**, **Password**, primary **Sign in**. One form for AD and local accounts; the Core decides by account (existing account → its provider; unknown name → the external provider). Nothing else on the card. |
| OIDC | Same card: primary **Sign in with Entra ID** (the provider's configured display name), then a folded disclosure **▸ Local account** that opens a Username/Password form with a secondary (non-primary) **Sign in** button. |

Error states (an inline box inside the card, one line, no sub-text):

| State | Text | Where |
|-------|------|-------|
| `login-wrong` | *Wrong username or password.* | in the form (OIDC: inside the open *Local account* section) |
| `login-disabled` | *This account is disabled.* | in the form. Only when an Airlock admin disabled the account and the password was correct. |
| `login-down` | *Can't reach Active Directory. Try again later.* (amber) | LDAP: in the form; OIDC: above the SSO button |
| `login-oidcerr` | *Sign-in with Entra ID failed. Try again.* | above the SSO button (expired/invalid `state`, IdP error, token validation failure) |
| `login-conflict` | *This Entra ID account can't sign in to Airlock.* | above the SSO button (the username belongs to an account of another provider, Q39; audited `auth.provider_mismatch`) |

### Request access (`#request`, `-sent`, `-pending`, `-rejected`, `-expired`)

Shown after a **successful** external authentication when no Airlock account exists. Same card style (540 px for the form, 380 px for the status pages), sub-line *Access request*.

| State | Content |
|-------|---------|
| form | 👋 **You don't have access to Airlock yet** · identity box (Username, Name, Email from the provider; read-only) · **Reason** *(optional)* textarea (placeholder *e.g. Oracle migration, ticket CHG-4821*, max 500 chars, no visible counter) · *Sign out* · primary **Request access** |
| sent | ✅ **Request sent** · *You can sign in once an admin approves it.* · *Sign out* |
| pending (signing in again while a request is open) | ⏳ **Waiting for an admin** · *Requested 26 Nov.* · *Sign out* |
| rejected | 🚫 **Your request was rejected** · *You can request again from 6 Dec.* · the admin's note as a quote (if any) · *Sign out* |
| expired | the form again with an amber line *Your previous request expired.* and the old reason pre-filled |

### SSH key step-up (`#stepup`, `#stepup@oidc`, `#stepup-wait@oidc`, `#stepup-done`)

Before adding an SSH key in the web (UX §2.8), a modal **🔐 Confirm it's you**:

- **LDAP / local:** *Enter your password to add an SSH key.* · password field · Cancel / **Confirm**.
- **OIDC:** *Sign in again to add an SSH key.* · Cancel / **Continue with Entra ID** · small line *Popup blocked? Continue in this tab*. Continue opens a **popup** with the IdP's authorize URL forcing re-authentication (`prompt=login`, `max_age=0`); the modal shows *⟳ Waiting for Entra ID…* with Cancel. When the popup finishes, it closes by itself and the modal goes away. *Continue in this tab* does the same as a full redirect and returns to the SSH keys page.
- **Confirmed (`stepup-done`):** the *New key* panel (Public key textarea + **Add key**) simply appears; no banner. The step-up is valid for **5 minutes**.
- The SSH keys page shown behind the modal is a placeholder; *All settings…* still gets its own round (user-main APPROVED).

### Admin

Admin layout as in the current implementation (header with logo + *Admin*, left nav). New nav entry **Access requests** directly under *Users & roles*, with a **warn-coloured count badge** of pending requests (hidden at 0).

| State | Content |
|-------|---------|
| `admin-requests` | **Access requests** title, tabs **Pending (3) · Rejected (1) · Expired (0) · Approved (12)**, table: *Person* (name bold, username mono, email dim) · *Reason* (or *no reason given*, dim) · *Requested* (relative) · *Expires* (relative; amber when ≤ 7 days) · actions **Reject…** / primary **Approve…**. No lead paragraph. |
| `admin-approve` | Modal **Approve Carol Jensen**: identity box (Username, Email, Provider) · **Roles** checkboxes with `user` pre-checked · Cancel / **Approve**. Approve creates the account with the request's provider; the request moves to *Approved*. |
| `admin-reject` | Modal **Reject Carol Jensen's request?** · **Note to Carol** *(optional)* textarea · Cancel / red **Reject**. The note is shown on the user's *rejected* page. |
| `admin-requests-empty` | Centred 🎉 **No pending requests** and a button **＋ Add user** (goes to the add-user form). |
| `admin-users` | Users & roles with an amber banner on top when requests are pending: 📨 **3 access requests** waiting · **Review**. Table columns: User (+ display name) · **Provider** (tag *Local* or the provider's display name) · Roles · Status · Last login · Managed · actions. **Reset password** is disabled for external users (tooltip *Password is managed in Active Directory*) and for config-managed users. |
| `admin-precreate` | *Add user* form under the table: **Signs in with** (select: the external provider's name, or *Local account*) · Username · Display name *(optional, placeholder "from Active Directory")* · Roles · **Create**. One hint line: *Must match the AD username.* (OIDC: *Must match the Entra ID username.*). External users get no password field. |
| `admin-provider` | **Login & keys** gets a read-only *Sign-in providers* table (Local accounts / the external provider; *Used for*; *Users* count; 🔒 *Managed by config*) and a key/value panel with the external provider's settings (LDAP: servers, TLS + CA file, service account + password **file path**, search base + filter, attribute mapping, SSH = passwords and keys, status *● reachable · 12 ms*; OIDC: issuer, client ID + secret **file path**, username claim, scopes, redirect URI, SSH = keys only, status *● discovery OK*). Secrets are never shown, only file paths. Lead line: *Set in the config file.* |

### SSH texts (no TUI change)

Sent with `ssh.BannerError` (vendored `golang.org/x/crypto/ssh`), so the client prints them before *Permission denied*:

| Case | Text |
|------|------|
| Wrong password / unknown user | nothing extra (keeps the 500 ms delay; no account enumeration) |
| Password OK, no Airlock account | `Airlock: you don't have access yet. Request it at <web URL>` |
| Request pending | `Airlock: your access request is waiting for an admin.` |
| Request rejected | `Airlock: your access request was rejected.` |
| Account disabled | `Airlock: this account is disabled.` |
| Directory unreachable | `Airlock: can't reach Active Directory. Try again later.` |
| OIDC mode, password tried for an OIDC account | `Airlock: use an SSH key. Add one at <web URL>` |

`<web URL>` is the configured public web URL (new `server` setting; fall back to omitting the URL if unset). "Active Directory" is the provider's configured display name.

## Decisions taken at approval (round README defaults, accepted without changes)

Recorded as **Q44** in [docs/04-open-questions.md](../../../docs/04-open-questions.md).

1. **Disabled directory account** (AD refuses the bind regardless of password): show *Wrong username or password.*; audit the real reason. *This account is disabled.* only for accounts an Airlock admin disabled, after a successful password check.
2. **Rejection note** to the user: kept, optional.
3. **Local account in OIDC mode:** folded under *Local account* on the login page.
4. **Step-up lifetime:** 5 minutes.
5. **Pre-creating OIDC users:** by exact username (the configured username claim); no directory search.

## Notes for the Implementer

- **Display name of the provider** ("Active Directory", "Entra ID") comes from the provider config (`display_name`), not hard-coded.
- **LDAP mode login routing:** existing account → check against that account's provider only; unknown username → external provider; success without account → request-access flow. A local account named like a directory user is never checked against LDAP (Q39).
- **Request-access session:** after a successful external auth without an account, the web gets a short-lived, limited "pending identity" session that can only see/submit its own request and sign out. Not a normal web session.
- **Pending badge:** count of `pending` requests, shown on the nav entry and as the banner on Users & roles. No email/SNMP (backlog, Q37).
- **Audit events:** `access.requested`, `access.approved`, `access.rejected`, `access.expired`, `user.created`, `auth.provider_mismatch`, plus the existing login success/failure events with the provider and reason.
- **States not shown** (design them in the same minimal style): rejected/expired/approved tabs' content (same table, read-only, with decision time and admin), request-access page in OIDC mode is identical to LDAP mode except the identity source, admin *Edit user* for external users (no password fields).

## Changes to the design docs

Updated in the approval commit:

- `docs/02-ux-flows.md` (+ summary) v0.6 → v0.7: §2.1 SSH login (LDAP passwords, SSH texts), §2.8 step-up per provider, §3.1 web login + request access, §5 admin (access requests, provider column, add external users, read-only provider settings).
- `docs/04-open-questions.md` (+ summary) v0.8 → v0.9: new decided **Q44** (the five defaults above).
- `docs/roadmap/B-auth-providers.md` (+ summary) v0.2 → v0.3: mockups approved, work items.
