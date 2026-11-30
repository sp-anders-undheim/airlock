# linux-jumphost — Airlock

A container-based replacement for our shared Linux jump hosts. Users connect over SSH or the web and land in a personal, disposable container built from a curated tooling image, with a persistent home directory. They never get a shell on the host itself.

This repository contains **Airlock as a local proof of concept on Kubernetes**: development and CI run on **kind** (Kubernetes in Docker), with TopoLVM for home volumes and a Helm chart for Airlock itself.

> **Stage E (merged into `main`, stabilising in work item 11):** DinD and Docker Compose were replaced by Kubernetes on kind (work item 10). The last DinD state is the git tag `dind-edition`. See [docs/roadmap/E-kubernetes.md](docs/roadmap/E-kubernetes.md).

- [Run it](#run-it) · [Demo credentials](#demo-credentials) · [LDAP mode](#ldap-mode-active-directory) · [OIDC mode](#oidc-mode-keycloak) · [Manual test checklist](#manual-test-checklist) · [Configuration](#configuration-hot-reload) · [Logs and audit](#logs-and-audit-events) · [Troubleshooting](#troubleshooting) · [Known limitations](#known-limitations-and-what-was-left-out)

## What this PoC is (and isn't)

| It is | It isn't |
|-------|----------|
| The real Airlock code: Go, standard library first, own SSH TUI, own WebSocket, own Kubernetes REST client (no client-go) | A production deployment. Only **kind** is tested; k3s/RKE2 validation is a later work item (Q54) |
| SSH (port 2222) and web (port 8080) front doors to the same sessions; one pod per session, Pod Security "restricted", read-only root filesystem, no ServiceAccount token | Hardened: plain HTTP, demo passwords in files, one gateway secret for both gateways (Q56 is next) |
| Local users plus Active Directory (LDAP, [LDAP mode](#ldap-mode-active-directory)) **or** an OIDC IdP ([OIDC mode](#oidc-mode-keycloak)) with access requests, SSH key self-service, a curated image catalogue, **hard** home quotas (TopoLVM), idle policy, admin UI, audit log | SAML (researched, not planned), MFA inside Airlock, SFTP, file upload, shared directories, backups, egress policy (see [the list](#known-limitations-and-what-was-left-out)) |

```mermaid
flowchart LR
  browser([Browser]) -->|HTTP + WebSocket :8080| web[web-gateway]
  sshc([ssh client]) -->|SSH :2222| ssh[ssh-gateway]
  web -->|internal API + secret| core[core]
  ssh -->|internal API + secret| core
  core --> pg[(postgresql)]
  core -->|Kubernetes API: pods, PVCs, exec| api[kube-apiserver]
  api --> s1[[session pods<br/>airlock-sessions]]
  s1 --- home[(home-u&lt;uid&gt; PVC<br/>TopoLVM)]
  core -->|registry API: tags, digests| reg[(registry:5000<br/>airlock-dev)]
  kubelet[kubelet] -->|pull with Core-managed Secret| reg
  s1 -.->|onward SSH| target[demo-target]
```

Namespaces: `airlock` (Core, gateways, bundled PostgreSQL), `airlock-sessions` (session pods, homes, the `prepare-home` helper, pull Secrets) and `airlock-dev` (dev tools only: registry, demo-target, Samba AD, Keycloak; never part of the chart). NetworkPolicies: only the gateways reach the Core, only the Core reaches PostgreSQL (and the simulated directory), and sessions accept no ingress. The Core reaches sessions only through the API server's `pods/exec`. The registry needs credentials for every pull and push; only the Core has them, and it hands them to the kubelet as a pull Secret per registry key (Q55), so a session can't replace an image for everyone.

## Prerequisites

One-time host setup from [work/09-kind-bootstrap](work/09-kind-bootstrap/HANDOVER.md) (WSL2 / Linux):

- Docker (Docker Desktop with WSL integration works), **kind v0.33.0**, **helm v4**, **kubectl** 1.35–1.37.
- `lvm2` and the loop-backed volume group `airlock-vg` for TopoLVM: `make host-storage` (= `scripts/dev/host-storage.sh up`, needs `sudo` once).
- `fs.inotify.max_user_instances` ≥ 8192 (see work item 09).
- Free ports **2222** (SSH), **8080** (web) and **8180** (Keycloak, OIDC mode).
- About 8 GB RAM for the cluster and ~5 GB disk for images.
- **No Go, no Node**: Go builds and tests run inside `golang:1.27-alpine`. `make test` also runs `helm lint`/`helm template`.
- For `make e2e` and the SSH steps below: the OpenSSH client and Python 3.

`make host-check` checks all of it.

## Run it

```bash
make up
```

The first run takes **about 5 to 10 minutes**: it builds the kind node image (with `lvm2`), the four Airlock images and the dev images, creates the kind cluster (`kind-airlock`: one control-plane, one worker), installs TopoLVM, generates `.secrets/` and a dev CA (`.dev/`), starts the dev registry and pushes three small sample images into it, and installs the Airlock chart ([deploy/helm/airlock](deploy/helm/airlock)) with [deploy/dev/values-dev.yaml](deploy/dev/values-dev.yaml). Later runs take about a minute (they rebuild and roll out changed images).

Check that it's healthy:

```bash
make ps                             # = kubectl --context kind-airlock get pods -A (Airlock parts only)
```

Every pod in `airlock` and `airlock-dev` must be `Running` and `1/1`.

Then:

- Web: <http://localhost:8080>
- SSH: `ssh -p 2222 alice@localhost`

`make down` deletes the cluster (sessions, homes, the database and the registry are gone; `.secrets/` stays, so passwords don't change).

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

**Reset everything** (the cluster, sessions, homes, generated passwords, the dev CA):

```bash
make reset                          # = make down + delete .secrets/* and .dev/
```

## LDAP mode (Active Directory)

A deployment runs **local accounts plus at most one external provider** (LDAP or OIDC). For development,
`make up-ldap` adds the auth simulation to the kind cluster ([deploy/dev/auth-sim.yaml](deploy/dev/auth-sim.yaml): a
Samba AD DC, realm `CORP.AIRLOCK.TEST`, LDAPS with a certificate from the dev CA, and Keycloak), and switches the Core
to [config/airlock.ldap.jsonc](config/airlock.ldap.jsonc):

```bash
make up-ldap        # = scripts/dev/kind.sh up ldap (Samba AD + Keycloak in airlock-dev, Core on airlock.ldap.jsonc)
make up             # back to local accounts only (Samba and Keycloak keep running until `make down`)
```

The first start provisions the domain (about a minute). Directory people share the password in
`.secrets/ad_user_password` (`make creds`):

| Directory user | Airlock account | Try |
|----------------|-----------------|-----|
| `dave.olsen` | none until an admin adds him (*Users & roles › Add user › Signs in with: Active Directory*) | Logs in on the web and over SSH with the AD password; `dave.olsen@corp.airlock.test` (UPN) works too |
| `carol.jensen`, `erik.lund` | none | Sign in → *You don't have access to Airlock yet* → **Request access**. As `admin`: *Access requests* (badge) → Approve with roles, or Reject with a note. Over SSH they get `Airlock: you don't have access yet. Request it at http://localhost:8080` |
| `mallory` | – | Disabled in AD: *Wrong username or password.* (the audit log says `directory_account_disabled`) |
| `admin` | the **local** admin | The AD password never opens the local `admin` (Q39). `admin@corp.airlock.test` is refused with *This Active Directory account can't sign in to Airlock.* and audited as `auth.provider_mismatch` |

`kubectl --context kind-airlock -n airlock-dev scale deploy/samba --replicas=0` simulates a directory outage: local accounts keep working, directory
users see *Can't reach Active Directory. Try again later.* (web and SSH). *Admin › Login & keys* shows the provider
settings (secret **file paths** only) and whether the directory is reachable. `make e2e` notices LDAP mode and runs
the LDAP checks as well. SSH login messages are auth banners: `ssh` hides them with `-o LogLevel=ERROR` or `-q`.

## OIDC mode (Keycloak)

The same auth simulation also runs **Keycloak** (realm `airlock`, login pages at <http://localhost:8180>), and
[config/airlock.oidc.jsonc](config/airlock.oidc.jsonc) makes it the external provider:

```bash
make up-oidc        # = scripts/dev/kind.sh up oidc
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
`kubectl --context kind-airlock -n airlock-dev exec deploy/samba -- samba-tool user disable dave.olsen`, then *Run now*.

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
| With a running `base:latest` session, publish a new version: `make publish IMAGE=base VERSION=1.2` (builds on the host, pushes with crane) | Within about a minute the session shows **newer image** (SSH *Your sessions*, web sidebar badge, `↑` on the tab and on the Restart button) |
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
| `ssh -t -p 2222 bob@localhost new base`, then `fallocate -l 600M ~/big.bin` | Fails with *No space left on device*: the home is a 0.5 GiB TopoLVM volume (hard quota) |
| `fallocate -l 400M ~/big.bin`, wait ~30 s (usage is measured every 20 s inside running sessions) | The meter shows the usage; near the limit the web shows the quota banner/toast |
| As `admin`: *Quotas* › bob's home size is config-locked; set alice's *Home size* to 12 GiB | alice's PVC `home-u<uid>` grows online (`kubectl -n airlock-sessions get pvc`); shrinking is refused (`volume.resize_failed` in the audit log) |

### 10. Admin UI (log in as `admin`, avatar › Admin)

| Page | Try | Expected |
|------|-----|----------|
| Users & roles | Create a user `carol` with a password; Edit roles; Disable; Reset password; Delete | Works for carol. `admin`, `alice`, `bob` show **Managed by config** and their buttons are disabled. A disabled user can't log in (SSH or web) |
| Login & keys | Set *Max SSH keys per user* to 2, Save | Users see `SSH keys (n/2)` and *Key limit reached* when full |
| Image catalogue | The image table (chips *Discovered tags · Check problems · Manual metadata · 🔒 Config*). Click *base*: read-only (**Managed by config**). *+ Add image*, registry `local`, type `net` in *Path* and pick `net-tools` from the suggestions: description, tools, version and links are detected (● detected; *Override* any of them), tags are ticked by the rules; *Add image*. On the new image's page: *Deprecate…* a tag with an end-of-life date in the past | The preview row on top is exactly what users get. Users see the image in the catalogue; the deprecated tag is flagged and, past its EOL, struck through and refused (*reached its end of life*). See *Tag discovery and rules* below for the automatic part |
| Registries (under *Image catalogue*) | Table grouped by host; *View* on `local`; *+ Add registry* `ui-test`, URL `registry:5000/uitest`, Basic, user `airlock`, a wrong password, *Save*, then *Test* | `local` and `local-dev` (same host, different logins) and `dockerhub` are read-only (🔒, credential shown as its file path). `ui-test` shows *● set · encrypted* and, after *Test*, **401 Unauthorized** with a banner and the test log; the password is never shown again. *Delete…* removes it |
| Quotas | Defaults; per-role and per-user overrides. Set alice's *Home size* to 1 (GiB) with ✓ | Alice's meter shows `/ 1 GiB` (that's how you resize a home). bob's home size shows **Managed by config** |
| Statistics | | Active sessions (with an admin **Stop**), usage per image, storage per user, a logins-over-time chart |
| Session policy | Idle policy, timeout and retention | All three are **Managed by config** in the demo config (locked). See *Config-locked and shadowed values* below |
| MOTD | Locked too (set in the config) | |
| Audit log | | The latest events: logins, session create/attach/detach/takeover/stop/end, key added/deleted, admin and config changes |

**Config-locked and shadowed values:** in [config/airlock.jsonc](config/airlock.jsonc) delete the `"session.retention": "7d",` line and save. Within ~3 s *Ended session retention* becomes editable. Set it to `3d` in the UI. Put the line back in the file: the field is locked again and shows **UI value (shadowed): 3d** greyed out. Remove the line again: `3d` is back. Each step writes a `setting.changed` audit event with its source.

### 11. Restarts and outages

| Step | Expected |
|------|----------|
| With sessions running: `kubectl --context kind-airlock -n airlock rollout restart deploy/airlock-ssh-gateway deploy/airlock-web-gateway` | Attached terminals drop (the web shows *Connection lost — Reconnecting…* and reconnects). **The sessions keep running**: `resume` shows the same shell |
| `kubectl --context kind-airlock -n airlock-sessions delete pod -l airlock.user=alice` | Within seconds the session ends with reason **outage**; the next login shows the ended notice. Recreate works and the home is still there |

## Configuration (hot reload)

- The config file is [config/airlock.jsonc](config/airlock.jsonc): JSON with `//` and `/* */` comments. `make up` puts `config/` into the ConfigMap `airlock-config`, mounted as a directory (no `subPath`) into the Core.
- **Hot reload:** edit the file, then `make config`; the ConfigMap reaches the Core within about a minute and the Core picks it up within 3 s after that. A file that doesn't parse is rejected and the previous config stays active (see `make logs`).
- Precedence: **the config file wins** and locks the setting in the admin UI; a value set in the UI earlier is kept as *shadowed* and comes back when you remove the key from the file. Objects (users, roles, images) removed from the file are kept and become UI-managed.
- **Idle policy:** the demo uses `"session.idle_timeout": "5m"`. Change it to `"8h"` (the production default), or set `"session.idle_policy"` to `"keep-running"` or `"stop-on-disconnect"`. Remove the lines to manage them in the admin UI instead.
- Environment variables (rendered by the chart, [deploy/helm/airlock/templates/core.yaml](deploy/helm/airlock/templates/core.yaml)) are bootstrap-only: DB connection, listen address, file paths.
- Runtime (`runtime.kubernetes`: session namespace, init image, DNS search, outage grace…), storage pool (`kubernetes.storage_class`, `access_mode`, `hard_quota`), `registry.ui_managed` / `registry.credentials_key_files`, `server` and `auth` are read at start-up: `kubectl --context kind-airlock -n airlock rollout restart deploy/airlock-core` after changing them. The registry list (`registry.registries`) hot-reloads. The `auth` section references secret **files** (bind password, CA bundle); only the Core reads them.

## Registries (stage C, work item 06)

- Images are a **registry key + path**: `{ "name": "base", "registry": "local", "path": "base" }`. Registries are defined in `registry.registries` ([config/airlock.jsonc](config/airlock.jsonc)): `local` = `registry:5000/airlock` (user `airlock`; https with the dev CA), `local-dev` = `registry:5000/dev` (user `airlock-dev`, a second login on the same host; the image `base-dev` comes from it), `dockerhub` = anonymous.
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
| Set a deprecated tag's end of life to yesterday (*EOL…*), *Check now* | No new sessions on it (`image.tag_eol` in the audit log). On Kubernetes the node's image is removed by the kubelet's image garbage collection, not by Airlock |

- API (through the web gateway, admin session): `POST /api/admin/images/detect`, `GET|PUT /api/admin/images/<name>/rules`, `POST …/rules/dry-run`, `POST …/tags/<tag>/approve|ignore`, `GET /api/admin/discovered`, `POST /api/admin/discovered/bulk`, `GET /api/admin/catalogue/activity`, `GET|PUT /api/admin/registries/<key>/rule-defaults`, `POST /api/admin/images/<name>/check`. Shapes: [work/07-tag-discovery/HANDOVER.md](work/07-tag-discovery/HANDOVER.md).
- Every automatic change is audited (`image.tag_discovered`, `image.tag_auto_approved`, `image.tag_auto_deprecated`, `image.tag_eol`, `image.local_removed`, …) and the reason is stored on the tag.
- **Upgrading from an older checkout:** the schema changed again (migration 0006); run `make reset && make up`. Work item 08 adds migration 0007 (`prefs.catalogue_view`), which applies on top.

## Logs and audit events

- Every component logs structured JSON to stdout: `make logs` (or `kubectl --context kind-airlock -n airlock logs -f deploy/airlock-core`). Requests carry an `X-Request-ID` across gateway → Core, visible as `request_id`.
- **Audit events** (logins, key changes, session lifecycle, admin and config changes) go to three places, standing in for the SIEM forwarder:
  - stdout of the Core: `kubectl --context kind-airlock -n airlock logs deploy/airlock-core | grep '"msg":"audit"'`
  - a JSON-lines file in the Core pod: `kubectl --context kind-airlock -n airlock exec deploy/airlock-core -- cat /var/log/airlock/audit.jsonl` (an `emptyDir`: lost with the pod)
  - the `audit_events` table, shown in **Admin › Audit log** and used for the statistics

## Make targets

| Target | Does |
|--------|------|
| `make up` / `make down` / `make ps` / `make logs` | Create or refresh the kind cluster and install everything; delete the cluster; pod status; follow the Airlock logs for 60 s |
| `make up-ldap` / `make up-oidc` | The same with the auth simulation (Samba AD and Keycloak in `airlock-dev`), Core in LDAP or OIDC mode |
| `make reset-ldap` / `make reset-oidc` | Re-provision only the simulated Active Directory / re-create only Keycloak |
| `make config` | Push `config/*.jsonc` into the `airlock-config` ConfigMap (hot reload) |
| `make creds` | Print the demo passwords |
| `make host-check` / `make host-storage` | Check the host prerequisites; create the loop-backed volume group for TopoLVM (work item 09) |
| `make test` | `helm lint` + `helm template`, `go vet` + unit tests (in `golang:1.27-alpine`) |
| `make e2e` | End-to-end smoke test against the running cluster (needs `ssh`, `python3`, `kubectl`): SSH and web login, sessions (restricted pods, caps dropped, no-new-privs), takeover, isolation (NetworkPolicy, no token, registry), keys, limits, gateway restarts, a deleted session pod (outage); in LDAP mode also directory logins, access requests, rejections and a directory outage; in OIDC mode SSO login, step-up, key + SSH, access request, bad state and an IdP outage; in every mode registries and the catalogue (detection, discovery, rules + dry run, overrides, inbox, EOL, restart on the newest tag) and the catalogue UI |
| `make publish IMAGE=base VERSION=1.2` | Build a newer sample image on the host and push it (crane) as `registry:5000/airlock/<IMAGE>:<VERSION>`, moving `latest` |
| `make publish-tag IMAGE=base DEST=demo TAGS=2.1,latest [VERSION=…] [DESCRIPTION=…]` | Build a sample image and push it as `registry:5000/airlock/<DEST>:<tag>` for each tag (tag discovery demos and E2E) |
| `make seed-images` | Push the sample images if missing (part of `make up`) |
| `make seed-catalogue` / `make unseed-catalogue` | Add / remove ~50 sample catalogue images (through the admin API, on the local sample paths) to try the catalogue with many images |
| `make vendor` | `go mod tidy` + `go mod vendor` |
| `make reset` | Delete the cluster and wipe `.secrets/` and `.dev/` |

## Troubleshooting

| Problem | Fix |
|---------|-----|
| `port is already allocated` (2222, 8080 or 8180) | Another stack (e.g. an old Compose checkout) holds the port; stop it. The ports are kind `extraPortMappings` in [deploy/dev/kind/cluster.yaml](deploy/dev/kind/cluster.yaml) |
| `make up` stops at the host check | Follow its hint; usually `make host-storage` (the volume group is gone after a fresh WSL install) |
| TopoLVM pods not ready, PVCs `Pending` | `scripts/dev/host-storage.sh status`; `kubectl --context kind-airlock -n topolvm-system logs ds/topolvm-lvmd-0`. The worker needs the `/dev` mount (work item 09) |
| The first `up` is slow | It pulls the kind node base, TopoLVM, PostgreSQL, the registry and Alpine packages from the internet. Run `make up` again; every step is idempotent |
| A new session fails with *Pull failed* | The kubelet couldn't pull (registry down, wrong credentials, missing tag): `kubectl --context kind-airlock -n airlock-sessions get events`. The error card has a reference (`err-…`) that appears in the Core log |
| *Your home is on a node that is unavailable or in maintenance* | The user's home volume lives on a node that is cordoned or down (TopoLVM volumes are node-local). `kubectl uncordon` it or wait |
| SSH: `REMOTE HOST IDENTIFICATION HAS CHANGED` after `make reset` | The host key (`.secrets/ssh/`) was regenerated: `ssh-keygen -R "[localhost]:2222"` |
| SSH menu times are in UTC | Set `sshGateway.tz` in [deploy/dev/values-dev.yaml](deploy/dev/values-dev.yaml) (e.g. `Europe/Oslo`) and `make up` (the web uses your browser's zone) |
| Web shows *not reachable* | `make ps`: the Core must be `1/1`; the gateways only talk to the Core |
| Start over | `make reset && make up` |

## Known limitations and what was left out

Deliberate PoC limitations:

- **kind only.** One worker, one loop-backed volume group; homes are node-local (TopoLVM, not replicated, no backups yet: Q11). Restarting the worker ends all sessions (sessions end on outages and are never recreated automatically).
- The Core's audit file is an `emptyDir`; stdout and the database are the durable copies.
- Re-attach replays the last 64 KiB of output instead of a full terminal emulator; full-screen programs redraw on resize.
- Plain HTTP and demo passwords in files.

Not built (later or out of scope for the PoC): per-gateway secrets and SSH login tickets (Q56), the optional admission policy, production distributions (k3s/RKE2), image pre-pulling, SAML and MFA, SFTP/SCP to home, in-browser editor and file upload/download, shared directories, multiple storage pools, backups, network egress policy, `NET_RAW` tools, extra idle conditions, SSH key expiry, opt-in root/sudo images, home expansion requests, **outbound connection logging**, session recording, a live admin session overview with kill (there is a simple *Stop* in Statistics), maintenance mode, HA, cosign signing, FIPS mode and CI. Details: [work/01-airlock-v1-poc/HANDOVER.md](work/01-airlock-v1-poc/HANDOVER.md).

## Repository layout

| Path | What |
|------|------|
| [cmd/](cmd/) | The four binaries: `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway`, `airlock-init` |
| [internal/](internal/) | Shared code. `core/…` is Core-only (DB, runtime, storage); the gateways only use `coreclient`, `api`, `ws`, `tui`, `prefix`, `sshkeys` (enforced by `internal/depcheck`) |
| [internal/webgw/static/](internal/webgw/static/) | The web UI (vanilla HTML/CSS/JS, embedded), vendored xterm.js 6.0.0 + addon-fit 0.11.0 |
| [config/airlock.jsonc](config/airlock.jsonc), [config/airlock.ldap.jsonc](config/airlock.ldap.jsonc), [config/airlock.oidc.jsonc](config/airlock.oidc.jsonc) | Demo configuration (local accounts; LDAP mode; OIDC mode) |
| [images/](images/) | Sample tooling images (stand-in for the external image pipeline); `samba-ad/` and `keycloak/` are the simulated Active Directory and IdP (dev only) |
| [deploy/helm/airlock/](deploy/helm/airlock/) | The Helm chart (Core, gateways, optional PostgreSQL, RBAC, NetworkPolicies, session namespace) |
| [deploy/dev/](deploy/dev/) | Dev only: kind cluster config and node image, TopoLVM values, dev values, registry, demo-target, Samba AD, Keycloak |
| [Dockerfile](Dockerfile), [Makefile](Makefile) | Build and run |
| [scripts/](scripts/) | `go.sh` (Go in a container), `dev/kind.sh` (the dev environment), `dev/host-storage.sh` (volume group), `e2e.sh` + `e2e/` (smoke test) |
| [work/01-airlock-v1-poc/](work/01-airlock-v1-poc/) | Plan, status, handover and summary of this implementation |
| [work/03-auth-ldap-requests/](work/03-auth-ldap-requests/) | Stage B part 1: provider set, LDAP, access requests, `auth-sim` |
| [work/04-auth-oidc/](work/04-auth-oidc/) | Stage B part 2: OIDC, step-up, Keycloak, SAML research note |
| [work/10-kind-conversion/](work/10-kind-conversion/) | Stage E: DinD/Compose → Kubernetes on kind |

## Design documents

Each design doc has a detailed version (for AI agents) and a short `.summary.md` version (for humans).

| # | Detailed | Short | About |
|---|----------|-------|-------|
| 1 | [Overview](docs/01-overview.md) | [summary](docs/01-overview.summary.md) | Problem, goals, personas, glossary |
| 2 | [UX flows](docs/02-ux-flows.md) | [summary](docs/02-ux-flows.summary.md) | SSH menu, web UI, admin UI, session lifecycle |
| 3 | [Architecture](docs/03-architecture.md) | [summary](docs/03-architecture.summary.md) | Components, modules, image contract, config rules |
| 4 | [Open questions](docs/04-open-questions.md) | [summary](docs/04-open-questions.summary.md) | Decided, open and pinned topics |
| – | [Air-gapped k3s/RKE2 install](docs/guides/airgap-k3s-rke2.md) | [summary](docs/guides/airgap-k3s-rke2.summary.md) | Intended production install procedure (draft, **not validated**; only kind is tested) |

## Working with AI agents

This project is built mostly by AI agents.

- [AGENTS.md](AGENTS.md): rules for every agent (read the docs first, work items, two-version docs, git)
- Custom agents in [.github/agents/](.github/agents/):

  | Agent | Does |
  |-------|------|
  | **Web Designer** | HTML mockup variants of the web UI, in feedback rounds |
  | **CLI Designer** | Runnable throwaway TUI prototypes of the SSH interface, in feedback rounds |
  | **Implementer** | Writes the real code, plans first, runs unit tests and E2E itself |
  | **Tester** | Heavy/E2E testing in its own session, writes `TEST-REPORT.md` |
  | **Doc Writer** | Installation and user guides, once the product is stable |

- Skills in [.github/skills/](.github/skills/): `work-item`, `dual-docs`, `mockup-rounds`
- Work items in [work/](work/) and mockups in [mockups/](mockups/)
