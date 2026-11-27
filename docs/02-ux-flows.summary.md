# Airlock — UX Flows (the short version)

> Status: **Draft v0.3** · Human edition · Full version: [02-ux-flows.md](02-ux-flows.md)

## Session lifecycle
```mermaid
stateDiagram-v2
  [*] --> Starting: create
  Starting --> Attached: attach (SSH/web)
  Attached --> Detached: disconnect / Ctrl-g q
  Detached --> Attached: resume (takes over any other attachment)
  Detached --> Stopped: idle policy / user stop
  Stopped --> Starting: restart (recreate)
  Stopped --> [*]: remove (scratch gone, home safe)
```
- **One terminal per session.** Open it from the web while it's open in SSH and the web wins. SSH gets a polite *"taken over"* note.
- **Restart** recreates the container. If `latest` has moved, you're asked: *new shiny* or *same as before*?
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
- **SFTP/SCP** goes to your home directory, no session needed.

## Web
- Dashboard with session cards, plus a **New session** button.
- Tabs and split panes, clipboard, themes and fonts, and later a VS Code-ish editor.
- Later: drag and drop upload, file browser, snippets, share links.

## Admin UI
- Users and roles, image catalogue, quotas, session policy, stats.
- Settings from the config file show up 🔒 **"Managed by config"**.

## Shared directories (nice to have)
- Allowed users create `/shared/<name>`, add members (read-write or read-only), and it's mounted in everyone's sessions.

## Things you need to decide / look at
- Try `Ctrl-g q` with a few real users before it's set in stone. Q6a is decided, but needs testing.
- Is the SSH theme the same setting as the web theme (Q22)?
- How long stopped sessions hang around (Q8).
