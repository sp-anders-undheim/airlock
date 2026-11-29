# Stage X — Research: workspace virtualization

> Status: **Draft v0.2** (v0.2: DinD removed, RWO homes, after stage E v0.3) · Stage status: **research** · Index: [README.md](README.md) · Output: **a research report only** (no spike, no implementation).

## Goal

Find out whether user sessions should run with **VM-level isolation** instead of plain containers, so that a Linux kernel vulnerability that escapes the container doesn't give an attacker root on the host (and the admin-zone network around it). Recommend an approach, or recommend not doing it.

## Why

- Session containers share the host kernel. Recent kernel bugs have allowed escapes from unprivileged containers, even with cap-drop ALL, `no-new-privileges` and seccomp.
- Airlock users get a shell by design, so the kernel attack surface is fully exposed to every user.
- The human's idea: take inspiration from KubeVirt and run the user's workspace in a lightweight VM that is still connected to a tooling container.

## Questions the report must answer

1. **Threat model:** what does VM isolation protect against that the current hardening (Arch §4.1, Pod Security "restricted", seccomp) doesn't? What stays exposed (network reach into the admin zone, the user's own home, the hypervisor)?
2. **Options** compared on isolation strength, compatibility with the image contract (Arch §6) and `airlock-init`, start latency, memory overhead per session (at ~30 concurrent sessions), operational complexity, and fit with the existing runtime drivers:

| Option | Shape | First notes |
|--------|-------|-------------|
| **Kata Containers** | Each Pod runs inside a lightweight VM (QEMU, Cloud Hypervisor or Firecracker) via a Kubernetes `RuntimeClass` | Closest to "same images, stronger boundary"; mostly a `runtimeClassName` on the session Pod |
| **gVisor** (`runsc`) | User-space kernel intercepting syscalls, via `RuntimeClass` | No VM and no nested-virtualization need; syscall compatibility and performance to check (ping, Ansible, network tools) |
| **KubeVirt** | Full VMs managed as Kubernetes resources | Heaviest; needs VM images instead of container images, so it breaks the image contract unless the container is run inside the VM |
| **Firecracker directly** | microVMs managed by Airlock | Would need a new runtime driver and a lot of code; likely too much |

3. **Infrastructure:** the production nodes are **mixed (bare metal and VMs)**. VM-based options need hardware virtualization: nested virtualization on VM nodes (performance and support caveats) or only bare-metal nodes. Can a per-node-pool `RuntimeClass` (with node selectors) handle a mixed cluster, and what happens to sessions when no capable node is free?
4. **Storage and networking** inside the VM: PVC mounts (RWO by default, TopoLVM reference, other CSI) with Kata (virtio-fs), unprivileged ping (`ping_group_range`), DNS, and future NetworkPolicy (Q4).
5. **Terminal path:** does exec/attach (`v5.channel.k8s.io`) and the `airlock-init` multiplexer work unchanged?
6. **Dev on kind:** can the chosen option run in the kind dev cluster (e.g. gVisor as a containerd runtime handler, Kata needs nested virtualization), or only on real nodes? (DinD was removed in stage E.)
7. **"VM connected to a tooling container"** (the KubeVirt-inspired idea): is there a benefit over Kata's model (the container *is* inside the VM)?
8. **Recommendation:** an option, a default (on for everyone, per role, per image), the cost, and the follow-up stage if it's worth doing.

## In scope

- Desk research, vendor and project docs, known CVE classes, published benchmarks.
- The report in `docs/` as a dual doc (e.g. `docs/research/X-workspace-virtualization.md` + `.summary.md`); the exact path is chosen by the researcher and linked from here.

## Out of scope

- A hands-on spike or prototype (the human chose report only). The report may *propose* a spike as a follow-up.
- Changes to the runtime drivers.

## Dependencies

- Builds on E's design (Pods, RuntimeClass). The research can run before E is implemented, but its recommendations target the Kubernetes driver.

## Open questions

| # | Question |
|---|----------|
| Q43 | VM isolation on a mixed (bare metal + VM) cluster: per-node-pool `RuntimeClass`, nested virtualization, or bare-metal-only nodes for sessions? |

## Acceptance criteria

- The report answers questions 1–8 with sources, includes a comparison table, and ends with a clear recommendation and its cost.
- Both doc versions exist and are linked from this file and the roadmap index.

## Candidate work items

1. Research report (one work item, or done with the research agent and recorded here).
