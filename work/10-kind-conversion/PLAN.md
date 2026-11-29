# PLAN — 10-kind-conversion

> Written before coding. Author: Implementer · Date: 2026-11-29 · Branch: `stage-e`

## Goal
Replace DinD/Compose with Kubernetes on kind in one shot: a Kubernetes API client on `net/http`, a `kubernetes` runtime and storage driver, a minimal Helm chart, dev tools in `deploy/dev/`, and Makefile/E2E on kind. **Done = `make test` green and the default E2E suite passes on kind from a clean `make down && make up`.** Stretch: LDAP (48) and OIDC (54) suites; record the state either way.

## Context read
- `AGENTS.md`, `.github/agents/implementer.agent.md`
- `docs/roadmap/E-kubernetes.md` v0.3 (all of it: the spec), `docs/03-architecture.md` §4, §6.1, §7.1, §9, §10, `docs/04-open-questions.md` Q18, Q49–Q56
- `work/09-kind-bootstrap/HANDOVER.md` (host: kind v0.33.0, helm v4.3.2, VG `airlock-vg`, `/dev` mount, lvm2 in the node, udev off)
- `work/08-catalogue-ui/HANDOVER.md` (E2E baselines 35/48/54, later 36)
- `compose.yaml`, `Makefile`, `Dockerfile`, `scripts/e2e.sh`, `scripts/e2e/*.py`, `config/*.jsonc`, `images/**`
- `internal/core/runtime/**`, `internal/core/storage/storage.go`, `internal/core/app/{sessions,attach,reconcile,discovery}.go`, `cmd/airlock-core/main.go`, `internal/initd`, `internal/ws`

## Decisions by the human (2026-11-29, this session)
| # | Decision |
|---|----------|
| H1 | **Image seeding: option B.** Sample images are built on the host with `docker build` (cache), saved as a tarball and pushed into the in-cluster dev registry by a throwaway `crane` container on the `kind` Docker network. No in-cluster builder, nothing privileged. (Deviation from "image-seeding Job" in §E1/the task.) |
| H2 | **Kubeconfig: JSON only** for an out-of-cluster Core (`kubectl config view --raw --minify --flatten -o json`); no YAML parser (Arch §10.2). In-cluster service-account auth is the normal path. |
| H3 | **Dev secrets generated on the host** (`docker run airlock-core:dev gen-secrets` into `.secrets/`), then turned into Kubernetes Secrets with kubectl. The chart only consumes `existingSecret`; the in-chart gen-secrets Job (§E7) is deferred. E2E and `make creds` keep reading `.secrets/`. |

## Scope
- [ ] `internal/core/kube`: REST client (in-cluster token re-read + CA; JSON kubeconfig subset: one context, client cert/key or token, CA data/file), `Status` → error mapping (not found, conflict, already exists, forbidden with verb/resource, quota), watch with `resourceVersion`/bookmarks/410 relist, exec over WebSocket `v5.channel.k8s.io` reusing `internal/ws` (TLS dial added), `SelfSubjectAccessReview`.
- [ ] `runtime.Driver` reshaped (Docker gone): `Pull` removed (digest/version/created from the registry client), `EnsurePullSecret`/`PrunePullSecrets` added (Q55), `Start` waits for Running and reports pull/start progress from pod status and events, `Exec` without env (env → arguments), `RemoveImage` kept as `ErrNotImplemented` (kubelet GC).
- [ ] `internal/core/runtime/kubernetes`: pod spec ("restricted": non-root UID/GID, seccomp RuntimeDefault, drop ALL, no privilege escalation, read-only root fs, `ping_group_range` sysctl, no SA token, `enableServiceLinks: false`, requests/limits incl. `ephemeral-storage`, `/tmp` emptyDir with `sizeLimit`, optional runtimeClass/nodeSelector/tolerations/priorityClass/dnsConfig/hostUsers), unit-tested **restricted validator** called before every create, two init containers (`init-bin`: `airlock-init install`; `init-user`: session image runs `/airlock/airlock-init prepare-user …`), passwd/group via `subPath`, required pod affinity on the user's pods for RWO, pull error → *Pull failed*, unschedulable home → *Your home is on a node that is unavailable or in maintenance. Try again later.*, exec only as the pod's UID, lost-node detection (`Ready=Unknown`/`DisruptionTarget` > `outage_grace`).
- [ ] `airlock-init`: `prepare-user` (UpsertEntry moved to `internal/passwd`) and `usage DIR` (statfs; bounded walk for soft-quota pools).
- [ ] `storage.Kubernetes`: PVC `home-u<uid>` with labels, idempotent Ensure (prepared annotation on the PVC), prepare-home helper pod (root, only CHOWN, no token, deny-all NetworkPolicy label, audited, deleted afterwards), Resize (patch, shrink refused), Delete, Usage via `airlock-init usage` exec in a running session; pool keys `kubernetes.storage_class`, `access_mode`, `hard_quota`.
- [ ] App changes: launch (resolve via registry client, pull secret, per-user start serialisation, 5 steps), reconciler (§E5: lost pods, outage grace, leftovers, stale pull secrets, finished helpers), measureHomes (last value stays), prefetch no-op logged once.
- [ ] Remove `internal/core/runtime/docker`, `storage.DockerVolumes`, `runtime.docker` config, `compose.yaml`, DinD bits; config validates `runtime.driver = kubernetes` only.
- [ ] TopoLVM spike first (custom kind node image with `lvm2`, lvmd DaemonSet, device class on `airlock-vg`); fallbacks OpenEBS LVM LocalPV → `local-path` with `hard_quota: false`.
- [ ] Helm chart `deploy/helm/airlock` (§E7 minimal): Core (1 replica, Recreate), both gateways, optional PostgreSQL StatefulSet, ServiceAccounts (Core, session, gateways), namespace-scoped Role/RoleBinding in the session namespace, NetworkPolicies (§E6), session namespace with PSA labels (enforce baseline, warn/audit restricted), config ConfigMap without subPath (or `existingConfigMap`), `existingSecret`, `global.imageRegistry`/`images.*`/`global.imagePullSecrets`, `global.caBundle` → `SSL_CERT_DIR`, SSH Service, `values.schema.json`.
- [ ] `deploy/dev/`: kind config (1 control-plane + 1 worker, `/dev` mount on the worker, port mappings 8080/2222/8180, containerd `certs.d` for the dev registry), dev CA + certs (openssl on the host), registry (TLS, htpasswd, fixed ClusterIP, NodePort for seeding), demo-target (headless Service), Samba AD, Keycloak (+ seed Job), ExternalName aliases (`registry`, `samba`, `keycloak`) in the `airlock` namespace so config URLs stay short, TopoLVM values, dev Helm values.
- [ ] Makefile on kind/helm/kubectl with the same target names, `host-check`, pins at the top, every target under `timeout`; `make test` adds `helm lint`/`helm template`.
- [ ] E2E ported to kubectl (`scripts/e2e/kube.py` helper); DinD restart check → "delete the session pod ends the session with `outage`"; network isolation uses Service names/pod IPs.
- [ ] README run instructions for kind; design docs touched only where reality differs (AGENTS.md §4).

## Out of scope
Q56 (per-gateway secrets, tickets), the optional admission policy, full air-gap checklist, production distributions, multi-worker tests (the kind config has one worker; a second one needs its own VG, see 09 gotcha), image pre-pulling, the in-chart secret generation Job (H3).

## Approach / steps
1. Stop the Compose stack (`docker compose --profile auth-sim down`, volumes kept). TopoLVM spike on a throwaway kind cluster; record the result.
2. `internal/core/kube` + unit tests (httptest fake API server, fake WebSocket exec).
3. `internal/passwd`, `airlock-init prepare-user|usage`.
4. Runtime driver + validator + tests; storage driver + tests; App/reconciler changes; delete the Docker code; config changes. `make test` green → commit.
5. Helm chart + `helm lint/template` in `make test` → commit.
6. `deploy/dev` + Makefile + dev values; `make up` until healthy → commit.
7. Port E2E; run default suite; fix; commit. Then LDAP/OIDC (stretch).
8. Remove `compose.yaml`, README, docs, HANDOVER/SUMMARY.

## Test strategy
- Unit: kube client (auth headers, Status mapping, watch with bookmark/410, exec channel framing incl. v5 close), pod spec builder + validator (restricted violations refused), PVC/helper specs, passwd upsert, `usage`, config validation, Helm via `helm lint` + `helm template` (two value sets).
- E2E (this session, logs in `work/10-kind-conversion/test-logs/`): `make e2e` default mode from a clean `make down && make up`; then `make up-ldap && make e2e`, `make up-oidc && make e2e` as a stretch goal.

## Risks
- TopoLVM in kind under Docker Desktop/WSL2 (lvm in the node, udev, `/dev`); fallback ready (kind's built-in local-path).
- containerd 2.x registry host config (`certs.d`) for `registry:5000` → fixed ClusterIP; TLS SAN must match.
- kindnet NetworkPolicy enforcement (needed for the isolation check).
- Memory on a 15 GiB host: small requests on session pods.
- E2E checks tied to Docker details (DinD image inspect, Compose logs, psql exec) need rewrites; the EOL local-removal assertion can't hold on kubelet GC.

## Open questions / decisions needed
- None blocking (H1–H3 decided). Anything new goes through ask-user.
