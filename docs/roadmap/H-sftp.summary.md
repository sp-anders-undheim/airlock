# Stage H — SFTP/SCP to home (the short version)

> Status: **Draft v0.2** · Human edition · Planned · Full version: [H-sftp.md](H-sftp.md) · Resolves Q32

## What you get
- `sftp` and `scp` straight into **your home**, through the SSH gateway, **no session needed**.
- Lands with the right owner, respects your quota, and everything gets audited.

```mermaid
sequenceDiagram
  actor U as sftp client
  participant G as SSH gateway
  participant C as Core
  participant H as Transfer helper<br/>(home mounted, your UID)
  U->>G: sftp subsystem
  G->>C: relay stream
  C->>H: start helper, pipe bytes
  H-->>U: files in ~
  Note over H: removed when you disconnect
```

- The gateway still never touches volumes. The trust boundary stays intact.

## Not in H
- Web upload/download and a file browser. Shared directories come later, but H leaves room for them.

## Things you need to decide / look at
- Vendor `pkg/sftp` (into `airlock-init`, which has zero `x/*` dependencies today), or write our own? Decided when H starts.
- Needs E first (no DinD shortcut any more). With RWO homes the helper runs on your home's node.
