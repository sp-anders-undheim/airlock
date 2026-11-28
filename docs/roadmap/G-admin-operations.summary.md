# Stage G — Admin operations (the short version)

> Status: **Draft v0.1** · Human edition · Planned · Full version: [G-admin-operations.md](G-admin-operations.md)

## What you get
- 👀 **Live session overview:** who runs what, attached or not, idle for how long, CPU/RAM. Filter, search, stop one or many ("everyone still on `base:1.0`, out you go").
- 🚧 **Maintenance mode:** blocks new sessions for non-admins, banner everywhere, optional scheduled "everyone out at 06:00".
- 📢 **Broadcast:** a message to everyone attached right now. Toast on the web; SSH shows it in the menu.

```mermaid
stateDiagram-v2
  [*] --> Normal
  Normal --> Maintenance: admin flips switch
  Maintenance --> Maintenance: new sessions blocked<br/>(admins exempt)
  Maintenance --> Normal: done patching ☕
```

## Not in G
- Session recording or watching someone's terminal. That needs a privacy discussion first.
- Home expansion requests (Q9).

## Things you need to decide / look at
- May a broadcast be printed **inside** someone's SSH terminal, or only in the menu? Being intrusive vs being noticed.
