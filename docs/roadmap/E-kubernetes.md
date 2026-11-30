# Stage E — Kubernetes runtime and storage drivers

> Status: **Draft v0.5** · Stage status: **in-progress** (on `main`; `stage-e` merged) · Version: **v4** · Index: [README.md](README.md)
>
> v0.5 (2026-11-30, decision by the human): `stage-e` was **merged into `main` early**, after work item 10, with `make test`, the default (36/36), LDAP (49/49) and OIDC (55/55) E2E suites green on kind. Acceptance criteria not yet verified at merge time (moved to work item 11, now on `main`): *Pull failed* in E2E, hard quota and online PVC growth through Airlock, two workers + cordoned node, two SSH gateway replicas, a server-side "restricted" check of session pods.
>
> v0.4 (2026-11-29, work item 10 as built): TopoLVM spike passed (reference backend confirmed, §E4); sample images are built on the host and pushed with `crane` instead of an in-cluster seeding Job (human decision H1, §E1); the Core reads JSON kubeconfigs only (H2, §E2); dev secrets are generated on the host and the chart only takes `existingSecret` (H3, §E7); the `runtime.Driver` reshape is recorded in §E3; make targets settled (§E1).
>
> v0.3 (2026-11-29, decisions by the human): Q49–Q56 decided, Q18 re-decided (RWO baseline, TopoLVM reference), Q11 required before production. **DinD, Docker Compose and the Docker runtime/storage drivers are removed**; all development and CI move to **kind**, including the dev tools (Samba AD, Keycloak, registry). The last DinD state is the git tag `dind-edition`. Stage E is developed on the branch `stage-e` and merged to `main` only when the E2E suite passes on kind.
> v0.2: environment tiers, Helm chart for air-gapped installs, driver mapping, NetworkPolicy and pod hardening in scope. v0.1: first scope.

## Goal

Replace the Docker runtime with a `kubernetes` runtime driver and a `kubernetes` storage driver, run every development and CI environment on **kind**, and ship Airlock as an **air-gap-friendly Helm chart**. Only kind is claimed as tested until a production cluster has been validated (Q54).

## Why

- Every production deployment runs on Kubernetes (decided). v1–v3 only had DinD, which was dev/PoC only, so **E blocks a real rollout**.
- Kubernetes gives hard home quotas (CSI), Pod Security, NetworkPolicy and RuntimeClass (needed by stage X).
- Target environments may be **air-gapped**: no internet, internal registries (ProGet, Artifactory, Harbor) with an internal CA. Everything E ships must work there with values only.
- Airlock is unreleased and has one developer, so the Docker path is dropped instead of being maintained next to Kubernetes (Q49).

## Current state (at tag `dind-edition`, end of v3)

- `internal/core/runtime/kubernetes` and `storage.Kubernetes` are stubs ("not implemented"); `storage.Kubernetes.HardQuota()` is hard-coded `true`.
- The `runtime.Driver` interface (`internal/core/runtime/runtime.go`) was shaped by Docker: `Pull` with byte progress, `Create` (also writes passwd/group through the archive API), `Start`, `Exec(uid)`, `RemoveImage`. §E3 maps each call.
- The docker storage driver fixes home ownership with a root helper container that has only `CAP_CHOWN` (`DockerVolumes.Ensure` → `RunHelper` → `airlock-init prepare-home`).
- Stage C delivered the Core's own **registry client** (`internal/core/registry`): digests, labels and created times come from the registry, not from the runtime.
- `internal/ws` has a WebSocket client that can be reused for exec over `v5.channel.k8s.io`.
- Gateway → Core authentication: **one shared secret** (`core_api_secret`) for both gateways; with it, the Core trusts the `X-Airlock-User` header (`internal/core/server/server.go`, `user()`). See §E6 and Q56.
- Dev workflow: `make up` (Compose + DinD), `make up-ldap` / `make up-oidc` (profile `auth-sim`: Samba AD, Keycloak), `make test`, `make e2e` (`scripts/e2e.sh` + Python checks in `scripts/e2e/`, which use `docker compose exec/run` in places).
- Dependency policy: no `client-go`; talk to the API server with `net/http` (Arch §10.2). kind, Helm and kubectl are developer/operator tools, not Go dependencies.

## E0. Branch and removal plan (Q49)

- Tag `dind-edition` marks the last commit with the DinD stack (annotated tag on `main`).
- All stage E work happened on the branch **`stage-e`** until the merge on 2026-11-30 (v0.5); since then it continues on `main` (AGENTS.md §5).
- Merge `stage-e` → `main` when: `make test` passes and the full E2E suite (default, LDAP, OIDC checks) passes on kind. **Done 2026-11-30** (v0.5): merged after work item 10 at the human's request; the remaining acceptance criteria below are completed on `main` by work item 11.
- Removed on the branch: `compose.yaml`, the `dind`/`seed-images`/`init-bin`/`secrets-init` Compose services, `internal/core/runtime/docker`, `storage.DockerVolumes`, the `runtime.docker` config section, DinD-specific README/Makefile content. Docker modes (Q19) are dropped.
- The DinD-only soft-quota path stays in the Core **only if** the storage fallback (§E4) needs it; otherwise it is removed too.

## E1. Environments (Q49, Q54)

| Tier | Cluster | Storage | Quotas | Used for |
|------|---------|---------|--------|----------|
| **Unit** | none: fake API server (`httptest`) | fake | n/a | Driver logic, pod specs, watch/reconnect, error mapping, Helm rendering (`helm lint`/`helm template`) |
| **Dev / CI** | **kind**, 1 control-plane + 1–2 workers | **TopoLVM** on a loop-backed LVM volume group (fallbacks in §E4) | **Hard** | All development, the full E2E suite, multi-node tests, Kubernetes version matrix (kind node images) |
| **Production validation** (follow-up work item) | k3s **or** RKE2 (no preference; should work on both) | TopoLVM on a real disk | Hard | Validating a real distribution before the docs claim support for it |
| **Production** | Any conformant cluster | Any compatible StorageClass (§E4) | Hard | Real use |

- **Documentation claims only kind** as tested until the production validation work item has passed on a distribution (Q54). OpenShift is not claimed.
- Dev tools run **inside kind** too, from `deploy/dev/` (never in the released chart): Samba AD DC (runs unprivileged today), Keycloak, the local registry (TLS with a **dev CA**, to exercise the air-gap CA path), `demo-target`, the dev CA itself, and image seeding. **As built (work item 10, H1):** the sample images are built on the host with `docker build` and pushed into the in-cluster registry by a throwaway `crane` container on the `kind` Docker network (`make seed-images`, `make publish`, `make publish-tag`); no in-cluster builder and nothing privileged.
- Host ports stay the same through kind `extraPortMappings`: web `localhost:8080`, SSH `localhost:2222`, Keycloak `localhost:8180`.
- Host prerequisites (bootstrap, work item 09): Docker, `kind`, `kubectl`, `helm` (pinned versions, checksums), `lvm2` and a loop-backed volume group for TopoLVM (one-time, needs `sudo`). The WSL2 kernel (6.18, checked 2026-11-29) has device-mapper, loop devices and XFS.
- Make targets (settled in work item 10; logic in `scripts/dev/kind.sh`): `make up` (create/refresh the kind cluster, build and load images, install `deploy/dev` + the chart), `make up-ldap` / `make up-oidc` (same, other config), `make down` (delete the cluster, keep nothing), `make e2e`, `make test` (adds `helm lint`/`helm template`). Every target bounded by `timeout`.

## E2. Kubernetes API client

- **Auth:** in-cluster service account (projected token re-read on rotation, CA from `/var/run/secrets/kubernetes.io/serviceaccount/`), and an out-of-cluster **kubeconfig subset** for development (one context; client cert/key or token; `certificate-authority(-data)`; no exec plugins). **JSON only** (no YAML parser, Arch §10.2; human decision H2): `kubectl config view --raw --minify --flatten -o json`.
- **Resources:** Pod, PVC, Secret (pull secrets), Event (pull errors), optionally Node and StorageClass (read-only, §E6).
- **Watch** pods by label selector with `resourceVersion` and bookmarks; on `410 Gone` relist. Polling fallback; the reconciler must not depend on a watch staying open.
- **Exec/attach:** WebSocket `v5.channel.k8s.io` (v5 adds the stdin close signal → `Stream.CloseWrite`). No SPDY fallback; version floor 1.31 (Q54).
- **Errors:** `Status` objects mapped to `runtime.IsNotFound`, conflict, forbidden (logged with the missing verb/resource) and quota exceeded.

## E3. Runtime driver: mapping the interface

| `runtime.Driver` call | Kubernetes |
|-----------------------|------------|
| `Ping` | `GET /version` + `SelfSubjectAccessReview` per needed verb at start-up; a clear error lists missing permissions |
| `Pull(repo, ref)` | **No pull.** Digest, version and created time from the **registry client**; the kubelet pulls when the pod starts. No byte progress: the start step shows an indeterminate *Pulling image…* driven by pod events (`Pulling`/`Pulled`) |
| `Create(spec)` | Creates the Pod (which starts it). `ErrImagePull`/`ImagePullBackOff` → the existing *Pull failed* step error after a timeout, then the Pod is deleted |
| `Start(id)` | Waits for `Running` (the Core's step sequence is kept) |
| `Stop(id)` | `DELETE` pod, `gracePeriodSeconds: 5`, wait until gone |
| `List` / `Inspect` | Label selector in the session namespace; `Running`, `OOMKilled`, `ExitCode` from pod and container status |
| `Exec(id, uid, cmd, env)` | Exec in the session container. Kubernetes runs exec as the pod's `runAsUser`: a different `uid` is **rejected**. `env` is passed as arguments to `airlock-init` |
| `RemoveImage` | Not implemented (kubelet image GC) |
| Prefetch on tag move | No-op in E (logged once); pre-pulling is a later optimisation |

The `runtime.Driver` interface may be reshaped now that Docker is gone; that is the implementer's call, recorded in the work item. **As built (work item 10):** `Pull` is gone (the Core resolves digest and version with its registry client before creating the pod); `Create` creates the pod and `Start(id, progress)` waits for `Running`, reporting *Pulling* from pod events and returning a classified `StartError` (`pull`, `unschedulable_home`, …); `EnsurePullSecret`/`PrunePullSecrets` manage the Q55 Secrets; `Exec(id, uid, cmd)` has no env (the attach ID travels in the mux hello frame); `RemoveImage` stays and returns `ErrNotImplemented`. The start shows five steps: quota, resolve, home, pull, start.

**Pod spec** (one Pod per session, created directly, `restartPolicy: Never`):

- Labels as in v1 (`airlock.managed`, `airlock.user`, `airlock.session-id`, …); name derived from the session id.
- `securityContext` (Pod Security "restricted" compliant): `runAsNonRoot`, `runAsUser`/`runAsGroup` = user UID/GID, `seccompProfile: RuntimeDefault`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `readOnlyRootFilesystem: true` (image contract C4), sysctl `net.ipv4.ping_group_range`.
- `automountServiceAccountToken: false`, a dedicated empty ServiceAccount, `enableServiceLinks: false`.
- Requests/limits from quotas, an **`ephemeral-storage` limit**, `/tmp` as `emptyDir` with `sizeLimit`.
- Optional per config: `runtimeClassName` (stage X), `nodeSelector`, `tolerations`, `priorityClassName`, `dnsConfig` (search domains), `hostUsers: false`.
- **The Core refuses to create a session pod that is not "restricted"-compliant** (unit-tested validator), because the namespace enforces only "baseline" (§E6, Q52).
- **Placement under RWO (Q18):** with node-local volumes (TopoLVM) the PV's node affinity pins the pod automatically. With network RWO volumes (Longhorn RWO, Ceph RBD) the Core adds a required pod affinity to the user's running session pods (`topologyKey: kubernetes.io/hostname`). Session starts are **serialised per user** so two first sessions can't race onto different nodes. A pod that can't be scheduled because its home's node is unavailable is mapped to a clear error (*Your home is on a node that is unavailable or in maintenance. Try again later.*) instead of hanging in `Pending`.

**`airlock-init` and passwd injection (two init containers):**

1. `init-bin` (image `airlock-init`, overridable): `airlock-init install /airlock` into an `emptyDir`.
2. `init-user` (the **session image**, `/airlock/airlock-init prepare-user …`): reads the image's `/etc/passwd`/`/etc/group`, upserts the user (logic of `docker.UpsertEntry`, moved to a shared package), writes both into a second `emptyDir`.
3. The session container mounts them over `/etc/passwd` and `/etc/group` with `subPath`, and `/airlock` read-only → **read-only root filesystem**.

Image volumes (`volumes[].image`, on by default since 1.35, GA 1.36) can replace step 1 later (`runtime.kubernetes.init_method`).

**Session pull credentials (Q55, decided: option A):** the Core keeps one `kubernetes.io/dockerconfigjson` Secret per registry key in the session namespace (deterministic name, label `airlock.registry=<key>`), created/updated/deleted from its registry config and UI, referenced in `imagePullSecrets`. Deliberate deviation from "credentials never leave the Core" (Arch §6.1). Only the Core's ServiceAccount can read Secrets there; session pods have no token. **Airlock's own image pull secret** (Helm `global.imagePullSecrets`) is separate and is never reused for session images; a registry used for both must be configured twice.

**Registry CA on the nodes:** Airlock does not distribute CAs to containerd (Arch §6.1). kind: `containerdConfigPatches`; other distributions: documented by the operator guide later.

## E4. Storage (Q18, Q52)

**Requirements for a compatible StorageClass** (replaces the RWX list in Arch §7.1): dynamic provisioning; **ReadWriteOnce** (RWX optional); **enforced** size limits; online expansion; normal filesystem semantics.

- RWO means one **node** at a time; several pods on that node can share the volume. Accepted consequences (human, 2026-11-29): all of a user's sessions run on one node; different users spread across nodes; during node maintenance or failure the affected users wait until their home is available again.
- Pool keys: `kubernetes.storage_class`, `access_mode` (`ReadWriteOnce` default, `ReadWriteMany` allowed).

**Reference backend: TopoLVM** (local LVM logical volumes, CSI):

- Hard limit (the LV size), online expansion, capacity-aware scheduling (new users land on nodes with free space), no NFS or iSCSI. Red Hat's OpenShift LVM Storage (LVMS) is built on it.
- Runs on kind with loop devices (TopoLVM's own demo). **Dev and production use the same storage.**
- **Not replicated:** a node down → its users can't start sessions; a lost disk → those homes are lost. Hence **backups (Q11) are required before production**.
- Spike at the start of work item 10: TopoLVM on kind under WSL2 (lvmd mode, loop-backed VG from work item 09, privileged node plugin). **Result: passed** (chart 17.3.1 / app 0.42.1, lvmd DaemonSet, custom kind node image with `lvm2` and udev off, worker with `/dev` mounted, webhooks off so no cert-manager): PVC bound in 5 s, writes stop with `ENOSPC` at the size, online expansion 1 → 2 GiB works, the LV goes with the PVC. Fallbacks not needed.
- Fallbacks, in order: OpenEBS LVM LocalPV (same model); then `local-path-provisioner` with **soft** quotas (the Core measures usage, warns, blocks new sessions; pool flag `hard_quota: false`, dev-only, a warning at start-up).
- Upgrade path for replication later: Longhorn in RWO mode or an enterprise array (PowerScale). No Airlock code change; placement rules above cover both.
- Rejected: Longhorn as the default (can't run on kind, NFS share-manager pod per RWX volume), OpenEBS Hostpath with XFS quotas (no resize), Piraeus/LINSTOR (DRBD kernel module in an air gap), Mayastor (hugepages, dedicated cores), Rook-Ceph (too heavy at this size), `csi-driver-nfs` (no enforced size).

**Driver behaviour:**

- **Ensure:** create the PVC, **named by UID** (`home-u<uid>`), labels `airlock.managed`, `airlock.user`, `airlock.uid`, `airlock.pool`, `airlock.kind=home`. Idempotent. `volumeBindingMode: WaitForFirstConsumer` classes bind on the first session.
- **Ownership (Q52, decided):** a new volume's root is owned by root. A **prepare-home helper pod** runs once per new volume **in the session namespace** (a pod can only mount PVCs of its own namespace): fixed image `airlock-init`, fixed command `prepare-home`, root with `drop: [ALL]`, `add: [CHOWN]`, changes only the volume root (not recursive, no symlink following), no network (deny-all NetworkPolicy label), no ServiceAccount token, ~10 s lifetime, audited. `fsGroup` is not used (group only; group-writable `~/.ssh` breaks OpenSSH). With WaitForFirstConsumer, the helper runs on the node the scheduler picks and thereby fixes the home's node.
- **Resize:** patch `spec.resources.requests.storage`; shrinking is refused with a clear message; resize failures shown in the admin view.
- **Usage:** never through kubelet stats (`nodes/proxy`). The Core execs `airlock-init usage /home/<user>` in a running session (`statfs` for hard-quota pools, a bounded walk for soft-quota pools); the last value stays while no session runs.
- **Delete:** delete the PVC with the user.

## E5. Reconciler and outages

- Pod gone, `Failed`/`Succeeded` or `OOMKilled` → session ends (`outage`, `error`), pod deleted.
- **Lost node:** pod `Ready=Unknown` or `DisruptionTarget` for longer than `runtime.kubernetes.outage_grace` (default 60 s) → session ends with `outage`, pod force-deleted. With RWO, Recreate waits until the volume is free (local volumes: until the node is back).
- Leftover pods without a live session, stale pull secrets and finished helper pods are cleaned up.

## E6. Security and RBAC

**Threats the human cares about most** (2026-11-29): an attacker exploiting a bug in Airlock's code, and a user reaching another user's home.

**Namespaces:** `airlock` (Core, gateways, optional PostgreSQL) and `airlock-sessions` (sessions, homes, helper pods, pull secrets). Names configurable; the chart can create them or use existing ones.

**Pod Security in `airlock-sessions` (Q52, decided):** `enforce: baseline`, `warn: restricted`, `audit: restricted`. Rationale: "restricted" doesn't protect homes from a compromised Core (it can exec into sessions or start a non-root pod with any UID and any PVC); the only extra exposure of "baseline" is that a compromised Core could start root (non-privileged) containers, a kernel attack surface concern. Sessions stay restricted through the Core's own validator (§E3).

**Optional admission policy** (Helm `admissionPolicy.enabled`, off by default, needs cluster-scope rights to install): a `ValidatingAdmissionPolicy` bound to `airlock-sessions` that (1) requires "restricted" for every pod except the exact `prepare-home` helper shape, and (2) **cross-checks home mounts:** a pod running as UID X may only mount the PVC `home-uX`. A Core bug that mounts the wrong home is then refused by the API server.

**RBAC (Q53, decided):** namespace-scoped Roles only by default.

| Where | Verbs and resources |
|-------|---------------------|
| `airlock-sessions` Role | pods: create, get, list, watch, delete · pods/exec: create, get · pods/attach: create, get · events: list, watch · PVCs: create, get, list, watch, patch, delete · secrets: create, get, list, update, delete |
| Optional ClusterRole (`rbac.clusterRead`, off) | nodes: get, list, watch · storageclasses: get — only for node names in outage details and an `allowVolumeExpansion` check at start-up |

**NetworkPolicy (in scope; egress rules per role stay Q4):** `airlock`: default-deny ingress; gateways accept on their ports; the Core only from the gateways; PostgreSQL only from the Core. `airlock-sessions`: deny all ingress; helper pods deny all egress. kind's kindnet, k3s and RKE2 enforce NetworkPolicy; the operator guide must warn that a CNI without it removes this boundary.

**Gateway trust (Q56, decided, work item in E):**

- **Separate secrets per gateway.** The web gateway's secret may never use `X-Airlock-User`; web requests always carry a web token the Core verifies. A compromised web gateway can no longer act as any user.
- **One-time login tickets for SSH password logins:** the Core verifies the password and issues a short-lived, single-use ticket bound to the SSH connection; later calls carry it. A compromised SSH gateway can't pick an arbitrary user for password logins.
- **SSH key logins remain trusted to the SSH gateway** (the protocol proves key possession to the gateway only, like `sshd`). Mitigation: gateway hardening (non-root, read-only root fs, no ServiceAccount token, NetworkPolicy: Core only), small code surface.
- mTLS between gateways and Core stays a later option.

**Other:** gateways and Core run non-root with read-only root filesystems; gateways get no ServiceAccount token. The SSH Service uses `externalTrafficPolicy: Local` (source IPs in the audit log); the web gateway trusts `X-Forwarded-For` only from configured proxy CIDRs.

**Encryption:** at rest is the storage layer's job (LUKS on the TopoLVM disk or volume group, encrypted arrays, encrypted backups), documented as an operator requirement; in transit between nodes via CNI encryption (WireGuard in Cilium/Calico) where needed. Per-user home encryption is rejected (no password for SSO/key users, breaks stage H, the Core relays keystrokes anyway). Secrets in homes are better addressed by Q15 (agent forwarding, Vault, short-lived certificates), a candidate to pull forward after E.

## E7. Deployment: Helm chart, air-gap first (Q50, Q51)

One chart, `deploy/helm/airlock`, versioned with the release; `helm template` for kubectl and GitOps users; no Kustomize base, no Operator (Q50, decided).

| Concern | Values | Notes |
|---------|--------|-------|
| Registry for all Airlock images | `global.imageRegistry` | Includes `airlock-init` used in session pods and the optional PostgreSQL image |
| Per-image path, tag, digest | `images.<name>.repository`, `.tag`, `.digest` | Digest wins; default tag = `appVersion` |
| Pull secrets for Airlock's own images | `global.imagePullSecrets` | Never reused for session images (Q55) |
| `airlock-init` for session pods | rendered into the Core config (`runtime.kubernetes.init_image`) | |
| CA bundle for the Core's outbound TLS | `global.caBundle.existingConfigMap` / `.existingSecret` / inline | Mounted and added via `SSL_CERT_DIR` next to the system CAs |
| Secrets | `existingSecret` for each: DB password, per-gateway API secrets (Q56), SSH host key, registry credentials key (Q42), web TLS, LDAP bind password, OIDC client secret, SCIM token | **As built (H3):** one `secrets.existingSecret` with the Core's files (gateways mount only `core_api_secret`) and `sshGateway.hostKey.existingSecret`; dev secrets are generated on the host (`airlock-core gen-secrets` in a container) and created with kubectl. The in-chart generation Job is deferred; no `lookup` |
| Airlock config | `config` (object → JSON ConfigMap) or `existingConfigMap` | Mounted without `subPath` (hot reload) |
| Exposure | SSH Service (type, port, IP, annotations, `externalTrafficPolicy`); web via Ingress **or** Gateway API `HTTPRoute` | ingress-nginx was retired in March 2026 |
| PostgreSQL (Q51, decided) | external by default (`database.*`); `postgresql.enabled: true` deploys a single-instance StatefulSet for test and single-host installs | Bundled one: no backups, no HA, documented as such |
| Scheduling | `nodeSelector`, `tolerations`, `affinity`, `priorityClassName` per component and for session pods | |
| Optional cluster-scope parts | `rbac.clusterRead`, `admissionPolicy.enabled` | Off by default |
| Chart dependencies | none | Storage (TopoLVM) and ingress are prerequisites |
| Distribution | OCI artefact (`helm push oci://…`) + `images.txt` with digests | Offline bundle later |
| Validation | `values.schema.json`; `helm lint` + `helm template` in `make test` | |

**Rendered:** Core Deployment (1 replica, `strategy: Recreate`), SSH and web gateway Deployments (replicas, PDBs, shared SSH host key Secret), Services, Ingress/HTTPRoute, ConfigMap, ServiceAccounts, Roles/RoleBindings, NetworkPolicies, optional namespaces, optional PostgreSQL, optional ClusterRole and admission policy.

## In scope

§E0–§E7, the config additions (bootstrap-only, Arch §9): `runtime.kubernetes` {`namespace`, `init_image`, `init_method`, `service_account`, `pull_secret_prefix`, `runtime_class`, `node_selector`, `tolerations`, `priority_class`, `dns_config`, `ephemeral_storage`, `tmp_size`, `outage_grace`, `host_users`}; pool keys `kubernetes.storage_class`, `access_mode`, `hard_quota`. Admin UI: show node and pull state where v1 shows the container (small, no mockup round).

## Out of scope

- Egress policy per role or image (Q4). Multiple pools (Q16, Q17). VM isolation (X). HA beyond gateway replicas (Q14), Core leader election.
- Backups (Q11) are **required before production** but designed in their own stage, not in E.
- Image pre-pulling, an offline bundle, an OpenShift profile, Operators/CRDs.
- Claiming support for any distribution other than kind (until the production validation work item).

## Dependencies

- C is done (registry client, named registries). H and X depend on E.

## Decisions (see [04-open-questions.md](../04-open-questions.md))

| # | Decision |
|---|----------|
| Q18 | Re-decided: RWO baseline (RWX optional), TopoLVM reference backend (spike passed in work item 10), OpenEBS LVM / local-path fallbacks, Longhorn RWO or PowerScale for replication later |
| Q49 | All dev and CI on kind; DinD, Compose and the Docker drivers removed; tag `dind-edition`, branch `stage-e`; dev tools inside kind, never in the chart |
| Q50 | Helm only |
| Q51 | PostgreSQL external by default, optional bundled StatefulSet |
| Q52 | Session namespace `enforce: baseline` + `warn/audit: restricted`, Core-side validator, narrow `prepare-home` helper, optional admission policy with the UID ↔ PVC cross-check, UID-based PVC names |
| Q53 | Namespace-scoped RBAC by default, optional `rbac.clusterRead` |
| Q54 | Tested and documented on kind only until validated; k3s or RKE2 for the validation (no preference); floor 1.31 |
| Q55 | Core-managed session pull Secrets; Airlock's own pull secret separate (duplicate config if a registry is used for both) |
| Q56 | Per-gateway secrets, one-time SSH password login tickets, SSH key logins trusted to the hardened SSH gateway |
| Q11 | Backups required before production (own stage) |

## Acceptance criteria (stage done; originally the `stage-e` → `main` merge gate, see v0.5)

- On kind: create, attach (SSH and web), detach, takeover, restart with "keep current", stop, recreate and remove work as on DinD; LDAP and OIDC flows work with Samba AD and Keycloak running in kind; pull errors show the *Pull failed* step.
- Home quota enforced by TopoLVM (or the documented fallback); growing a quota expands the PVC online.
- Deleting a session pod ends the session with `outage`; with two workers, a cordoned node's users get the clear "home unavailable" message (local volumes).
- Gateways restart without ending sessions; two SSH gateway replicas share the host key.
- Session pods pass "restricted" with a read-only root filesystem and no token, and cannot reach the Core, PostgreSQL or the dev directory/IdP admin ports (NetworkPolicy check in E2E).
- `make test` passes (incl. Helm lint/template); `make e2e` passes on kind; no Compose or DinD left in the tree.

## Work items

| # | Work item | Content |
|---|-----------|---------|
| 09 | `work/09-kind-bootstrap` | Prepare the WSL2 host: kind, kubectl, helm (pinned), lvm2 + loop-backed VG for TopoLVM, a throwaway kind smoke cluster. Handover for 10 |
| 10 | `work/10-kind-conversion` | One-shot conversion on `stage-e`: API client, runtime and storage drivers, TopoLVM spike, minimal Helm chart, `deploy/dev` (Samba AD, Keycloak, registry, demo target, seeding), Makefile/E2E on kind, removal of DinD/Compose/Docker drivers. Goal: the default E2E smoke test passes |
| 11 | `work/11-kind-stabilize` | Run every suite on kind, fix what breaks, make `make up`/`down`/`e2e` repeatable. Goal: a stable dev environment and the merge criteria above |
| later | hardening | Q56 gateway trust, admission policy, NetworkPolicy completeness, air-gap checklist (§E7), pod hardening review |
| later | production validation | k3s or RKE2 + TopoLVM on a real disk; only then do the docs claim that distribution |
