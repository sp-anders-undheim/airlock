# Airlock — Architecture (conceptual)

> Status: **Draft v0.2**. This document is deliberately free of language and framework choices.

## 1. Component overview

```
                 ┌──────────────────────── Airlock host / cluster ───────────────────────┐
  SSH client ───▶│ SSH Gateway ─┐                                                          │
  (ssh/sftp)     │  (menu TUI,  │                                                          │
                 │   SFTP)      │     ┌──────────────┐    ┌────────────────┐               │
                 │              ├────▶│ Core / API   │───▶│ Runtime driver │──▶ [session   │──▶ Target
  Browser ──────▶│ Web Gateway ─┘     │ (sessions,   │    │ Docker | K8s   │     containers]│    systems
  (HTTPS/WS)     │  (UI, terminal     │  catalogue,  │    └────────────────┘       │        │   (admin zone)
                 │   over WebSocket,  │  quotas,     │    ┌────────────────┐       │        │
                 │   admin UI)        │  audit)      │───▶│ Storage driver │──▶ home / scratch
                 │                    └──────┬───────┘    └────────────────┘   / shared vols │
                 │                           │  ┌──────────────┐                             │
                 │                           ├─▶│ Auth modules │ static | LDAP | OIDC | SAML │
                 │                           │  └──────────────┘                             │
                 │                           ├─▶ State store (users, sessions, catalogue…)   │
                 │                           └─▶ Audit/event sink ──▶ SIEM (syslog/…)        │
                 └──────────────────────────────────────────────────────────────────────────┘
```

**Key principle:** users never get a shell on the host. Both gateways only (1) authenticate, (2) talk to the Core and (3) proxy a TTY stream into a container.

## 2. Components

| Component | Responsibility |
|-----------|----------------|
| **SSH Gateway** | Purpose-built SSH server (not the host's `sshd`). Authenticates through the auth modules, renders the menu TUI, handles shortcuts and proxies the PTY into the session through the runtime API. Also serves SFTP backed by the user's home volume. **Session containers run no SSH server.** |
| **Web Gateway** | Serves the user and admin UI. Streams terminals over WebSocket. Handles browser login, including SSO redirects later. |
| **Core / API** | The single source of truth for users, roles, sessions, images, quotas and favourites. Enforces limits and policy. Both gateways use the same API, which keeps SSH and web consistent. |
| **Auth modules** | Pluggable providers behind one interface (see §3). |
| **Runtime driver** | Creates, starts, stops, removes, attaches to and lists containers, and applies CPU/RAM limits and mounts (see §4). |
| **Storage driver** | Provisions and resizes home, scratch and shared volumes in a **storage pool** and reports their usage (see §7.1). |
| **State store** | Persistent metadata such as users, sessions and the catalogue. It does not hold the users' files. |
| **Audit sink** | Structured events (login, session create/attach/stop, outbound connections) sent to a local log and a SIEM forwarder. |
| **Reaper** | A background job that enforces idle timeouts, cleans up stopped sessions and removes images that have reached end of life. |

## 3. Authentication & authorization modules

```
AuthProvider
  ├─ capabilities: { password, publickey, web_redirect, groups }
  ├─ authenticate_password(user, pw)        → Identity | fail
  ├─ authenticate_publickey(user, key)      → Identity | fail
  ├─ begin_web_login() / complete_web_login → Identity | fail   (OIDC/SAML)
  └─ lookup(user)                           → Identity (+ groups)
```

- **v1:** a `static` provider. Users are defined in config or the admin UI, with a password hash and/or SSH public keys.
- **Later:** `ldap`, `oidc` and `saml` (PingFederate). Several providers can be chained, for example a local break-glass admin plus LDAP.
- **Authorization** is **managed inside Airlock** (admin UI), with roles mapped to permissions. Mapping IdP groups to roles can come later.
- The "SSH + SSO" problem (no password to check when using OIDC/SAML) is pinned in the open questions. Candidate solutions are SSH keys registered through the web UI, a device-code flow and short-lived SSH certificates.

Example permissions: `session:use`, `image:custom`, `shared-dir:create`, `admin:users`, `admin:images`, `admin:quotas`, `admin:stats`.

## 4. Runtime drivers

One interface, two implementations. **Both are first-class**: DinD keeps local development simple, and Kubernetes is the production target.

```
RuntimeDriver
  create(session_spec) · start · stop · remove · attach(tty) · exec · list · stats · pull
session_spec = { image@digest, user uid/gid, cpu, memory, mounts[home, scratch, shared…], env, labels }
```

Airlock never builds images. It only pulls them and starts containers.

### 4.1 Docker driver (DinD)

- The Docker driver only talks to the **Docker API**. Where the daemon runs is a deployment choice, not separate code.
- **Supported mode: Docker-in-Docker (DinD)**, for local development and the PoC. A Docker Compose stack contains the Airlock components, a `docker:dind` daemon and the storage service(s).
  - Only the Airlock core talks to the DinD daemon. The gateways and session containers can never reach the Docker API.
  - Known limitations: the DinD container is privileged, **all sessions die if the DinD container restarts**, and storage that is overlay on overlay is slower.
- *Future, not yet supported:* host daemon with user-namespace remapping, rootless Docker, Podman. All of them use the same Docker API.
- Session containers run with:
  - a non-root UID that matches the user
  - `--cap-drop=ALL` with no capabilities added back in v1
  - `no-new-privileges`
  - a read-only root filesystem where the image allows it
  - CPU, memory and PID limits

### 4.2 Kubernetes driver

| Concept | Docker (DinD) | Kubernetes |
|---------|---------------|------------|
| Session | Container | Pod (one per session) in a dedicated namespace |
| Home | Volume in the storage pool | PVC per user (RWX if sessions can run on different nodes) |
| Scratch | Volume in the storage pool | PVC/ephemeral volume in the storage pool |
| Storage pool | Compose-provided storage service | StorageClass (in-stack service or external CSI later) |
| Limits | `--cpus`, `--memory` | requests/limits, ResourceQuota |
| Hardening | cap-drop, `no-new-privileges` | Pod Security "restricted", runAsNonRoot, seccomp |
| Unprivileged ping | Default in Docker (`net.ipv4.ping_group_range`) | Set the safe sysctl `net.ipv4.ping_group_range` on the pod |
| Network policy (later) | Docker networks / iptables | NetworkPolicy |
| Attach | Docker attach/exec API | `pods/attach` / `exec` |

### 4.3 Resilience: sessions outlive the gateways

- Gateways and core **keep no session state in memory**. Everything lives in the state store and the runtime, where session containers and pods are found by their labels.
- If a gateway crashes or is upgraded, only the **attachments** drop. Sessions keep running, and users simply resume.
- On Kubernetes, gateways can run as several replicas behind a load balancer. All SSH gateway replicas must share the **same SSH host key**, otherwise users get host key warnings.
- Single host (DinD): there is no high availability. Gateway restarts are safe, but a restart of the DinD daemon or the host kills all sessions.

### 4.4 Network capabilities

| Tool | Needs | v1 |
|------|-------|----|
| `ping` | Nothing, if the kernel allows unprivileged ICMP (`ping_group_range`) and the binary has **no** file capabilities or setuid bit | ✅ |
| `traceroute` (default UDP mode) | Nothing | ✅ |
| `traceroute -I/-T`, `mtr`, `tcpdump` | `NET_RAW` | ❌ Not in v1 |
| *(none of the above)* | `NET_ADMIN` | Never needed. It's for changing interfaces, routes and firewall rules. |

`NET_RAW` is only safe with **per-session network isolation**. On a network shared with other sessions, raw sockets make it possible to spoof traffic (for example ARP) and intercept other users' sessions.

## 5. Session & terminal model

- Each session container runs a small **init plus a persistent terminal multiplexer process** (or Airlock's own equivalent). The shell therefore survives detach, and a re-attach (SSH ↔ web) reconnects to the same shell.
- Only **one attachment** at a time. A new attach takes over the old one, and the old client gets a message.
- The hostname and prompt show the image and session number.
- **No SSH server inside the session.** The gateway reaches the shell through the runtime API (attach/exec). Images only need the SSH *client*, to reach target systems.
- A session records the exact **image digest** it was started from. This is what makes "Restart → keep current version" possible when the tag has moved.

## 6. Image contract

Any image in the catalogue, including custom images, must follow this contract so Airlock can run it predictably. A separate "How to build an Airlock image" guide will cover it in detail.

| # | Requirement |
|---|-------------|
| C1 | Linux image with `bash` (or `sh`) and `coreutils`. |
| C2 | Works with an **arbitrary non-root UID/GID** injected at runtime. Airlock creates the passwd entry and sets `HOME=/home/<user>`. |
| C3 | No required `ENTRYPOINT`/`CMD` behaviour. Airlock overrides it with its own init. |
| C4 | Doesn't write outside `/home/<user>`, `/scratch` and `/tmp` at runtime, so it works with a read-only root filesystem. |
| C5 | Labels: `airlock.image=true`, `airlock.description`, `airlock.tools` (a list), and `airlock.root=optional` if it is an opt-in sudo image. |
| C6 | Pushed to an **approved internal registry**. Custom paths outside it require the `image:custom` permission. |
| C7 | Built and patched regularly by an **image pipeline outside Airlock**. Tags are immutable, and the pipeline moves `latest`. |
| C8 | Includes the OpenSSH **client**. It must **not** run an SSH server. |
| C9 | `ping` (and similar tools) must work **without** file capabilities or setuid. In a container with all capabilities dropped, a binary with file capabilities fails to run. |

**Root:** there is no root by default. Selected *opt-in* images may allow `sudo` **inside** the container. The container is still unprivileged, and the extra permission is granted per role.

## 7. Storage layout inside a session

| Path | Type | Lifetime | Default size |
|------|------|----------|--------------|
| `/home/<user>` | Persistent, per user, same in every image | Until the user is deleted | Fixed (e.g. 5 GiB), admin-expandable |
| `/scratch` | Ephemeral, per session | Deleted with the session | 10 GiB, adjustable |
| `/shared/<name>` | Persistent, shared *(nice to have)* | Until removed | Per directory |
| everything else | Container layer | Lost on restart or remove | n/a |

Credentials for target systems (`~/.ssh`, kubeconfigs, vault files) live in home for v1.

### 7.1 Storage pools

- A **storage pool** is a storage backend that volumes are created in. Each pool has a name, a type (for example NFS or block), a capacity and connection details.
- Pools are **provided by the Airlock stack itself**:
  - **DinD:** a storage service (for example an NFS server) defined in Docker Compose.
  - **Kubernetes:** an in-stack storage service exposed as a StorageClass.

  Connecting to external systems (an enterprise NAS, Ceph, cloud CSI) should be possible later.
- **v1 supports exactly one pool**, used for home, scratch and shared volumes. Every volume still **records which pool it lives in**, so that multiple pools can be added later without changing the data model.
- Later (see open questions Q16–Q17): multiple pools, rules for picking a pool for a new volume, tagging pools for home, scratch or shared use, and taking a pool out of service.
- The pool type must enforce **volume size limits** (quotas), because sizes are part of the user's quota.
- Pools must behave like a normal filesystem (correct file permissions, file locking, atomic rename). **Object storage such as S3 is not suitable** for live volumes, because SSH keys, git and many tools rely on that behaviour.

### 7.2 Backups

Backups of home and shared volumes will be needed. They should go to an **external system**, separate from the pools. The design is deferred (Q11).

## 8. Audit & observability

v1 events, all structured and forwarded to the SIEM:

- Login success and failure (user, source IP, channel, auth provider)
- Session create, attach, detach, takeover, stop, restart and remove (user, image@tag, session id)
- **Outbound connections** (user, session, destination IP:port, time). These come from the container network layer (for example conntrack or flow logs on the session network), so users can't bypass them.
- Admin actions (user, role, quota and catalogue changes)

Later: full session recording (asciicast) and file transfer logging.

## 9. Configuration

Settings come from three places, which keeps Airlock GitOps-friendly:

| Source | Used for | Reloadable without restart? |
|--------|----------|-----------------------------|
| **Environment variables** | Bootstrap only: state store connection, listen addresses, path to the config file | No, a restart is needed |
| **Config file** (mounted file or ConfigMap) | Anything an operator wants to manage in Git: auth providers, runtime driver, registry allow-list, defaults, quotas, policies, users, images… | **Yes, hot reload** by watching the file and/or on `SIGHUP`. A mounted ConfigMap updates within about a minute (not when mounted with `subPath`). |
| **Admin UI** (stored in the state store) | Everything that isn't set in the config file | Takes effect immediately |

### 9.1 Precedence rules

1. **The config file always wins.** A setting defined in the config file is **locked** in the admin UI and shown as *"Managed by config"*.
2. **Locking works per setting and per object:**
   - Scalar settings (for example `session.idle_timeout`) are locked one by one.
   - Objects defined in the config file (for example an image entry or a user) are marked `managed-by: config` as a whole. Admins can still add *other* objects in the UI.
3. **Set in the UI first, then added to the config file:** the config value takes over immediately. The previous UI value is **kept as "shadowed"** (shown greyed out in the UI), and the change is written to the audit log.
4. **Removed from the config file:** the setting becomes editable again and falls back to its **shadowed UI value if one exists**, otherwise to the built-in default.
5. Every change, whether from a config reload or the UI, writes an audit event that records its source.

Open: what happens to *objects* (not settings) that are removed from the config file? Should they be deleted, or kept and become UI-managed? (Q7a)

Secrets in the config file, such as an LDAP bind password, should be **references** to secret files or Kubernetes Secrets, not inline values.
