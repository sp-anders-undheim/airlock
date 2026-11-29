# Air-gapped k3s / RKE2 — the short version

**Status:** Draft v0.1. Full guide (the one to actually follow): [airgap-k3s-rke2.md](airgap-k3s-rke2.md).

> ⚠️ **Not validated.** Only kind is tested (Q54). This is the intended procedure until the production-validation
> work item runs it on a real k3s or RKE2 box with a real disk.

## The idea

- No internet in the cluster. Everything comes from **one internal registry**.
- Airlock is one Helm chart (`deploy/helm/airlock`). `global.imageRegistry` re-points every image in one line.
- Homes live on **TopoLVM** (hard quota, online growth). Plan B: OpenEBS LVM. Plan C: local-path with
  `hard_quota: false`, also known as "quotas are a suggestion".

```mermaid
flowchart LR
  subgraph connected[Connected side]
    build[docker build x4<br/>+ helm package<br/>+ crane pull] --> media[(tarballs)]
  end
  media -->|sneakernet| push[crane push]
  subgraph airgap[Air-gapped side]
    push --> reg[(Internal registry)]
    reg --> nodes[k3s / RKE2 nodes<br/>registries.yaml + CA]
    reg --> core[Airlock Core<br/>caBundle]
    core --> sess[Session pods<br/>airlock-sessions]
    sess --> lvm[(TopoLVM homes)]
  end
```

## Steps in one breath

1. **Collect:** distribution tarballs, 4 Airlock images, TopoLVM chart + images, postgres (if bundled), session images.
2. **Install k3s/RKE2** offline, with `registries.yaml` + CA on every node *before* first start.
3. **VG + TopoLVM:** `vgcreate airlock-vg`, label the nodes, install the chart from the dev values (webhooks off).
4. **Push** everything with `crane push`.
5. **Secrets:** `airlock-secrets` (Core files), `airlock-ssh-hostkey`, `airlock-ca`. The chart generates nothing.
6. **Config:** start from `config/airlock.jsonc`; set `init_image`, real URLs, internal registries, drop `dns_config`.
7. **Helm install** with `values-airgap.yaml` (in the full guide; it renders cleanly with `helm template`).
8. **Verify:** pods Ready, no RBAC complaints in the Core log, a session gets a pod + `home-u<uid>` PVC.

## Gotchas worth knowing

- **NetworkPolicy must be enforced** by the CNI (k3s: don't disable it; RKE2 Canal: fine). Otherwise sessions can
  reach the Core and PostgreSQL directly.
- RKE2 `profile: cis` defaults to `restricted`; the sessions namespace needs `baseline` (chart labels it).
- RKE2 has no LoadBalancer by default → `enable-servicelb`, MetalLB, or NodePort for SSH.
- Session **egress** isn't locked down yet (Q4).
- Q56 still open: gateways share one `core_api_secret`.

## Things you need to decide / look at

- When to schedule the production-validation work item (k3s **or** RKE2 — still no preference, Q54) so this guide
  can drop its "not validated" banner.
