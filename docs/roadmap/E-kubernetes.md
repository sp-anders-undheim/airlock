# Stage E — Kubernetes runtime and storage drivers

> Status: **Draft v0.1** · Stage status: **planned** · Index: [README.md](README.md)

## Goal

Implement the `kubernetes` runtime driver and the `kubernetes` storage driver, so Airlock can run in production: on any conformant cluster, with **single-node k3s + Longhorn (1 replica)** as the single-host reference (Arch §4.2, §7.1, Q18).

## Why

- Every production deployment runs on Kubernetes (decided). v1 only has DinD, which is dev/PoC only, so **E blocks a real rollout**.
- Kubernetes also gives hard home quotas (CSI), Pod Security "restricted", NetworkPolicy (Q4 later) and RuntimeClass (needed by stage X).

## Current state (v1)

- `internal/core/runtime/kubernetes` and `storage.Kubernetes` are stubs that return "not implemented".
- The `runtime.Driver` and `storage.Driver` interfaces exist and the Docker driver implements them.
- `internal/ws` has a WebSocket client that can be reused for `exec` over `v5.channel.k8s.io`.
- Dependency policy: no `client-go`; talk to the API server with `net/http` (Arch §10.2).

## In scope

- **API client:** in-cluster service account (token file, CA bundle) and an out-of-cluster kubeconfig subset for development. Watch or poll with `resourceVersion`.
- **Runtime driver:** one Pod per session in a dedicated namespace, `restartPolicy: Never`, labels as in v1, requests/limits from quotas, Pod Security "restricted" (runAsNonRoot, the user's UID/GID, seccomp `RuntimeDefault`, drop ALL, no privilege escalation), the safe sysctl `net.ipv4.ping_group_range`, `emptyDir` for `/tmp`.
- **airlock-init injection:** an init container (or image volume where supported) puts the static binary into an `emptyDir` (Arch §5, implementation detail).
- **passwd/group injection** without the Docker archive API, e.g. a generated ConfigMap or an init step. This also makes a **read-only root filesystem** possible (HANDOVER v1 next step 3).
- **Attach/exec** over WebSocket (`v5.channel.k8s.io`), reusing the muxproto relay; pull progress and digests from Pod status.
- **Pull credentials:** `imagePullSecrets` from the registry records (after C, the named registries; before C, `registry.auth[]`).
- **Storage driver:** an RWX PVC per user in the pool's StorageClass, online expansion when a quota grows, usage reporting (kubelet volume stats or a helper), deletion with the user.
- **Reconciler:** pods on `NotReady`/unreachable nodes and gone pods end sessions with reason `outage` (Arch §4.3).
- **Deployment artefacts:** manifests or a Helm chart for core, gateways, PostgreSQL (or an external one), RBAC with least privilege (pods, pods/exec, pods/attach, PVCs, secrets for pull credentials in the session namespace only), a shared SSH host key Secret for gateway replicas.
- **Test environment:** a k3s (or kind) based E2E target, runnable on a developer machine with a timeout; the existing E2E checks run against both runtimes.

## Out of scope

- Network egress policy per role or image (Q4) — NetworkPolicy support is prepared, but rules come later.
- Multiple storage pools (Q16, Q17), backups (Q11).
- VM isolation (stage X), which builds on E's RuntimeClass support.
- Wider HA beyond gateway replicas (Q14).

## Dependencies

- None hard. If C is done first, pull credentials come from named registries; otherwise from `registry.auth[]`.
- H and X depend on E.

## Mockups / research needed

- No UI mockups (admin pages may show the runtime and node, a small change).
- Research: the init-binary injection method across k3s, RKE2 and OpenShift (image volumes need newer Kubernetes); usage reporting for Longhorn PVCs; OpenShift's SCC differences.

## Open questions

- Existing: Q14 (HA), Q16/Q17 (pools), Q11 (backups) stay later.
- New questions are expected when E starts (manifests vs Helm, OpenShift support level). They will get Q numbers then.

## Acceptance criteria

- On single-node k3s + Longhorn: create, attach (SSH and web), detach, takeover, restart with "keep current", stop, recreate and remove all work like on DinD.
- The home quota is enforced by the backend; growing a quota expands the PVC online.
- Deleting a pod or draining the node ends the session with reason `outage`; Recreate works on another node (multi-node test where available).
- Gateways restart without ending sessions; two SSH gateway replicas share the host key.
- `make test` passes; the E2E suite passes against both DinD and k3s.

## Candidate work items

1. Kubernetes API client + runtime driver + init/passwd injection + read-only root fs.
2. Storage driver (PVCs, expansion, usage) + reconciler outage handling.
3. Deployment artefacts + k3s E2E target.
