# Airlock — Roadmap (the short version)

> Status: **Draft v0.9** · Human edition · Full version: [README.md](README.md)

## How the naming works
- **Letters** (A, B, C…) = stages. They only identify a stage, they don't set the order. No more "step 1.1.3-final-v2".
- **vN** = the order things actually get built. A = v1, B = v2, and after that we'll see.
- **Work items** (`work/NN-…`) = the actual tasks. A version can be several of them (mockups + build).
- Letters are **never reused**. Merged or dropped stages keep their row so nobody gets confused later.

## The stages

| | Stage | Status |
|-|-------|--------|
| A | v1 PoC | ✅ done (v1) |
| B | Auth providers: LDAP **or** OIDC, provisioning (SCIM, auto-provisioning, directory sync) | ✅ **done (v2)**: LDAP, OIDC, access requests, provisioning (SCIM, auto-provisioning, directory sync); SAML dropped |
| C | Image catalogue: registries, tags, auto-detect, UI (**D merged in**) | ✅ **done (v3)**: 06 registry client, 07 tag discovery, 08 catalogue UI |
| D | ~~Catalogue frontend~~ → merged into C | merged |
| E | Kubernetes runtime + storage, DinD retired, kind for dev | 🚧 **in progress (v4)**, `stage-e` merged into `main`: 09 bootstrap, 10 conversion, 11 stabilise |
| F | Users & roles UI for 100+ users | planned |
| G | Admin ops: live sessions, maintenance mode, broadcast | planned |
| H | SFTP/SCP to home | planned |
| X | Research: VMs for workspace isolation | research |

```mermaid
flowchart LR
  A[A ✅] --> B[B · Auth<br/>v2 ✅]
  A --> C[C · Catalogue<br/>v3 ✅]
  A --> E[E · Kubernetes]
  B --> F[F · Users UI]
  F -.-> G[G · Admin ops]
  E --> H[H · SFTP]
  E --> X[X · VM research]
```

## House rules
- Each stage file is a **scope statement**, not a design. The real design happens when the stage starts.
- UI work starts with mockups. Yes, again. You liked it last time.
- New questions get new Q numbers in [04-open-questions](../04-open-questions.md).

## Things you need to decide / look at
- You picked **C** after B. **E** (Kubernetes) is still the one that blocks a real rollout; it's next in line unless you say otherwise.
