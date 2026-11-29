# SUMMARY — 10-kind-conversion

> Human edition. Full details: [HANDOVER.md](HANDOVER.md)

## What happened
- 🪦 **DinD and Compose are dead.** `compose.yaml`, the Docker driver and the docker storage driver are deleted. Moment of silence: done.
- ☸️ Airlock now runs on **kind**: `make up` builds everything, creates the cluster, installs TopoLVM, the dev tools and the **Helm chart**. The make targets have the same names, so your muscle memory survives.
- 🧪 **E2E on kind:** default **36/36** (twice from a clean `make down && make up`), LDAP **49/49**, OIDC **55/55**. All green. The suites gained checks since the DinD baselines (35/48/54).
- 💾 **TopoLVM spike passed** first try: hard limit (writes stop at the size), online resize, the volume goes with the PVC. No fallback needed. WSL2 behaved, which nobody expected.

```mermaid
flowchart LR
  you([You]) -->|:8080 / :2222| gw[Gateways]
  gw --> core[Core]
  core --> pg[(PostgreSQL)]
  core -->|REST + exec over WebSocket| api[kube-apiserver]
  api --> pod[[Session pod<br/>restricted, read-only root]]
  pod --- home[(home-u&lt;uid&gt;<br/>TopoLVM)]
  kubelet -->|pull with Core-made Secret| reg[(registry:5000<br/>dev CA)]
```

- 📦 **Air-gapped k3s/RKE2 guide** written ([docs/guides/airgap-k3s-rke2.md](../../docs/guides/airgap-k3s-rke2.md)). ⚠️ Not validated: only kind has been tested.

## How a session starts now
- **Resolving:** the Core asks the registry for the digest. There's no "docker pull" any more.
- **Preparing home:** creates the PVC, and on first use a tiny root helper pod with *only* CHOWN fixes the owner.
- **Pulling:** the kubelet pulls, and the step follows the pod events.
- **Starting:** the pod is Running.
- Errors are mapped: *Pull failed: …*, and *Your home is on a node that is unavailable or in maintenance*.

## Your three calls (thanks)
- **H1:** sample images are built on your host and pushed by a `crane` container. Nothing privileged runs in the cluster.
- **H2:** the Core reads JSON kubeconfigs only. YAML stays banished.
- **H3:** dev secrets are made on the host into `.secrets/`, and the chart only takes `existingSecret`.

## Bugs that kind found
- **Restart race:** Restart stopped the old pod first, and the reconciler saw the pod vanish and declared an outage. The order is now: mark the session starting, then stop the pod.
- **"Ready" isn't "reachable":** right after a rollout, the gateway → Core path needs a few more seconds (NetworkPolicy catching up). `make up` now waits for a real login round trip.
- **`make down` leaked a home LV** into your volume group. It now deletes the homes before the cluster (0 LVs left, checked).
- **Keycloak down on kind** shows up as a connection *reset* (kind's port forwarder), not *refused*. The test browser now treats both as unreachable.

## Not done yet (for work item 11)
- ⚠️ E2E doesn't cover these yet: the hard quota through Airlock, growing a PVC from the admin UI, *Pull failed* from the kubelet, two workers plus the cordoned-node message, and two SSH gateway replicas.
- ⚠️ EOL tags no longer remove images. On Kubernetes that's the kubelet's job (garbage collection), so `image.local_removed` never fires.
- Leftover helper pods after a Core crash are only cleaned up the next time that user starts a session.
- The admin UI doesn't show resize failures yet; they are logged and audited.

## Things you need to decide / look at
- Your old Compose volumes (`docker volume ls | grep airlock_`) are still there, untouched as you asked. Delete them after the merge, or keep them as souvenirs.
- Should the admin UI say something like "removed by the cluster" for EOL tags, now that Airlock can't remove images itself?
- Work item 11 is ready to start from the HANDOVER's "Next steps".
