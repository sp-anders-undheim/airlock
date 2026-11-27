# Airlock — UX Flows (the short version)

> Status: **Draft v0.2** · Human edition · Full version: [02-ux-flows.md](02-ux-flows.md)

## Session lifecycle
```mermaid
stateDiagram-v2
  [*] --> Starting: create
  Starting --> Attached: attach (SSH/web)
  Attached --> Detached: disconnect / detach key
  Detached --> Attached: resume (takes over any other attachment)
  Detached --> Stopped: idle policy / user stop
  Stopped --> Starting: restart (recreate)
  Stopped --> [*]: remove (scratch gone, home safe)
```
- **One terminal per session.** Open it from the web while it's open in SSH and the web wins. SSH gets a polite *"taken over"* note.
- **Restart** recreates the container. If `latest` has moved, you're asked: *new shiny* or *same as before*?
- **When detached:** admins choose `stop-on-disconnect`, `idle-timeout` or `keep-running`. v1 counts "idle" as no terminal attached for X time.

## SSH
- `ssh alice@airlock` opens a **full-screen menu** (arrow keys): sessions, new, resume, restart, stop, remove, images, favourites.
- **New session:** pick an image, pick a tag (`latest` preselected), and you're in.
- **Detach key:** back to the menu, with the session still running. It has a default, and you can change it. It must not fight with tmux, screen, telnet, Cisco or k9s (a surprisingly crowded keyboard).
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
- The actual default detach key (Q6a). Good luck: every key combination is already taken.
- How long stopped sessions hang around (Q8).
