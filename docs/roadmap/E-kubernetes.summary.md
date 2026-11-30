# Stage E — Kubernetes (the short version)

> Status: **Draft v0.5** · Human edition · **In progress** on `main` (`stage-e` merged) · v4 · Full version: [E-kubernetes.md](E-kubernetes.md)

## The big moves
- ⚠️ **DinD is gone.** Compose, DinD and the Docker drivers are deleted on `stage-e`. The last DinD state lives on as the tag **`dind-edition`**.
- ⚠️ **Everything dev runs on kind**, including Samba AD, Keycloak and the registry. Those dev tools are **never** in the released Helm chart.
- ⚠️ **`stage-e` is merged into `main`** (2026-11-30, your call), with all three E2E suites green on kind. Still unverified, so work item 11 does it on `main`: *Pull failed*, quota + online growth, cordoned node, two SSH replicas, the "restricted" check.
- **Only kind is claimed as tested** until a real k3s/RKE2 cluster has been validated.

## Storage: the plot twist
- **RWO instead of RWX.** A home attaches to one node at a time; all your sessions live on that node; different users spread out.
- **TopoLVM** (local LVM volumes) is the reference: hard limits, online resize, runs on kind → **dev = prod storage**. Longhorn is out.
- ⚠️ **Not replicated.** Node down = its users wait. Disk dead = homes gone. **Backups (Q11) are required before production.**
- Fallbacks if TopoLVM on WSL2 sulks: OpenEBS LVM, then plain local-path with soft limits. **Not needed: the TopoLVM spike passed** (work item 10: hard limit, online resize, all on a loop file).

## As built in work item 10 (your three calls)
- **Sample images:** built on your host with `docker build`, pushed into the kind registry by a throwaway `crane` container. No in-cluster builder (H1).
- **Kubeconfig:** the Core reads JSON kubeconfigs only (no YAML parser). In-cluster it uses its ServiceAccount anyway (H2).
- **Dev secrets:** made on the host into `.secrets/`, then turned into Kubernetes Secrets; the chart only takes `existingSecret` (H3).
- The runtime interface lost `Pull`: the Core asks the registry for the digest, the kubelet pulls. Starts show five steps.

```mermaid
flowchart LR
  subgraph kind[kind cluster]
    subgraph a[airlock]
      GW[Gateways] --> Core --> PG[(PostgreSQL)]
    end
    subgraph s["airlock-sessions"]
      P1[Pod alice #1] & P2[Pod alice #2] --> H1[(home-u10001<br/>TopoLVM)]
      P3[Pod bob #1] --> H2[(home-u10002)]
    end
    subgraph d[deploy/dev only]
      AD[Samba AD] & KC[Keycloak] & REG[Registry + dev CA]
    end
  end
  Core -->|REST + WS exec| API[kube-apiserver] --> s
```

## Security (because you asked the right questions)
- **Found a real hole:** both gateways share one secret, and with it the Core believes any `X-Airlock-User`. One gateway bug = act as anyone, admin included. Fix (Q56): **separate secrets per gateway** + **one-time tickets for SSH password logins**. SSH key logins stay trusted to the SSH gateway (that's how SSH works, sshd has the same deal), so it gets hardened.
- **Other people's homes:** a separate disk per user, unique UIDs, `0700`, and an optional Kubernetes rule that says "UID X may only mount `home-uX`". Even a Core bug gets told no by the API server.
- Session namespace: "baseline" enforced, "restricted" warned and audited, and the Core refuses to build anything that isn't restricted. The root-ish chown helper runs once per new home and does exactly one thing.
- Encryption at rest = the storage layer (LUKS). Per-user encryption: no. SSH keys out of home: Q15, a good next step after E.

## Helm, air-gap first
- Every image path/digest, pull secret, CA bundle and secret is a value. No public subcharts, no `lookup` tricks.
- PostgreSQL external by default; `postgresql.enabled: true` for test/single-host.
- Airlock's own pull secret ≠ session image pull secrets. A registry used for both gets configured twice. On purpose.

## Work items
1. **09 kind bootstrap:** make this WSL box kind-ready.
2. **10 one-shot conversion:** drivers, chart, dev tools in kind, DinD deleted, smoke test green.
3. **11 stabilise:** run everything, fix everything, repeatable `make up/down/e2e`.
4. Later: hardening (Q56 etc.), production validation on k3s or RKE2.

## Things you need to decide / look at
- Nothing blocking right now. 🎉 The TopoLVM spike in work item 10 may come back with "fallback needed"; you'll hear about it.
