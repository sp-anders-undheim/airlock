# Airlock — Architecture (the short version)

> Status: **Draft v0.14** · Human edition · Full version: [03-architecture.md](03-architecture.md)

## The big picture
```mermaid
flowchart LR
  ssh([SSH client]) --> sg[airlock-ssh-gateway<br/>menu TUI]
  web([Browser]) --> wg[airlock-web-gateway<br/>UI + terminals]
  sg & wg -->|internal API| core[airlock-core]
  core --> auth[Auth modules<br/>static + one of LDAP/OIDC]
  core --> rt[Runtime driver<br/>Kubernetes]
  core --> st[Storage driver<br/>one pool: home volumes]
  core --> db[(PostgreSQL)]
  core --> audit[Audit → SIEM]
  rt --> sess[Session pods<br/>airlock-init as PID 1] --> targets[Target systems]
```
- **Gateways** only log you in and pipe your terminal into a container. No host shell for you, sorry.
- **Only the core** holds the keys to the database and the runtime. A hacked gateway gets a host key and a sad face.
- **Session containers run no SSH server**, only the SSH *client*.
- Restarting a gateway doesn't kill sessions. You just reconnect.

## Who checks your password? (stage B)
```mermaid
flowchart TD
  L[login + password] --> A{account exists?}
  A -->|yes, local| S[argon2 hash]
  A -->|yes, LDAP| D[directory: search, then bind]
  A -->|no| X{external provider configured?}
  X -->|no| N[Wrong username or password]
  X -->|LDAP| D2[directory] -->|ok, still no account| R[Request access page]
  D2 -->|name belongs to a local account| M[refused + auth.provider_mismatch]
```
- **Local + at most one external provider** (LDAP *or* OIDC). Each account has exactly one provider; the local `admin` is never checked against the directory, so nobody in AD can "become" it.
- **LDAP:** service account searches, then we bind as you. LDAPS or StartTLS only (plain LDAP only with an `insecure` flag, for dev). Disabled AD accounts get the boring generic error; the real reason goes to the audit log.
- Bind passwords and CA bundles are **file references read only by the Core**. The gateways can't even link the LDAP library (a test checks).
- People the directory knows but Airlock doesn't get a tiny **request session** that can do exactly one thing: ask an admin nicely.
- **OIDC** (Entra ID, PingFederate, Keycloak): code flow + PKCE, written with the standard library. The web gateway just carries the browser back and forth; the Core keeps the client secret and checks the tokens. OIDC users get SSH via keys only, and adding a key pops up the IdP for a fresh login.
- **SAML:** not building it (you nodded). SAML-only IdPs go through an OIDC broker. XML signatures stay someone else's CVE farm.

## Who gets an account? (provisioning, work item 05)
```mermaid
flowchart TD
  OK[IdP / AD says: valid person, no account] --> AP{auth.auto_provision}
  AP -->|all, or a rule matches| C[account created with the rule's roles] --> IN[signed in]
  AP -->|off / no match| RQ{auth.access_requests}
  RQ -->|on| REQ[Request access page]
  RQ -->|off| NO[You don't have access. Ask an administrator.]
  IdP[IdP SCIM connector] -->|/scim/v2 + bearer token| CORE[Core: create, update, deactivate, soft-delete, groups → roles]
  AD[(Active Directory)] -.->|every 15 min| SYNC[directory sync: disable leavers]
```
- **Rules** (ordered, first match wins, each with its own roles): LDAP group (nested), LDAP filter, OU; OIDC claim (groups, roles, anything) and e-mail domain. Applied once, at creation.
- **SCIM**: joiners, movers and leavers driven by the IdP. Leavers lose web logins, running sessions *and* SSH keys at once. DELETE is a soft delete: the home stays until an admin deletes the account.
- **Directory sync**: the LDAP twin of SCIM leavers, with a guard that refuses to disable more than max(5, 10 %) of the accounts in one go (because someone *will* typo `base_dn`).
- **UPN usernames** (`carol@corp.example`) can be mapped to `carol` with `strip_domains`.
- All provisioning policy lives in normal **settings** (UI or config file); the SCIM token file and mappings live in the bootstrap `auth` section.

## SSH keys
- Users' login keys live in **PostgreSQL**, tied to the Airlock user, whatever the auth provider (local, LDAP, OIDC). That's how SSO users get SSH (Q2a). Key logins never ask the directory.
- The **Core validates** every key with `x/crypto/ssh` plus an explicit type allow-list (it would happily parse DSA otherwise). The UI check is only for convenience.
- Web adds need a **fresh login**. Successful logins update *last used* and put the fingerprint in the audit log.
- Config-defined break-glass users can still carry bootstrap keys in the config file. Self-service keys never go there.

## Registries (stage C, work item 06)
```mermaid
flowchart LR
  img[image ansible<br/>= proget-ops + airlock/ansible] --> reg[registry proget-ops<br/>proget.example.com/docker-ops<br/>token flow, own login]
  core[Core registry client] -->|tags, digests, labels| reg
  core -->|credential by key, per pull| rt[runtime pull]
  ui[Admin UI] -->|password, write-only| core -->|AES-256-GCM| db[(PostgreSQL)]
```
- **Named registries:** key + URL with feed path + auth (anonymous, basic, token flow) + optional custom CA. Images are **registry key + path**; credentials are picked **by key**, so two ProGet feeds on one host can have different logins.
- The Core has its **own registry client** (standard library): token flow, pagination, digests, labels. No more asking the Docker daemon, which Kubernetes doesn't have anyway.
- Registries come from the config file (hot reload, read-only in the UI) and, with `registry.ui_managed`, from the admin UI.
- **Credentials never leave the Core.** The API says *set* (or shows the password *file path*), never the secret.
- **Q42:** UI-entered passwords are AES-256-GCM-encrypted with a key file only the Core reads. Rotate by putting the new key first; lose it and admins re-type the passwords (status *key_missing*), but nothing falls over.
- A custom CA must also be trusted by whatever pulls (the nodes' containerd). We don't push CAs around.
- **Exception (Q55):** on Kubernetes the kubelet pulls, so the Core keeps pull Secrets in the session namespace. Only the Core can read them.

## Tag discovery and rules (stage C, work item 07)
```mermaid
flowchart LR
  pipe[image pipeline] -->|push 2.19, sha-1a2b| reg[(registry)]
  rec[Core reconciler<br/>every 15 min / Check now] -->|tags/list + config blob| reg
  rec --> ign[sha-… → ignored]
  rec --> disc[2.19 → discovered] -->|rule x.y| ok[approved]
  ok -->|keep newest 4| dep[2.14 deprecated<br/>EOL +30 d] -->|EOL passed, nobody uses it| rm[local image removed]
```
- **Labels fill in the catalogue:** `airlock.*` first, else the OCI labels (`org.opencontainers.image.description|version|source|documentation`). Admins can override any field, and an override **sticks** when the next tag says something else. Every field is optional, even the description.
- **Rules per image (Q40/Q41):** release pattern (x.y, x.y.z, YYYY.MM or your own regex) + tracked moving tags + an ignore pattern for CI junk; keep the newest N, optionally *older than X days*, end of life 30 days later. Moving tags are never deprecated. The **dry run** is literally the same function as saving.
- New images start from the **registry's rule defaults**; without them, auto-approve is **off** (inbox only). Config images get discovery only if the file gives them `rules`.
- Every automatic change is **audited** and the reason is kept on the tag (*auto-approved by rule …*). Users only ever see approved tags, newest first.

## Runtimes
- ⚠️ **Kubernetes only, everywhere.** Dev and CI run on **kind**. DinD and Compose were retired in stage E (tag `dind-edition`, for nostalgia).
- Only kind is claimed as tested until a k3s or RKE2 cluster has been validated.
- Helm chart, air-gap first: every image, digest, pull secret, CA and secret is a value.

## Sessions don't come back from the dead
- An outage (node down, drain, OOM) **ends** sessions. Everything outside `~` is gone.
- **No auto-recreate.** When you reconnect you get *"#1 ended: outage at 03:12. [Recreate] [Remove]"*. Idle timeouts work the same way.
- With node-local homes, Recreate waits until the node is back ("your home is on a node in maintenance").
- States: `starting → running → ended`. Stop = ended. Remove only works on ended sessions.

## Storage
```mermaid
flowchart LR
  pool[Pool 'main'<br/>= one connection] --> drv[kubernetes driver]
  drv --> sc[StorageClass → CSI<br/>TopoLVM reference]
  sc --> v[(home-u10001 10 GiB<br/>RWO, one node)]
```
- **Backend** = the thing storing bytes. **Driver** = our code for one kind of backend. **Pool** = one configured connection (like a DB connection string). **Volume** = one home.
- v1: **one pool**. Airlock creates, resizes and deletes *volumes*, never pools.
- **CSI is the "S3 API" of Kubernetes storage.** Swap TopoLVM for Longhorn, Ceph or Dell PowerScale by changing the StorageClass, no code changes.
- A compatible StorageClass needs: dynamic provisioning, **RWO** (RWX optional), **enforced** sizes, online expansion. All your sessions live on your home's node; other users spread out.
- **TopoLVM** runs on kind too, so dev = prod storage (the spike in work item 10 passed: hard limit + online resize on kind). The runtime driver no longer "pulls": the Core asks the registry for the digest and the kubelet pulls. ⚠️ Not replicated: **backups (Q11) are required before production.**
- A tiny chown-only helper prepares each new home once. Encryption at rest = the storage layer's job.
- **Home is the only persistent storage. Scratch is gone.** Home is now 10 GiB by default.

## Tech stack
- **Go**, standard library first. FIPS 140-3 built in, static binaries, AI writes it well.
- Dependency budget for v1: `x/crypto` (SSH, password hashing) and `lib/pq`. **That's about it.** (`x/sys/cpu` tags along inside `x/crypto`; we don't call it.) No `client-go`, our own WebSocket, our own TUI (and, until v3, our own Docker client). Everything is vendored.
- Stage B adds **`go-ldap/ldap/v3`** (Q35, approved) and its three hangers-on: `asn1-ber`, `go-ntlmssp`, `google/uuid`. Core only. OIDC and SCIM are standard library.
- Stage C's registry client and credential encryption: standard library too. Zero new modules.
- **Web:** vanilla HTML/CSS/JS, no build step, plus xterm.js 6.0.0 and its fit addon. Your `node_modules` folder stays a myth.
- **Four images, one repo, one version tag:** `airlock-core`, `airlock-ssh-gateway`, `airlock-web-gateway` and `airlock-init`, on `scratch` or distroless static.
- **Supply chain:** `govulncheck` in CI, an SBOM per image, signed images.

## Security defaults
- Non-root user, **all capabilities dropped**, `no-new-privileges`, CPU/RAM/disk limits, read-only root filesystem, no Kubernetes token in session pods.
- `ping` and `traceroute` work anyway. `tcpdump` doesn't, and that's on purpose for v1.
- **Q56:** each gateway gets its own secret, and SSH password logins get one-time tickets from the Core. A hacked web gateway can no longer pretend to be anyone.

## Config: who wins?
```mermaid
flowchart TD
  F{In config file?} -->|yes| L[🔒 Config value wins<br/>UI value kept as 'shadowed']
  F -->|no| U[Editable in admin UI]
  L -->|removed from file| R[Shadowed UI value returns<br/>or built-in default]
```
- The config file is **JSON with comments** and hot-reloads. Environment variables are for bootstrap only.
- New setting `catalogue.discovery_interval` (15 min, `0` = off; Docker Hub never more than hourly, it bites).
- Except the `auth` and `server` sections and `registry.ui_managed` / the credentials key files: read at start-up. Change them, restart the Core. The registry list itself hot-reloads.

## Things you need to decide / look at
- What happens to *objects* removed from the config file (Q7a)?
- How long ended sessions stay in the list (Q8).
- Gateway ↔ core authentication: decided (Q56), per-gateway secrets + SSH tickets; mTLS maybe later.
