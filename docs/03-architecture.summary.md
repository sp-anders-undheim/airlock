# Airlock — Architecture (the short version)

> Status: **Draft v0.2** · Human edition · Full version: [03-architecture.md](03-architecture.md)

## The big picture
```mermaid
flowchart LR
  ssh([SSH client]) --> sg[SSH Gateway<br/>menu + SFTP]
  web([Browser]) --> wg[Web Gateway<br/>UI + terminals]
  sg & wg --> core[Core / API]
  core --> auth[Auth modules<br/>static → LDAP/OIDC/SAML]
  core --> rt[Runtime driver<br/>DinD or Kubernetes]
  core --> st[Storage driver<br/>pool: home/scratch/shared]
  core --> db[(State store)]
  core --> audit[Audit → SIEM]
  rt --> sess[Session containers] --> targets[Target systems]
```
- **Gateways** only log you in and pipe your terminal into a container. No host shell for you, sorry.
- **Session containers run no SSH server.** They only have the SSH *client* for reaching targets.
- **Gateways and core keep no session state in memory**, so restarting or upgrading them doesn't kill sessions. You just reconnect.

## Runtimes
- **DinD** for development and the PoC: one Docker Compose stack, easy. If DinD restarts, all sessions go poof.
- **Kubernetes** for production: one pod per session, and the gateways can scale.

## Security defaults
- Non-root user, **all capabilities dropped**, `no-new-privileges`, CPU/RAM/PID limits.
- `ping` and `traceroute` work anyway (kernel magic, no capabilities needed). `tcpdump` doesn't, and that's on purpose for v1.

## Image contract (the rules for images)
- Has bash and coreutils, runs as any UID, doesn't care about its own entrypoint.
- SSH client yes, SSH server **no**.
- No setcap or setuid binaries (they break in locked-down containers).
- Comes from an approved registry, with immutable tags. `latest` is moved by a pipeline, not by Airlock.

## Storage
- **Storage pools**, provided by the stack (for example an NFS service). v1 has exactly **one**, but every volume remembers its pool for later.
- **No S3 for live home directories.** git and SSH keys would cry. S3 might suit backups later.

## Config: who wins?
```mermaid
flowchart TD
  F{In config file?} -->|yes| L[🔒 Config value wins<br/>UI value kept as 'shadowed']
  F -->|no| U[Editable in admin UI]
  L -->|removed from file| R[Shadowed UI value returns<br/>or built-in default]
```
- Environment variables are for bootstrap only (restart needed). The config file **hot-reloads**.

## Things you need to decide / look at
- What happens to *objects* removed from the config file (Q7a)?
- Which storage service provides the pool (Q18)? This is the next real blocker.
