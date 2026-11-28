# Stage E — Kubernetes (the short version)

> Status: **Draft v0.1** · Human edition · Planned · Full version: [E-kubernetes.md](E-kubernetes.md)

## Why this matters
- ⚠️ **Production = Kubernetes, and v1 only runs on DinD.** Without E, Airlock is a very nice demo.
- The single-host reference is **k3s + Longhorn (1 replica)**.

## What you get
- One **Pod per session**, hardened (Pod Security "restricted", non-root, seccomp, drop ALL).
- One **RWX PVC per user** for home: **hard** quotas, online resize. Goodbye soft quotas.
- Attach/exec over WebSocket. Still no `client-go`; we keep our minimalist badge.
- **Read-only root filesystem** becomes possible (v1 needed a writable one for passwd injection).
- Node dies → sessions end as `outage` → Recreate on another node. Same rules as today.
- Manifests or a Helm chart, least-privilege RBAC, shared SSH host key for gateway replicas.
- The E2E suite runs against **both** DinD and k3s.

```mermaid
flowchart LR
  GW[Gateways<br/>replicas] --> Core
  Core -->|REST + WS| API[kube-apiserver]
  API --> P1[Pod: alice #1]
  API --> P2[Pod: bob #1]
  P1 & P2 --> PVC[(RWX PVCs<br/>Longhorn)]
```

## Not in E
- Network egress rules per role (Q4), multiple pools, backups, VM isolation (that's X).

## Things you need to decide / look at
- When to schedule E. After B, it's the one between you and a real rollout.
- Is OpenShift a target, or only k3s/RKE2? (Gets a Q number when E starts.)
