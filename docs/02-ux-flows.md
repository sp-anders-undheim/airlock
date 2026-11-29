# Airlock — UX Flows

> Status: **Draft v0.14**. v0.14 (work item 08, stage C5): §2.3 SSH picker search; §4 catalogue view saved per user (server side), groups A–Z with *Other* last, Restart/Recreate offer the newest tag on web and SSH. v0.13 (work item 07): §4 defines "newest" (push time) and how sessions on a deprecated tag show it and offer the newest tag; §5 records the automatic tag states and that *Unapprove* ignores a tag. v0.12 (work item 06): §5 *Registries* records the credential key decision (Q42) and the *credentials unreadable* state. v0.11 (roadmap stage C, C5): the image catalogue (§4) and the admin catalogue and registries (§5) follow the approved web design [mockups/web/image-catalogue/APPROVED.md](../mockups/web/image-catalogue/APPROVED.md); image logos are dropped. v0.10 (work item 05): provisioning: SSH messages for *no access* and unusable usernames (§2.1), auto-provisioned sign-ins, the request page's *closed* state and the sign-out at the IdP (§3.1), the admin *Provisioning* panel and SCIM/directory tags (§5). v0.9 (work item 04): the step-up as built (§2.8: no prompt inside the 5-minute window; *Continue in this tab* returns to *New key*). v0.8 (work item 03): SSH messages without a configured web URL, usernames with dots and case-insensitive logins (§2.1), the request page's *approved* state (§3.1). v0.7 (roadmap stage B) adds LDAP/OIDC sign-in, access requests and the provider-aware admin pages (§2.1, §2.8, §3.1, §5), following the approved web design [mockups/web/auth/APPROVED.md](../mockups/web/auth/APPROVED.md). v0.6 added SSH key management (§2.8, Q27). Mock-ups are illustrative, not final. The SSH screens in §2 follow the approved CLI design (round 02, variant D1). The web home screen and terminal workspace in §3 follow the approved web design (user-main, round 03). v0.5 changed the lifecycle: there is no scratch and no "stopped" state any more. Sessions **end**, and ended sessions can be **recreated** (§1). Where the approved mockups show "stopped", "Start" or scratch, this document wins.

SSH and web are **two views of the same backend**. Everything a user can do in the SSH menu, they can also do in the web UI. The web UI adds comfort features on top.

---

## 1. Session lifecycle (shared by SSH and web)

```
              create                      attach (SSH or web)
   [none] ───────────────▶ [starting] ───▶ [running / attached]
                                               │        ▲
                                     disconnect│        │re-attach (takes over
                                               ▼        │ any existing attachment)
                                         [running / detached]
                                               │
     user stop / idle policy / admin / outage  │  (idle policy configurable, see §1.1)
                                               ▼
                                           [ended]  container removed, home untouched
                                             │  │
                          recreate (by user) │  │ remove (by user, or auto-cleanup after N days, Q8)
                                             ▼  ▼
                                    [starting]  [gone from the list]
```

Rules:

- Max **3 sessions per user** by default (`starting` and `running` count; `ended` doesn't). Admins can change this per user or role.
- **One terminal per session.** A new attachment from SSH or the web takes over the old one, which is shown a message like *"Session taken over from web at 14:02"*. This lets users start a session in the browser and continue it over SSH, or the other way round.
- **Home** (`/home/<user>`, 10 GiB default) is mounted in every session and is the **only** thing that persists. Everything else, including `/tmp`, installed packages and running processes, is lost when the session ends. There is no scratch volume.
- **Stop** ends the session: the container is stopped and removed. The session stays in the list as `ended`.
- A session also **ends** when the idle policy stops it (§1.1), when an admin stops it, or when the container is lost in an **outage** (host or node failure, runtime restart). Airlock **never recreates sessions automatically**.
- **Recreate** (on an ended session) starts a new container from the same image, keeping the session number and name. Airlock only pulls images, it never builds them.
- **Restart** (on a running session) is stop + recreate in one step. This is the "I broke something" button.
  - For both: if the session uses a moving tag (for example `latest`) and a newer image has been published since the session started, the user is asked:
    *"A newer `ansible:latest` is available (published 2 days ago). [Use newer] [Keep current version]"*. "Keep current" reuses the exact image version (digest) the session was started with.
- **Remove** is only available on **ended** sessions and removes them from the list.

### 1.1 Disconnect and idle policy

What happens to a detached session is a **policy that admins set** (global default, with per-role overrides later), so different behaviours can be tested during the PoC. "End" always means: stop and remove the container, keep the record so the user can recreate it.

| Policy | Behaviour |
|--------|-----------|
| `stop-on-disconnect` | End the session as soon as the last attachment disconnects. |
| `idle-timeout` | Keep running while detached and end it after *X* (e.g. 8h) with **no terminal attached**. |
| `keep-running` | Never end automatically. Only the ended-session retention cleanup applies. |

v1 measures idle only as **"no terminal attached for X time"**. These extra conditions can be added later as configurable parameters:

- no keyboard input for X time
- no user processes running besides the shell
- a hard maximum session age (for example 24h)

Long-running jobs such as an Ansible run keep running while detached, as long as the policy allows it.

### 1.2 Ended session notice

When a user reconnects (SSH intro, web home screen or workspace) and a session has ended **since they last saw it**, they are told once, with the reason. A user-initiated Stop doesn't trigger the notice.

```
┌ ! #1 ansible:latest (deploy) ended ──────────────────────────────┐
│ Reason: outage at 03:12 (the host restarted).                    │
│ Everything outside your home directory was reset.                │
│                                   [Recreate]  [Remove]  [Later]  │
└──────────────────────────────────────────────────────────────────┘
```

The reasons in plain words:
- *idle for 8h (idle-timeout)*
- *you disconnected (stop-on-disconnect)*
- *stopped by an admin*
- *outage (host, node or runtime restart)*
- *the container exited* (for example out of memory)
- *you stopped it* (shown only in the lists)

Ended sessions also show their reason in the session lists (§2.2, §3.2). In the SSH TUI the notice is a centred dialog over the intro screen. On the web it's an inline card on the home screen, or a toast in the workspace. The exact design follows the approved dialog and toast styles and hasn't been mocked up.

---

## 2. SSH experience

### 2.1 Login

```
$ ssh alice@airlock.example.com
alice@airlock's password:          (or SSH key)
```

A deployment has **local (static) accounts plus at most one external provider**: LDAP (Active Directory first) **or** OIDC (Q39, [roadmap stage B](roadmap/B-auth-providers.md)). Over SSH:

- **Local accounts:** password and/or SSH key.
- **LDAP mode:** directory users log in with their **directory password** (Q2d) or an SSH key.
- **OIDC mode:** OIDC users log in with **SSH keys only**. They sign in on the web and register a key there (Q2 option a).

Users manage their own login keys in Options › SSH keys or in the web UI (§2.8). Device-code flow and SSH certificates remain pinned (Q2).

**Messages during login** (approved texts, [auth APPROVED.md](../mockups/web/auth/APPROVED.md)). They are sent as an SSH auth banner, so the client prints them before *Permission denied*. Wrong password or unknown user prints **nothing extra** (no account enumeration; the 500 ms delay stays).

| Case | Text |
|------|------|
| Password OK, no Airlock account | `Airlock: you don't have access yet. Request it at <web URL>` |
| Request pending | `Airlock: your access request is waiting for an admin.` |
| Request rejected | `Airlock: your access request was rejected.` |
| Account disabled in Airlock | `Airlock: this account is disabled.` |
| Directory unreachable | `Airlock: can't reach Active Directory. Try again later.` |
| OIDC mode, password tried | `Airlock: use an SSH key. Add one at <web URL>` |
| Password OK, no account, access requests switched off | `Airlock: you don't have access. Ask an administrator.` |
| Password OK, directory name can't be an Airlock username | `Airlock: your Active Directory username can't be used here. Ask an administrator.` |

With **auto-provisioning** on (§5, [Arch §3.2](03-architecture.md#32-provisioning-stage-b7b9-work-item-05)) a directory user whose password is right and who matches the setting gets an account during this login and goes straight to the menu; no message. An account disabled by SCIM or the directory sync gets the same *this account is disabled.* text; its SSH key logins stop as well.

"Active Directory" is the provider's configured display name; `<web URL>` is the configured public web address (`server.web_url`). Without it, the texts end before the URL part (`Airlock: you don't have access yet.`, `Airlock: use an SSH key.`). Key logins never get a message (a key probe proves nothing about the person).

Usernames are lower-case and may contain dots (directory names like `carol.jensen`); logins are case-insensitive, and a directory user may also log in with their UPN (`carol.jensen@corp.example.com`), which maps to the same account.

### 2.2 Intro screen and "Your sessions" (full-screen TUI)

Approved design: [mockups/cli/ssh-main-menu/APPROVED.md](../mockups/cli/ssh-main-menu/APPROVED.md) (round 02, variant D1).

An interactive login always opens the **intro screen** (it is never skipped):

```
┌─ Airlock ──────────────────────────────────────────── alice ─┐
│                  ▄▀█ █ █▀█ █   █▀█ █▀▀ █▄▀                   │
│                  █▀█ █ █▀▄ █▄▄ █▄█ █▄▄ █ █                   │
│                     Welcome back, alice                      │
│                                                              │
│         ▶ Resume #1 ansible:latest                 r         │
│            deploy · running · last used 2h 14m ago           │
│           New session                              n         │
│                                                              │
│           Your sessions (2/3)                      s         │
│           Options                                  o         │
│           Help                                     ?         │
│           Quit                                     q         │
│                                                              │
│       Message of the day: Maintenance Sat 06:00–08:00        │
│  Home 1.2 / 10 GiB ██░░░░░░░░               Detach: Ctrl-g q │
└──────────────────────────────────────────────────────────────┘
```

- **Resume #N** opens the session the user attached to most recently (SSH or web). It is only shown when the user has sessions. With no sessions, **New session** is the first item.
- The second line under Resume shows name, state and "last used", or the idle warning ("! stops in 25 min unless you attach").
- After a detach, the user lands back on the intro with Resume pointing at the session they just left.

**Your sessions** is the management view (a table):

```
│  Your sessions (2/3)                       policy: idle-timeout 8h │
│    #   IMAGE              NAME      STATE     TERMINAL   UPTIME    │
│  ▶ #1  ansible:latest     deploy    ● running detached   2h 14m  newer image
│    #2  db-clients:2.3     -         ○ ended   -          idle 8h   │
│  ───────────────────────────────────────────────────────────────── │
│   [N] New session     [Enter] Attach / recreate [I] Image catalogue│
│   [R] Restart/Recreate [S] Stop                 [D] Remove         │
│   [F] Favourites      [O] Options               [H] Help           │
│   [Esc] Back to intro                                              │
```

- List-style views use **split panes** (list on the left, details on the right): the new-session image and tag picker, the image catalogue, Options and Help.
- **Ended sessions** show `○ ended` and the reason in the last column instead of the uptime. `Enter` or `R` on an ended session offers **Recreate** (with the newer-image question when relevant). `D` (Remove) works only on ended sessions, and `S` (Stop) only on running ones.
- **Navigation keys:** arrows and `j`/`k`, Enter, letter hotkeys.
  - `Esc` and `q` both go back one level.
  - On the intro, `q` quits and `Esc` does nothing.
  - In text fields, only `Esc` leaves.

### 2.3 New session flow

```
New session ─▶ Pick image ─▶ Pick tag ─▶ (optional) name ─▶ Starting… ─▶ shell
               ★ favourites   latest (default)
               all approved   2.16, 2.15, …
               custom path*   
```

\* *Custom image path* is only shown to users with the `image:custom` permission.

- **Search** (work item 08): in the image list, typing a letter or digit (or `/`) filters the images by name, description and tools; the box title shows *Images n/m*. `Enter` or `↓` goes back to the list with the filter kept, `Esc` clears the search (a second `Esc` goes back). `j`, `k`, `f` and `q` stay hotkeys.
- **Deprecated tag:** *Restart* / *Recreate* of a session whose tag is deprecated first asks *[U] Use &lt;newest&gt;* / *[K] Keep &lt;tag&gt;*; the session list shows *! deprecated*.

### 2.4 Inside the session

- The prompt shows the context, for example `alice@ansible:latest #1 ~ $`, so users always know they're in Airlock.
- The screen is otherwise **minimal**: one dim hint line on attach (`[airlock] #1 ansible:latest · Ctrl-g q detaches · Ctrl-g ? help`), and no status bar.
- **Detach is a prefix key followed by `q`.** The default is **`Ctrl-g` then `q`**. It's only needed over SSH, because the web UI has buttons.
  - `Ctrl-g Ctrl-g` sends `Ctrl-g` to the program, `Ctrl-g l` lists your sessions and `Ctrl-g ?` shows help. After the prefix, a one-line key bar appears until the next key. There is no timeout.
  - **Each user can change the prefix** (Options › Detach key, or the web UI settings). Offered: `Ctrl-g` (default), `Ctrl-t`, `Ctrl-\`, `Ctrl-o`.
  - Blocked because they clash with common tools: `Ctrl-a` (screen, bash start-of-line), `Ctrl-b` (tmux), `Ctrl-p` (Docker `Ctrl-p Ctrl-q`, bash history), `Ctrl-]` (telnet). Also avoided: `Ctrl-^` (Cisco break), `~.` (caught by the user's own SSH client) and the k9s shortcuts.
  - Why `Ctrl-g`: of all Ctrl+letters only `g` (emacs/less "cancel") and `t` (rarely used "transpose") are free, and both sit on the same key on Nordic and US layouts. `Ctrl-\` needs AltGr on Nordic keyboards.
- `exit` in the shell ends the attachment. What happens to the session then follows the disconnect policy (§1.1).

### 2.5 Non-interactive shortcuts (power users)

These skip the menu. The exact syntax is TBD.

| Example | Meaning |
|---------|---------|
| `ssh alice@airlock` | Interactive menu (default) |
| `ssh -t alice@airlock resume` | Attach to the most recent session |
| `ssh -t alice@airlock resume 2` | Attach to session #2 |
| `ssh -t alice@airlock new ansible` | New session from `ansible:latest` |
| `ssh -t alice@airlock new ansible:2.15` | New session with a pinned tag |
| `ssh alice@airlock ls` | List sessions (script-friendly output) |

### 2.6 File transfer

- **No SFTP/SCP in v1.** SFTP to the user's home (and later shared directories) through the SSH gateway is pinned for a later iteration (Q32).
- Files are moved from inside the session as usual: `scp`/`rsync`/`sftp` from the session to targets, Git, internal artifact repositories. Web upload and download are web backlog items (§3.4).

### 2.7 Options (SSH)

Split panes with the categories on the left:

| Category | Contents |
|----------|----------|
| Appearance | **Theme:** Default, Solarized, Nord, Gruvbox, Dracula, Monochrome. **Accents:** Rich (coloured frame, bars, selection) or Muted (colour only on keys and states). Moving the cursor does **not** preview; `Enter` applies and saves the highlighted value; `R` reverts to what was active when Options was opened. Default: Default + Rich. |
| Detach key | The prefix (§2.4), with blocked keys listed and explained. |
| SSH keys | The user's login keys: list, New, Delete (§2.8). |
| Limits & policy | Read only: session limit, idle policy, home quota. |
| About | Server, user and source address. |

- Colour degrades gracefully: 256 colours → 8/16 colours → `NO_COLOR`/Monochrome (bold, dim and reverse only). Meaning never depends on colour alone.
- Whether the theme is per user and shared with the web UI is open (Q22).

### 2.8 SSH keys (shared by SSH and web)

Users manage the **public keys they log in to Airlock with**. Decided in Q27. The same window and rules exist in both UIs:

- **SSH UI:** Options › SSH keys (§2.7).
- **Web UI:** avatar › All settings… › SSH keys (§3).

**Scope.** These keys are only for **logging in to Airlock** over SSH. They are **not** copied into sessions, which have no SSH server (Arch §5–6), and they are not keys for connecting onward to targets. Those stay in the user's home (Q15). The keys are stored in PostgreSQL by the Core (Arch §3.1).

**Management window** (a split pane in SSH, a settings panel on the web):

```
│  SSH keys (2/10)                                                  │
│  ▶ alice@laptop        ED25519   SHA256:9f2c…Qk   │ Title    alice@laptop
│    yubikey-5c          ED25519-SK SHA256:a71e…3d   │ Type     ssh-ed25519
│                                                    │ Finger-  SHA256:9f2cX0…Qk
│                                                    │  print
│                                                    │ Added    2026-11-02
│                                                    │ Last     today 09:14 from 10.20.4.17
│                                                    │  used
│  ──────────────────────────────────────────────────────────────── │
│   [N] New key     [D] Delete     [Esc] Back                       │
```

- Each key shows **title**, **key type**, **SHA256 fingerprint**, **added date** and **last used** (time and source IP, or *never*). The fingerprint is the same format that `ssh-keygen -lf` prints, so users can match it.
- Actions: **New** and **Delete** only. There is **no Edit**. To change a title or key, delete it and add it again, which keeps the audit trail simple.
- Empty state: *No SSH keys yet* with one line on how to find your public key (`cat ~/.ssh/id_ed25519.pub`) and the *New key* action.
- At the limit, *New* is disabled with *Key limit reached (10/10)*.

**New key flow:**

```
New key ─▶ Paste public key ─▶ [validate + extract comment] ─▶ Title (pre-filled from comment, editable) ─▶ Key added
```

1. **Paste the key** as one line (`<type> <base64> [comment]`). The SSH TUI must support **bracketed paste**, because RSA keys are long (about 400–750 characters) and must arrive as one input, not as keystrokes.
2. **Validate.** The browser or TUI does a quick check first, so the user can't continue with a malformed key, and shows an inline error. The **Core always validates again** and is the authority (it parses the key with `x/crypto/ssh`). The rules:
   - Allowed types: `ssh-ed25519`, `ecdsa-sha2-nistp256/384/521`, `ssh-rsa` with **at least 2048 bits**, and FIDO security keys `sk-ssh-ed25519@openssh.com` and `sk-ecdsa-sha2-nistp256@openssh.com`.
   - Rejected: **DSA (`ssh-dss`)** (1024-bit only, SHA-1, removed from current OpenSSH), RSA below 2048 bits, certificates (`*-cert-v01@openssh.com`), **private keys** (with an explicit *"This looks like a private key. Never paste it anywhere. Paste the `.pub` file."* message), and lines with `authorized_keys` **options** (`from=`, `command=`, …) in front of the key.
   - Duplicates: the same key (same fingerprint) can't be added twice **for the same user**. The same key on two different accounts is allowed.
   - Limit: **10 keys per user** by default (admin-configurable).
3. **Title.** The comment from the key (for example `alice@laptop`) is pre-filled as the title, and the user can change it. If there is no comment, the field is empty and required. Max 64 characters.
4. **Key added.** A confirmation with the fingerprint.

**Logging in again on the web.** Before a key is added in the web UI, a **modal asks the user to log in again** (*🔐 Confirm it's you*). This protects against a hijacked web session adding the attacker's own key. The SSH UI does **not** ask, because the SSH login is already fresh. Per provider ([auth APPROVED.md](../mockups/web/auth/APPROVED.md)):

- **Local and LDAP accounts:** *Enter your password to add an SSH key.* → Confirm.
- **OIDC accounts:** *Sign in again to add an SSH key.* → *Continue with <IdP>* opens a **popup** that forces re-authentication at the IdP (`prompt=login`, `max_age=0`); the modal waits and closes when the popup is done. A *Popup blocked? Continue in this tab* link does the same as a full-page redirect back to the SSH keys page.
- The confirmation is valid for **5 minutes** (Q44); after that, adding a key asks again. A sign-in counts as a confirmation, so right after logging in nothing is asked. Deleting never asks.
- After *Continue in this tab* the user comes back to *SSH keys* and the *New key* panel opens by itself. If the popup reports a failure (e.g. the IdP signed in somebody else), the modal closes with a one-line message.

**Delete.** A confirmation with title and fingerprint. Deleting is allowed even if it removes the user's last way in, but there is an **extra warning** in two cases:

- The key is the one the current SSH connection used: *"You're logged in with this key. This connection stays open, but the next login needs another key or your password."*
- It is the user's **last login method** for SSH (no other keys, and no password): *"This is your last way to log in over SSH. To get back in you'll need the web login or an admin."*

**Not in v1:** key expiry or a maximum key age (Q34), a non-interactive `ssh alice@airlock keys add …` shortcut (rejected: the menu is enough), and admin views of user keys (§5).

---

## 3. Web experience

The web UI has two user screens: the **home screen** (§3.2) and the **terminal workspace** (§3.3). Their design is approved: see [mockups/web/user-main/APPROVED.md](../mockups/web/user-main/APPROVED.md) (round 03, `home.html` + `workspace.html`), which has the full detail, reference screenshots, the states that were and weren't mocked up, and implementer notes. This section summarises it. All icons in the mockups are placeholders; the implementation uses an icon pack / SVG icons.

**Shared chrome (both screens):**

- **Header (40 px):** logo · centred **search bar** (`Sessions, images, commands…`, opens the command palette) · **home storage meter** (`🏠 Home 1.2 / 10 GiB`, red and bold at ≥ 90 %) · **avatar**. Nothing else; the workspace header shows no session context. On the home screen the logo is followed by *Home*.
- **Command palette:** drops from the top centre. Opened by the search bar or **`Ctrl+Shift+Space`** (alternative offered in settings: `Ctrl+Shift+L`; see Q23). Only the Shift combination is intercepted, so `Ctrl+Space` still reaches the shell. `↑↓` select, `Enter` run, `Esc` close. Sections: *Sessions* (open or start), *Focused tab · #n* (workspace only: Detach, Restart…, Stop…, Split right/down with…, Move tab to other group, Focus other group) and *Airlock* (New session…, Home or Image catalogue, All settings…, Toggle sidebar, Help & SSH access).
- **Avatar menu:** account and navigation only: name, role and login type; *All settings…* (theme, font, keys); Image catalogue; Keyboard shortcuts; Help & SSH access; Sign out (sessions keep running).
- **All settings…:** one page for Appearance (theme, with the same names as SSH §2.7), Terminal (font size, copy on select, paste behaviour), Keys (palette shortcut; the SSH detach prefix, §2.4), **SSH keys** (the key management window and rules from §2.8, plus the web-only fresh login modal before adding) and Account (login type, sign out everywhere). **Not designed yet**; it gets its own mockup round. Theme scope is Q22.
- **MOTD:** a toast at the centre-bottom, dismissable with ✕, shown again only when the message text changes. It never overlaps the warning toasts.
- Single-letter shortcuts (`R`, `N`) only work when the focus is **not** in a terminal.

### 3.1 Login

Approved design: [mockups/web/auth/APPROVED.md](../mockups/web/auth/APPROVED.md) (round 02). **Minimal text** is a rule for every auth screen: one-line messages, no explanations, no SSH hints on the login page, and never the word "break-glass" (the UI says *Local account*).

- **LDAP mode:** a centred card with *Username*, *Password* and **Sign in**. One form for directory and local accounts: an existing account is checked against its own provider only; an unknown username is checked against the directory.
- **OIDC mode:** **Sign in with <IdP>** (the provider's display name), and a folded **Local account** section with its own username/password form.
- **Errors** (one line, inside the card): *Wrong username or password.* · *This account is disabled.* (only for accounts an Airlock admin disabled, after a correct password; a disabled *directory* account gets the generic message, Q44) · *Can't reach <provider>. Try again later.* · *Sign-in with <IdP> failed. Try again.* · *This <IdP> account can't sign in to Airlock.* (its username belongs to another provider's account, Q39).

Whether the user lands on the home screen or directly in the workspace after login is open (Q25).

**Request access.** A person who authenticates successfully with the external provider but has **no Airlock account** sees the request page instead of the home screen (Q37):

```
Login OK, no account ─▶ 👋 You don't have access to Airlock yet ─▶ Request access ─▶ ✅ Request sent
                         (username, name, email; Reason (optional))
Next login while open ─▶ ⏳ Waiting for an admin · Requested 26 Nov.
Rejected              ─▶ 🚫 Your request was rejected · You can request again from 6 Dec. (+ the admin's note)
Expired (30 days)     ─▶ the form again, with "Your previous request expired."
```

If an admin approves the request while the page is open, reloading it shows ✅ *You have access* · *Sign in again to start.* · **Sign in** (not mocked up; same style).

**Provisioning (work item 05, not mocked up, same minimal style):**

- **Auto-provisioned:** a person who matches the auto-provisioning setting never sees the request page; the account is created during the sign-in and they land on the home screen.
- **Access requests switched off** (`auth.access_requests`): the sign-in fails with *You don't have access to Airlock. Ask an administrator.* (login page error box, also after SSO). A request session that was open when the switch went off shows 🚫 *You don't have access to Airlock* · *Ask an administrator.* · **Sign out** (state `closed`); a pending request keeps showing *Waiting for an admin*.
- **Unusable username** (the provider authenticated the person, but the name isn't a valid Airlock username even after the username mapping): *Your <provider> username “X” can't be used in Airlock. Ask an administrator.*
- **Sign out at the IdP:** with `idp_logout` configured, **Sign out** of an SSO session briefly shows *Signing you out…* and continues to the IdP's sign-out page, which returns to the login page. *Sign out everywhere* stays local.

The page can only show and submit the person's own request, and sign out. One open request per person; a new request is possible 7 days after a rejection. Approval creates the account, and the next login works normally.

### 3.2 Home screen

One centred column, the web twin of the SSH intro screen (§2.2):

```
┌ Airlock  Home ──── [🔍 Sessions, images, commands… Ctrl+Shift+Space] ── 🏠 1.2/10 GiB ─ (A) ┐
│                                                                                             │
│              Welcome back, alice                                                            │
│              2 of 3 sessions · home 1.2 / 10 GiB                                            │
│                                                                                             │
│              ┌ ▶ Resume #1 ansible:latest (deploy) ────────────────────── R ┐              │
│              ┌ ＋ New session…  ★ ansible:latest · ★ k8s-tools:latest ──── N ┐              │
│                                                                                             │
│              Your sessions (2/3)                                                            │
│              ● #1 ansible:latest   deploy        3d 2h        Open ▸                        │
│              ○ #2 db-clients:2.3                 ended · idle 8h   Recreate ▸               │
│                                                                                             │
│              Home ▬▬▬▬▬───────── 1.2 / 10 GiB                                               │
│              Same sessions over SSH: ssh alice@airlock.example.com                         │
└─────────────────────────────────────────────────────────────────────────────────────────────┘
```

- **Resume #n** reopens the last used session in the workspace (`R`). **New session…** opens the workspace with the New session picker (`N`). Session rows open a running session or **recreate** an ended one; an ended row also offers *Remove* (§1).
- **Idle warning:** inline on the Resume card, e.g. *stops in 25 min: no terminal attached for 7h 35m (idle-timeout 8h)* (§1.1).
- **Quota and session limit:** an inline red banner when home is ≥ 90 % full; *New session* is disabled with *Session limit reached (3/3)* when the limit is hit. (Home is not a terminal, so inline banners are fine here; the workspace uses toasts.)
- **Empty:** *Welcome, alice*, one line explaining session and home, and *New session…* as the main card. No session list.

### 3.3 Terminal workspace

```
┌ Airlock ────────── [🔍 Sessions, images, commands…] ────────── 🏠 1.2/10 GiB ── (A) ┐
│ Sessions        ⇤ │ ● #1 ansible:latest deploy ↑ ✕ │ ● #3 k8s-tools:latest ✕ │ ＋  ⋯ ◫ │
│ ● #1 ansible:latest│ alice@ansible:latest #1 ~ $                                       │
│ ○ #2 db-clients:2.3│                                                                    │
│ ● #3 k8s-tools     │                                                                    │
│ ＋ New session   N │                                                                    │
│                    │                                                                    │
│ ● #1 ansible deploy│                                                                    │
│ ⏏  ↻  ■ │ ◫  ⬓    │                                                                    │
│ ⌂ Home             │                                          ┌ ! #1 … stops in 25 min ┐│
│ 📦 Image catalogue │                                          │ Keep alive · Let it stop│
│ ? Help & SSH access│                                          └─────────────────────────┘│
└────────────────────┴────────────────────────────────────────────────────────────────────┘
```

- **Sidebar:** the *Sessions* list (state dot, `#n image:tag`, name, ↑ when a newer image exists), ＋ New session (`N`), the **session actions** block, then ⌂ Home · Image catalogue · Help & SSH access. A collapse button turns it into a 48 px icon rail. No favourites in the sidebar; favourites appear only at the top of the New session picker.
- **Session actions:** a caption (`● #1 ansible:latest deploy`, or *#3 k8s-tools:latest · right group* with two groups) and icon buttons **Detach · Restart… · Stop… │ Split right · Split down**, with tooltips (label, explanation, SSH equivalent such as `Ctrl-g q`; only keys that exist in §2.4, so no `Ctrl-g r` hint for Restart — the mockup shows one by mistake). Restart shows **↑** when a newer image exists. They act on the **focused group's active tab** and are **shown only when that tab is a running, attached session**. With two groups open, the split buttons are disabled. In the collapsed rail the buttons stack vertically.
- **Tabs:** **one tab = one attachment to one session** (§1). The tab is the session header: state dot, `#n image:tag`, name, ↑ (newer image), ⇄ SSH (taken over), pull % (starting). ✕ detaches; the session keeps running. Hovering a tab shows a card with state, image and version, update and limits. Right-click: Detach · Restart… · Stop… · Split right · Split down · Move to other group · Rename…. There is **no** terminal header bar and **no** footer status bar; the terminal fills the full height below the tab strip.
- **Editor groups (split, VS Code style):** each group has its own tab strip, its own ＋ (new session in this group) and group actions (⋯, ✕ close group). Side by side → two tab strips at the top; stacked → the lower group's strip sits in the middle. The focused group is highlighted; the unfocused one is dimmed and shows its actions on hover only. A 5 px sash resizes. **Max 2 groups in v1** (Q28).
  - Because a session has only one attachment, *Split right/down* **moves** the tab into a new group (VS Code would duplicate it). If it was the only tab in its group, the new group opens with a session picker.
  - Closing a group detaches its tabs (sessions keep running). Closing the last tab of a group closes the group.
- **Drag and drop:** with one group, dragging a tab to an edge half of the terminal splits (*#3 opens in a new group*). With two groups, dropping on the other group moves the tab there, with an insertion marker on its strip; edge zones are off.
- **New session:** a modal: image list (★ favourites first) → tag list (`latest` preselected with the version it points to; deprecated tags flagged with their end-of-life date; end-of-life tags disabled) → details → optional name. Opened from a group's ＋, the session opens in that group.
- **Starting:** a card in the new tab with the step list and pull progress; the tab shows the %.
- **Pull error:** a card with the failing step and a reference, and *Retry · Pick another image · Close tab*.
- **Taken over from SSH** (§1): a card over the dimmed terminal saying where and when the session was opened (*SSH at 14:02, client, source IP*) and that it keeps running, with **Take it back** · Close tab · Switch to another session. The tab shows ⇄ SSH.
- **Empty:** one *New session…* button, a note that favourites are in the picker, a palette tip and the SSH hint.
- **Warnings are floating toasts, bottom-right**, overlaying the terminal so it **never resizes**, and they never take keyboard focus from it. *Idle:* *#1 ansible:latest (deploy) stops in 25 min* with **Keep alive · open #1 in a tab** (v1 idle = no terminal attached, §1.1; Q29) / *Let it stop* / ✕. *Quota:* *Home is 94% full* with a meter, **Manage storage…** / *Remind me at 98%* / ✕. They stack upwards and stay until dismissed or resolved. Re-reminder thresholds and a stack cap are Q31.
- **Keys:** in the web terminal, `Ctrl-g` currently goes straight to the shell; whether the SSH prefix (§2.4) also works in the browser is Q24. Closing a browser tab detaches without a warning (Q26). `Ctrl+Shift+B` and `Alt+1/2` were rejected because they clash with browsers.
- **Not designed yet** (later rounds or in the same style during implementation): All settings… incl. theme picker; the Restart dialog with the *newer image* choice and Stop / Remove confirmations (reuse the wording of the SSH dialogs in [mockups/cli/ssh-main-menu/APPROVED.md](../mockups/cli/ssh-main-menu/APPROVED.md)); Rename; the session picker for a new empty group; Image catalogue, Help & SSH access and Keyboard shortcuts pages; connection lost / reconnecting.

Still planned for the workspace:

- **Clipboard integration** for copy and paste between the browser and the terminal (copy on select and paste behaviour in All settings…).
- **Theme and font settings**, saved per user (in All settings…; a quick font size control in the avatar menu is Q30).
- **SSH public key management** in All settings… › SSH keys (§2.8, Q27).
- **In-browser editor** (VS Code-like) for editing files in home. This is the largest web feature, so it may come after the PoC.

### 3.4 Later iterations

- Drag and drop upload, and download from a file browser for home and shared directories
- Saved snippets and a command library
- Read-only session sharing links

---

## 4. Image catalogue (user view)

Approved web design: [mockups/web/image-catalogue/APPROVED.md](../mockups/web/image-catalogue/APPROVED.md) (round 02, variant A *Console*). The SSH image picker is not re-designed yet; it gets search for long catalogues (stage C5).

- Browse approved images with a description, the included tools and the available tags. Images restricted to roles the user doesn't have are not shown. No image logos.
- **Web:** one dense **table**, list only (no cards). Sections: **★ Favourites** first (can be turned off), then the groups set by the admin; *Group by* group, registry or none.
  - Toolbar: search (`/`, matches name, description and tools), tool filter, *Group by*, *★ first*, and a **column chooser** (Description, Tools, Default tag, Tags, Registry; the image name is always shown).
  - The **Image** header sorts A–Z / Z–A **inside each section**; favourites and the group order stay put. Sort, columns, grouping and *★ first* are saved **per user on the server** (they follow the user to another browser; work item 08, E1).
  - **Group order** (E2): groups are listed A–Z; images without a group come last under *Other*. Grouped by registry: registries A–Z.
  - Keys: `/` search, `↑` `↓` move, `Enter` start, `f` favourite, `c` columns. Sections can be folded.
  - Every row has an always-visible, icon-only **▶ Start session** button in the accent colour (also `Enter`). It opens a **Start session** modal.
- **Start session modal:** the **3 newest approved tags** (by push time; a moving tag counts from when it last moved), then *Show all N tags*. `latest` is the default. Deprecated tags show a warning with their end-of-life date; end-of-life tags are struck through and can't be picked. A moving tag that is newer than one of the user's sessions says so (*↑ newer than your session #1*). Side panel: tools, image reference, registry, source/docs links, your sessions on this image; optional session name. Discovered (unapproved) tags never show.
- Users can mark **favourites**, which appear first in both SSH and the web.
- Deprecated tags can't be used for new sessions after their end-of-life date.
- **Newest** (work item 07): the push time is the image's build time (`created`) when plausible, else the time Airlock first saw it; on equal times moving tags come first. The catalogue API lists approved tags newest first, so the modal takes the first three.
- **Sessions on a deprecated tag** keep running and show *! deprecated · EOL &lt;date&gt;* (home, workspace sidebar, SSH session list); *Restart* / *Recreate* ask *Use &lt;newest&gt;* / *Keep &lt;tag&gt;* on web and SSH (work item 08, E4) and offer the newest usable tag of the image (the session API carries `tag_deprecated`, `tag_eol`, `newest_tag`; the restart request may switch the tag). After the end-of-life date the tag can't start sessions; its local image is removed once no session uses it.
- **Workspace New session modal** (work item 08): keeps its three columns (image · tag · name) and reuses the catalogue's search (name, description, tools), tool filter and the *3 newest tags + Show all* list.
- **Not in the approved design:** a per-tag changelog (earlier drafts listed one; a *What changed* diff of the `airlock.tools` labels was proposed in round 01 variant B and dropped with it). Later, if wanted.

---

## 5. Admin interface (web only)

| Area | Must-have functions |
|------|---------------------|
| **Users & roles** | Create, disable and delete users. Assign roles and permissions (`admin`, `image:custom`, `shared-dir:create`, …). Reset credentials (local accounts only; disabled for directory/IdP users). A **Provider** column shows *Local* or the external provider's name. **Add user** can create a local account (with password) or an **external user in advance** (username must match the directory/IdP username; no password), who can then log in without an access request. Admins **cannot view or revoke** a user's SSH keys (§2.8); to cut off access they disable the user, which blocks every login method. Key changes still show up in the audit log. An amber banner links to pending access requests. Provisioning tags (work item 05): *SCIM* in the managed column; status *disabled · by SCIM* / *disabled · by directory sync* and *deprovisioned* (deleted in the IdP; **Delete** removes the account and its home); roles *set by SCIM groups*. In *Edit*, SCIM-managed names and group-set roles are locked with a one-line hint. |
| **Access requests** | Own nav entry with a **count badge** of pending requests (in-app only; email/SNMP later, Q37). Tabs *Pending · Rejected · Expired · Approved*. Pending table: person (name, username, email), reason, requested, expires (amber within 7 days), **Reject…** / **Approve…**. Approve = dialog with roles (`user` pre-selected) → creates the account. Reject = dialog with an optional note shown to the person. Requests expire after 30 days. |
| **Login & keys** | Max SSH keys per user (default 10). There is no switch to turn off self-service keys. A read-only **Sign-in providers** view: local accounts and the external provider (LDAP or OIDC), what each is used for, user counts, and the provider's settings (secret **file paths** only, never secrets) with a reachability status. Providers are config-file only. **Provisioning** (work item 05, not mocked up): *Auto-provisioning* mode (*Off* · *Everyone <provider> accepts* (amber warning, roles for new accounts) · *By rules*) with an ordered rule table (#, rule, matches, roles; ↑ ↓ Edit Delete; *Add rule* dialog: name, type (LDAP group, LDAP filter, OU/subtree, token claim + allowed values, e-mail domain; only the provider's types), value, roles) and **Save**; *Access requests* on/off; **SCIM provisioning** (endpoint, token file, last request, counts, *Group → roles* mapping editor) or *Not configured*; **Directory sync** in LDAP mode (interval, recent runs with result and counts, **Run now**). Each value shows *Managed by config* when the config file sets it. |
| **Image catalogue** | Approved design: [image-catalogue APPROVED.md](../mockups/web/image-catalogue/APPROVED.md) (stage C). **Image table** with filter chips (*Discovered tags · Check problems · Manual metadata · Config*) and a banner for registry problems. **Add image**: pick a **registry** from a dropdown and type a **path** (suggestions from the registry's catalogue API where it exists); the Core reads the labels and pre-fills description, tools, version, source and docs, each **detected or overridden** (nothing detected: fill in by hand); pick a group and roles; approve discovered tags; set rules; a preview shows the image as one user-list row. **Image page**: discovered tags (*Approve · Ignore · Approve as tracked*), approved tags with audit hints (*auto-approved by rule …*), deprecate with an end-of-life date, rules with a dry run (shape: Q40, Q41), metadata overrides. A cross-image **discovered-tags inbox**. Restrict images to roles (optional). No logos. Tag states (work item 07): *approved*, *discovered* (waiting), *ignored* (ignore pattern or an admin; shown only as a count with the names on demand); *Unapprove* makes a tag ignored so a rule doesn't approve it again; an admin's *Undeprecate* sticks against the auto-deprecate rule. Config images (🔒) show discovered and rule-approved tags read-only. |
| **Registries** | Named registries / feeds (stage C), grouped by host: key, base URL with feed path, auth (anonymous, basic, token flow), write-only credentials, TLS / custom CA, connection status. One **modal** to add, edit or view a registry with *Test connection*. Config-file registries open read-only (*Managed by config*, credential shown as its file path). Adding and editing in the UI only when `registry.ui_managed` is on; UI-entered credentials are stored encrypted with a Core-only key (Q42, [Arch §6.1](03-architecture.md#61-registries)). If that key is lost, the registry's status reads *credentials unreadable, re-enter* and the admin enters the credential again in the modal. A registry used by images can't be removed (*n images use it*). |
| **Quotas** | Defaults and per-user or per-role overrides for home size (default 10 GiB), CPU and RAM per session (default 1 CPU / 2 GiB) and max sessions. |
| **Statistics** | Active sessions, usage per image, storage usage, logins over time. |
| **Session policy** | Disconnect/idle policy and timeout (§1.1), ended-session retention (Q8). |

Later: a live session overview with kill support, a storage expansion request queue, shared directory management, broadcast messages and MOTD, and maintenance mode.

Settings can be managed from **both a config file and the admin UI**. Anything set in the config file is shown as **locked** (*"Managed by config"*) in the UI. See [architecture §9](03-architecture.md#9-configuration).

---

## 6. Shared directories (nice to have)

- Admins, and users with the `shared-dir:create` permission, can create a shared directory. Admins can open this up to all users.
- The owner adds members with read-write or read-only access.
- Shared directories are mounted at `/shared/<name>` in the sessions of every member.
- Each directory has its own quota, managed by admins.
