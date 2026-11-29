# Airlock — Overview

> Status: **Draft v0.6** (v0.6: G7 — Kubernetes only, DinD removed in stage E) · Project name: **Airlock** (you pass through the airlock before reaching the target systems).
> Spelling: `Airlock` in prose, `airlock` in code, CLI and container names. A long-form/product name (e.g. "Airlock Toolkit Service") is still open.

## 1. Problem statement

Today the admin zone is reached through a few long-lived RHEL jump hosts:

- ~160 users have access (peak ~30 concurrent, normally 10–15).
- Everyone has root/sudo, mainly to install packages.
- Hosts drift and are hard to patch because anyone can install anything.
- Ansible is pre-installed for those who need automation; users clone playbooks and run them manually.

This is a security problem (shared root on a host with access to the whole admin zone) and an operational problem (no reproducible tooling, painful patching).

## 2. Vision

Replace the jump hosts with a service where **users never log in to the host itself**. Instead, every login lands in a
**personal, disposable container** built from a **curated tooling image**, with a **small persistent home directory**.

- The host stays minimal, locked down and easy to patch.
- Tooling comes from versioned images, so it's reproducible and upgraded centrally.
- Users can still experiment inside their container, but nothing outside `~` survives the session.

Expected scale: up to about **40 users** of the new service (the old hosts had ~160 accounts), with peaks of ~30 concurrent sessions.

## 3. Goals

| # | Goal |
|---|------|
| G1 | Two ways in: **SSH** and **Web**, sharing one backend, with the same capabilities and the same sessions (Alternative C). |
| G2 | Users always work inside an **unprivileged container**, never on the host. No root by default. |
| G3 | A **curated image catalogue** with versioned tags. `latest` is the default, older tags can be pinned, and users can mark favourites. |
| G4 | **Persistent home** per user, mounted into every image. Home is the **only** persistent storage; everything else is lost when a session ends. |
| G5 | **Pluggable authentication**: static users first, then LDAP, OIDC and SAML/PingFederate later. |
| G6 | **Admin interface** for users and roles, the image catalogue, quotas and usage statistics. |
| G7 | **Kubernetes runtime** behind a pluggable driver interface: kind for development and CI, any conformant cluster in production. The Docker-in-Docker (DinD) driver of v1–v3 was removed in stage E (Q49). |
| G8 | **Auditability**: session lifecycle and outbound connection logs, forwarded to a SIEM. |
| G9 | **Airlock never builds images.** It only pulls approved images and starts containers from them. |
| G10 | **Sessions outlive the front-end.** Restarting or upgrading the gateways must not kill running sessions. (Sessions do **not** survive outages of the host, node or runtime; they end and the user can recreate them.) |
| G11 | **Minimal supply chain.** Standard library first, a tiny vendored dependency set, minimal base images (see [architecture §10](03-architecture.md#10-technology-dependencies--packaging)). |

## 4. Non-goals (for now)

- Not a PAM/privileged access vault. Credentials to target systems stay in the user's home (see open questions).
- Not a general-purpose dev environment or CI runner.
- No MFA, no per-role network restrictions and no session recording in v1. These are tracked in [open questions](04-open-questions.md).
- No packet capture (`tcpdump`) or other tools that need `NET_RAW` in v1.
- No serial console access.
- No high availability for the single-host setup.
- Running without Kubernetes (Docker/DinD support was dropped in stage E).
- Preserving anything outside home across a session end: no scratch volume, no saved container layer, no process checkpointing.
- SFTP/SCP in v1 (pinned for later, Q32).
- No migration of existing home directories. Users start fresh.

## 5. Users & personas

| Persona | Typical work | Needs |
|---------|--------------|-------|
| **Linux/platform sysadmin** | SSH to servers, run Ansible, kubectl/helm, scripting | Ansible/K8s images, persistent `~/.ssh`, Git |
| **DBA** | Database clients, file transfers between zones | DB-client image, room in home for dumps (admins can expand home) |
| **Airlock admin** | Operates Airlock itself | Admin UI, image catalogue, quotas, stats |

Typical session: a working day (a few hours). Work done from Airlock includes onward SSH, Ansible, kubectl/helm/cloud CLIs, network device access, DB clients, file transfer and ad-hoc scripting.

## 6. Core concepts (glossary)

| Term | Meaning |
|------|---------|
| **Image** | An approved container image with tools, for example `airlock/ansible:latest`. Follows the [image contract](03-architecture.md#6-image-contract). |
| **Catalogue** | The list of approved images and tags that an admin manages. |
| **Session** | A container that belongs to one user and is created from one image. States: `starting`, `running` (attached or detached) and `ended` (container removed, only the record is kept so the user can **Recreate** or **Remove** it). A user can have a limited number of non-ended sessions (default 3, configurable). |
| **Attachment** | A terminal connected to a session over SSH or the web. A session has **one active attachment**, and a new attach takes over the old one. |
| **Home** | The user's persistent volume (default **10 GiB**, expandable by admins), mounted at `/home/<user>` in every session. The only persistent storage. |
| **Storage backend** | The system that stores the bytes, for example TopoLVM, Longhorn or Dell PowerScale. Airlock doesn't manage it. |
| **Storage driver** | Airlock code that asks one kind of backend for volumes: `kubernetes` (PVCs through CSI) or `docker` (named volumes, dev only). |
| **Storage pool** | A named, configured connection to a backend through a driver, comparable to a database connection string. v1 supports **one pool**, but every volume records its pool so that more pools can be added later. |
| **Volume** | One home (or later shared) space in a pool, with a size limit. |
| **Shared directory** | *(Nice to have)* A persistent directory that is owned by one user, shared with members and mounted into their sessions. |
| **Gateway** | The SSH and web front doors. They authenticate the user and proxy the terminal into the session. |
| **SSH key** | A public key that a user registers in Airlock (SSH Options or web settings) to **log in to Airlock** over SSH. Not copied into sessions. See [UX §2.8](02-ux-flows.md#28-ssh-keys-shared-by-ssh-and-web). |
| **Runtime driver** | The pluggable backend that creates and runs containers (Kubernetes; a Docker API driver existed until v3). |
| **Recreate** | Starts a new container for a session from its image (same version, or the newer one if the tag has moved). The image is pulled, never built. Home is kept and everything else is fresh. **Restart** is the same thing for a running session. |
| **Ended** | A session whose container is gone: stopped by the user, by the idle policy, by an admin or by an outage. Never recreated automatically. |

## 7. Document map

1. **Overview** (this document)
2. [UX flows](02-ux-flows.md): what SSH users, web users and admins see and do
3. [Architecture](03-architecture.md): components, modules, the image contract, storage, and the technology and packaging decisions (§10)
4. [Open questions](04-open-questions.md): pinned decisions and later topics
5. [Roadmap](roadmap/README.md): the planned stages after the v1 PoC (lettered A, B, C…; implemented as v1, v2, … in any order)
