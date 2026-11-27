# Airlock — Open Questions & Pinned Topics

> Status: **Draft v0.4**. Each item gets resolved into the other docs once a decision is made.

## Decided

| # | Topic | Decision | Where |
|---|-------|----------|-------|
| Q1 | **Disconnect behaviour** | An admin-configurable policy (`stop-on-disconnect` / `idle-timeout` / `keep-running`), so behaviours can be tested in the PoC. v1 idle = "no terminal attached for X time". | [UX §1.1](02-ux-flows.md#11-disconnect-and-idle-policy) |
| Q6 | **Detach key** | A **prefix key followed by `q`**, which each user can change. Prefix twice sends it through, `prefix l` lists sessions, `prefix ?` gives help. No in-session `airlock detach` command. Changed from a single key, which was pressed twice to send it, when the CLI design was approved ([APPROVED.md](../mockups/cli/ssh-main-menu/APPROVED.md)). | [UX §2.4](02-ux-flows.md#24-inside-the-session) |
| Q6a | **Default detach key** | **`Ctrl-g`**, so `Ctrl-g q` detaches. Alternatives offered: `Ctrl-t`, `Ctrl-\`, `Ctrl-o`. `Ctrl-a`, `Ctrl-b`, `Ctrl-p` and `Ctrl-]` are blocked. `Ctrl-\` was rejected as the default because it needs AltGr on Nordic keyboards. Still to be validated with real users. | [UX §2.4](02-ux-flows.md#24-inside-the-session) |
| Q7 | **Config file vs admin UI** | The config file wins and locks the setting per key, and objects are marked `managed-by: config`. A UI value is kept as "shadowed" and restored when the key is removed from the config. Hot reload for the config file, env vars for bootstrap only. | [Arch §9](03-architecture.md#9-configuration) |
| Q12 | **Ping and traceroute** | Work without extra capabilities (unprivileged ICMP, UDP traceroute). No `NET_RAW` or `NET_ADMIN` in v1, and no tcpdump. | [Arch §4.4](03-architecture.md#44-network-capabilities) |
| Q13 | **Serial access** | Not needed. | — |
| Q14 | **High availability** | No HA for single host (DinD). On Kubernetes, sessions survive gateway restarts and upgrades. Wider HA is deferred. | [Arch §4.3](03-architecture.md#43-resilience-sessions-outlive-the-gateways) |
| — | **Restart semantics** | Restart recreates the container (pull, never build). When a moving tag has a newer image, the user chooses "use newer" or "keep current" (digest). | [UX §1](02-ux-flows.md#1-session-lifecycle-shared-by-ssh-and-web) |
| — | **SSH in sessions** | No SSH server in session containers. The OpenSSH client only. | [Arch §5–6](03-architecture.md#5-session--terminal-model) |
| — | **Docker mode** | DinD is the supported Docker mode (development and PoC). Kubernetes for production. | [Arch §4](03-architecture.md#4-runtime-drivers) |
| — | **Storage** | Storage pools provided by the stack. One pool in v1, and the data model records the pool per volume. S3 is ruled out for live volumes. | [Arch §7.1](03-architecture.md#71-storage-pools) |

## Open decisions

| # | Topic | Options / notes | Status |
|---|-------|-----------------|--------|
| Q2 | **SSH auth with SSO (OIDC/SAML)** | (a) SSH keys registered in the web UI after SSO, (b) device-code flow, (c) short-lived SSH certificates issued after web SSO, (d) LDAP password for SSH only. | Pinned |
| Q3 | **MFA** | Not in v1. Later it is delegated to the IdP for web, and SSH depends on Q2. | Pinned |
| Q4 | **Network egress policy** | Open to the whole admin zone in v1. Later per role or per image restrictions. | Pinned |
| Q5 | **Long-form/product name** | `Airlock` is the project name. Long form candidates: "Airlock Toolkit Service" (AirLTS). Note that "LTS" usually reads as "Long Term Support". | Open |
| Q7a | **Objects removed from the config file** | Delete them, or keep them and make them UI-managed? | Open |
| Q8 | **Stopped session retention** | How long a stopped session is kept before auto-removal (e.g. 7 days). | Open |
| Q9 | **Home expansion requests** | v1: an admin changes the quota. Later: a request and approval flow in the UI. | Open |
| Q10 | **Opt-in root images** | Which images, and which roles get them? `sudo` inside an unprivileged container only. | Open |
| Q11 | **Backups of home and shared volumes** | Needed, to an external system. Design deferred. | Pinned |
| Q15 | **Credentials in home** | Fine for v1. Later: SSH agent forwarding through the gateway, Vault/CyberArk integration, short-lived SSH certs to targets. | Pinned |
| Q16 | **Multiple storage pools: placement** | When more than one pool exists, how is a pool chosen for a new volume? Default pool plus admin assignment per user or role, least-used, or user choice. Tag pools for home, scratch or shared use? | Later |
| Q17 | **Multiple storage pools: removal** | *Cordon* (no new volumes, admin moves volumes by hand), *drain* (Airlock moves volumes, and the affected sessions must stop), or *block until empty*. Suggested: cordon first, automated drain later. | Later |
| Q18 | **Storage service choice** | Which in-stack storage service provides the pool (NFS server, Longhorn, OpenEBS, Rook-Ceph, …), and how are volume sizes enforced? | Open |
| Q19 | **Further Docker modes** | Host daemon with user-namespace remapping, rootless Docker, Podman. They use the same Docker API, so mostly testing and documentation. | Later |
| Q20 | **Extra idle conditions** | No keyboard input, no user processes, hard max session age, as configurable parameters. | Later |
| Q21 | **Network diagnostics toolkit** | An opt-in image with `NET_RAW` (tcpdump, mtr). Requires per-session network isolation first. | Later |
| Q22 | **Where the theme setting lives** | The SSH menu has themes (Default, Solarized, Nord, Gruvbox, Dracula, Monochrome) with Rich or Muted accents. Is the choice per user and shared with the web UI's theme setting (§3), or per device or connection? The approved web mockups ([user-main](../mockups/web/user-main/APPROVED.md)) already use the **same theme names as SSH**; the web picker lives in *All settings…*, which is not designed yet. Whether web also offers Rich/Muted accents is part of this question. | Open |
| Q23 | **Web command palette shortcut** | `Ctrl+Shift+Space` (only the Shift combination is intercepted, so `Ctrl+Space` reaches the shell). Does it work on real users' OS and IME setups (some use it to switch input method)? Fallback offered in settings: `Ctrl+Shift+L`. `Ctrl+Shift+B` and `Alt+1/2` were rejected (browser clashes). | Open |
| Q24 | **SSH prefix in the web terminal** | Should the web terminal also honour the detach prefix (`Ctrl-g q` detaches when the terminal has focus), or does `Ctrl-g` always go to the shell because the web has buttons? Currently: always to the shell. | Open |
| Q25 | **Landing page after web login** | Always the home screen ([UX §3.2](02-ux-flows.md#32-home-screen)), or straight into the workspace (e.g. when sessions are running, or as a user setting)? | Open |
| Q26 | **Closing a browser tab** | Closing the tab or window detaches (the session keeps running, per the disconnect policy) **without a warning**. OK, or ask with `beforeunload` while sessions are attached? | Open |
| Q27 | **SSH key management in the web UI** | Let users add and remove SSH public keys in the web UI (avatar menu or All settings…)? Ties into Q2 option (a). | Open |
| Q28 | **Max editor groups in v1** | 2 (as mocked up), or 3–4 (e.g. a 2×2 grid)? With a session limit of 3, more than 3 groups is pointless. | Open |
| Q29 | **Idle toast "Keep alive"** | Means "open the session in a tab" (v1 idle = no terminal attached, Q1), or a separate *Extend by 8h* without attaching? The latter is a new, admin-configurable policy feature. | Open |
| Q30 | **Quick font size control** | Keep a font size − / + in the avatar menu (handy when screen sharing), or only in All settings…? | Open |
| Q31 | **Toast reminders and stack cap** | Proposed re-reminders: idle at 5 min left, quota at 98 %. Cap the toast stack (e.g. 3 plus "+N more")? | Open |

## Later iterations (backlog)

- Web: drag and drop upload, file browser, saved snippets, read-only session share links
- Admin: live session overview with kill support, expansion request queue, shared directory management, MOTD and broadcast, maintenance mode
- Full session recording and file transfer audit
- Mapping IdP groups to roles
- Shared directories
- Multiple storage pools and connections to external storage
