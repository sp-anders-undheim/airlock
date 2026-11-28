# Airlock — Open Questions & Pinned Topics

> Status: **Draft v0.7**. Each item gets resolved into the other docs once a decision is made. v0.7 adds Q35–Q43 from the [roadmap](roadmap/README.md) and links Q2, Q3 and Q32 to their stages.

## Decided

| # | Topic | Decision | Where |
|---|-------|----------|-------|
| Q1 | **Disconnect behaviour** | An admin-configurable policy (`stop-on-disconnect` / `idle-timeout` / `keep-running`), so behaviours can be tested in the PoC. v1 idle = "no terminal attached for X time". | [UX §1.1](02-ux-flows.md#11-disconnect-and-idle-policy) |
| Q6 | **Detach key** | A **prefix key followed by `q`**, which each user can change. Prefix twice sends it through, `prefix l` lists sessions, `prefix ?` gives help. No in-session `airlock detach` command. Changed from a single key, which was pressed twice to send it, when the CLI design was approved ([APPROVED.md](../mockups/cli/ssh-main-menu/APPROVED.md)). | [UX §2.4](02-ux-flows.md#24-inside-the-session) |
| Q6a | **Default detach key** | **`Ctrl-g`**, so `Ctrl-g q` detaches. Alternatives offered: `Ctrl-t`, `Ctrl-\`, `Ctrl-o`. `Ctrl-a`, `Ctrl-b`, `Ctrl-p` and `Ctrl-]` are blocked. `Ctrl-\` was rejected as the default because it needs AltGr on Nordic keyboards. Still to be validated with real users. | [UX §2.4](02-ux-flows.md#24-inside-the-session) |
| Q7 | **Config file vs admin UI** | The config file wins and locks the setting per key, and objects are marked `managed-by: config`. A UI value is kept as "shadowed" and restored when the key is removed from the config. Hot reload for the config file, env vars for bootstrap only. | [Arch §9](03-architecture.md#9-configuration) |
| Q12 | **Ping and traceroute** | Work without extra capabilities (unprivileged ICMP, UDP traceroute). No `NET_RAW` or `NET_ADMIN` in v1, and no tcpdump. | [Arch §4.4](03-architecture.md#44-network-capabilities) |
| Q13 | **Serial access** | Not needed. | — |
| Q14 | **High availability** | No HA for single host (DinD). On Kubernetes, sessions survive gateway restarts and upgrades. Wider HA is deferred. | [Arch §4.3](03-architecture.md#43-resilience-sessions-outlive-the-gateways-not-outages) |
| — | **Restart semantics** | Restart recreates the container (pull, never build). When a moving tag has a newer image, the user chooses "use newer" or "keep current" (digest). | [UX §1](02-ux-flows.md#1-session-lifecycle-shared-by-ssh-and-web) |
| — | **SSH in sessions** | No SSH server in session containers. The OpenSSH client only. | [Arch §5–6](03-architecture.md#5-session--terminal-model) |
| — | **Docker mode** | DinD is the supported Docker mode, for **development and the PoC only**. Every production deployment runs on Kubernetes, including single-host (single-node k3s with Longhorn at 1 replica). | [Arch §4](03-architecture.md#4-runtime-drivers) |
| — | **Storage terms** | *Backend* (stores the bytes, not managed by Airlock) · *driver* (Airlock code for one kind of backend) · *pool* (one configured connection, like a DB connection string) · *volume* (one home). v1 = **one pool**. Airlock creates, resizes and deletes volumes, never pools. Every volume records its pool. S3 is ruled out for live volumes. | [Arch §7.1](03-architecture.md#71-storage-pools) |
| Q18 | **Storage service** | Kubernetes: the `kubernetes` storage driver creates RWX PVCs in a StorageClass, so **any compatible CSI backend** works (dynamic provisioning, RWX, enforced size, online expansion). **Longhorn** is the default in-stack backend. `csi-driver-nfs` and `nfs-subdir` aren't compatible (no enforced size). Dev (DinD): `docker` driver with named volumes and **soft quotas**, because Longhorn can't run without Kubernetes. | [Arch §7.1](03-architecture.md#71-storage-pools) |
| — | **Scratch and persistence** | **Home is the only persistent storage.** No scratch volume. Everything outside home (container layer, `/tmp`, processes, scrollback) is lost when a session ends. Default home size raised to **10 GiB**. | [Arch §7](03-architecture.md#7-storage-layout-inside-a-session), [UX §1](02-ux-flows.md#1-session-lifecycle-shared-by-ssh-and-web) |
| — | **Session states and outages** | `starting → running (attached/detached) → ended`. **Stop** ends the session (container removed). Outages, idle timeouts and admin stops also end sessions, with a recorded reason. **Never auto-recreated**: on reconnect the user is offered **Recreate**. **Remove** is only available on ended sessions. Ended sessions don't count toward the session limit. | [Arch §5.1](03-architecture.md#51-session-states), [UX §1](02-ux-flows.md#1-session-lifecycle-shared-by-ssh-and-web) |
| — | **Language** | **Go**, standard library first. | [Arch §10.1](03-architecture.md#101-language-go) |
| — | **Dependency policy** | Standard library wherever possible, even at the cost of more code. Every dependency is vendored and justified. v1: `golang.org/x/crypto` (SSH, password hashing) and `lib/pq`. No Docker SDK, no `client-go`. Own WebSocket, TUI and config comment stripper. | [Arch §10.2](03-architecture.md#102-dependency-policy-standard-library-first) |
| — | **Web frontend** | Vanilla HTML/CSS/JS, no build step, no framework. xterm.js (+ fit addon) vendored. | [Arch §10.2](03-architecture.md#102-dependency-policy-standard-library-first) |
| — | **Packaging** | One repo, one version tag, **separate images**: `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway`, `airlock-init`. Only the Core holds DB and runtime credentials. Base image `scratch` or distroless static. | [Arch §10.3](03-architecture.md#103-packaging-one-repo-separate-images) |
| — | **State store** | PostgreSQL in every deployment. | [Arch §2](03-architecture.md#2-components) |
| — | **Config file format** | JSON with `//` and `/* */` comments. Env vars stay bootstrap-only. | [Arch §9](03-architecture.md#9-configuration) |
| Q27 | **SSH key management** | Users manage their own **login** public keys in both UIs: SSH Options › SSH keys and web All settings… › SSH keys. Stored in PostgreSQL, not the config file; never copied into sessions. **New and Delete only, no Edit.** New = paste → validate (frontend check plus authoritative Core check) → title pre-filled from the key comment → added. Allowed: ed25519, ECDSA, RSA ≥ 2048, FIDO `sk-*`; DSA, certificates, options and private keys are rejected. Duplicates are rejected per user only. Max 10 per user (configurable). The list shows SHA256 fingerprint, added date and last used (time and IP). The web asks for a fresh login in a modal before adding; SSH doesn't. Deleting the last login method only warns. Admins can't view or revoke keys (they disable the user); adds and deletes are audited. No expiry (Q34), no `keys` CLI shortcut, no admin switch to turn off self-service. | [UX §2.8](02-ux-flows.md#28-ssh-keys-shared-by-ssh-and-web), [Arch §3.1](03-architecture.md#31-user-managed-ssh-keys) |

## Open decisions

| # | Topic | Options / notes | Status |
|---|-------|-----------------|--------|
| Q2 | **SSH auth with SSO (OIDC/SAML)** | (a) SSH keys registered in the web UI after SSO, (b) device-code flow, (c) short-lived SSH certificates issued after web SSO, (d) LDAP password for SSH only. **(a) is the v1 route**, via self-service keys (Q27). (b) and (c) stay candidates for later. Roadmap stage [B](roadmap/B-auth-providers.md) brings **(d) into scope** for users whose provider is LDAP. | Pinned |
| Q3 | **MFA** | Not in v1. Later it is delegated to the IdP for web, and SSH depends on Q2. Stage [B](roadmap/B-auth-providers.md): OIDC web logins get the IdP's MFA; no MFA inside Airlock. | Pinned |
| Q4 | **Network egress policy** | Open to the whole admin zone in v1. Later per role or per image restrictions. | Pinned |
| Q5 | **Long-form/product name** | `Airlock` is the project name. Long form candidates: "Airlock Toolkit Service" (AirLTS). Note that "LTS" usually reads as "Long Term Support". | Open |
| Q7a | **Objects removed from the config file** | Delete them, or keep them and make them UI-managed? | Open |
| Q8 | **Ended session retention** | How long an ended session stays in the list before it is removed automatically (e.g. 7 days). Only metadata is kept, since the container is already gone. | Open |
| Q9 | **Home expansion requests** | v1: an admin changes the quota. Later: a request and approval flow in the UI. | Open |
| Q10 | **Opt-in root images** | Which images, and which roles get them? `sudo` inside an unprivileged container only. | Open |
| Q11 | **Backups of home and shared volumes** | Needed, to an external system. Design deferred. Candidate for the default stack: Longhorn's backup target (S3-compatible or NFS). | Pinned |
| Q15 | **Credentials in home** | Fine for v1. Later: SSH agent forwarding through the gateway, Vault/CyberArk integration, short-lived SSH certs to targets. | Pinned |
| Q16 | **Multiple storage pools: placement** | When more than one pool exists, how is a pool chosen for a new volume? Default pool plus admin assignment per user or role, least-used, or user choice. Tag pools for home or shared use? | Later |
| Q17 | **Multiple storage pools: removal** | *Cordon* (no new volumes, admin moves volumes by hand), *drain* (Airlock moves volumes, and the affected sessions must stop), or *block until empty*. Suggested: cordon first, automated drain later. | Later |
| Q19 | **Further Docker modes** | Host daemon with user-namespace remapping, rootless Docker, Podman. They use the same Docker API, so mostly testing and documentation. | Later |
| Q20 | **Extra idle conditions** | No keyboard input, no user processes, hard max session age, as configurable parameters. | Later |
| Q21 | **Network diagnostics toolkit** | An opt-in image with `NET_RAW` (tcpdump, mtr). Requires per-session network isolation first. | Later |
| Q22 | **Where the theme setting lives** | The SSH menu has themes (Default, Solarized, Nord, Gruvbox, Dracula, Monochrome) with Rich or Muted accents. Is the choice per user and shared with the web UI's theme setting (§3), or per device or connection? The approved web mockups ([user-main](../mockups/web/user-main/APPROVED.md)) already use the **same theme names as SSH**; the web picker lives in *All settings…*, which is not designed yet. Whether web also offers Rich/Muted accents is part of this question. | Open |
| Q23 | **Web command palette shortcut** | `Ctrl+Shift+Space` (only the Shift combination is intercepted, so `Ctrl+Space` reaches the shell). Does it work on real users' OS and IME setups (some use it to switch input method)? Fallback offered in settings: `Ctrl+Shift+L`. `Ctrl+Shift+B` and `Alt+1/2` were rejected (browser clashes). | Open |
| Q24 | **SSH prefix in the web terminal** | Should the web terminal also honour the detach prefix (`Ctrl-g q` detaches when the terminal has focus), or does `Ctrl-g` always go to the shell because the web has buttons? Currently: always to the shell. | Open |
| Q25 | **Landing page after web login** | Always the home screen ([UX §3.2](02-ux-flows.md#32-home-screen)), or straight into the workspace (e.g. when sessions are running, or as a user setting)? | Open |
| Q26 | **Closing a browser tab** | Closing the tab or window detaches (the session keeps running, per the disconnect policy) **without a warning**. OK, or ask with `beforeunload` while sessions are attached? | Open |
| Q28 | **Max editor groups in v1** | 2 (as mocked up), or 3–4 (e.g. a 2×2 grid)? With a session limit of 3, more than 3 groups is pointless. | Open |
| Q29 | **Idle toast "Keep alive"** | Means "open the session in a tab" (v1 idle = no terminal attached, Q1), or a separate *Extend by 8h* without attaching? The latter is a new, admin-configurable policy feature. | Open |
| Q30 | **Quick font size control** | Keep a font size − / + in the avatar menu (handy when screen sharing), or only in All settings…? | Open |
| Q31 | **Toast reminders and stack cap** | Proposed re-reminders: idle at 5 min left, quota at 98 %. Cap the toast stack (e.g. 3 plus "+N more")? | Open |
| Q32 | **SFTP to home and shared volumes** | SFTP/SCP through the SSH gateway into the user's home (and later shared directories), without a running session. Not in v1. Candidate library: `github.com/pkg/sftp`. SFTP into a session's ephemeral filesystem was rejected. Planned as roadmap stage [H](roadmap/H-sftp.md). | Pinned |
| Q33 | **Offloading home data to a data lake** | Nice to have, not a requirement: tiering or offloading home data to enterprise storage (e.g. Dell PowerScale or ObjectScale). Possible routes: an enterprise CSI StorageClass as the pool, or a backup target (Q11). | Later |
| Q34 | **SSH key expiry and stricter key policy** | No expiry in v1 (Q27). Later options: an optional expiry date per key, an admin-set maximum key age, automatic cleanup of keys unused for N days, raising the RSA minimum from 2048 to 3072, or allowing only FIDO keys for some roles. | Later |
| Q35 | **LDAP client library** | Our own minimal client (BER, bind, search, StartTLS/LDAPS) or vendored `github.com/go-ldap/ldap/v3` (+ `go-asn1-ber`). Evaluated during stage [B](roadmap/B-auth-providers.md) against Arch §10.2. | Open |
| Q36 | **Auth simulator for the dev stack** | Keycloak + OpenLDAP, Keycloak + glauth/lldap, Dex + glauth, or Samba AD DC + Keycloak, as an opt-in compose profile `auth-sim`. Pros and cons in [B §B5](roadmap/B-auth-providers.md#b5-auth-simulation-in-the-dev-stack). Suggested: Samba AD DC + Keycloak. | Open |
| Q37 | **Access request details** | Users who authenticate with an external provider but have no account request access, and admins approve (with roles) or reject (decided for B). Open: who is notified and how, the default role offered on approval, expiry of stale requests, rate limiting. | Open |
| Q38 | **UID/GID for directory users** | Use AD/LDAP `uidNumber`/`gidNumber` when present, or always allocate from Airlock's `user_uid_seq`? Affects home ownership and files exchanged with other systems. | Open |
| Q39 | **Username collisions across providers** | A static `admin` and an AD `admin`; the same person via LDAP and OIDC (linking); how the local break-glass admin is protected from being shadowed. | Open |
| Q40 | **Auto-approve rule for tags** | A tag pattern (e.g. `^\d+\.\d+\.\d+$`), tracked moving tags (`latest`, `production`), both, or something else; per image or per registry. Stage [C](roadmap/C-image-catalogue.md). | Open |
| Q41 | **Auto-deprecation rule for tags** | Keep the newest N, deprecate by age, or both; default grace period before end of life; effect on running sessions on a newly deprecated tag. Stage [C](roadmap/C-image-catalogue.md). | Open |
| Q42 | **Key for encrypted registry credentials** | Admins may enter registry credentials in the UI (when the config flag allows UI-managed registries); they are stored encrypted in PostgreSQL (decided for C). Open: where the key lives (file, Kubernetes Secret), rotation, and what happens when it is lost. | Open |
| Q43 | **VM isolation on a mixed cluster** | Production nodes are a mix of bare metal and VMs. Per-node-pool `RuntimeClass`, nested virtualization, or bare-metal-only nodes for sessions? Research stage [X](roadmap/X-workspace-virtualization.md). | Open |

## Later iterations (backlog)

- Web: drag and drop upload, file browser, saved snippets, read-only session share links
- Admin: live session overview with kill support, expansion request queue, shared directory management, MOTD and broadcast, maintenance mode
- Full session recording and file transfer audit
- Mapping IdP groups to roles
- Shared directories
- Multiple storage pools and connections to external storage
