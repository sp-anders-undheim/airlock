# linux-jumphost — Airlock

A container-based replacement for our shared Linux jump hosts. Users connect over SSH or the web and land in a personal, disposable container built from a curated tooling image, with a persistent home directory. They never get a shell on the host itself.

This repository contains **Airlock v1 as a local proof of concept**: the whole thing runs on Docker Compose with Docker-in-Docker (DinD).

> **Stage E in progress:** the branch `stage-e` replaces DinD and Compose with Kubernetes (kind for development). This README describes the DinD stack on `main`; the last DinD state is also kept as the tag `dind-edition`. See [docs/roadmap/E-kubernetes.md](docs/roadmap/E-kubernetes.md).

- [Run it](#run-it) · [Demo credentials](#demo-credentials) · [LDAP mode](#ldap-mode-active-directory) · [OIDC mode](#oidc-mode-keycloak) · [Manual test checklist](#manual-test-checklist) · [Configuration](#configuration-hot-reload) · [Logs and audit](#logs-and-audit-events) · [Troubleshooting](#troubleshooting) · [Known limitations](#known-limitations-and-what-was-left-out)

## What this PoC is (and isn't)

| It is | It isn't |
|-------|----------|
| The real Airlock code: Go, standard library first, own SSH TUI, own WebSocket, own Docker REST client | A production deployment. **DinD is for development and the PoC only**; production runs on Kubernetes (the driver is a stub for now) |
| SSH (port 2222) and web (port 8080) front doors to the same sessions | Hardened: plain HTTP, demo passwords in files, a privileged DinD container |
| Local users plus Active Directory (LDAP, [LDAP mode](#ldap-mode-active-directory)) **or** an OIDC IdP ([OIDC mode](#oidc-mode-keycloak)) with access requests, SSH key self-service, a curated image catalogue, quotas, idle policy, admin UI, audit log | SAML (researched, not planned), MFA inside Airlock, SFTP, file upload, shared directories, backups, egress policy (see [the list](#known-limitations-and-what-was-left-out)) |

```mermaid
flowchart LR
  browser([Browser]) -->|HTTP + WebSocket :8080| web[web-gateway]
  sshc([ssh client]) -->|SSH :2222| ssh[ssh-gateway]
  web -->|internal API + secret| core[core]
  ssh -->|internal API + secret| core
  core --> pg[(postgres)]
  core -->|Unix socket only| dind[dind]
  dind --> s1[[session containers]]
  dind --> reg[(registry:5000)]
  core -->|registry API: tags, digests| reg
  s1 -.->|onward SSH| target[demo-target]
```

Only the Core can reach Postgres and the Docker API. The Docker API is a **Unix socket in a shared volume**, mounted only into `core` (and the image seeding helper). There is no TCP port 2375. Session containers live inside DinD on a network without Postgres or the Core, so they can't reach either. The local registry needs credentials for every pull and push; only the Core and the seeding helper have them, so a session can't replace an image for everyone. The Core also talks to the registry directly (its own registry client, for tag digests) over an internal network that sessions can't reach.

## Prerequisites

- Docker Engine with Docker Compose v2 (`docker compose`). Privileged containers must be allowed (DinD needs it).
- Free ports **2222** (SSH) and **8080** (web).
- About 3 GB of disk for images and DinD storage.
- That's it: **no Go, no Node**. Go builds and tests run inside `golang:1.27-alpine`.
- Optional, for `make e2e` and the SSH steps below: the OpenSSH client and Python 3.

## Run it

```bash
docker compose up -d --build        # or: make up
```

The first run takes **about 3 to 6 minutes**: it builds the four Airlock images, pulls Postgres, DinD and the registry, then the `seed-images` helper builds three small sample images inside DinD and pushes them to the local registry. Later runs take seconds.

Check that it's healthy:

```bash
docker compose ps                   # or: make ps
```

`postgres`, `dind`, `registry`, `core`, `ssh-gateway` and `web-gateway` must show `(healthy)`, and `demo-target` `Up`. The one-shot helpers `secrets-init`, `init-bin` and `seed-images` exit with code 0 (`docker compose ps -a` shows them).

Then:

- Web: <http://localhost:8080>
- SSH: `ssh -p 2222 alice@localhost`

## Demo credentials

Passwords are generated on the first start into `./.secrets/` (git-ignored, readable by you):

```bash
make creds                          # or: cat .secrets/alice_password
```

| User | Roles | Notes |
|------|-------|-------|
| `admin` | admin, user | Sees the **Admin** entry in the avatar menu |
| `alice` | user | Normal user |
| `bob` | user | Home quota of **0.5 GiB** (set in the config file), to make the quota demo quick |

All three are defined in [config/airlock.jsonc](config/airlock.jsonc), so they are **locked** in the admin UI. Users you create in the admin UI are editable.

**Reset everything** (containers, volumes, sessions, homes, generated passwords):

```bash
make reset                          # = docker compose down -v + delete .secrets/*
```

## LDAP mode (Active Directory)

A deployment runs **local accounts plus at most one external provider** (LDAP or OIDC). For development, the opt-in
`auth-sim` compose profile adds a simulated Active Directory (Samba AD DC, realm `CORP.AIRLOCK.TEST`, LDAPS with its
own CA), and [config/airlock.ldap.jsonc](config/airlock.ldap.jsonc) points the Core at it:

```bash
make up-ldap        # = AIRLOCK_CONFIG_FILE=airlock.ldap.jsonc docker compose --profile auth-sim up -d --build
make up             # back to local accounts only (samba keeps running until `make down`)
```

The first start provisions the domain (about a minute). Directory people share the password in
`.secrets/ad_user_password` (`make creds`):

| Directory user | Airlock account | Try |
|----------------|-----------------|-----|
| `dave.olsen` | none until an admin adds him (*Users & roles › Add user › Signs in with: Active Directory*) | Logs in on the web and over SSH with the AD password; `dave.olsen@corp.airlock.test` (UPN) works too |
| `carol.jensen`, `erik.lund` | none | Sign in → *You don't have access to Airlock yet* → **Request access**. As `admin`: *Access requests* (badge) → Approve with roles, or Reject with a note. Over SSH they get `Airlock: you don't have access yet. Request it at http://localhost:8080` |
| `mallory` | – | Disabled in AD: *Wrong username or password.* (the audit log says `directory_account_disabled`) |
| `admin` | the **local** admin | The AD password never opens the local `admin` (Q39). `admin@corp.airlock.test` is refused with *This Active Directory account can't sign in to Airlock.* and audited as `auth.provider_mismatch` |

`docker compose --profile auth-sim stop samba` simulates a directory outage: local accounts keep working, directory
users see *Can't reach Active Directory. Try again later.* (web and SSH). *Admin › Login & keys* shows the provider
settings (secret **file paths** only) and whether the directory is reachable. `make e2e` notices LDAP mode and runs
the LDAP checks as well. SSH login messages are auth banners: `ssh` hides them with `-o LogLevel=ERROR` or `-q`.

## OIDC mode (Keycloak)

The same `auth-sim` profile also runs **Keycloak** (realm `airlock`, login pages at <http://localhost:8180>), and
[config/airlock.oidc.jsonc](config/airlock.oidc.jsonc) makes it the external provider:

```bash
make up-oidc        # = AIRLOCK_CONFIG_FILE=airlock.oidc.jsonc docker compose --profile auth-sim up -d --build
```

The login page now shows **Sign in with Keycloak** and a folded **Local account** form (for `admin`, `alice`, `bob`).
Keycloak people share the password in `.secrets/kc_user_password` (`make creds`):

| IdP user | Airlock account | Try |
|----------|-----------------|-----|
| `olivia.oidc` | none until an admin adds her (*Add user › Signs in with: Keycloak*) | Sign in with Keycloak → Home. *All settings… › SSH keys › New key*: within 5 minutes of signing in it opens directly; later a *Confirm it's you* popup sends you to Keycloak again. Then `ssh -p 2222 -i KEY olivia.oidc@localhost`. A password over SSH prints `Airlock: use an SSH key. Add one at http://localhost:8080` |
| `nora.noacct` | none | Sign in → *Request access* → approve as `admin` → sign in again |
| `admin` | the **local** admin | Refused: *This Keycloak account can't sign in to Airlock.* (`auth.provider_mismatch`) |

The Keycloak admin console is at <http://localhost:8180> (user `admin`, password `.secrets/kc_admin_password`).
`make e2e` notices OIDC mode and runs the OIDC checks. `make reset-oidc` re-creates only Keycloak.

In OIDC mode *Sign out* also signs you out of Keycloak (`idp_logout: true` in the demo config; RP-initiated logout).

## Provisioning: auto-provisioning, SCIM, directory sync

Who gets an Airlock account without an admin approving each person (stage B7–B9, [Arch §3.2](docs/03-architecture.md#32-provisioning-stage-b7b9-work-item-05)).
Everything below is under *Admin › Login & keys › Provisioning*. You can also put the settings in the config file's
`settings` section, which locks them (see the commented examples in the demo configs).

**Auto-provisioning** (`auth.auto_provision`): *Off* (default: access requests as above), *Everyone <provider>
accepts* (with the roles for new accounts), or *By rules*: an ordered list where the first matching rule wins and
gives its roles. Rules are applied once, when the account is created. Rule types:

| Provider | Rule | Example (demo stack) |
|----------|------|----------------------|
| LDAP | Group, including nested groups on AD | `CN=airlock-users,CN=Users,DC=corp,DC=airlock,DC=test` (contains `dave.olsen` and the nested group `airlock-dba` with `carol.jensen`) |
| LDAP | LDAP filter on the user's entry | `(mail=*@corp.airlock.test)` |
| LDAP | OU / subtree | `CN=Users,DC=corp,DC=airlock,DC=test` |
| OIDC | Token claim with allowed values (`groups`, Entra `roles`, `realm_access.roles`, …) | claim `groups` ∋ `airlock-ops` (`olivia.oidc` is a member in Keycloak) |
| both | E-mail domain | `idp.airlock.test` |

**Access requests** (`auth.access_requests`): switch them off, and people who aren't auto-provisioned read *You
don't have access to Airlock. Ask an administrator.* (SSH: the same, without a URL).

**SCIM 2.0** (OIDC demo config: `"scim": { "token_file": "/secrets/scim_token" }`): an IdP's provisioning connector
pushes accounts and groups to `http://localhost:8080/scim/v2` with the bearer token from `.secrets/scim_token`.

```bash
T=$(cat .secrets/scim_token)
curl -s -H "Authorization: Bearer $T" -H 'Content-Type: application/scim+json' \
  -d '{"userName":"sam.scim","displayName":"Sam Scim","emails":[{"value":"sam@idp.airlock.test","primary":true}]}' \
  http://localhost:8080/scim/v2/Users
```

- Setting it up at a real IdP. All three take *Tenant URL / Base URL* `https://<airlock>/scim/v2` and *Secret token* = the token file's content:
  - **Entra ID:** Enterprise application › Provisioning › Automatic.
  - **Okta:** SCIM 2.0 app with *HTTP Header* auth.
  - **PingOne / PingFederate:** SCIM outbound connector.
  
  Map `userName` to the same name the sign-in uses (or use `username_mapping.strip_domains` for UPNs).
- `active=false` disables the account and ends its web logins and running sessions. `DELETE` disables it and marks
  it *deprovisioned*; the home stays until an admin deletes the account.
- *SCIM group → roles* (`scim.group_roles`): a SCIM account in a mapped group gets exactly the mapped roles.
- SCIM can't create or take over local accounts (`409`).

**Directory sync** (LDAP mode, `auth.ldap_sync.interval`, default `15m`): disables accounts whose AD entry is gone
or disabled (their SSH keys stop working too). It re-enables them when the entry is active again. A run that would
disable more than max(5, 10 %) of the accounts is refused. Try it with
`docker compose exec samba samba-tool user disable dave.olsen`, then *Run now*.

**Usernames:** Airlock usernames are lower-case letters, digits, `.`, `-` and `_`, start with a letter, and are at
most 32 characters long. UPNs like `carol@corp.example` need `username_mapping.strip_domains` in the provider
config. Anyone else gets *Your <provider> username “X” can't be used in Airlock.*

## Manual test checklist

Work through these in order; each step lists what you should see. `PW` means the user's password from `make creds`. The demo config uses a **5-minute idle timeout**, so a detached session ends after 5 minutes (that's step 6).

### 1. SSH login, intro screen, new session, detach and resume

| Step | Expected |
|------|----------|
| `ssh -p 2222 alice@localhost`, type alice's password | The **intro screen**: Airlock logo, *Welcome, alice*, *New session* selected, MOTD, home meter, *Detach: Ctrl-g q* |
| Press `n`, pick `base` with Enter, Enter again on `latest`, type a name (`demo`), Enter | *Starting #1 base:latest (demo)* with steps (✓ Checking quota, pulling with a progress bar, Preparing home, Starting container), then a shell: `[airlock] #1 base:latest (demo) · Ctrl-g q detaches · Ctrl-g ? help` and the prompt `alice@base:latest #1 ~ $` |
| `id; echo $HOME; export DEMO=still-here; echo hello > ~/notes.txt` | uid `100xx(alice)`, `/home/alice` |
| Press `Ctrl-g` | A key bar at the bottom: `airlock › q detach  l sessions  ? help  Ctrl-g send Ctrl-g  Esc cancel` |
| Press `q` | Back on the intro: *Detached from #1. It keeps running (idle-timeout 5m).* and *Resume #1 base:latest* is selected |
| Press `r` | The same shell: `echo $DEMO` prints `still-here`, earlier output is replayed |
| `Ctrl-g ?`, then any key; `Ctrl-g x` | A one-line help bar; *not an airlock key* |
| Resize your terminal below 60×18 while on the menu | *Terminal too small (WxH). Airlock needs at least 60x18.* Resize back: it redraws |

### 2. The same session on the web: takeover

| Step | Expected |
|------|----------|
| Keep the SSH session attached. Open <http://localhost:8080>, log in as alice | The **home screen**: *Welcome back, alice*, *Resume #1 base:latest (demo)* card, *Your sessions (1/3)*, home bar, MOTD toast at the bottom |
| Click *Resume #1* | The workspace opens #1 in a tab; `echo $DEMO` shows `still-here`. The SSH terminal shows the **Session taken over** dialog (*opened from the web at HH:MM (Chrome, IP)*) |
| In SSH press Enter (*Take it back*) | SSH is attached again; the web tab shows a **Session taken over** card with *Take it back · Close tab*, and the tab shows `⇄ SSH` |

### 3. The web workspace

| Step | Expected |
|------|----------|
| `Ctrl+Shift+Space` (or click the search bar) | The **command palette** with *Sessions*, *Focused tab · #1* and *Airlock* sections; `↑↓`, Enter, Esc work. `Ctrl+Space` alone still reaches the shell |
| Click *＋ New session* (or press `N` outside the terminal) | The **New session** modal: images (★ toggles favourites, which move to the top), tags (`latest = 1.1 …`, `1.0 ! deprecated · EOL 2027-03-31`; on *net-tools*, `0.9` is struck through: end of life), details, optional name. Enter starts it; the tab shows a starting card with steps and a %, then the shell |
| Sidebar *Split right* (or right-click a tab › Split right) | Two editor groups side by side; the moved tab is focused, the other group is dimmed. Drag the 5 px sash to resize. *Split right/down* are now disabled (max 2 groups) |
| Drag a tab onto the other group's tab strip | An insertion marker; dropping moves the tab. With one group, dragging a tab over the right or bottom half of the terminal shows *Split right/down · opens in a new group* |
| Hover a tab; right-click a tab | A hover card (state, image and version, digest, update, limits); a menu: Detach · Restart… · Stop… · Split right · Split down · Move to other group · Rename… |
| Collapse the sidebar (button at its top) | A 48 px icon rail with the action buttons stacked |
| Avatar (top right) | Name, role, *static login*; All settings…, Image catalogue, Keyboard shortcuts, Help & SSH access, (Admin), Sign out |
| Click ✕ on the MOTD toast; reload | It stays away until the message text changes |
| Close the browser tab | No warning; the session keeps running (detached) |

### 4. Stop, restart, recreate, remove

| Step | Expected |
|------|----------|
| Web sidebar ■ *Stop…* on a session, confirm | The tab shows *#N … ended · you stopped it* with Recreate / Remove / Close tab. In SSH *Your sessions* (`s`) it shows `○ ended  stopped …` |
| *Recreate* | A new container from the same image: `cat ~/notes.txt` still works, `echo $DEMO` is empty, `/tmp` is empty |
| ↻ *Restart…* on a running session | A confirmation, then the session restarts (starting card, new shell, home kept) |
| *Remove* on an ended session (web) or `D` in SSH *Your sessions* | A confirmation; the session disappears from the list |
| In SSH *Your sessions*: `S` on a running session, `D` on a running one | Stop asks *Stop #N …? [Y] Stop [N] Cancel*; `D` on a running one says *Only ended sessions can be removed* |

### 5. "Newer image available"

| Step | Expected |
|------|----------|
| With a running `base:latest` session, publish a new version: `make publish IMAGE=base VERSION=1.2` (or `docker compose run --rm seed-images publish base 1.2`) | Within about a minute the session shows **newer image** (SSH *Your sessions*, web sidebar badge, `↑` on the tab and on the Restart button) |
| Restart it (web ↻ or SSH `R`) | A dialog: *A newer base:latest is available (published …). Current: 1.1 sha256:… (this session) · Newer: 1.2 sha256:…* with **Use newer** / **Keep current version** |
| Choose *Keep current version*, then `cat /etc/airlock-image` | `airlock/base 1.1` (pinned by digest). Restart again with *Use newer*: `airlock/base 1.2` |

### 6. Idle timeout and the ended-session notice

| Step | Expected |
|------|----------|
| Detach from a session (SSH `Ctrl-g q` or close the web tab) and wait | Web: an idle toast *#N … stops in Xm* with **Keep alive · open #N in a tab** / *Let it stop* (it reappears near the end). SSH intro: *! #N … stops in X min* |
| Wait 5 minutes without attaching | The session ends (reason *idle for 5m (idle-timeout)*) |
| Log in again over SSH | A centred dialog **#N … ended** · *Reason: idle for 5m (idle-timeout) at HH:MM* · `[Enter] Recreate [D] Remove [L] Later`. On the web home: the same notice as an inline card; in the workspace as a toast. It is shown once (Later marks it seen) |

### 7. SSH keys

| Step | Expected |
|------|----------|
| On your machine: `ssh-keygen -t ed25519 -f /tmp/airlock_demo -C me@laptop` | |
| Web: avatar › All settings… › SSH keys › **New key** | A **Log in again to add a key** modal asks for your password first |
| Paste `/tmp/airlock_demo.pub`, then Add | The title is pre-filled from the comment (`me@laptop`); the key appears with type, SHA256 fingerprint, added date, last used *never* |
| Try pasting the private key (`/tmp/airlock_demo`) or an `ssh-dss …` line | *This looks like a private key. Never paste it anywhere. Paste the .pub file.* / *DSA keys … are not allowed* |
| `ssh -p 2222 -i /tmp/airlock_demo -o IdentitiesOnly=yes alice@localhost` | Logs in without a password. The key now shows *last used … from IP* |
| In that SSH session: Options (`o`) › SSH keys › `D` on that key | A delete dialog with *! You're logged in with this key. This connection stays open, but the next login needs another key or your password.* |
| (Optional) Options › SSH keys › `N` and paste a public key (bracketed paste) | Validated, title from the comment, *Key added: SHA256:…* |

The second warning (*This is your last way to log in over SSH…*) appears when a user without a password deletes their last key (create such a user in the admin UI without a password to see it).

### 8. Non-interactive shortcuts

| Command | Expected |
|---------|----------|
| `ssh -p 2222 alice@localhost ls` | An aligned table: `ID IMAGE NAME STATE TERMINAL UPTIME` |
| `ssh -p 2222 alice@localhost ls --json` | One JSON object per line: `{"id":1,"image":"base:latest","name":"demo","state":"running","tty":false}` |
| `ssh -t -p 2222 alice@localhost resume` / `resume 1` | *airlock: attached to #1 base:latest. Ctrl-g q detaches.* then the shell; `Ctrl-g q` prints *detached from #1; it keeps running* |
| `ssh -t -p 2222 alice@localhost new net-tools` | *airlock: #2 net-tools:latest · pulling … starting … ready*, then a shell |
| `ssh -t -p 2222 alice@localhost resume 9; echo $?` | *airlock: no session #9. You have #1, #2.* and exit code `2` |
| Fill all 3 slots, then `ssh -t -p 2222 alice@localhost new base; echo $?` | *airlock: session limit reached (3/3)* and exit code `3` |

### 9. Quotas

| Step | Expected |
|------|----------|
| `ssh -t -p 2222 bob@localhost new base`, then `fallocate -l 600M ~/big.bin` | Works (soft quota: writes aren't blocked) |
| Wait ~30 s (usage is measured every 20 s), detach, look at the SSH footer and the web header | Red meter *Home 0.6 / 0.5 GiB ! 117% full*; web home shows a red banner, the workspace a quota toast with *Manage storage… / Remind me at 98%* |
| Try a new session (SSH `n` or web) | Blocked: *Your home is full (0.6 GiB of 0.5 GiB). Free up space…* |
| `rm ~/big.bin` in the running session, wait ~30 s | New sessions work again |

### 10. Admin UI (log in as `admin`, avatar › Admin)

| Page | Try | Expected |
|------|-----|----------|
| Users & roles | Create a user `carol` with a password; Edit roles; Disable; Reset password; Delete | Works for carol. `admin`, `alice`, `bob` show **Managed by config** and their buttons are disabled. A disabled user can't log in (SSH or web) |
| Login & keys | Set *Max SSH keys per user* to 2, Save | Users see `SSH keys (n/2)` and *Key limit reached* when full |
| Image catalogue | The image table (chips *Discovered tags · Check problems · Manual metadata · 🔒 Config*). Click *base*: read-only (**Managed by config**). *+ Add image*, registry `local`, type `net` in *Path* and pick `net-tools` from the suggestions: description, tools, version and links are detected (● detected; *Override* any of them), tags are ticked by the rules; *Add image*. On the new image's page: *Deprecate…* a tag with an end-of-life date in the past | The preview row on top is exactly what users get. Users see the image in the catalogue; the deprecated tag is flagged and, past its EOL, struck through and refused (*reached its end of life*). See *Tag discovery and rules* below for the automatic part |
| Registries (under *Image catalogue*) | Table grouped by host; *View* on `local`; *+ Add registry* `ui-test`, URL `http://registry:5000/uitest`, Basic, user `airlock`, a wrong password, *Save*, then *Test* | `local` and `local-dev` (same host, different logins) and `dockerhub` are read-only (🔒, credential shown as its file path). `ui-test` shows *● set · encrypted* and, after *Test*, **401 Unauthorized** with a banner and the test log; the password is never shown again. *Delete…* removes it |
| Quotas | Defaults; per-role and per-user overrides. Set alice's *Home size* to 1 (GiB) with ✓ | Alice's meter shows `/ 1 GiB` (that's how you resize a home). bob's home size shows **Managed by config** |
| Statistics | | Active sessions (with an admin **Stop**), usage per image, storage per user, a logins-over-time chart |
| Session policy | Idle policy, timeout and retention | All three are **Managed by config** in the demo config (locked). See *Config-locked and shadowed values* below |
| MOTD | Locked too (set in the config) | |
| Audit log | | The latest events: logins, session create/attach/detach/takeover/stop/end, key added/deleted, admin and config changes |

**Config-locked and shadowed values:** in [config/airlock.jsonc](config/airlock.jsonc) delete the `"session.retention": "7d",` line and save. Within ~3 s *Ended session retention* becomes editable. Set it to `3d` in the UI. Put the line back in the file: the field is locked again and shows **UI value (shadowed): 3d** greyed out. Remove the line again: `3d` is back. Each step writes a `setting.changed` audit event with its source.

### 11. Restarts and outages

| Step | Expected |
|------|----------|
| With sessions running: `docker compose restart ssh-gateway web-gateway` | Attached terminals drop (the web shows *Connection lost — Reconnecting…* and reconnects). **The sessions keep running**: `resume` shows the same shell |
| `docker compose restart dind` | Within ~10 s every session ends with reason **outage (host, node or runtime restart)**; the next login shows the ended notice. Leftover containers are removed. Recreate works |

## Configuration (hot reload)

- The config file is [config/airlock.jsonc](config/airlock.jsonc): JSON with `//` and `/* */` comments, mounted read-only into the Core.
- **Hot reload:** the Core checks the file every 3 s (and on `docker compose kill -s HUP core`). A file that doesn't parse is rejected and the previous config stays active (see `docker compose logs core`).
- Precedence: **the config file wins** and locks the setting in the admin UI; a value set in the UI earlier is kept as *shadowed* and comes back when you remove the key from the file. Objects (users, roles, images) removed from the file are kept and become UI-managed.
- **Idle policy:** the demo uses `"session.idle_timeout": "5m"`. Change it to `"8h"` (the production default), or set `"session.idle_policy"` to `"keep-running"` or `"stop-on-disconnect"`. Remove the lines to manage them in the admin UI instead.
- Environment variables (in [compose.yaml](compose.yaml)) are bootstrap-only: DB connection, listen address, file paths. Changing them needs `docker compose up -d`.
- Runtime, storage pool, `registry.ui_managed` / `registry.credentials_key_files`, `server` and `auth` are read at start-up: `docker compose restart core` after changing them. The registry list (`registry.registries`) hot-reloads. The `auth` section references secret **files** (bind password, CA bundle); only the Core reads them.

## Registries (stage C, work item 06)

- Images are a **registry key + path**: `{ "name": "base", "registry": "local", "path": "base" }`. Registries are defined in `registry.registries` ([config/airlock.jsonc](config/airlock.jsonc)): `local` = `http://registry:5000/airlock` (user `airlock`), `local-dev` = `http://registry:5000/dev` (user `airlock-dev`, a second login on the same host; the image `base-dev` comes from it), `dockerhub` = anonymous.
- Credentials are picked **by registry key** and only the Core reads them (password files in `.secrets`). The demo config sets `"ui_managed": true`, so admins may add registries through the API (`POST /api/admin/registries` with `key`, `url`, `auth`, `username`, `password`); those credentials are stored AES-256-GCM-encrypted with `.secrets/registry_credentials_key`. The API never returns a password.
- *Test connection*: `POST /api/admin/registries/<key>/test` (status `ok`, `auth_failed`, `tls_error`, …, plus a log). Path suggestions: `GET /api/admin/registries/<key>/catalog?q=…`.
- **Key rotation:** add a new key file **first** in `credentials_key_files` (keep the old one listed), restart the Core (it re-encrypts), then remove the old file. **Lost key:** the Core still starts; affected registries show `key_missing` and need their credential re-entered.
- **Upgrading from an older checkout:** the database schema changed (images are key + path now) and v1 was never released, so run `make reset && make up`.

## Image catalogue UI (stage C, work item 08)

The approved design ([mockups/web/image-catalogue/APPROVED.md](mockups/web/image-catalogue/APPROVED.md)) for users and admins.

| Try | Expected |
|-----|----------|
| `make seed-catalogue`, then log in as `alice` › avatar › *Image catalogue* | ~50 images in one dense table, grouped (A–Z, *Other* last), ★ favourites first. Search with `/` (names, descriptions, tools), *Tool* filter, *Group by* group · registry · none, *▥ Columns*, click *Image* to sort Z–A. Reload or use another browser: your view is kept (saved on the server) |
| ▶ on a row (or `Enter`) | *Start session* modal: the 3 newest approved tags, *Show all*, About (tools, image, registry, links, your sessions), name, *Start* opens the workspace |
| Workspace › *New session* | The same search, tool filter and 3-newest tag list |
| SSH › *Your sessions* › `i` (or *New session*), type `net` | The image list filters as you type (*Images n/m*); `Esc` clears |
| Admin: deprecate the tag of a running session, then *Restart* it (web or SSH) | *Use &lt;newest&gt;* / *Keep &lt;tag&gt;*; the session list shows *! deprecated* |
| Admin › *Image catalogue* › *Discovered tags*, *Activity*, *Rule defaults*; an image › *Edit rules* | Inbox with bulk Approve/Ignore and the automatic changes; rules editor with a live dry run; per-registry defaults (🔒 when set in the config file) |

`make unseed-catalogue` removes the sample images again.

## Tag discovery and rules (stage C, work item 07)

The Core lists the tags of catalogue images every `catalogue.discovery_interval` (default 15 min; *Admin › Image catalogue › Check now* runs it at once), reads the labels from the registry (no pull) and applies per-image rules. Design: [Arch §6.2](docs/03-architecture.md#62-metadata-detection-tag-discovery-and-rules).

| Try | Expected |
|-----|----------|
| `make publish IMAGE=ansible VERSION=1.1`, then *Check now* on `ansible` | `1.1` appears as **approved** with *auto-approved by rule `^\d+\.\d+$`*: the config gives `ansible` rules (x.y, track `latest`, keep 4). Its rows are read-only (🔒 config) |
| `make publish-tag IMAGE=base DEST=demo TAGS=1.0,latest`, then *Add image* `demo` (registry `local`, path `demo`) | Description, tools, version, source/docs links are pre-filled from the labels; `latest` and `1.0` are approved by `local`'s rule defaults |
| `make publish-tag IMAGE=base DEST=demo TAGS=sha-1a2b3c` and `... TAGS=1.1-rc1`, *Check now* | `sha-…` is **ignored** (only counted); `1.1-rc1` is **discovered** (*doesn't match …*) with *Approve · Approve as tracked · Ignore* |
| Push `TAGS=1.2`, `1.3`, `1.4`, `1.5` the same way (add `DESCRIPTION="New text"` to one), *Check now* | New releases are approved, the oldest beyond *keep newest 4* get **deprecated** with end of life +30 days (*auto-deprecated: keep newest 4*). The detected description changes; an overridden one stays |
| *Edit rules* on `demo`: change *keep newest* to 1 | The dry run (updated as you type) lists exactly what *Save rules* then does |
| Set a deprecated tag's end of life to yesterday (*EOL…*), *Check now* | No new sessions on it; once no session uses it, its local image is removed (`image.local_removed` in the audit log) |

- API (through the web gateway, admin session): `POST /api/admin/images/detect`, `GET|PUT /api/admin/images/<name>/rules`, `POST …/rules/dry-run`, `POST …/tags/<tag>/approve|ignore`, `GET /api/admin/discovered`, `POST /api/admin/discovered/bulk`, `GET /api/admin/catalogue/activity`, `GET|PUT /api/admin/registries/<key>/rule-defaults`, `POST /api/admin/images/<name>/check`. Shapes: [work/07-tag-discovery/HANDOVER.md](work/07-tag-discovery/HANDOVER.md).
- Every automatic change is audited (`image.tag_discovered`, `image.tag_auto_approved`, `image.tag_auto_deprecated`, `image.tag_eol`, `image.local_removed`, …) and the reason is stored on the tag.
- **Upgrading from an older checkout:** the schema changed again (migration 0006); run `make reset && make up`. Work item 08 adds migration 0007 (`prefs.catalogue_view`), which applies on top.

## Logs and audit events

- Every component logs structured JSON to stdout: `docker compose logs -f core` (or `make logs`). Requests carry an `X-Request-ID` across gateway → Core, visible as `request_id`.
- **Audit events** (logins, key changes, session lifecycle, admin and config changes) go to three places, standing in for the SIEM forwarder:
  - stdout of the Core: `docker compose logs core | grep '"msg":"audit"'`
  - a JSON-lines file: `docker compose cp core:/var/log/airlock/audit.jsonl ./audit.jsonl`
  - the `audit_events` table, shown in **Admin › Audit log** and used for the statistics

## Make targets

| Target | Does |
|--------|------|
| `make up` / `make down` / `make ps` / `make logs` | Start (build), stop, status, follow logs for 60 s |
| `make up-ldap` | Start in LDAP mode with the simulated Active Directory (`auth-sim` profile) |
| `make reset-ldap` | Re-provision only the simulated Active Directory (new domain and CA; recreates the Core, keeps everything else) |
| `make up-oidc` / `make reset-oidc` | Start in OIDC mode with the simulated IdP (Keycloak); re-create only Keycloak |
| `make creds` | Print the demo passwords |
| `make test` | `go vet` + unit tests, in `golang:1.27-alpine` |
| `make e2e` | End-to-end smoke test against the running stack (needs `ssh` and `python3`): SSH and web login, sessions, takeover, isolation (incl. registry), keys, limits, restarts; in LDAP mode also directory logins, access requests, rejections and a directory outage; in OIDC mode SSO login, step-up, key + SSH, access request, bad state and an IdP outage; in every mode registries and the catalogue (detection, discovery, rules + dry run, overrides, inbox, EOL cleanup, restart on the newest tag) and the catalogue UI (pages and scripts, saved view, SSH picker search) |
| `make publish IMAGE=base VERSION=1.2` | Publish a newer sample image and move `latest` |
| `make publish-tag IMAGE=base DEST=demo TAGS=2.1,latest [VERSION=…] [DESCRIPTION=…]` | Build a sample image and push it as `registry:5000/airlock/<DEST>:<tag>` for each tag (tag discovery demos and E2E) |
| `make seed-catalogue` / `make unseed-catalogue` | Add / remove ~50 sample catalogue images (through the admin API, on the local sample paths) to try the catalogue with many images |
| `make vendor` | `go mod tidy` + `go mod vendor` |
| `make reset` | Wipe all state |

## Troubleshooting

| Problem | Fix |
|---------|-----|
| `port is already allocated` (2222 or 8080) | Free the port, or change the left side of `ports:` in [compose.yaml](compose.yaml) (e.g. `"2223:2222"`) and use that port |
| `dind` keeps restarting / is unhealthy | DinD needs `privileged: true`. Rootless Docker, some corporate setups and Docker Desktop with enhanced isolation don't allow it. `docker compose logs dind` |
| The first `up` is slow or `seed-images` fails | It pulls `alpine` and packages from the internet into DinD. Check `docker compose logs seed-images`, then run `docker compose up -d` again (seeding is idempotent) |
| A new session hangs in *Pulling* | The registry or DinD is busy; `docker compose logs core`. The error card has a reference (`err-…`) that appears in the Core log |
| SSH: `REMOTE HOST IDENTIFICATION HAS CHANGED` after `make reset` | The host key lives in a volume and was regenerated: `ssh-keygen -R "[localhost]:2222"` |
| SSH menu times are in UTC | Start the stack with your zone: `TZ=Europe/Oslo docker compose up -d` (the SSH gateway uses `TZ`; the web uses your browser's zone) |
| Web shows *not reachable* | `docker compose ps`: `core` must be healthy; the gateways only talk to the Core |
| Start over | `make reset && make up` |

## Known limitations and what was left out

Deliberate PoC limitations:

- **DinD only.** The DinD container is privileged; storage is overlay on overlay; restarting DinD ends all sessions (by design: sessions end on outages and are never recreated automatically).
- **Soft home quotas** (docker storage driver): usage is measured every 20 s and new sessions are blocked when home is full; writes are not blocked.
- **Writable root filesystem** in sessions (Airlock writes the passwd entry before the container starts). The image contract allows a read-only root where the image supports it; not done in the PoC.
- Re-attach replays the last 64 KiB of output instead of a full terminal emulator; full-screen programs redraw on resize.
- Plain HTTP and demo passwords in files.

Not built (later or out of scope for a DinD PoC): Kubernetes runtime and storage drivers (stubs that return "not implemented"), OIDC (work item 04), SAML and MFA, SFTP/SCP to home, in-browser editor and file upload/download, shared directories, multiple storage pools, backups, network egress policy, `NET_RAW` tools, extra idle conditions, SSH key expiry, opt-in root/sudo images, home expansion requests, **outbound connection logging**, session recording, a live admin session overview with kill (there is a simple *Stop* in Statistics), maintenance mode, HA, cosign signing, FIPS mode and CI. Details: [work/01-airlock-v1-poc/HANDOVER.md](work/01-airlock-v1-poc/HANDOVER.md).

## Repository layout

| Path | What |
|------|------|
| [cmd/](cmd/) | The four binaries: `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway`, `airlock-init` |
| [internal/](internal/) | Shared code. `core/…` is Core-only (DB, runtime, storage); the gateways only use `coreclient`, `api`, `ws`, `tui`, `prefix`, `sshkeys` (enforced by `internal/depcheck`) |
| [internal/webgw/static/](internal/webgw/static/) | The web UI (vanilla HTML/CSS/JS, embedded), vendored xterm.js 6.0.0 + addon-fit 0.11.0 |
| [config/airlock.jsonc](config/airlock.jsonc), [config/airlock.ldap.jsonc](config/airlock.ldap.jsonc), [config/airlock.oidc.jsonc](config/airlock.oidc.jsonc) | Demo configuration (local accounts; LDAP mode; OIDC mode) |
| [images/](images/) | Sample tooling images and the seeding helper (stand-in for the external image pipeline); `samba-ad/` and `keycloak/` are the simulated Active Directory and IdP (dev only) |
| [compose.yaml](compose.yaml), [Dockerfile](Dockerfile), [Makefile](Makefile) | Build and run |
| [scripts/](scripts/) | `go.sh` (Go in a container), `e2e.sh` + `e2e/` (smoke test) |
| [work/01-airlock-v1-poc/](work/01-airlock-v1-poc/) | Plan, status, handover and summary of this implementation |
| [work/03-auth-ldap-requests/](work/03-auth-ldap-requests/) | Stage B part 1: provider set, LDAP, access requests, `auth-sim` |
| [work/04-auth-oidc/](work/04-auth-oidc/) | Stage B part 2: OIDC, step-up, Keycloak, SAML research note |

## Design documents

Each design doc has a detailed version (for AI agents) and a short `.summary.md` version (for humans).

| # | Detailed | Short | About |
|---|----------|-------|-------|
| 1 | [Overview](docs/01-overview.md) | [summary](docs/01-overview.summary.md) | Problem, goals, personas, glossary |
| 2 | [UX flows](docs/02-ux-flows.md) | [summary](docs/02-ux-flows.summary.md) | SSH menu, web UI, admin UI, session lifecycle |
| 3 | [Architecture](docs/03-architecture.md) | [summary](docs/03-architecture.summary.md) | Components, modules, image contract, config rules |
| 4 | [Open questions](docs/04-open-questions.md) | [summary](docs/04-open-questions.summary.md) | Decided, open and pinned topics |

## Working with AI agents

This project is built mostly by AI agents.

- [AGENTS.md](AGENTS.md): rules for every agent (read the docs first, work items, two-version docs, git)
- Custom agents in [.github/agents/](.github/agents/):

  | Agent | Does |
  |-------|------|
  | **Web Designer** | HTML mockup variants of the web UI, in feedback rounds |
  | **CLI Designer** | Runnable throwaway TUI prototypes of the SSH interface, in feedback rounds |
  | **Implementer** | Writes the real code, plans first, runs unit tests |
  | **Tester** | Heavy/E2E testing in its own session, writes `TEST-REPORT.md` |
  | **Doc Writer** | Installation and user guides, once the product is stable |

- Skills in [.github/skills/](.github/skills/): `work-item`, `dual-docs`, `mockup-rounds`
- Work items in [work/](work/) and mockups in [mockups/](mockups/)
