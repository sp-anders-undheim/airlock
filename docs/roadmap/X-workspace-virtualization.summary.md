# Stage X — Workspace virtualization research (the short version)

> Status: **Draft v0.1** · Human edition · Research only · Full version: [X-workspace-virtualization.md](X-workspace-virtualization.md)

## The worry
- Containers share the host kernel. One good kernel bug and "unprivileged container" becomes "root on the host, next to the admin zone". 😬
- Airlock hands every user a shell, so the kernel is fully exposed to every user.

## The idea
Put each session behind a **VM boundary**, so a kernel escape only lands in a tiny VM.

```mermaid
flowchart TB
  subgraph Today
    C1[alice container] --- K[(Shared host kernel)]
    C2[bob container] --- K
  end
  subgraph With Kata or similar
    V1[alice microVM<br/>own kernel] --- H[(Host)]
    V2[bob microVM<br/>own kernel] --- H
  end
```

## Contenders
| Option | One-liner |
|--------|-----------|
| **Kata Containers** | Same Pod, but inside a microVM. Mostly a `runtimeClassName`. |
| **gVisor** | A fake kernel in user space. No VM, so no nested-virt needs. |
| **KubeVirt** | Full VMs. Powerful, heavy, and it doesn't fit our image contract well. |
| **Firecracker by hand** | We'd write a whole new runtime. Probably overkill, even for us. |

## The output
- A **report**, no spike: threat model, comparison (isolation, start time, RAM per session, ops pain), a recommendation and its cost.
- Your nodes are **mixed bare metal + VMs**, so the report must cover nested virtualization and per-node-pool runtime classes (**Q43**).

## Things you need to decide / look at
- Nothing yet. Read the report when it lands, then decide whether it becomes a real stage.
