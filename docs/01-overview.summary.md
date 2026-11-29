# Airlock — Overview (the short version)

> Status: **Draft v0.6** · Human edition · Full version: [01-overview.md](01-overview.md)

## The problem, in one breath
- 160 accounts, a few RHEL jump hosts, **everyone has root**. 🔥 *This is fine.* 🔥 (Realistically about 40 will use Airlock.)
- Everyone installs whatever they like, so patching is an archaeological dig.

## The fix
- Nobody logs in to the host. Ever.
- Everyone lands in **their own disposable container** made from an approved image (Ansible, k8s-tools, db-clients…).
- Break it? Hit **Restart** and get a fresh container. Your home folder survives, and your crimes don't.
- Host goes down? Your session **ends**. Home survives, everything else is gone, and you get a **Recreate** button. No necromancy.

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
- 💾 Persistent home (10 GiB). That's the *only* thing that persists.
- 🔌 Pluggable login (static users now, LDAP/OIDC/SAML later)
- 🛠️ Admin UI for users, images, quotas and stats
- ☸️ Kubernetes everywhere: kind on your laptop, a real cluster in production. DinD retired in stage E.
- 🧾 Audit logs to the SIEM
- 🧘 Restarting the front-end doesn't kill sessions
- 📦 Tiny supply chain: Go, standard library first, a handful of vendored dependencies

## Not doing (yet)
- MFA, network restrictions, session recording, tcpdump, serial consoles, SFTP (later, Q32)
- High availability for the single-host setup (one VM is a single point of everything)
- Running without Kubernetes. Saving anything outside home when a session ends.
- Migrating old home directories. Fresh start, Marie Kondo style.

## Words we use
| Word | Means |
|------|-------|
| Session | Your container (max 3 running by default). `starting → running → ended` |
| Ended | Container gone (stop, idle, outage). Only the record is left: Recreate or Remove it. |
| Home | Your persistent folder, the same in every image. The only thing that survives. |
| Recreate / Restart | Fresh container from the image. Home is kept, everything else is new. |
| SSH key | Your public key for logging in to Airlock. You add it yourself in Options or All settings…. |
| Backend / driver / pool / volume | The storage box / our code for it / one configured connection (one in v1) / your home |

## What's next
- See the [roadmap](roadmap/README.summary.md): stages are letters (A = v1, done), built as v2, v3… in whatever order makes sense. **B (auth providers) is v2.**

## Things you need to decide / look at
- Long-form product name (Q5). "AirLTS" has a "Long Term Support" problem.
