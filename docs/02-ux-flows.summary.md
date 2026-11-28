# Airlock — UX Flows (the short version)

> Status: **Draft v0.5** · Human edition · Full version: [02-ux-flows.md](02-ux-flows.md)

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
  intro -->|o| opts[Options: theme, accents, detach key]
  intro -->|?| help[Help]
  shell -->|Ctrl-g q| intro
```
- **Intro first, always:** *Resume #N* (last used), New session, Your sessions, Options, Help, Quit.
- **Your sessions** is the table you already liked. List views (images, Options, Help) use **split panes**.
- **Inside a session:** just your shell and one hint line. Zen mode.
- **Detach = `Ctrl-g` then `q`** (a prefix, changeable). `Ctrl-g Ctrl-g` sends `Ctrl-g` through.
- **Themes:** Default, Solarized, Nord, Gruvbox, Dracula, Monochrome × Rich/Muted accents. `Enter` applies, `R` reverts, no live preview.
- `Esc` and `q` both mean "back". On the intro, `q` quits.
- **Shortcuts for power users:** `ssh -t alice@airlock resume 2`, `… new ansible:2.15`, `… ls`
- **No SFTP/SCP in v1.** SFTP to your home is pinned for later (Q32). Move files from inside the session.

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
- **Avatar menu:** account + navigation. Theme, font and keys live in **All settings…**, which isn't designed yet (own round).
- **Home screen** = the SSH intro screen wearing a browser: Resume #n, New session…, Your sessions (n/3), home bar, SSH hint.
- **Workspace:** sidebar with sessions, **session action buttons** (Detach · Restart · Stop │ Split right · Split down, only for a running attached tab), then Home / Images / Help.
- **One tab = one session attachment.** The tab *is* the header; hover it for details, right-click for actions. No terminal header, no footer.
- **Splits = VS Code editor groups** (max 2 in v1), each with its own tab strip. Drag a tab to split or move it. Split *moves* the tab, because a session can't be attached twice.
- **Warnings are toasts** bottom-right (idle, quota), MOTD centre-bottom. The terminal never resizes for them. You're welcome.
- Also covered: new-session picker (deprecated / end-of-life tags), starting with pull %, pull error, "taken over from SSH".
- Icons are placeholders — the real thing gets a proper icon pack.
- Still to come: clipboard, theme/font settings, a VS Code-ish editor; later drag and drop upload, file browser, snippets, share links.

## Admin UI
- Users and roles, image catalogue, quotas, session policy, stats.
- Settings from the config file show up 🔒 **"Managed by config"**.

## Shared directories (nice to have)
- Allowed users create `/shared/<name>`, add members (read-write or read-only), and it's mounted in everyone's sessions.

## Things you need to decide / look at
- Try `Ctrl-g q` with a few real users before it's set in stone. Q6a is decided, but needs testing.
- Is the SSH theme the same setting as the web theme (Q22)?
- How long ended sessions hang around (Q8).
- The approved mockups still say "stopped" and "Start", and show 5 GiB homes. The docs win: read it as `ended`, *Recreate* and 10 GiB. The ended-session notice hasn't been mocked up.
- Nine fresh web questions, Q23–Q31: palette shortcut, `Ctrl-g` in the browser, landing page, closing a tab silently, SSH keys in the web, max groups, what *Keep alive* means, font size in the avatar menu, toast reminders. See [04-open-questions.md](04-open-questions.md).
- The mockup's Restart tooltip says *SSH: `Ctrl-g r`*, which doesn't exist. Drop the hint, or add the key on purpose.
