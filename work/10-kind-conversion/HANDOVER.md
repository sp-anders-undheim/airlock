# HANDOVER — 10-kind-conversion

> Audience: the next AI agent, assumed to have **zero context**. Branch: `stage-e`. Date: 2026-11-29. Role: Implementer (also ran every E2E suite itself; no subagents, AGENTS.md §7).

## TL;DR
- DinD/Compose are gone. Airlock runs on **kind** (`kind-airlock`: 1 control-plane + 1 worker) with **TopoLVM** homes, installed by a minimal **Helm chart** (`deploy/helm/airlock`) plus dev tools in `deploy/dev/`. `make` target names are unchanged.
- New Core code: `internal/core/kube` (own Kubernetes client: REST, watch, exec over WebSocket v5), `internal/core/runtime/kubernetes` (pod per session, "restricted" validator, init containers, pull Secrets), `internal/core/storage` (PVC `home-u<uid>`, prepare-home helper pod, resize, usage).
- **E2E on kind: default 36/36 (also from a clean `make down && make up`), LDAP 49/49, OIDC 55/55** (baselines on DinD: 35/48/54; one check was added to each suite in work item 08 and one isolation check changed). `make test` green (incl. `helm lint`/`template`).
- TopoLVM spike **passed**; no fallback needed.
- Next (work item 11): run all suites repeatedly from `make down && make up`, the stage E acceptance items not yet covered by E2E (see "Next steps"), then Q56.

## Current state
STATUS.md checklist: all items done. Test results (logs in `work/10-kind-conversion/test-logs/`, git-ignored):

| Suite | Result | Log |
|-------|--------|-----|
| `make test` (vet, unit, helm lint + 2 templates) | green | `unit-3.log` |
| default (`make up && make e2e`) | 35/36 first run (restart race, fixed), then **36/36** | `e2e-1-default.log`, `e2e-3-default.log` |
| LDAP (`make up-ldap && make e2e`) | **49/49** | `e2e-4-ldap.log` |
| OIDC (`make up-oidc && make e2e`) | 54/55 (IdP-down check: kind resets instead of refusing; harness fixed), then **55/55** | `e2e-5-oidc.log`, `e2e-7-oidc.log` |
| clean `make down && make up && make e2e` | **36/36** twice (the second with the final code; `make down` left 0 LVs) | `e2e-6-clean.log`, `e2e-8-final.log` |

Not covered by E2E yet (acceptance criteria of stage E, for work item 11): hard quota and online PVC growth through Airlock (only proven in the spike), *Pull failed* from a kubelet pull error, two-worker placement and the cordoned-node message, two SSH gateway replicas sharing the host key, admin UI node/pull state (not built).

## Architecture as built

```
host (WSL2, Docker Desktop)
 ├─ .secrets/             gen-secrets output (+ registry/htpasswd, ssh/ssh_host_ed25519_key)   git-ignored
 ├─ .dev/                 dev CA + certs, containerd certs.d, rendered kind config, crane scratch  git-ignored
 └─ kind cluster "airlock" (node image airlock-kind-node:v1.36.4 = kindest/node v1.36.4 + lvm2, udev off)
     ├─ control-plane     (tainted, runs nothing of ours)
     └─ worker            /dev mounted from the host; ports 8080→30080, 2222→30022, 8180→30180; label airlock.dev/storage=topolvm
         ├─ topolvm-system   TopoLVM 0.42.1 (chart 17.3.1), lvmd DaemonSet on the worker, VG airlock-vg, SC topolvm-airlock (xfs, WFFC, expansion)
         ├─ airlock          Helm release "airlock": airlock-core (Recreate, SA airlock-core), airlock-ssh-gateway (NodePort 30022,
         │                    externalTrafficPolicy Local), airlock-web-gateway (NodePort 30080), airlock-postgresql-0 (bundled, standard SC),
         │                    ConfigMap airlock-config (config/*.jsonc), Secrets airlock-secrets / airlock-ssh-hostkey, ConfigMap airlock-dev-ca,
         │                    NetworkPolicies, ExternalName aliases registry / samba / keycloak → airlock-dev (dev only, deploy/dev/base.yaml)
         ├─ airlock-sessions PSA enforce=baseline, warn/audit=restricted; session pods airlock-s<id>-g<gen>, PVCs home-u<uid>,
         │                    helper pods prepare-home-u<uid>, pull Secrets airlock-pull-<key>, SA airlock-session (no token),
         │                    NetworkPolicies: deny all ingress; helper pods deny all
         └─ airlock-dev      registry (registry:2, TLS from the dev CA, htpasswd, ClusterIP 10.96.0.20, NodePort 30500, PVC on "standard"),
                              demo-target (headless Service), samba + keycloak (+ keycloak-seed Job) in LDAP/OIDC mode, their NetworkPolicies
```

Flow of a session start (`internal/core/app/sessions.go` `launch`): steps *Checking quota → Resolving image → Preparing home → Pulling image → Starting container*.
1. Resolve: `lookupImage` uses the registry client (`ImageConfig`) for digest + version; `pullAuth` + `RT.EnsurePullSecret` writes the Q55 Secret.
2. Per-user lock (`App.lockUser`, in process; the Core is a single replica) for the rest of the start (RWO placement race).
3. `ensureHome` → `storage.Kubernetes.Ensure`: GET PVC; create if missing; if the PVC lacks annotation `airlock.prepared=true`, run the helper pod (root, only CHOWN, `airlock-init prepare-home /h UID GID`), wait for `Succeeded`, delete it, annotate the PVC, audit `volume.prepared`. With WaitForFirstConsumer the helper binds the volume to its node.
4. `container_id` = pod name is written to the DB **before** `RT.Create` (so the reconciler never takes it for a leftover).
5. `RT.Create` validates the pod (`ValidateRestricted`) and POSTs it; `RT.Start` polls the pod every second and its events every 2 s: `Pulling`/`Pulled` (filtered to the session image) drive the pull step; `ErrImagePull`/`ImagePullBackOff` for > 20 s → `StartError{pull}` → *Pull failed: …*; unschedulable for > 15 s with a **bound** home PVC → `StartError{unschedulable_home}` → *Your home is on a node that is unavailable or in maintenance. Try again later.*; other unschedulable > 3 min; `CreateContainer*Error` > 30 s; `Failed` pod → init container exit details.

Pod spec (`internal/core/runtime/kubernetes/podspec.go` `BuildPod`): restartPolicy Never, grace 5 s, SA `airlock-session`, no token, no service links, hostname = image-number, pod `runAsUser/Group` = UID/UID, `runAsNonRoot`, seccomp RuntimeDefault, sysctl `net.ipv4.ping_group_range=0 2147483647`; every container: `allowPrivilegeEscalation: false`, drop ALL, read-only root fs. Init `init-bin` (`airlock-init:dev`, `/airlock-init install /airlock` into emptyDir 64Mi); init `init-user` (session image, `/airlock/airlock-init prepare-user /airlock-etc USER UID GID GECOS HOME`); container `session` (`/airlock/airlock-init run`, mounts home PVC, `/airlock` ro, `/etc/passwd` + `/etc/group` via subPath ro, `/tmp` emptyDir `tmp_size`). Requests cpu 50m / mem 64Mi / eph 64Mi; limits cpu/memory from quotas, `ephemeral-storage` from config. RWO pools get a required pod affinity to the user's session pods (`airlock.role=session,airlock.uid=<uid>`, topology hostname); a pod matching its own term schedules when none exists. Optional: runtimeClass, nodeSelector, tolerations, priorityClass, dnsConfig, hostUsers.

Reconciler (`reconcile.go`): every 5 s **and** on a nudge from `Driver.WatchSessions` (pod watch with bookmarks and 410 relist; the loop never depends on it). Pod gone → outage; `Container.Lost` (Ready=Unknown or DisruptionTarget longer than `outage_grace`) → outage, `Stop` force-deletes (grace 0) when lost or still there after 20 s; OOMKilled → error; leftover session pods without a live session are deleted. Every 20 s: `measureHomes` (exec `airlock-init usage /home/<user>` in one running session per user; values stay when no session runs) and `prunePullSecrets` (keys that no longer exist or are anonymous). Prefetch on a moved tag is a no-op (logged once). `RemoveImage` returns `ErrNotImplemented`, so the EOL cleanup never marks `local_removed_at` (kubelet GC).

Exec/attach (`internal/core/kube/exec.go`): WebSocket to `/api/v1/namespaces/<ns>/pods/<pod>/exec?container=session&command=…&stdin&stdout&stderr`, subprotocol `v5.channel.k8s.io` (refused if the server picks another), bearer token or client cert, TLS from the client config. Channel 0 stdin, 1 stdout (returned by `Read`), 2 stderr (first 8 KiB kept), 3 status (→ `ExitError` with the exit code), `CloseWrite` sends `[255, 0]`. `Driver.Exec` refuses a uid other than the pod's label `airlock.uid` (`ErrWrongUID`).

Client auth (`internal/core/kube/client.go`): `InCluster()` (token file re-read every minute, SA CA, namespace) or `FromKubeconfig(path, context)` — **JSON only** (H2). `StatusError` with `IsNotFound/IsAlreadyExists/IsConflict/IsForbidden/IsQuotaExceeded/IsGone`. `Can()` = SelfSubjectAccessReview; `Driver.Ping` checks every verb in `kubernetes.Needed` at start-up and logs the missing ones (the Core starts anyway).

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/kube/{client,watch,exec,types}.go` + `client_test.go` | Kubernetes client on net/http (see above); object subset types |
| `internal/ws/ws.go` | `Dial` accepts `wss`/`https` (TLS dial), records the negotiated subprotocol in `Conn.Subproto` |
| `internal/core/runtime/runtime.go` | Reshaped `Driver` interface (see Decisions), `Spec.PullSecret`, `Container.Lost/Node`, `Progress`, `StartError`, labels `airlock.uid`, `airlock.role` |
| `internal/core/runtime/kubernetes/{podspec,driver}.go` + `driver_test.go` | Pod builder, `ValidateRestricted`, pull Secrets (`airlock-pull-<key>`, label `airlock.registry`, annotation `airlock.registry-key`), Create/Start/Stop/List/Inspect/Exec, `WatchSessions` |
| `internal/core/storage/storage.go` + `storage_test.go` | `Driver` interface (Usage = measured volumes only), `VolumeName(uid)`, `Kubernetes` (PVC, helper pod, resize with shrink refused → `ErrShrink`, delete, usage) |
| `internal/passwd/passwd.go` + test | `UpsertEntry` (moved from the docker driver), `Apply` |
| `internal/initd/k8s.go` + test, `cmd/airlock-init/main.go` | `prepare-user OUT USER UID GID GECOS HOME`, `usage DIR [--walk]` |
| `internal/core/config/config.go` | `runtime.kubernetes` (namespace, kubeconfig, context, init_image, init_method, service_account, pull_secret_prefix, runtime_class, node_selector, tolerations, priority_class, dns_config, ephemeral_storage, tmp_size, outage_grace, host_users), pool `kubernetes.storage_class`, `access_mode`, `hard_quota`; `runtime.driver` must be kubernetes |
| `cmd/airlock-core/main.go` | `kubeDrivers()`, Ping at start-up, `WatchSessions` → `NudgeReconciler`, audit hook for helper runs, warning for `hard_quota: false` |
| `internal/core/app/{sessions,reconcile,attach,admin,app}.go` | launch rewrite, `lookupImage`, `lockUser`, `ensureHome` (always Ensure), restart order fix, reconciler outage/lost/prune/nudge, resize failures audited (`volume.resize_failed`) |
| `config/*.jsonc` | kubernetes runtime + TopoLVM pool; registry URLs `registry:5000/...` (https); LDAP `ldaps://samba:636`, `ca_file /etc/airlock-ca/ca.crt` |
| `deploy/helm/airlock/` | Chart (see values.yaml comments). Templates: `core.yaml` (config/CA ConfigMaps when inline, SA, Deployment Recreate, Service), `gateways.yaml` (SA without token, Deployments, Services, PDB if replicas > 1, Ingress), `postgresql.yaml`, `sessions.yaml` (namespace + PSA labels, session SA, Role/RoleBinding, optional ClusterRole), `networkpolicies.yaml`; `values.schema.json` |
| `deploy/dev/kind/{cluster.yaml,node.Dockerfile}` | kind config template (`@ROOT@`, `@NODE_IMAGE@`), lvm2 node image |
| `deploy/dev/{topolvm-values,values-dev}.yaml`, `base.yaml`, `auth-sim.yaml`, `keycloak-seed-job.yaml` | Dev-only manifests |
| `scripts/dev/kind.sh` | The dev environment: `check`, `up [default|ldap|oidc]`, `down`, `seed`, `publish`, `publish-tag`, `config`, `status`, `logs`. Pins at the top |
| `Makefile` | Same target names on kind.sh; new `host-check`, `host-storage`, `config`, `seed-images`, `helm-check` (part of `make test`) |
| `scripts/e2e.sh`, `scripts/e2e/kube.py`, `scripts/e2e/*.py` | E2E on kubectl |
| `images/samba-ad/entrypoint.sh` | Uses a mounted dev-CA certificate from `/tls` when present |
| `docs/guides/airgap-k3s-rke2.md` (+ `.summary.md`) | Air-gapped k3s/RKE2 install guide, Draft v0.1, **not validated** (Q54). Its example `values-airgap.yaml` renders with `helm template` |
| Removed | `compose.yaml`, `images/seed.sh`, `internal/core/runtime/docker/`, `storage.DockerVolumes`, `runtime.docker` config |

## How to run / test

```bash
make host-check                 # tools, VG airlock-vg, sysctls (work item 09 set the host up)
make up                         # ~6-10 min cold, ~1-2 min warm; ends with a login round trip check
make e2e                        # default suite (~3 min)
make up-ldap && make e2e        # LDAP (Samba AD + Keycloak in airlock-dev), ~6 min
make up-oidc && make e2e        # OIDC
make up                         # back to default mode (Samba/Keycloak keep running)
make test                       # helm lint/template + go vet + unit tests
make down                       # delete the cluster; .secrets/ and .dev/ stay
make reset                      # down + wipe .secrets/ and .dev/
make ps | make logs | make creds | make config
make publish IMAGE=base VERSION=1.2 ; make publish-tag IMAGE=base DEST=demo TAGS=2.1,latest
kubectl --context kind-airlock -n airlock-sessions get pods,pvc,secrets
```
Always pass `--context kind-airlock` (kind switches the current context, but don't rely on it).

## Decisions made

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| H1 (human): sample images built on the host, pushed by a `crane` container (`gcr.io/go-containerregistry/crane:v0.21.0`, digest-pinned in kind.sh) on the `kind` network to NodePort 30500 | In-cluster BuildKit Deployment + seeding Job | Faster (host cache), nothing privileged; deviation from "image-seeding Job" |
| H2 (human): JSON kubeconfig only | Write a YAML subset parser | Arch §10.2; in-cluster auth is the normal path |
| H3 (human): dev secrets generated on the host (`docker run airlock-core:dev gen-secrets`), chart takes `existingSecret` | In-chart gen Job | E2E and `make creds` read `.secrets/`; Job deferred |
| `runtime.Driver` reshaped: no `Pull`; `Create` + `Start(progress)`; `EnsurePullSecret`/`PrunePullSecrets`; `Exec` without env; `RemoveImage` kept (not implemented) | `Run` (create+start), `Resolve` in the driver | Keeps the Core's step sequence; the digest comes from the Core's registry client; DB records the pod name before creation |
| Pod name `airlock-s<sessionID>-g<generation>` | username-based | Usernames may not be valid DNS names; unique per generation |
| Prepared state on the PVC (annotation `airlock.prepared`), `Ensure` on every start | DB flag only | A PVC lost in the cluster (e.g. `make down` with an external DB) is recreated and prepared again |
| Dev registry keeps the name `registry:5000`: ExternalName in `airlock` + containerd `certs.d/registry:5000/hosts.toml` → fixed ClusterIP 10.96.0.20 (cert SANs include it) | FQDN `registry.airlock-dev.svc:5000` everywhere | Config, E2E and image references unchanged; the kubelet can't use cluster DNS |
| Same ExternalName trick for `samba` (LDAPS cert from the dev CA, URL `ldaps://samba:636`) and `keycloak` | | Config unchanged except the LDAP URL; the Core trusts the dev CA via `global.caBundle` → `SSL_CERT_DIR=/etc/ssl/certs:/etc/airlock-ca` |
| Port mappings and NodePorts on the **worker** | control-plane | `externalTrafficPolicy: Local` for SSH needs the gateway's node to receive the traffic; only the worker is schedulable |
| Exec probes for Core, gateways, PostgreSQL, Keycloak | httpGet | NetworkPolicies (default deny ingress) would have to admit kubelet traffic, which is CNI-specific |
| Session pod requests small (50m / 64Mi) with limits = quotas | requests = limits | A 15 GiB dev host; quotas are limits |
| TopoLVM fs `xfs` | ext4 | No root-owned `lost+found` in homes |
| `make up` waits for a wrong-password login (303) through the web gateway | rely on pod readiness | After a rollout the gateway → Core path took a few seconds more (NetworkPolicy programming for new pod IPs); the first E2E attempt after an upgrade timed out |

## Design changes
- `docs/roadmap/E-kubernetes.md` (+ summary) v0.3 → v0.4: TopoLVM spike result (§E4), seeding H1 (§E1), JSON kubeconfig H2 (§E2), driver reshape and five start steps (§E3), secrets H3 (§E7), make targets settled.
- `docs/03-architecture.md` (+ summary) v0.13 → v0.14: §4 RuntimeDriver interface listing; §7.1 TopoLVM "spike passed".
- `docs/04-open-questions.md` (+ summary) v0.15 → v0.16: Q18 "pending a spike" → confirmed.
- `README.md`: run instructions, prerequisites, modes, checklist steps, config, logs, make targets, troubleshooting, limitations, layout for kind.

## Plan changes
- No in-cluster seeding Job (H1), no gen-secrets Job (H3).
- Fixed during E2E: `Relaunch` stopped the old pod before switching the session to `starting`; the pod watch nudged the reconciler, which ended the session as an outage → restart returned 409. Now the DB switches first, then the old pod is stopped in the launch goroutine.
- `make down` deletes homes before the cluster (leaked LV found after the first clean run).
- OIDC IdP-down check: the test browser treats a connection reset like a refused connection (kind's port forwarder accepts and resets when Keycloak has no pod).
- E2E adaptations: the DinD-restart check became "deleting a session pod ends the session with outage and leaves no pods"; the isolation check targets the Core/PostgreSQL Services and pod IPs, also checks for no ServiceAccount token, uses https (`curl -k`) to the registry ClusterIP and pod IP, and in auth modes also Samba 636 and Keycloak 9000; the EOL check verifies the image on the node with `crictl inspecti repo@digest` and asserts that **no** local removal is recorded (kubelet GC); the lost-key check scales the Core to 0, re-syncs the Secret from `.secrets/`, scales to 1; Compose logs → `kubectl logs`; psql → `kubectl exec airlock-postgresql-0`.

## Known issues / gotchas
1. **Kubelet GC instead of EOL removal:** `image.local_removed` is never emitted on Kubernetes; the admin hint *EOL cleanup* never appears. Decide in a later item whether the UI should say "removed by the cluster".
2. **Leftover helper pods** after a Core crash during `prepare-home` are only removed by the next `Ensure` for that user (no reconciler sweep yet).
3. **Resize failures** are logged and audited (`volume.resize_failed`) but not shown in the admin UI.
4. **One worker, one VG.** A second worker needs its own VG (work item 09 next step 4) and its own lvmd device class; the kind config has the label `airlock.dev/storage=topolvm` for that.
5. `make down` now deletes the session pods and PVCs first and waits for the TopoLVM PVs to go, so the LVs are removed (verified: 0 LVs after `make down`). Before this fix a `kind delete` with live PVCs left LVs in `airlock-vg` (one was found and removed with `lvremove` inside the worker). If a cluster dies otherwise: `sudo lvs airlock-vg`, then `sudo lvremove airlock-vg/<lv>`. The script calls `host-storage.sh attach` (tidy) only if sudo needs no password.
6. **`.secrets` from the Compose era** are reused if present (gen-secrets never overwrites); the ssh host key now lives in `.secrets/ssh/`, the registry htpasswd in `.secrets/registry/`.
7. NetworkPolicy relies on kindnet's enforcement (works on kind v0.33). A CNI without NetworkPolicy removes the boundary (operator guide must say so).
8. Gateways become Ready before the Core (their healthcheck is local); `make up` therefore waits for a login round trip.
9. The old Compose volumes (`airlock_*`) still exist in Docker (not deleted, as asked). `docker volume ls | grep airlock_` — safe to remove once `stage-e` is merged.
10. The dev registry's PVC, PostgreSQL and the Samba/Keycloak data use kind's `standard` (local-path) class; only homes use TopoLVM.

## Next steps (work item 11)
1. Repeat `make down && make up && make e2e` (and LDAP/OIDC) a few times; record flakes.
2. E2E for the remaining acceptance criteria: hard quota (`fallocate` beyond the size fails), admin quota increase grows the PVC online, *Pull failed* (e.g. a tag whose blob was deleted from the registry, or a wrong pull secret), two SSH gateway replicas (`--set sshGateway.replicas=2`) with one host key, session pod "restricted" check via a server-side dry run in a `restricted`-enforced namespace.
3. Two workers: second VG + device class; cordon test for the *home unavailable* message.
4. Admin UI: node and pull state where v1 showed the container (stage E scope, small, no mockup round).
5. Reconciler sweep for finished/leftover helper pods.
6. Production validation (later item): follow `docs/guides/airgap-k3s-rke2.md` on k3s or RKE2 with TopoLVM on a real disk and fix the guide where it is wrong; then drop its "not validated" banner.
7. Then the hardening item: Q56 (per-gateway secrets, SSH login tickets), optional admission policy, air-gap checklist.

## References
- Design: `docs/roadmap/E-kubernetes.md` v0.4, `docs/03-architecture.md` §4, §7.1, `docs/04-open-questions.md` Q18, Q49–Q56
- Host setup: `work/09-kind-bootstrap/HANDOVER.md`
- TopoLVM spike manifest: `work/10-kind-conversion/topolvm-spike.yaml`
