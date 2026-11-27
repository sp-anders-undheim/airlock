# Airlock — Overview

> Status: **Draft v0.2** · Project name: **Airlock** (you pass through the airlock before reaching the target systems).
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

## 3. Goals

| # | Goal |
|---|------|
| G1 | Two ways in: **SSH** and **Web**, sharing one backend, with the same capabilities and the same sessions (Alternative C). |
| G2 | Users always work inside an **unprivileged container**, never on the host. No root by default. |
| G3 | A **curated image catalogue** with versioned tags. `latest` is the default, older tags can be pinned, and users can mark favourites. |
| G4 | **Persistent home** per user, mounted into every image, plus **ephemeral scratch** per session. |
| G5 | **Pluggable authentication**: static users first, then LDAP, OIDC and SAML/PingFederate later. |
| G6 | **Admin interface** for users and roles, the image catalogue, quotas and usage statistics. |
| G7 | **Pluggable runtime**: Docker-in-Docker (DinD) for local development and the PoC, Kubernetes for production. Both stacks are first-class. |
| G8 | **Auditability**: session lifecycle and outbound connection logs, forwarded to a SIEM. |
| G9 | **Airlock never builds images.** It only pulls approved images and starts containers from them. |
| G10 | **Sessions outlive the front-end.** Restarting or upgrading the gateways must not kill running sessions. |

## 4. Non-goals (for now)

- Not a PAM/privileged access vault. Credentials to target systems stay in the user's home (see open questions).
- Not a general-purpose dev environment or CI runner.
- No MFA, no per-role network restrictions and no session recording in v1. These are tracked in [open questions](04-open-questions.md).
- No packet capture (`tcpdump`) or other tools that need `NET_RAW` in v1.
- No serial console access.
- No high availability for the single-host (DinD) setup.
- No migration of existing home directories. Users start fresh.

## 5. Users & personas

| Persona | Typical work | Needs |
|---------|--------------|-------|
| **Linux/platform sysadmin** | SSH to servers, run Ansible, kubectl/helm, scripting | Ansible/K8s images, persistent `~/.ssh`, Git |
| **DBA** | Database clients, file transfers between zones | DB-client image, scratch space for dumps |
| **Airlock admin** | Operates Airlock itself | Admin UI, image catalogue, quotas, stats |

Typical session: a working day (a few hours). Work done from Airlock includes onward SSH, Ansible, kubectl/helm/cloud CLIs, network device access, DB clients, file transfer and ad-hoc scripting.

## 6. Core concepts (glossary)

| Term | Meaning |
|------|---------|
| **Image** | An approved container image with tools, for example `airlock/ansible:latest`. Follows the [image contract](03-architecture.md#6-image-contract). |
| **Catalogue** | The list of approved images and tags that an admin manages. |
| **Session** | A running container that belongs to one user and is created from one image. A user can have a limited number of sessions (default 3, configurable). |
| **Attachment** | A terminal connected to a session over SSH or the web. A session has **one active attachment**, and a new attach takes over the old one. |
| **Home** | The user's persistent volume (fixed default size, expandable by admins), mounted at `/home/<user>` in every session. |
| **Scratch** | Ephemeral volume per session (default 10 GiB) for unpacking and moving large files. Deleted with the session. |
| **Storage pool** | A storage backend (for example an NFS or block service) that volumes are created in. v1 supports **one pool**, but every volume records its pool so that more pools can be added later. |
| **Shared directory** | *(Nice to have)* A persistent directory that is owned by one user, shared with members and mounted into their sessions. |
| **Gateway** | The SSH and web front doors. They authenticate the user and proxy the terminal into the session. |
| **Runtime driver** | The pluggable backend that creates and runs containers (Docker API for DinD, Kubernetes). |
| **Recreate** | Removes a session's container and starts a new one from the image. The image is pulled, never built. Home is kept and scratch is wiped. |

## 7. Document map

1. **Overview** (this document)
2. [UX flows](02-ux-flows.md): what SSH users, web users and admins see and do
3. [Architecture](03-architecture.md): components, modules and the image contract (no language or framework yet)
4. [Open questions](04-open-questions.md): pinned decisions and later topics
