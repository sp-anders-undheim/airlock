# Airlock — UX Flows

> Status: **Draft v0.2**. Mock-ups are illustrative, not final.

SSH and web are **two views of the same backend**. Everything a user can do in the SSH menu, they can also do in the web UI. The web UI adds comfort features on top.

---

## 1. Session lifecycle (shared by SSH and web)

```
              create                      attach (SSH or web)
   [none] ───────────────▶ [starting] ───▶ [running / attached]
                                               │        ▲
                                     disconnect│        │re-attach (takes over
                                               ▼        │ any existing attachment)
                                         [running / detached]
                                               │
                     idle timeout / user stop  │  (policy configurable, see §1.1)
                                               ▼
                                          [stopped] ──restart──▶ [starting]
                                               │
                                        remove │ (or auto-cleanup after N days)
                                               ▼
                                           [removed]  → scratch deleted, home untouched
```

Rules:

- Max **3 sessions per user** by default. Admins can change this per user or role.
- **One terminal per session.** A new attachment from SSH or the web takes over the old one, which is shown a message like *"Session taken over from web at 14:02"*. This lets users start a session in the browser and continue it over SSH, or the other way round.
- **Home** (`/home/<user>`) is mounted in every session. **Scratch** (`/scratch`, 10 GiB default) belongs to one session.
- **Restart** *recreates* the container: the old container is removed and a new one is started from the same image. Airlock only pulls images, it never builds them. Home is kept and scratch is wiped. This is the "I broke something" button.
  - If the session uses a moving tag (for example `latest`) and a newer image has been published since the session started, the user is asked:
    *"A newer `ansible:latest` is available (published 2 days ago). [Use newer] [Keep current version]"*. "Keep current" reuses the exact image version (digest) the session was started with.
- **Remove** deletes the container and its scratch.

### 1.1 Disconnect and idle policy

What happens to a detached session is a **policy that admins set** (global default, with per-role overrides later), so different behaviours can be tested during the PoC:

| Policy | Behaviour |
|--------|-----------|
| `stop-on-disconnect` | Stop the session as soon as the last attachment disconnects. |
| `idle-timeout` | Keep running while detached and stop after *X* (e.g. 8h) with **no terminal attached**. |
| `keep-running` | Never stop automatically. Only the stopped-session retention cleanup applies. |

v1 measures idle only as **"no terminal attached for X time"**. These extra conditions can be added later as configurable parameters:

- no keyboard input for X time
- no user processes running besides the shell
- a hard maximum session age (for example 24h)

Long-running jobs such as an Ansible run keep running while detached, as long as the policy allows it.

---

## 2. SSH experience

### 2.1 Login

```
$ ssh alice@airlock.example.com
alice@airlock's password:          (or SSH key)
```

The v1 auth source is static users with an SSH key and/or password. LDAP, OIDC and SAML come later. How SSH works with SSO is pinned in the [open questions](04-open-questions.md).

### 2.2 Main menu (full-screen TUI, arrow keys)

```
┌─ Airlock ────────────────────────────────────────── alice ─┐
│  Message of the day: Maintenance Sat 06:00–08:00           │
│                                                            │
│  Your sessions (2/3)                                       │
│  ▶ #1  ansible:latest      running   detached   2h 14m     │
│    #2  db-clients:2.3      stopped              1d         │
│                                                            │
│  ─────────────────────────────────────────────────────────  │
│    [N] New session        [Enter] Attach / resume          │
│    [R] Restart            [S] Stop        [D] Remove       │
│    [I] Image catalogue    [F] Favourites  [H] Help         │
│    [Q] Quit                                                │
│                                                            │
│  Home: 1.2 / 5 GiB used                                    │
└────────────────────────────────────────────────────────────┘
```

### 2.3 New session flow

```
New session ─▶ Pick image ─▶ Pick tag ─▶ (optional) name ─▶ Starting… ─▶ shell
               ★ favourites   latest (default)
               all approved   2.16, 2.15, …
               custom path*   
```

\* *Custom image path* is only shown to users with the `image:custom` permission.

### 2.4 Inside the session

- The prompt shows the context, for example `alice@ansible:latest #1 ~ $`, so users always know they're in Airlock.
- A **detach key** returns to the menu and leaves the session running. It's only needed over SSH, because the web UI has buttons.
  - There is a sensible default, and **each user can change it** (menu → Settings, or the web UI settings).
  - The default must not clash with common tools: `Ctrl-a` (screen, bash start-of-line), `Ctrl-b` (tmux), `Ctrl-p Ctrl-q` (Docker, but `Ctrl-p` is bash history), `Ctrl-]` (telnet), `Ctrl-^` (Cisco break), `~.` (caught by the user's own SSH client) and the k9s shortcuts. The final default is TBD (Q6).
  - Pressing the detach key twice sends it through to the program in the session.
- `exit` in the shell ends the attachment. What happens to the session then follows the disconnect policy (§1.1).

### 2.5 Non-interactive shortcuts (power users)

These skip the menu. The exact syntax is TBD.

| Example | Meaning |
|---------|---------|
| `ssh alice@airlock` | Interactive menu (default) |
| `ssh -t alice@airlock resume` | Attach to the most recent session |
| `ssh -t alice@airlock resume 2` | Attach to session #2 |
| `ssh -t alice@airlock new ansible` | New session from `ansible:latest` |
| `ssh -t alice@airlock new ansible:2.15` | New session with a pinned tag |
| `ssh alice@airlock ls` | List sessions (script-friendly output) |

### 2.6 File transfer

- **SFTP/SCP to Airlock** lands in the user's **home volume**. No running session is needed.
- *Proposal:* expose the scratch of running sessions as `/sessions/<id>/scratch` over SFTP, so large files can be moved without filling up home.
- Pulling from Git or internal artifact repositories happens from inside the session as usual.

---

## 3. Web experience

### 3.1 Login

Users sign in on a login page that is backed by the configured auth provider (a static user form in v1, an SSO redirect later).

### 3.2 Dashboard

```
┌ Airlock ───────────────────────────────────────────── alice ▾ ┐
│ [+ New session]                         Home: 1.2 / 5 GiB      │
│                                                                │
│ Sessions                                                       │
│ ┌──────────────────────────┐ ┌──────────────────────────┐      │
│ │ #1 ansible:latest        │ │ #2 db-clients:2.3        │      │
│ │ ● running · 2h 14m       │ │ ○ stopped · 1d           │      │
│ │ [Open] [Restart] [Stop]  │ │ [Start] [Remove]         │      │
│ └──────────────────────────┘ └──────────────────────────┘      │
│                                                                │
│ ★ Favourite images:  ansible · k8s-tools · db-clients          │
└────────────────────────────────────────────────────────────────┘
```

### 3.3 Terminal workspace

- **Tabs and split panes** let one user view several sessions side by side. Each pane is still one attachment to one session.
- **Clipboard integration** for copy and paste between the browser and the terminal.
- **Theme and font settings**, saved per user.
- **In-browser editor** (VS Code-like) for editing files in home and scratch. This is the largest web feature, so it may come after the PoC.

### 3.4 Later iterations

- Drag and drop upload, and download from a file browser for home and shared directories
- Saved snippets and a command library
- Read-only session sharing links

---

## 4. Image catalogue (user view)

- Browse approved images with a description, the included tools, available tags and a changelog.
- `latest` is selected by default, and older tags can be pinned.
- Users can mark **favourites**, which appear first in both SSH and the web.
- Deprecated tags are shown with a warning and can't be used for new sessions after their end-of-life date.

---

## 5. Admin interface (web only)

| Area | Must-have functions |
|------|---------------------|
| **Users & roles** | Create, disable and delete users. Assign roles and permissions (`admin`, `image:custom`, `shared-dir:create`, …). Reset credentials (v1 static users). |
| **Image catalogue** | Add an image or tag, set a description and logo, approve, deprecate with an end-of-life date, and restrict images to roles (optional). |
| **Quotas** | Defaults and per-user or per-role overrides for home size, scratch size, CPU and RAM per session (default 1 CPU / 2 GiB) and max sessions. |
| **Statistics** | Active sessions, usage per image, storage usage, logins over time. |
| **Session policy** | Disconnect/idle policy and timeout (§1.1), stopped-session retention. |

Later: a live session overview with kill support, a storage expansion request queue, shared directory management, broadcast messages and MOTD, and maintenance mode.

Settings can be managed from **both a config file and the admin UI**. Anything set in the config file is shown as **locked** (*"Managed by config"*) in the UI. See [architecture §9](03-architecture.md#9-configuration).

---

## 6. Shared directories (nice to have)

- Admins, and users with the `shared-dir:create` permission, can create a shared directory. Admins can open this up to all users.
- The owner adds members with read-write or read-only access.
- Shared directories are mounted at `/shared/<name>` in the sessions of every member.
- Each directory has its own quota, managed by admins.
