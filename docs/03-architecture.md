# Airlock — Architecture (conceptual)

> Status: **Draft v0.14**. v0.14 (work item 10, as built): §4 driver interface reshaped for Kubernetes (no `pull`; `start` waits with progress; pull secrets), §7.1 TopoLVM spike passed. v0.13 (stage E planning, 2026-11-29): Kubernetes is the only runtime, DinD and the Docker drivers removed (§4, §4.1, §10.2, §10.3; Q49); kind for development; RWO homes with TopoLVM as the reference backend (§4.2, §4.3, §7.1; Q18); backups required before production (§7.2; Q11); session pull Secrets (§6.1; Q55); per-gateway secrets and SSH login tickets (§10.3; Q56); Helm chart (§10.3; Q50, Q51). v0.12 (work item 08): image metadata fields are all optional (the description is no longer required). v0.11 (work item 07, stage C3/C4): OCI labels in the image contract (C5), metadata detection, tag discovery and rules (§6.2), the EOL cleanup (§2, §4 `RemoveImage`), catalogue audit events (§8), `catalogue.discovery_interval` and the config keys `rules`, `group`, `rule_defaults` (§9). v0.10 (work item 06, stage C1/C2): named registries and the Core's own registry client (§6.1), credential encryption (Q42), C6 and the registry config (§9), §10.2 rows. §1–§9 are conceptual. The language, dependency policy and packaging are decided in §10. v0.4 added user-managed SSH keys (§3.1). v0.5 records the dependencies actually vendored by the v1 PoC (§10.2: `golang.org/x/sys` as a transitive dependency of `x/crypto`, the pinned xterm.js versions) and the PoC choice for the internal API authentication (§10.3). v0.6 (stage B): static + at most one external auth provider (§3, Q39). v0.7 (work item 03): the provider set and the LDAP provider as built (§3), key logins for every provider (§3.1), auth audit events (§8), the bootstrap-only `auth`/`server` sections (§9) and the LDAP client modules (§10.2). v0.8 (work item 04): the OIDC provider and the gateway/Core split of the redirect flow (§3), SAML not planned (§10.2, pending the human). v0.9 (work item 05): provisioning (§3.2: auto-provisioning rules, access-request switch, SCIM 2.0, LDAP directory sync, username mapping, RP-initiated logout), the new audit events (§8) and settings (§9), SAML dropped (§10.2, decided).

## 1. Component overview

```
                 ┌──────────────────────── Airlock host / cluster ───────────────────────┐
  SSH client ───▶│ SSH Gateway ─┐                                                          │
  (ssh/sftp)       │  (menu TUI)  │                                                          │
  │              │     ┌──────────────┐    ┌────────────────┐               │
                 │              ├────▶│ Core / API   │───▶│ Runtime driver │──▶ [session   │──▶ Target
  Browser ──────▶│ Web Gateway ─┘     │ (sessions,   │    │ Kubernetes     │     containers]│    systems
  (HTTPS/WS)     │  (UI, terminal     │  catalogue,  │    └────────────────┘       │        │   (admin zone)
                 │   over WebSocket,  │  quotas,     │    ┌────────────────┐       │        │
                 │   admin UI)        │  audit)      │───▶│ Storage driver │──▶ home / shared 
                 │                    └──────┬───────┘    └────────────────┘   volumes       │
                 │                           │  ┌──────────────┐                             │
                 │                           ├─▶│ Auth modules │ static | LDAP | OIDC | SCIM │
                 │                           │  └──────────────┘                             │
                 │                           ├─▶ State store (users, sessions, catalogue…)   │
                 │                           └─▶ Audit/event sink ──▶ SIEM (syslog/…)        │
                 └──────────────────────────────────────────────────────────────────────────┘
```

**Key principle:** users never get a shell on the host. Both gateways only (1) authenticate, (2) talk to the Core and (3) proxy a TTY stream into a container.

**Trust boundary:** the gateways face the users and hold no credentials for the state store or the runtime API. Only the Core can reach the state store, the runtime API and the storage driver, so terminal streams are relayed through the Core. Each component is a separate image (§10.3).

## 2. Components

| Component | Responsibility |
|-----------|----------------|
| **SSH Gateway** | Purpose-built SSH server (not the host's `sshd`). Authenticates through the Core (which runs the auth modules), renders the menu TUI, handles shortcuts and proxies the PTY into the session through a stream relayed by the Core. **Session containers run no SSH server.** SFTP to home and shared volumes is pinned for a later iteration (Q32). |
| **Web Gateway** | Serves the user and admin UI. Streams terminals over WebSocket. Handles browser login, including SSO redirects later. |
| **Core / API** | The single source of truth for users, roles, sessions, images, quotas and favourites. Enforces limits and policy. Both gateways use the same internal API, which keeps SSH and web consistent. The only component with credentials for the state store and the runtime API. |
| **Auth modules** | Pluggable providers behind one interface (see §3). |
| **Runtime driver** | Creates, starts, stops, removes, attaches to and lists containers, and applies CPU/RAM limits and mounts (see §4). |
| **Storage driver** | Provisions, resizes and deletes home (and later shared) volumes in the **storage pool** and reports their usage (see §7.1). |
| **State store** | **PostgreSQL**, in every deployment (dev and production). Persistent metadata such as users, sessions and the catalogue. It does not hold the users' files. |
| **Audit sink** | Structured events (login, session create/attach/stop, outbound connections) sent to a local log and a SIEM forwarder. |
| **Reaper / reconciler** | A background job in the Core that enforces idle timeouts, ends sessions whose container is gone (§4.3), removes leftover containers, cleans up ended session records after the retention period (Q8) and removes images that have reached end of life. |

## 3. Authentication & authorization modules

```
Provider set (Q39) = static (always on) + at most ONE external provider (ldap | oidc)
  ├─ Store            accounts (users table), identity lookup, SSH key logins for every provider (§3.1)
  ├─ static           argon2id password hashes
  ├─ External         Name(), DisplayName(), Capabilities{password, publickey, web_redirect, groups}
  │    ├─ PasswordChecker.CheckPassword(login, pw) → ExternalIdentity | failure     (LDAP)
  │    └─ Start(flow) → authorize URL; Finish(state, code, binding) → ExternalIdentity | failure     (OIDC)
  └─ Set.Password(login, pw) → account | failure(provider, reason)
```

- **Provider set (Q39):** a deployment runs the `static` provider (local accounts, including the break-glass admin) plus **at most one external provider** (`ldap` or `oidc`). A config with both is a start-up error. Each account belongs to exactly one provider (`users.provider`); usernames are globally unique; there is no linking.
- **Routing of a password login** (`Set.Password`, used for SSH passwords, web logins and the web step-up):
  - The login is trimmed and lower-cased (usernames are lower-case; directories are case-insensitive). Only ASCII `A–Z` is folded (work item 05, T1 F1): Unicode case mapping would merge distinct names (`İ` → `i`, Kelvin sign → `k`) into one account; such names stay as they are and are invalid usernames. Usernames may contain dots (`carol.jensen`).
  - **Existing account →** checked against **its own provider only**. A local account is never checked against the directory. An account whose provider is not configured any more can't log in with a password.
  - **Unknown username →** checked against the external provider. The provider's canonical username (e.g. `sAMAccountName`, also for a UPN login) decides: no account → *no account* (access request, B4); an account of **another** provider → rejected and audited `auth.provider_mismatch`; an account of the same provider → logged in.
  - Failures carry the provider and a **reason** for the audit log (`wrong_password`, `unknown_user`, `directory_account_disabled`, `account_disabled`, `unreachable`, …). Callers only see the approved one-line texts (UX §2.1, §3.1); wrong password and unknown user are indistinguishable.
- **LDAP provider (B2):** search, then bind. A service account binds (password read from a **file**, on every login) and searches `base_dn` with an escaped filter (AD default `(&(objectClass=user)(sAMAccountName={user}))`; logins with `@` use the UPN filter when `upn_login` is on). Exactly one entry must match. With `active_directory` (default) a set `userAccountControl` bit 2 (disabled) rejects the login before the user bind. Then the Core binds as the found DN with the password; an empty password is refused before any bind. Display name and e-mail are mapped from configurable attributes and refreshed on each login; UIDs always come from `user_uid_seq` (Q38). Transport is **LDAPS or StartTLS** (TLS ≥ 1.2, optional CA bundle file); plain `ldap://` needs an explicit `insecure: true` (dev only). Several URLs are tried in order; every dial and operation is bounded by `timeout` (default 5 s). A reachability check (connect, service bind, read the search base) feeds the admin view.
- **OIDC provider (B3, web only):** standard library only. Authorization code flow with **PKCE (S256)**, `state` and `nonce`; discovery from `/.well-known/openid-configuration` (optionally from a separate `discovery_url` when the Core and the browser reach the IdP under different names); a JWKS cache refreshed on an unknown `kid` (rate-limited); ID token checks: signature (RS256/384/512, ES256/384; `none` and HMAC refused), `iss`, `aud`/`azp`, `exp`, `iat`, `nonce`, and `auth_time` for a step-up. The username comes from a configurable claim (default `preferred_username`). An OIDC identity is mapped to an account with the same Q39 rules as a password login. OIDC accounts log in over SSH with keys only (§3.1).
- **The redirect split:** the web gateway serves `/login/oidc/start` and `/login/oidc/callback` and only relays: it puts a random **browser binding** into a cookie (`airlock_oidc`, SameSite=Lax) and passes `state`, `code` and the binding to the Core. The Core creates and consumes the flow (`oidc_flows`, hashed `state`, single use, 10 minutes, bound to the browser), holds the PKCE verifier and nonce, exchanges the code with the **client secret** (`client_secret_basic`, a Core-only file) and verifies the ID token. The gateway never sees a token. Because the callback arrives as a cross-site navigation, the gateway answers with a small same-origin page that continues to `/`, so the SameSite=Strict session cookie is sent.
- **Step-up for adding SSH keys (Q27, Q44):** local and LDAP accounts re-enter their password (LDAP accounts are checked against the directory). OIDC accounts start a flow with purpose `stepup` (`prompt=login`, `max_age=0`) in a popup or the same tab; the callback checks that the IdP re-authenticated the same person after the step-up started (`auth_time`) and sets the session's 5-minute fresh marker.
- **Access requests (B4, Q37):** a successful external authentication without an account gets a limited **request session** (own table and cookie, 30 minutes) that can only read and submit the person's own request and sign out. Requests: one pending request per (provider, username), expiry after 30 days (reconciler), a new request 7 days after a rejection. Approval creates the account with the request's provider and the chosen roles.
- **Credentials stay in the Core** (§1): bind passwords, CA bundles and the OIDC client secret are file references read only by the Core; the gateways can't link the LDAP client (`internal/depcheck`) and never handle tokens.
- **Authorization** is **managed inside Airlock** (admin UI), with roles mapped to permissions. Mapping IdP groups to roles can come later.
- The "SSH + SSO" problem (no password to check when using OIDC/SAML) is pinned in the open questions (Q2). The v1 answer is option (a): **SSH keys registered by the user** (§3.1). LDAP accounts can also log in over SSH with their directory password (Q2d). A device-code flow and short-lived SSH certificates stay candidates for later.

Example permissions: `session:use`, `image:custom`, `shared-dir:create`, `admin:users`, `admin:images`, `admin:quotas`, `admin:stats`.

### 3.2 Provisioning (stage B7–B9, work item 05)

How external accounts come into existence, change and go away, without an admin approving each person.

```
external login OK, no account (ErrNoAccount)
  └─ auth.auto_provision: off | all | rules ── match ─▶ create account (roles of mode/rule) ─▶ normal login
                                            └─ no match ─▶ auth.access_requests on ─▶ request session (B4)
                                                                                off ─▶ "no access" (web + SSH banner)
IdP ── SCIM 2.0 (/scim/v2, bearer token) ─▶ Core: create / update / deactivate / soft-delete accounts, groups → roles
AD  ◀─ directory sync (reconciler, every auth.ldap_sync.interval) ── disable / re-enable LDAP accounts
```

- **Auto-provisioning (`auth.auto_provision`, a setting: UI-editable, config-lockable, hot reload; Q45):** mode `off` (default), `all` (everyone the provider accepts, with `roles`, default `user`), or `rules`: an ordered list, the first matching rule wins and gives its roles. Rule types: LDAP `ldap_group` (group DN; nested membership on AD with `LDAP_MATCHING_RULE_IN_CHAIN`, direct `memberOf` otherwise), `ldap_filter` (a filter evaluated as a base-object search on the user's own entry), `ldap_ou` (the user's DN is in the subtree; parsed, case-insensitive); OIDC `claim` + `values` (an ID-token claim, string or array, dotted paths such as `realm_access.roles`, case-insensitive any-match; an Entra *group overage* `_claim_names` entry counts as no match and is audited); `email_domain` (both providers; OIDC only when `email_verified` is not `false`). Rules of the other provider's type are ignored. LDAP rules run as the service account after the user bind (one connection per login, opened only if a group/filter rule is reached); a directory outage during evaluation fails the login (`provider_unavailable`) rather than falling through; a broken filter is audited as `rule_error` and skipped. Rules apply **only when the account is created**; afterwards admins or SCIM manage roles and disabling. Missing roles are dropped and audited (`missing_roles`). An auto-created account is `managed_by='ui'`, settles a pending access request (`access.approved`, `source: auto_provision`) and logs in at once (web and LDAP SSH passwords). An admin-deleted account is created again on the next sign-in; disable it to block the person.
- **Access-request switch (`auth.access_requests`, default on):** off → people without an account who are not auto-provisioned get *You don't have access to Airlock. Ask an administrator.* (403 `no_access`, SSH banner without URL), the request page shows the `closed` state and submissions are refused (`requests_off`). Pending requests stay with the admins.
- **SCIM 2.0 service provider (B7, Q46):** `auth.scim.token_file` (bootstrap-only; requires an external provider). The web gateway relays `/scim/v2/*` to the Core's `/v1/scim/*` and passes the IdP's bearer token in `X-Airlock-SCIM-Token` (the `Authorization` header between gateway and Core carries the gateway secret); the gateway neither checks nor logs it. The Core reads the token file on every request (rotation) and compares SHA-256 digests in constant time; failures are audited as `scim.auth_failure` without the token. Package `internal/core/scim` (standard library) implements filters (RFC 7644 §3.4.2.2), PATCH (incl. Entra/Okta quirks: capitalised ops, `"False"` strings, no-path value objects, value-path filters, member removal by value array), list responses, paging and the discovery documents. Endpoints: `ServiceProviderConfig`, `ResourceTypes`, `Schemas`, `Users` (list/filter/page, get, POST, PUT, PATCH, DELETE), `Groups` (same). Bulk, sort, ETags, `/Me` and password changes are not supported (advertised).
  - SCIM sees only accounts of the external provider (Q39): a POST for a local account's name is `409 uniqueness`. An existing account of the provider that SCIM doesn't manage (approved earlier, or soft-deleted) is **adopted**. `userName` goes through the username mapping; the IdP's original `userName` is stored (`users.scim_username`) and echoed back, and `filter=userName eq` matches either form. Renames are refused (`mutability`).
  - `active=false` → `deactivate`: disabled with `users.disabled_by='scim'`, web sessions deleted, running sessions ended (reason `admin`, detail *account deactivated (scim)*), so SSH key logins stop too. `active=true` re-enables only accounts SCIM disabled. **DELETE is a soft delete** (Q46): disabled, `deprovisioned_at` set, SCIM link and group memberships removed (GET → 404); a later POST of the same name re-activates the account with its home. Admins delete deprovisioned accounts (and homes) in the UI.
  - SCIM-managed accounts (`managed_by='scim'`): display name, e-mail and active state are locked in the admin UI (`409 managed_by_scim`); roles stay admin-managed unless the **group → roles mapping** applies.
  - Groups are stored (`scim_groups`, `scim_group_members`). Setting `scim.group_roles` (`[{group, roles}]`, matching the group's display name case-insensitively or its externalId exactly): a SCIM account in at least one mapped group gets exactly the union of the mapped roles (`users.roles_from_scim`, locked in the UI, `409 roles_from_scim`); leaving all mapped groups gives the default roles back (the `auth.auto_provision` roles). Roles are recomputed on every group change, on a mapping change and by the reconciler.
- **LDAP directory sync (B8, Q47):** every `auth.ldap_sync.interval` (default `15m`, `0` off) the reconciler looks up all LDAP accounts with the configured user filter (chunks of 50 names in one OR filter, also `name@domain` for each `strip_domains` entry). Entry missing → `deactivate` (reason `directory_missing`), AD-disabled → `deactivate` (`directory_disabled`), with `disabled_by='directory'`; an active entry re-enables accounts the sync disabled (never an admin's disable); display name and e-mail are refreshed. Any search error changes nothing. **Guard:** a run that would disable more than `max(5, 10 %)` of the LDAP accounts is refused (`auth.ldap_sync.guard`), protecting against a wrong `base_dn`. Runs are recorded in `ldap_sync_runs` (last 50) for the admin view; a PostgreSQL advisory lock keeps two Cores from syncing at once; admins can *Run now*.
- **Username mapping (B9):** `auth.ldap.username_mapping` / `auth.oidc.username_mapping` `{"strip_domains": [...]}` lower-cases the provider's name and strips a listed `@domain` (UPNs such as `carol.jensen@corp.example` → `carol.jensen`); unlisted domains stay (and are invalid, since usernames can't contain `@`). Applied to the LDAP username attribute, the OIDC username claim and the SCIM `userName`. A person the provider **authenticated** whose (mapped) name isn't a valid Airlock username gets *Your <provider> username “X” can't be used in Airlock. Ask an administrator.* (403 `bad_username`, SSH banner; audit reason `invalid_username`) instead of *Wrong username or password.*
- **RP-initiated logout (B9):** with `auth.oidc.idp_logout: true` the Core keeps the raw ID token of an SSO web session (`web_sessions.id_token_hint`, deleted with the session) and `POST /v1/web/logout` returns the discovery `end_session_endpoint` with `id_token_hint`, `client_id` and `post_logout_redirect_uri` (`auth.oidc.post_logout_redirect_url`, default `server.web_url` + `/login`). The gateway answers *Sign out* with its same-origin continue page that navigates there (a 303 after a form POST would be blocked by the `form-action 'self'` CSP). *Sign out everywhere* stays local. No `end_session_endpoint` → local sign-out only.

### 3.1 User-managed SSH keys

UX: [02-ux-flows.md §2.8](02-ux-flows.md#28-ssh-keys-shared-by-ssh-and-web). Decided in Q27.

- **Storage:** keys are stored in **PostgreSQL** by the Core and belong to the Airlock user, **whichever auth provider** the user comes from (static, LDAP or OIDC). This is what makes SSH work for SSO users. Keys are **not** config file objects. Q7's "config wins" rule doesn't apply to them, because they are user data that changes often, not deployment settings.
- **Bootstrap keys:** static users defined in the config file (for example a break-glass admin) may still have keys in the config file. Those are part of the user definition, are only used for login, and are **not shown** in the user's management window.
- **Record per key:** `id`, `user_id`, `title` (≤ 64 chars), `type`, `bits` (RSA/ECDSA), `public_key` (canonical `authorized_keys` form without options or comment), `fingerprint_sha256`, `created_at`, `last_used_at`, `last_used_ip`. Unique on `(user_id, fingerprint_sha256)`. There is **no** global uniqueness: the same key may exist on two accounts.
- **Validation (Core, authoritative):** parsed with `x/crypto/ssh` (`ParseAuthorizedKey`). Allowed: `ssh-ed25519`, `ecdsa-sha2-nistp256/384/521`, `ssh-rsa` ≥ 2048 bits, `sk-ssh-ed25519@openssh.com`, `sk-ecdsa-sha2-nistp256@openssh.com`. Rejected: `ssh-dss`, RSA < 2048, certificates, any `authorized_keys` options, and anything that looks like a private key. `x/crypto/ssh` still parses DSA keys, so the type allow-list must be enforced explicitly. The frontend check (vanilla JS in the web, Go in the SSH gateway TUI) is only for the user's convenience.
- **Limit:** max keys per user, default **10**, an admin setting (Arch §9).
- **No edit API:** create and delete only. The title is set at creation.
- **Fresh login for web adds:** the web API for adding a key requires a **recent authentication** (a short-lived step-up marker on the web session, set by logging in again in a modal). SSH-originated adds skip it, because the SSH login is fresh. Deleting does not require it.
- **SSH login:** the SSH gateway passes the offered public key to the Core, which looks it up for that user, among both stored keys and config-defined bootstrap keys. This works for accounts of **every** provider (static, LDAP, OIDC) and never contacts the external provider. On success the Core updates `last_used_at` and `last_used_ip`, and the login audit event records the key fingerprint.
- **Admin access:** no admin API to list or revoke a user's keys. Disabling the user blocks all logins, key-based included. Deleting a user deletes their keys.
- **Not in v1:** key expiry or maximum key age (Q34), and automatic import of keys from LDAP (`sshPublicKey`) or the IdP.

## 4. Runtime drivers

One interface behind which the runtime sits. Since stage E (v4) there is **one implementation, Kubernetes**, used for **every** environment: development and CI on kind, production on any conformant cluster (§4.2). The Docker driver (DinD) existed for development and the PoC until v3 and was removed (Q49); its last state is the git tag `dind-edition`.

```
RuntimeDriver
  ping · create(session_spec) · start(progress) · stop (= remove) · list · inspect · exec(uid, cmd) (attach = exec of airlock-init attach)
  ensure_pull_secret(registry key) · prune_pull_secrets · remove_image (EOL cleanup, §6.2; not implemented on Kubernetes: kubelet GC)
session_spec = { image@digest, pull secret, user uid/gid, cpu, memory, mounts[home, shared…], env, labels }
```

Airlock never builds images. It only pulls them and starts containers.

**Sessions never restart on their own.** Pods are created with `restartPolicy: Never`. A session container that exits or disappears for any reason ends the session (§5.1); it is never started again. "Stop" in the driver interface therefore means stop **and remove** (delete the pod).

### 4.1 Docker driver (DinD) — removed in v4

Until v3 a Docker driver talked to a Docker-in-Docker daemon in a Docker Compose stack (dev/PoC only, soft home quotas, all sessions ended when DinD restarted). Stage E removed it, together with Compose and the `docker` storage driver (Q49, Q19 dropped). The last DinD state is the git tag `dind-edition`; its design is in that tag's version of this section.

### 4.2 Kubernetes driver

The Kubernetes driver talks to the Kubernetes REST API directly (no `client-go`, see §10.2). It targets any conformant distribution (version floor 1.31). **Development and CI run on kind**, which is the only environment documented as tested until a production validation on k3s or RKE2 has passed (Q54). Details of the driver, the pod spec and the Helm chart: [stage E](roadmap/E-kubernetes.md).

| Concept | Kubernetes |
|---------|------------|
| Session | Pod (one per session) in the session namespace, created directly (not through a Deployment) |
| Home | One PVC per user (`home-u<uid>`), **ReadWriteOnce** by default, from the pool's StorageClass (§7.1). All of a user's sessions run on the node where the home is attached |
| `/tmp` with a read-only root fs | `emptyDir` with `sizeLimit` |
| Storage pool | `kubernetes` storage driver + StorageClass (TopoLVM is the reference) |
| Size limits | Hard (enforced by the CSI backend) |
| Limits | requests/limits incl. `ephemeral-storage` |
| Hardening | Pod Security "restricted"-compliant pods (validated by the Core; the namespace enforces "baseline" so the home-ownership helper can run, Q52), runAsNonRoot, seccomp, drop ALL, read-only root fs, no ServiceAccount token |
| `airlock-init` and passwd | Init containers: one copies `airlock-init` into an `emptyDir`, one builds `/etc/passwd`/`/etc/group` from the session image's own files |
| Unprivileged ping | The safe sysctl `net.ipv4.ping_group_range` on the pod |
| Network policy | NetworkPolicy: no ingress to sessions; control plane reachable only along the gateway → Core → PostgreSQL path. Egress rules per role later (Q4) |
| Pull credentials | Core-managed `dockerconfigjson` Secrets per registry key in the session namespace (Q55) |
| Attach | `pods/exec` over WebSocket (`v5.channel.k8s.io`) |

### 4.3 Resilience: sessions outlive the gateways, not outages

- Gateways and core **keep no session state in memory**. Everything lives in the state store and the runtime, where session containers and pods are found by their labels.
- If a gateway crashes or is upgraded, only the **attachments** drop. Sessions keep running, and users simply resume.
- On Kubernetes, gateways can run as several replicas behind a load balancer. All SSH gateway replicas must share the **same SSH host key**, otherwise users get host key warnings.
- **Outages end sessions.** If the container is lost (node restart, drain or failure, a storage outage that kills the container, OOM), the session **ends** with a recorded reason. Everything outside the user's home is gone. Airlock does **not** auto-recreate it: when the user reconnects, they are offered **Recreate** (§5.1, UX §1).
  - A pod on a lost node (`Ready=Unknown` or `DisruptionTarget` for longer than `outage_grace`, default 60 s) or a pod that is gone is ended by the reconciler with reason `outage`; leftover pods without a live session are deleted.
  - With ReadWriteOnce homes, Recreate waits until the home is free again. With node-local volumes (TopoLVM) that means until the node is back; the user gets a clear "home unavailable" message meanwhile. Accepted by the human for maintenance and failures (Q18).
- No high availability for homes on node-local storage: a node restart ends its sessions and makes its users wait. Gateway restarts are always safe.

### 4.4 Network capabilities

| Tool | Needs | v1 |
|------|-------|----|
| `ping` | Nothing, if the kernel allows unprivileged ICMP (`ping_group_range`) and the binary has **no** file capabilities or setuid bit | ✅ |
| `traceroute` (default UDP mode) | Nothing | ✅ |
| `traceroute -I/-T`, `mtr`, `tcpdump` | `NET_RAW` | ❌ Not in v1 |
| *(none of the above)* | `NET_ADMIN` | Never needed. It's for changing interfaces, routes and firewall rules. |

`NET_RAW` is only safe with **per-session network isolation**. On a network shared with other sessions, raw sockets make it possible to spoof traffic (for example ARP) and intercept other users' sessions.

## 5. Session & terminal model

- Each session container runs **`airlock-init`** as PID 1: a small static binary (§10.3) that sets up the user and runs a **persistent terminal multiplexer process** (Airlock's own, not tmux). The shell therefore survives detach, and a re-attach (SSH ↔ web) reconnects to the same shell. Because the binary is static, it works in any image that meets the contract. How it is injected into the image is an implementation detail: on Kubernetes an init container copies it into an `emptyDir` (image volumes later, stage E §E3).
- Only **one attachment** at a time. A new attach takes over the old one, and the old client gets a message.
- The hostname and prompt show the image and session number.
- **No SSH server inside the session.** The gateway reaches the shell through a stream relayed by the Core, which uses the runtime API (attach/exec). Images only need the SSH *client*, to reach target systems.
- A session records the exact **image digest** it was started from. This is what makes "Restart/Recreate → keep current version" possible when the tag has moved.
- `HISTFILE` lives in home and is appended after every command (`PROMPT_COMMAND="history -a"` or equivalent), so shell history survives the end of a session.

### 5.1 Session states

| State | Container | Counts toward the session limit | Notes |
|-------|-----------|---------------------------------|-------|
| `starting` | Being pulled or created | Yes | |
| `running` | Running; `attached` or `detached` | Yes | |
| `ended` | **Removed** | **No** | Only metadata is kept: number, name, image, tag, digest, end time and **reason** (`user-stop`, `idle-timeout`, `stop-on-disconnect`, `outage`, `admin`, `error`). Offers **Recreate** and **Remove**. Cleaned up automatically after the retention period (Q8). |

- **Stop** ends a running session: the container is stopped and removed. There is no "paused" or "stopped but resumable" state, because nothing outside home survives anyway.
- **Recreate** starts a new container for an ended session, from the same image (same digest, or the newer one if the tag has moved and the user chooses it). **Restart** is the same operation on a running session (stop + recreate). Both keep the session number and name.
- **Remove** is only available on ended sessions. It deletes the session record from the list.
- Sessions are **never recreated automatically**, not after an outage and not after an idle stop. The user is offered Recreate when they reconnect.
- When the limit is reached, Recreate is blocked like New session (ended sessions don't count, but recreating one makes it count again).

## 6. Image contract

Any image in the catalogue, including custom images, must follow this contract so Airlock can run it predictably. A separate "How to build an Airlock image" guide will cover it in detail.

| # | Requirement |
|---|-------------|
| C1 | Linux image with `bash` (or `sh`) and `coreutils`. |
| C2 | Works with an **arbitrary non-root UID/GID** injected at runtime. Airlock creates the passwd entry and sets `HOME=/home/<user>`. |
| C3 | No required `ENTRYPOINT`/`CMD` behaviour. Airlock overrides it with its own init. |
| C4 | Doesn't write outside `/home/<user>` and `/tmp` at runtime, so it works with a read-only root filesystem. |
| C5 | Labels: `airlock.image=true`, `airlock.description`, `airlock.tools` (comma-separated, or a JSON array starting with `[`), `airlock.version`, and `airlock.root=optional` if it is an opt-in sudo image. **Recommended** next to them (stage C3): the OCI labels `org.opencontainers.image.description`, `org.opencontainers.image.version`, `org.opencontainers.image.source` and `org.opencontainers.image.documentation` (http(s) links). Optional: `airlock.group`. The Core reads them from the registry (§6.2) and pre-fills the catalogue entry; `airlock.*` wins over the OCI label where both exist. |
| C6 | Pushed to one of the **named registries** (§6.1). A catalogue image is a registry key + a path. Users with the `image:custom` permission may start other paths, but only under a registry that allows custom paths. |
| C7 | Built and patched regularly by an **image pipeline outside Airlock**. Tags are immutable, and the pipeline moves `latest`. |
| C8 | Includes the OpenSSH **client**. It must **not** run an SSH server. |
| C9 | `ping` (and similar tools) must work **without** file capabilities or setuid. In a container with all capabilities dropped, a binary with file capabilities fails to run. |

**Root:** there is no root by default. Selected *opt-in* images may allow `sudo` **inside** the container. The container is still unprivileged, and the extra permission is granted per role.

### 6.1 Registries

Stage C1/C2 (work item 06). Airlock pulls from **named registries**; registries in use are ProGet, JFrog Artifactory, Harbor and Docker Hub, often with several feeds per host.

| Concept | Meaning |
|---------|---------|
| **Registry** | A named connection: **key** (`proget-ops`), **URL** = `[http(s)://]host[:port][/feed/path]` (https by default; `http://` only for dev registries), **auth** (`anonymous`, `basic`, `token`), credentials, optional custom CA (PEM, on top of the system pool), *catalogue API* flag (`_catalog` for path suggestions; off for Docker Hub) and *allow custom* flag (default on). |
| **Image** | Registry **key + path** (`proget-ops` + `airlock/ansible`). The full reference is computed: `proget.example.com/docker-ops/airlock/ansible`. Moving an image to a mirror changes the key, not its tags. `docker.io` references use the API host `registry-1.docker.io`, and one-segment paths get `library/`. |
| **Reference prefix** | `host[:port]/feed/path/`; unique per registry, so a custom reference maps to exactly one registry (longest prefix wins). |

- **Credentials are picked by registry key, not by host**, so two feeds on one host can use different logins. The Core resolves them per use and hands them to the runtime (Kubernetes: `imagePullSecrets`, stage E; until v3 Docker: `X-Registry-Auth` per pull). They never leave the Core: not in API responses (the API shows *set* / *not set*, and the `password_file` path for config registries), not to the gateways, not in logs or audit data. **One exception (Q55):** on Kubernetes the kubelet pulls, so the Core keeps one `dockerconfigjson` Secret per registry key in the session namespace, readable only by the Core's ServiceAccount.
- **Registry client** (`internal/core/registry`, Core only, standard library): `/v2/` ping, Docker **token flow** (`WWW-Authenticate: Bearer realm,service,scope` → token request with Basic credentials, cached per scope until it expires; the realm must be https unless the registry itself is http), Basic and anonymous access, `tags/list` and `_catalog` with `Link` pagination (same origin only, bounded), manifest digests (HEAD with a GET fallback), and image config blobs through the manifest (OCI index / Docker manifest list → the runtime's platform, `linux/amd64` by default; blobs verified by digest). Redirects to another host (CDN, S3) never carry the credentials. Errors are classified (`auth_failed`, `not_found`, `rate_limited`, `tls_error`, `unreachable`, `bad_response`, `credentials_unavailable`, `key_missing`) and shown as the registry's connection status.
- **Digest checks** for moving tags use this client (no longer the Docker daemon's `/distribution` endpoint), so they work the same on Kubernetes.
- **Sources:** registries come from the config file (`managed_by: config`, read-only in the UI, hot reload) and, when `registry.ui_managed` is on, from the admin UI (`managed_by: ui`). A config registry removed from the file stays and becomes UI-managed (Q7a default), keeping its password file until an admin replaces the credential.
- **UI-entered credentials (Q42):** stored in PostgreSQL sealed with **AES-256-GCM** (ciphertext = version, key id, nonce, sealed data; the registry key is bound as additional data). The key comes from a Core-only file (`registry.credentials_key_files`, base64 of 32 random bytes; a Compose secret or a Kubernetes Secret). **Rotation:** the first file encrypts and every listed file decrypts; at start-up the Core re-encrypts rows sealed with an older key (`registry.credentials_rekeyed`), then the old file can be removed. **Lost key:** the Core starts anyway; affected registries get status `key_missing` (*credentials unreadable, re-enter*), pulls from them fail with a clear error, `registry.credentials_unreadable` is audited, and an admin re-enters the credential. There is no recovery path.
- **Custom CA and the runtime:** the Core's client trusts the registry's custom CA, but the runtime that pulls must trust it too (the nodes' containerd; kind: `containerdConfigPatches`). Airlock does not distribute CAs to the runtime. The Core's own extra CAs (registries, LDAP, OIDC) can also come from a Helm-mounted CA bundle (`SSL_CERT_DIR`, stage E §E7).

### 6.2 Metadata detection, tag discovery and rules

Stage C3/C4 (work item 07). Pure logic in `internal/core/catalogue` (no database access), state in `images` / `image_tags` / `registry_rule_defaults` (migration 0006).

**Metadata (C3).** The Core reads the image config blob through the registry client (manifest → config, `linux/amd64` for multi-arch images; no pull) and detects: description (`airlock.description`, else `org.opencontainers.image.description`), tools (`airlock.tools`), version (`airlock.version`, else `org.opencontainers.image.version`; also per tag), source and docs links (`org.opencontainers.image.source|documentation`, http(s) only), group (`airlock.group`). Label values are untrusted and length-limited. Detected values are defaults; each field can be **overridden**, and an override **sticks** when later tags bring different labels. A field the admin fills in while nothing was detected counts as overridden (*manual*); every field is optional, including the description (work item 08, human feedback). The reconciler refreshes the detected values from the **newest approved tag**. Config-file values (`description`, `tools`, `group`) are locked overrides.

**Tag states.** `approved` · `discovered` (seen in the registry, waiting) · `ignored` (matches the ignore pattern, or ignored by an admin); plus `deprecated` and an end-of-life date as before. Every tag stores **how** it got its state (`config`, `admin`, `rule`, `tracked`, `discovery`) with the rule text or admin name, and who deprecated it (`config`, `admin`, `rule` + reason), so the admin UI shows hints such as *auto-approved by rule `^\d+\.\d+$`* or *auto-deprecated: keep newest 4*. Users only ever see approved tags.

**Newest** (work item 07, D2): the push time is the image config's `created` when plausible (2000-01-01 … now + 1 day), else the first time Airlock saw the digest; ties: moving tags first, then version-aware tag order. The user catalogue lists tags newest first.

**Rules (Q40/Q41), per image, JSON:**

```jsonc
{ "release_preset": "x.y",            // x.y | x.y.z | YYYY.MM | custom (+ "release_pattern": Go regexp, anchored, ≤ 200 chars)
  "auto_approve": true,               // approve discovered tags matching the release pattern
  "tracked": ["latest", "production"],// tracked moving tags: approved, never deprecated
  "ignore_pattern": "^sha-|^pr-",     // searched (not anchored): matching tags never reach the inbox
  "keep_newest": 4,                   // keep the newest N approved release tags, deprecate older ones (0 = off)
  "older_than_days": 0,               // also deprecate release tags older than X days (never the newest; 0 = off)
  "eol_days": 30 }                    // end of life = deprecation date + N days
```

- Auto-deprecation never touches tracked tags, config-pinned tags, tags whose push time is unknown yet, or tags with an admin decision on deprecation (an admin *undeprecate* sticks).
- New images start from the registry's **rule defaults** (`registry_rule_defaults`; locked when set in the config file, decision D7), else the **built-in defaults** (work item 07, D6): preset `x.y.z`, auto-approve **off**, track `latest`, ignore `^sha-|^pr-`, keep newest 4, EOL 30 days.
- The **dry run** evaluates proposed rules on the image's stored tags with the same function the save and the reconciler use; saving applies exactly that plan.

**Discovery (C4).** Every `catalogue.discovery_interval` (default 15 min, `0` = off; Docker Hub at most hourly) and on *Check now*, per image: `tags/list` (paginated) → new tags matching the ignore pattern are stored as `ignored` without further requests; the others get their config read (≤ 20 per image and run, ≤ 5 on Docker Hub; the rest next run) and are stored as `discovered` → the rules run → detected metadata is refreshed. A `429` backs the registry off for `Retry-After` (default 15 min) for discovery and digest checks. One run at a time per Core.

**Config images** (work item 07, D1): discovery runs only for config images that carry `rules`; their listed tags are pinned (never auto-deprecated, `deprecated`/`eol` from the file); discovered and rule-approved tags live in the state store and are read-only in the UI.

**Digest checks** (every minute, approved tags): `HEAD` the manifest; when a tag moved, read version, labels and created time from the config blob, prefetch the image (unless deprecated), flag running sessions as *newer available* and audit `image.tag_moved`.

**End of life** (§2): a tag past its EOL date can't start sessions; running sessions continue and show *deprecated* with the newest usable tag (restart/recreate may switch to it). Once **no non-ended session** uses the tag (by tag or digest), the reconciler removes the local image (`repo:tag`, and `repo@digest` unless a live tag shares the digest) through `RuntimeDriver.RemoveImage` (Kubernetes: not implemented, the kubelet's image GC applies; the removed Docker driver removed it without force). Work item 07, D4: immediately, no extra grace.

## 7. Storage layout inside a session

| Path | Type | Lifetime | Default size |
|------|------|----------|--------------|
| `/home/<user>` | **The only persistent storage.** Per user, same in every image | Until the user is deleted | **10 GiB**, admin-expandable |
| `/shared/<name>` | Persistent, shared *(nice to have)* | Until removed | Per directory |
| everything else (incl. `/tmp`) | Container layer or tmpfs | **Lost when the session ends** (stop, idle timeout, restart, outage) | n/a |

- There is **no scratch volume** (dropped in v0.3). Large files go in home, which is why the default home size went up from 5 to 10 GiB.
- Anything a user writes outside home is never cleaned up by Airlock, because it disappears with the container. There is no attempt to save or restore the container's writable layer, scrollback or running processes.
- Credentials for target systems (`~/.ssh`, kubeconfigs, vault files) live in home for v1.

### 7.1 Storage pools

#### Terms

| Term | Meaning | Example |
|------|---------|---------|
| **Storage backend** | The system that actually stores the bytes. Airlock does not install or manage it. | TopoLVM (local LVM), Longhorn, Ceph, Dell PowerScale, NetApp |
| **Storage driver** | Airlock code that knows how to ask one *kind* of backend for volumes. | `kubernetes` (creates PVCs) |
| **Storage pool** | A named, configured **connection**: one driver plus its parameters. Comparable to a database connection string. | `main` → driver `kubernetes`, StorageClass `topolvm-airlock` |
| **Volume** | One home (or later shared) space, created **in** a pool, with a size limit. Records the pool it lives in. | `home-u10001` (alice), 10 GiB |

- **v1 supports exactly one pool**, i.e. one storage connection. Every volume still **records which pool it lives in**, so that multiple pools can be added later without changing the data model.
- Airlock creates, resizes and deletes **volumes** through the driver. It never creates or deletes **pools** or anything inside the backend beyond its own volumes. Pools are defined by an operator in the config file.
- Later (see open questions Q16–Q17): multiple pools, rules for picking a pool for a new volume, tagging pools for home or shared use, and taking a pool out of service.

#### Storage drivers

```
StorageDriver
  create_volume(name, size, access: rwo|rwx) · resize(name, size) · delete(name) · usage(name) · mount_spec(name) → for the runtime driver
```

| Driver | Used with | Backend | Size limit |
|--------|-----------|---------|------------|
| `kubernetes` | The Kubernetes runtime (every environment, incl. kind) | Any **CSI** driver, through a StorageClass | **Hard**, enforced by the backend. A pool flag `hard_quota: false` (dev-only fallback, e.g. `local-path-provisioner`) switches to **soft** quotas: the Core measures usage, warns the user and blocks new sessions when home is full |

The `docker` storage driver (named volumes in DinD, soft quotas) was removed in v4 together with the Docker runtime (§4.1).

**Why CSI:** CSI is to Kubernetes storage what the S3 API is to object storage, a standard interface with many providers. The `kubernetes` driver only creates and resizes PVCs (`accessModes` from the pool, `ReadWriteOnce` by default; `storageClassName` from the pool config) and deletes them. It contains **no vendor-specific code**, so the backend can be replaced by changing the StorageClass.

**A StorageClass is Airlock-compatible when it supports all of** (Q18, re-decided in stage E):

1. Dynamic provisioning
2. `ReadWriteOnce` (`ReadWriteMany` optional). With RWO a home is attached to one node at a time: all of a user's sessions run on that node (node-local volumes pin pods by PV node affinity; for network RWO volumes the Core adds pod affinity and serialises a user's session starts), different users spread across nodes, and during maintenance or a node failure the affected users wait until their home is available again.
3. **Enforced** size limits (writes fail with `ENOSPC`/`EDQUOT` at the PVC size)
4. Online volume expansion (`allowVolumeExpansion: true`)
5. Normal filesystem semantics: POSIX permissions, file locking, atomic rename. **Object storage such as S3 is not suitable** for live volumes.

| Backend | Access | Hard size limit | Verdict |
|---------|--------|-----------------|---------|
| **TopoLVM** | RWO, node-local LVM volumes | Yes (logical volume size) | **Reference backend** (stage E spike passed, work item 10). Online expansion, capacity-aware scheduling, no NFS/iSCSI, runs on kind with loop devices, so dev = production. The base of Red Hat's OpenShift LVM Storage. **Not replicated**: a node down makes its users wait, a lost disk loses those homes (backups required, Q11). Needs `lvm2` and a volume group on every node. |
| OpenEBS LVM LocalPV | RWO, node-local | Yes | Fallback with the same model. |
| `local-path-provisioner` | RWO (RWX with a shared path) | **No** | Dev-only fallback with `hard_quota: false`. |
| Longhorn | RWO, or RWX via one NFS share-manager pod per volume | Yes | Compatible, replicated; the upgrade path when homes must survive a node. Not the default: needs `open-iscsi` on every node and cannot run on kind. |
| Rook-Ceph (RBD / CephFS) | RWO / RWX | Yes | Compatible, but heavy (3+ nodes, high RAM) for this size. |
| JuiceFS CE | RWX | Yes (directory quotas) | Compatible. Needs S3 plus a metadata DB and FUSE. |
| Dell PowerScale CSI, NetApp Trident, other enterprise CSI | RWX | Yes (e.g. PowerScale SmartQuotas) | Compatible. Plug in later through a StorageClass, no Airlock code. |
| OpenEBS Hostpath with XFS quotas | RWO | Yes | **Not compatible**: no resize. |
| `csi-driver-nfs`, `nfs-subdir-external-provisioner` | RWX | **No** | **Not compatible**: the PVC size is not enforced. |

**Home ownership (Q52):** a new volume's root is owned by root. A short-lived `prepare-home` helper pod (root with only `CHOWN`, volume root only, no network, no token) runs once per new volume in the session namespace; `fsGroup` is not used. Details in [stage E §E4](roadmap/E-kubernetes.md#e4-storage-q18-q52).

**Encryption at rest** is the storage layer's job (LUKS under the volume group, encrypted arrays, encrypted backups) and an operator requirement; per-user home encryption is not planned.

### 7.2 Backups and offloading

Backups of home and shared volumes go to an **external system**, separate from the pools. They are **required before production** (Q11), because the reference backend is not replicated; the design is its own stage after E (candidates: CSI volume snapshots exported to S3/NFS, or a file-level backup job per home). Offloading or tiering home data to a data lake is a nice-to-have, not a requirement (Q33).

## 8. Audit & observability

v1 events, all structured and forwarded to the SIEM:

- Login success and failure (user, source IP, channel, auth provider, the failure **reason**, and the key fingerprint for public key logins); `login.no_account` (external login without an account), `auth.provider_mismatch` (Q39), step-up `login.reauth` / `login.reauth_failure`
- Access requests: `access.requested`, `access.approved` (source admin, `user_created`, `auto_provision` or `scim`), `access.rejected`, `access.expired`, and `user.created` (source `admin`, `access_request`, `config`, `auto_provision` (with the rule) or `scim`)
- Provisioning (§3.2): `auth.auto_provision_skipped` (no roles left, claim overage, rule errors), `user.deactivated` / `user.reactivated` (source `scim` or `directory`, reason, sessions ended), `user.roles_changed` (source `scim_group`), `scim.user.updated|adopted|deprovisioned`, `scim.group.created|updated|deleted`, `scim.auth_failure` (never the token), `auth.ldap_sync.run` (when something changed or failed), `auth.ldap_sync.guard`, `admin.auth.ldap_sync.requested`; `logout` records `idp_logout`; raw login names in `login.failure` are truncated to 256 characters
- SSH key added and deleted (user, channel, source IP, key type, fingerprint, title)
- Session create, attach, detach, takeover, stop, restart, recreate, end (with reason) and remove (user, image@tag, session id)
- **Outbound connections** (user, session, destination IP:port, time). These come from the container network layer (for example conntrack or flow logs on the session network), so users can't bypass them.
- Catalogue automation (§6.2, Core, channel `system`, never credentials): `image.tag_discovered` (one per image and run: new tags, ignored count), `image.tag_auto_approved` (`by` rule or tracked, the rule), `image.tag_auto_ignored` / `image.tag_auto_unignored`, `image.tag_auto_deprecated` (reason, EOL), `image.tag_moved` (versions, prefetched), `image.tag_eol`, `image.local_removed` (refs), `image.metadata_detected` (changed fields, which of them stay overridden), `image.check_failed` (on a new error kind). Each carries `trigger` (`schedule`, `check`, `created`, `rules_saved`). Admin: `admin.image.saved` (overrides, rules, approved tags), `admin.image.rules_saved`, `admin.image.tag_approved` (`tracked`), `admin.image.tag_ignored`, `admin.image.tag_saved|tag_deleted|deleted|checked`, `admin.registry.rule_defaults_saved`
- Admin actions (user, role, quota and catalogue changes); registries (§6.1): `admin.registry.created`, `admin.registry.updated` (changed field names, never values of secrets), `admin.registry.deleted`, `admin.registry.tested` (status), and from the Core `registry.credentials_rekeyed` / `registry.credentials_unreadable` (Q42); `config.applied` counts registries

Later: full session recording (asciicast) and file transfer logging.

## 9. Configuration

Settings come from three places, which keeps Airlock GitOps-friendly:

| Source | Used for | Reloadable without restart? |
|--------|----------|-----------------------------|
| **Environment variables** | Bootstrap only: state store connection, listen addresses, path to the config file | No, a restart is needed |
| **Config file** (mounted file or ConfigMap, **JSON with `//` and `/* */` comments**) | Anything an operator wants to manage in Git: auth providers, runtime driver, storage pool, registry allow-list, defaults, quotas, policies, users, images… | **Yes, hot reload** by watching the file and/or on `SIGHUP`. A mounted ConfigMap updates within about a minute (not when mounted with `subPath`). |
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

**Registries** (`registry.registries[]`, §6.1) **hot-reload**: password files are read per use, so registries (and images that reference them) can be added without a restart. Example:

```jsonc
"registry": {
  "ui_managed": true,                                        // admins may add registries in the UI (bootstrap)
  "credentials_key_files": ["/secrets/registry_credentials_key"], // Q42, bootstrap, Core only
  "registries": [
    { "key": "proget-ops", "url": "proget.example.com/docker-ops", "auth": "token",
      "username": "airlock-ops", "password_file": "/secrets/proget_ops_token" },
    { "key": "dockerhub", "url": "docker.io", "auth": "anonymous" }
  ]
},
"images": [{ "name": "ansible", "registry": "proget-ops", "path": "airlock/ansible", "tags": [{ "tag": "latest" }] }]
```

**Catalogue** (§6.2): `catalogue.discovery_interval` is an ordinary setting (duration, default `15m`, `"0"` = off; UI-editable, lockable from `settings`). Images may carry `group` and `rules` (discovery for a config image needs `rules`); registries may carry `rule_defaults` (locked in the UI). Example:

```jsonc
{ "key": "proget-ops", "url": "proget.example.com/docker-ops", "auth": "token", "username": "airlock-ops",
  "password_file": "/secrets/proget_ops_token",
  "rule_defaults": { "release_preset": "x.y", "auto_approve": true, "tracked": ["latest"], "keep_newest": 4, "eol_days": 30 } }
```

**Bootstrap-only sections:** `runtime`, `storage`, `registry.ui_managed` and `registry.credentials_key_files`, `server` (name, `web_url` = the public web address used in SSH login messages) and `auth` (the external provider, Q39) are read at start-up. A hot reload that changes `auth` or `server` is logged and ignored until the Core restarts, because `auth` references secret files (bind password, CA bundle) that only the Core reads. Providers are config-file only and shown read-only in the admin UI. The same applies to `auth.scim` (token file), `username_mapping`, `idp_logout` and `post_logout_redirect_url`. The **provisioning policy** is in ordinary settings instead (UI-editable, lockable from the config file's `settings` section, hot reload): `auth.auto_provision` and `scim.group_roles` (JSON values validated by the Core), `auth.access_requests` (bool) and `auth.ldap_sync.interval` (duration, `"0"` = off) (§3.2).

The config file is **JSON with comments**: `//` line comments and `/* */` block comments are allowed and stripped by Airlock's own small pre-parser (string-aware) before `encoding/json` parses it. No YAML (it would need a third-party parser, §10.2). Trailing commas are not allowed.

## 10. Technology, dependencies & packaging

### 10.1 Language: Go

All Airlock components are written in **Go** (current stable release). The workload is mostly I/O proxying for a few dozen terminals, so raw speed doesn't separate the candidates. Dependencies, security and maintainability do:

- **The standard library covers most of what we need:** HTTP/1.1 and HTTP/2 server and client, TLS, crypto, JSON, `html/template`, `embed` (web assets inside the binary), `log/slog`, `database/sql`, Unix sockets and `os/exec`.
- **FIPS 140-3:** since Go 1.24 the standard library contains a validated cryptographic module that can be switched on at runtime (`GODEBUG=fips140=on`). No extra library is needed if FIPS becomes a requirement.
- **Supply chain tooling built in:** the module checksum database, `go mod vendor`, `govulncheck` (reports only vulnerabilities in code that is actually reachable), and the dependency list embedded in every binary (`go version -m`).
- **Static binaries** run on a minimal base image (§10.3) and can be injected into arbitrary session images (`airlock-init`, §5).
- Goroutines map naturally onto one connection per terminal.
- AI agents write idiomatic Go reliably: a small language, one formatter (`gofmt`), strict compiler.

Rejected alternatives:
- **Rust:** an equally good fit on performance and safety, but the async ecosystem (`tokio`, `russh`, `kube-rs`) brings in hundreds of crates, which goes against §10.2.
- **Python:** fine for the mockups, but needs a runtime in every image, is slower, and the SSH server and crypto libraries pull in native dependencies.
- **Java and C#:** heavy runtimes, and few SSH server options.

### 10.2 Dependency policy: standard library first

- Use the **standard library wherever humanly possible**, even if that means writing more code. Every third-party module must be justified (what it does, why the standard library isn't enough, who maintains it) in the work item's `HANDOVER.md` and listed in the table below.
- All dependencies are **vendored** (`go mod vendor`, committed to git). That keeps them reviewable in diffs and makes offline or air-gapped builds possible.
- Each binary links only what it imports (§10.3). The gateways must not import the state store driver or the runtime clients.

| Need | Decision | Status |
|------|----------|--------|
| SSH server (SSH gateway) | `golang.org/x/crypto/ssh` (maintained by the Go team) | v1 |
| Password hashing | `golang.org/x/crypto` (argon2id or bcrypt) | v1 (argon2id) |
| CPU feature detection | `golang.org/x/sys` (only the `cpu` package), pulled in **transitively** by `x/crypto` (argon2, blake2b, chacha20). Not imported by Airlock code; `airlock-init` uses the standard `syscall` package for its PTY | v1 (indirect) |
| PostgreSQL (Core only) | `github.com/lib/pq` (`database/sql` driver, no transitive dependencies) | v1 |
| Docker API (Core only) | **No SDK.** Own REST client over the Unix or TCP socket, including hijacked attach streams | v1–v3; **removed in v4** (Q49) |
| Kubernetes API (Core only) | **No `client-go`.** Own REST client for the few resources we need (Pod, PVC, Secret, Node, watch), in-cluster service account auth, exec and attach over WebSocket (`v5.channel.k8s.io`) | v1 |
| WebSocket (web gateway, and the Kubernetes exec client) | **Own implementation** of RFC 6455 | v1 |
| Config file comments | Own string-aware comment stripper in front of `encoding/json` | v1 |
| Registry v2 / OCI distribution client (Core only) | **Own code** on `net/http` (token flow, pagination, manifests, config blobs; §6.1). No `go-containerregistry` | v3 (stage C, work item 06) |
| Encryption of UI-entered registry credentials (Core only) | Standard library `crypto/aes` + `crypto/cipher` (AES-256-GCM; Q42) | v3 (stage C, work item 06) |
| TUI (SSH menu) | **Own code**, writing ANSI escape sequences directly (no curses or TUI framework) | v1 |
| SFTP | `github.com/pkg/sftp` is the candidate | Later (Q32) |
| LDAP (Core only) | `github.com/go-ldap/ldap/v3` v3.4.15 (Q35): search, bind, StartTLS, LDAPS, filter escaping. Writing our own BER/LDAP client was rejected. Maintained by the go-ldap community (MIT) | v2 (stage B) |
| LDAP transitive | `github.com/go-asn1-ber/asn1-ber` v1.5.8 (BER encoding, go-ldap maintainers), `github.com/Azure/go-ntlmssp` v0.1.1 (NTLM bind support compiled into go-ldap, unused by Airlock, Microsoft), `github.com/google/uuid` v1.6.0 (go-ldap helpers, Google). The gateways must not link any of them (`internal/depcheck`) | v2 (indirect) |
| OIDC | Own code on top of `net/http` and `crypto` (discovery, JWKS, JWS RS/ES verification, claims, PKCE). No third-party module | v2 (stage B) |
| SAML | **Not planned** (decided by the human, 2026-11-28, work item 05; research in [work/04-auth-oidc/SAML-RESEARCH.md](../work/04-auth-oidc/SAML-RESEARCH.md)): OIDC covers PingFederate and Entra ID; a SAML-only IdP goes through an OIDC broker. A library (`crewjam/saml` + `goxmldsig` + 4 more modules) would put an XML signature engine on the login path | Dropped |
| SCIM 2.0 (service provider) | Standard library (`internal/core/scim`: filter parser, PATCH engine, discovery documents); no SCIM library | v2 (work item 05) |
| Web frontend | **Vanilla HTML/CSS/JS, no build step, no framework.** Only **xterm.js** (and its fit addon) vendored as static files and served through `embed`. Pinned in the PoC: `@xterm/xterm` 6.0.0 and `@xterm/addon-fit` 0.11.0 (MIT, maintained by the xterm.js team; sha256 in the work item handover) | v1 |

### 10.3 Packaging: one repo, separate images

One Go module, one repository and **one version tag**, but a separate binary and image per component:

| Image | Binary (`cmd/…`) | Contains | Reaches | Holds secrets |
|-------|------------------|----------|---------|---------------|
| `airlock-core` | `airlock-core` | API, reconciler, auth modules, storage and runtime drivers, PostgreSQL driver, registry client | PostgreSQL, runtime API, storage, registries | DB password, runtime credentials, registry credentials and the credentials key |
| `airlock-ssh-gateway` | `airlock-ssh-gateway` | SSH server, TUI, Core API client | Core only | SSH host key |
| `airlock-web-gateway` | `airlock-web-gateway` | HTTP/WebSocket server, embedded web UI, Core API client | Core only | TLS certificate |
| `airlock-init` | `airlock-init` | PID 1 and terminal multiplexer for session containers | nothing | nothing |

Shared code lives in `internal/`. The gateways only use the Core API client package.

Why separate images instead of one image with subcommands (both were considered):
- **Smaller blast radius:** a bug in the SSH or HTTP parser gives the attacker no DB password or runtime credentials, and no core code to reuse. A single binary would contain all of it.
- **Meaningful scanning:** CVE scanners and `govulncheck` report per binary, so a vulnerability in core-only code doesn't flag the user-facing images.
- **Network segmentation:** NetworkPolicy makes sure only the Core reaches PostgreSQL and the runtime API.
- **Failure isolation:** each component crashes and restarts on its own (G10), and gateways scale independently.

The trade-offs we accept:
- **An authenticated internal API** between the gateways and the Core. The v1 PoC uses a **shared secret read from a file** (`Authorization: Bearer`), the same for both gateways, and the Core trusts the gateway's `X-Airlock-User` header. **Decided for stage E (Q56):** separate secrets per gateway (the web gateway's secret can't assert a user; web requests carry a Core-verified web token) and one-time Core-issued tickets for SSH password logins. SSH key logins remain trusted to the hardened SSH gateway. mTLS remains a later option.
- **N-1 compatibility:** the Core API must accept requests from gateways one release behind, because a rolling upgrade on Kubernetes briefly runs mixed versions.
- **Request IDs** that are carried across components, so logs can be correlated.

An optional all-in-one demo image can be added later without changing this boundary.

**Deployment:**
- **Helm chart** (`deploy/helm/airlock`, Q50), air-gap first: every image path/digest, pull secret, CA bundle and secret is a value; no chart dependencies. One Deployment per gateway (scalable) and one Core Deployment with a single replica and `strategy: Recreate` (leader election can come later). PostgreSQL external by default, optionally bundled for test/single-host installs (Q51). Details: [stage E §E7](roadmap/E-kubernetes.md#e7-deployment-helm-chart-air-gap-first-q50-q51).
- **Development and CI:** a kind cluster running the same chart plus the dev tools from `deploy/dev/` (Samba AD, Keycloak, local registry with a dev CA, demo target, image seeding), which are never part of the released chart. Docker Compose with DinD was the dev/PoC stack until v3 (tag `dind-edition`).

**Base image:** `FROM scratch` with CA certificates, or a distroless static `nonroot` image. Either way there's no shell and no package manager. The binaries are built with `CGO_ENABLED=0` and `-trimpath`.

### 10.4 Supply chain

- Vendored dependencies (§10.2) and `go.sum` verified against the Go checksum database.
- `govulncheck` and `go vet` in CI. CI fails on reachable vulnerabilities.
- An SBOM per image, generated from the binary's embedded module list.
- Signed images (for example cosign) and reproducible builds (`-trimpath`, pinned toolchain).
- FIPS 140-3 mode available as a switch (§10.1). Whether it's required is not known yet. Nothing in the design prevents it.
