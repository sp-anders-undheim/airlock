# Airlock — UX Flows (the short version)

> Status: **Draft v0.14** · Human edition · Full version: [02-ux-flows.md](02-ux-flows.md)

## Session lifecycle
```mermaid
stateDiagram-v2
  [*] --> Starting: create
  Starting --> Attached: attach (SSH/web)
  Attached --> Detached: disconnect / Ctrl-g q
  Detached --> Attached: resume (takes over any other attachment)
  Attached --> Ended: stop / outage
  Detached --> Ended: idle policy / stop / admin / outage
  Ended --> Starting: recreate (by you, never automatic)
  Ended --> [*]: remove (or auto-cleanup, Q8)
```
- **One terminal per session.** Open it from the web while it's open in SSH and the web wins. SSH gets a polite *"taken over"* note.
- **Home is the only thing that survives.** No scratch, no "stopped but resumable". When a session ends, everything outside `~` is gone. Yes, even that thing you `pip install`ed into `/tmp`.
- **Ended** sessions don't count toward your 3. When you come back you get *"#1 ended: outage at 03:12. [Recreate] [Remove] [Later]"*.
- **Restart** (running) and **Recreate** (ended) both ask *new shiny* or *same as before?* if `latest` has moved.
- **Remove** only works on ended sessions.
- **When detached:** admins choose `stop-on-disconnect`, `idle-timeout` or `keep-running`. v1 counts "idle" as no terminal attached for X time.

## SSH
The CLI design is approved: round 02, variant D1 ([APPROVED.md](../mockups/cli/ssh-main-menu/APPROVED.md)). 🏆

```mermaid
flowchart LR
  login([ssh alice@airlock]) --> intro[Intro screen]
  intro -->|r| shell[Session shell]
  intro -->|n| pick[Image / tag panes] --> start[Starting…] --> shell
  intro -->|s| table[Your sessions table]
  intro -->|o| opts[Options: theme, accents, detach key, SSH keys]
  intro -->|?| help[Help]
  shell -->|Ctrl-g q| intro
```
- **Intro first, always:** *Resume #N* (last used), New session, Your sessions, Options, Help, Quit.
- **Your sessions** is the table you already liked. List views (images, Options, Help) use **split panes**.
- **Inside a session:** just your shell and one hint line. Zen mode.
- **Detach = `Ctrl-g` then `q`** (a prefix, changeable). `Ctrl-g Ctrl-g` sends `Ctrl-g` through.
- **Themes:** Default, Solarized, Nord, Gruvbox, Dracula, Monochrome × Rich/Muted accents. `Enter` applies, `R` reverts, no live preview.
- `Esc` and `q` both mean "back". On the intro, `q` quits.
- **Image picker search** (stage C): just start typing (or `/`) and the list shrinks to matching names, descriptions and tools. `Esc` clears. Fifty images, zero scrolling marathons.
- **Shortcuts for power users:** `ssh -t alice@airlock resume 2`, `… new ansible:2.15`, `… ls`
- **No SFTP/SCP in v1.** SFTP to your home is pinned for later (Q32). Move files from inside the session.

## Signing in (stage B, approved: [auth APPROVED.md](../mockups/web/auth/APPROVED.md)) 🏆
- **Local accounts + one external provider:** LDAP (AD) **or** OIDC (Entra ID & co). Never both.
- **SSH:** LDAP users use their AD password or a key; OIDC users use keys only.
- **Web login:** a small card. LDAP mode = username + password. OIDC mode = *Sign in with Entra ID* + a folded *Local account* form.
- **Minimal text everywhere.** One-line errors, no essays, no SSH hints on the login page, and nobody says "break-glass" out loud.
- **No account yet?** → *Request access* (optional reason) → admin approves (picks roles) or rejects (optional note). Expires after 30 days; retry 7 days after a rejection.
- **Or skip the queue (work item 05):** with auto-provisioning on, matching people get an account during the sign-in. With access requests switched off, everyone else reads *You don't have access to Airlock. Ask an administrator.* (SSH: same, no URL).
- **Weird directory names** (UPNs, spaces, leading digits) now get *Your <provider> username “X” can't be used in Airlock.* instead of a lying "wrong password".
- **SSO sign-out** can also sign you out at the IdP (when the admin turns on `idp_logout`).
- **Admin › Login & keys › Provisioning:** auto-provisioning mode + rule table, the requests switch, SCIM status + group → roles, and the directory sync with *Run now*. Users get *SCIM*, *deprovisioned* and *disabled by directory sync* tags.

```mermaid
flowchart LR
  L[Login OK] -->|has account| H[Home]
  L -->|no account| R[Request access] --> P[⏳ Waiting]
  P -->|approve + roles| H
  P -->|reject + note| X[🚫 retry in 7 days]
  P -->|30 days| E[Expired → ask again]
```
- **SSH says it in one line too**, e.g. `Airlock: you don't have access yet. Request it at …` (no `web_url` configured → the sentence just stops after *yet.*). Wrong passwords just get the classic *Permission denied*.
- Usernames may have dots (`carol.jensen`) and logins don't care about case (`Carol.Jensen` works). If an admin approves while the request page is still open, a reload says *You have access · Sign in again*.

## SSH keys (both UIs, Q27 ✅)
Your **login** keys for Airlock, in SSH *Options › SSH keys* and web *All settings… › SSH keys*. It's also how SSO users get SSH access (Q2a).

```mermaid
flowchart LR
  new([New key]) --> paste[Paste .pub line]
  paste --> check{Valid?<br/>UI check + Core check}
  check -->|no| err[Inline error] --> paste
  check -->|yes| title[Title, pre-filled from comment]
  title -->|web only| reauth[Log in again modal]
  title -->|SSH| added([Key added ✔])
  reauth --> added
```
- The list shows title, type, SHA256 fingerprint, added date and last used (time + IP). Actions: **New** and **Delete**. No Edit: delete and add it again.
- Allowed: ed25519, ECDSA, RSA ≥ 2048, FIDO `sk-*`. **DSA is rejected.** So are certificates, `from=`/`command=` options and private keys (we'll shout at you if you paste one).
- Max **10 per user**. The same key twice on *your* account is rejected; on someone else's account it's allowed.
- Keys live in **PostgreSQL** and never go into your sessions. Onward-SSH keys stay in `~/.ssh`.
- Deleting your last way in only **warns**. After that it's the web login or an admin, and that admin will judge you.
- **Confirm it's you** before adding a key on the web: your password, or (OIDC) a popup sign-in at the IdP. Valid for 5 minutes, and a fresh sign-in counts, so right after logging in nobody asks twice. Popup blocked? *Continue in this tab* and you land back on *New key*.
- Admins can't see or revoke your keys. They disable the user instead. Adds and deletes go to the SIEM.
- Not in v1: expiry (Q34), an `ssh … keys add` shortcut, an admin switch to turn off self-service keys.

## Web
The web design is approved too: user-main round 03 ([APPROVED.md](../mockups/web/user-main/APPROVED.md)). 🏆 Two screens, one terminal-obsessed audience.

```mermaid
flowchart LR
  login([Web login]) -.->|Q25| home[Home screen]
  login -.->|Q25| ws[Workspace]
  home -->|Resume R / Open| ws
  home -->|New session N| pick[New session picker] --> start[Starting… tab] --> ws
  ws -->|logo / ⌂ Home| home
  ws -->|Ctrl+Shift+Space| pal[Command palette]
```
- **Header everywhere:** logo · search bar (= command palette, `Ctrl+Shift+Space`) · home storage meter · avatar. That's it.
- **Avatar menu:** account + navigation. Theme, font, keys and **SSH keys** live in **All settings…**, which isn't designed yet (own round).
- **Home screen** = the SSH intro screen wearing a browser: Resume #n, New session…, Your sessions (n/3), home bar, SSH hint.
- **Workspace:** sidebar with sessions, **session action buttons** (Detach · Restart · Stop │ Split right · Split down, only for a running attached tab), then Home / Images / Help.
- **One tab = one session attachment.** The tab *is* the header; hover it for details, right-click for actions. No terminal header, no footer.
- **Splits = VS Code editor groups** (max 2 in v1), each with its own tab strip. Drag a tab to split or move it. Split *moves* the tab, because a session can't be attached twice.
- **Warnings are toasts** bottom-right (idle, quota), MOTD centre-bottom. The terminal never resizes for them. You're welcome.
- Also covered: new-session picker (deprecated / end-of-life tags), starting with pull %, pull error, "taken over from SSH".
- Icons are placeholders — the real thing gets a proper icon pack.
- Still to come: clipboard, theme/font settings, a VS Code-ish editor; later drag and drop upload, file browser, snippets, share links.

## Image catalogue (stage C, approved: [image-catalogue APPROVED.md](../mockups/web/image-catalogue/APPROVED.md)) 🏆
- **Users:** one dense table, no cards. ★ Favourites first, then groups. Search, tool filter, A–Z / Z–A, and a column chooser (the image name stays, it has tenure).
- Every row has a bright **▶** button → **Start session** modal with the 3 newest approved tags and *Show all*. Deprecated = warning, end of life = struck through.
- **Admins:** image table + inbox of discovered tags, image page with rules and a dry run, and **Add image** = registry dropdown + path → labels pre-fill the rest (override anything).
- **Registries:** grouped by host, add/edit/view in one modal, credentials write-only. Config ones are read-only. Lost encryption key → *credentials unreadable, re-enter* (Q42).
- Your sort, columns, grouping and ★-first choice are **saved on the server**, so they follow you to the next browser. Groups go A–Z, the ungrouped huddle under *Other*.
- **"Newest"** = when the image was built (or first seen, if the builder lied about the date). Sessions on a deprecated tag keep running, say so (*! deprecated*), and Restart asks *Use 2.18* / *Keep 2.14* — on the web and over SSH.
- Discovered and ignored tags **never** reach users. *Unapprove* = ignore, so the rule doesn't sneak it back in.
- **No logos.** No changelog either (for now).

```mermaid
flowchart LR
  cat[Catalogue table] -->|▶| modal[Start session modal] -->|Start| ws[Workspace tab]
  reg[(Registry)] -->|new tags| inbox[Discovered] -->|rule or admin| cat
```

## Admin UI
- Users and roles, image catalogue, registries, quotas, session policy, stats.
- Settings from the config file show up 🔒 **"Managed by config"**.
- **Stage B:** *Access requests* page with a count badge (approve with roles / reject with a note), a *Provider* column on users, *Add user* for directory/IdP users in advance, and a read-only view of the sign-in provider on *Login & keys*.

## Shared directories (nice to have)
- Allowed users create `/shared/<name>`, add members (read-write or read-only), and it's mounted in everyone's sessions.

## Things you need to decide / look at
- Try `Ctrl-g q` with a few real users before it's set in stone. Q6a is decided, but needs testing.
- Is the SSH theme the same setting as the web theme (Q22)?
- How long ended sessions hang around (Q8).
- The approved mockups still say "stopped" and "Start", and show 5 GiB homes. The docs win: read it as `ended`, *Recreate* and 10 GiB. The ended-session notice hasn't been mocked up.
- Eight web questions still open, Q23–Q31 (Q27, SSH keys, is done): palette shortcut, `Ctrl-g` in the browser, landing page, closing a tab silently, max groups, what *Keep alive* means, font size in the avatar menu, toast reminders. See [04-open-questions.md](04-open-questions.md).
- The SSH keys window needs a look in the next mockup rounds: the SSH Options pane and the web All settings… round. The 64-character title limit is my guess, so shout if you want something else.
- The mockup's Restart tooltip says *SSH: `Ctrl-g r`*, which doesn't exist. Drop the hint, or add the key on purpose.
- Catalogue rules: the approved mockup *proposes* answers to Q40 / Q41 (pattern + tracked tags + ignore pattern; keep newest 4, end of life after 30 days). They're still open until you say yes in the implementation plan.
