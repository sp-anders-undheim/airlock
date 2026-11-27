# Airlock — Overview (the short version)

> Status: **Draft v0.2** · Human edition · Full version: [01-overview.md](01-overview.md)

## The problem, in one breath
- 160 people, a few RHEL jump hosts, **everyone has root**. 🔥 *This is fine.* 🔥
- Everyone installs whatever they like, so patching is an archaeological dig.

## The fix
- Nobody logs in to the host. Ever.
- Everyone lands in **their own disposable container** made from an approved image (Ansible, k8s-tools, db-clients…).
- Break it? Hit **Restart** and get a fresh container. Your home folder survives, and your crimes don't.

```mermaid
flowchart LR
  U([You]) -->|SSH or browser| A[Airlock gateways]
  A --> S1[Your session #1<br/>ansible:latest]
  A --> S2[Your session #2<br/>db-clients:2.3]
  S1 & S2 --> H[(Your home<br/>persistent)]
  S1 & S2 -->|onward SSH, kubectl, DB…| T[Target systems]
```

## Goals (TL;DR)
- 🚪 Two doors, SSH and web, into the **same** sessions
- 🔒 Unprivileged containers, no root by default
- 📦 Curated, versioned images. Airlock **pulls** them and never builds them.
- 💾 Persistent home plus throwaway scratch per session
- 🔌 Pluggable login (static users now, LDAP/OIDC/SAML later)
- 🛠️ Admin UI for users, images, quotas and stats
- ☸️ DinD for development and the PoC, Kubernetes for production
- 🧾 Audit logs to the SIEM
- 🧘 Restarting the front-end doesn't kill sessions

## Not doing (yet)
- MFA, network restrictions, session recording, tcpdump, serial consoles
- High availability for the single-host setup (one VM is a single point of everything)
- Migrating old home directories. Fresh start, Marie Kondo style.

## Words we use
| Word | Means |
|------|-------|
| Session | Your running container (max 3 by default) |
| Home | Your persistent folder, the same in every image |
| Scratch | Big temporary space per session (10 GiB), gone when the session goes |
| Recreate / Restart | Fresh container from the image. Home is kept and scratch is wiped. |
| Storage pool | Where volumes live (just one in v1) |

## Things you need to decide / look at
- Long-form product name (Q5). "AirLTS" has a "Long Term Support" problem.
