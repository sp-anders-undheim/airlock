# PLAN — 09-kind-bootstrap

> Written before coding. Author: Implementer (host bootstrap, no product code) · Date: 2026-11-29

## Goal
This WSL2 Ubuntu 24.04 host can run the stage E kind dev environment: pinned `kind` and `helm` (checksum-verified), `lvm2`, a persistent loop-backed LVM volume group `airlock-vg` for TopoLVM, the kind host tuning, and a smoke-tested throwaway cluster. Work item 10 gets a handover it can turn into `make` targets.

## Context read
- `AGENTS.md` (§5 stage branch `stage-e`, §6.1 bounded commands, §7 no subagents)
- `docs/roadmap/E-kubernetes.md` §E0 (branch/removal), §E1 (environments, host prerequisites, make target proposal), §E4 (TopoLVM reference backend, loop-backed VG, spike in WI 10), work item table
- `docs/03-architecture.md` §7.1 (storage pools, StorageClass requirements, TopoLVM needs `lvm2` and a VG on every node)
- `work/08-catalogue-ui/HANDOVER.md` (most recent item; unrelated to the host)
- Upstream: kind v0.33.0 release notes (node images), TopoLVM v0.42.1 `test/e2e/` (kind cluster config, host-side lvmd via `systemd-run`, `/dev` extraMount, lvmd calls `nsenter -t 1 /sbin/lvm`)

## Host facts verified before starting (2026-11-29)
- Ubuntu 24.04.5, kernel `6.18.58.1-microsoft-standard-WSL2`, systemd running, 8 CPUs, 15 GiB RAM, ~945 GiB free on `/`.
- **Docker is Docker Desktop with WSL integration** (`docker info` → `OperatingSystem=Docker Desktop`, `/usr/bin/docker` → `/mnt/wsl/docker-desktop/...`), engine 29.9.2, cgroup v2, `cgroupfs` driver. The engine runs in the `docker-desktop` distro, sharing the kernel. `/dev/loop0`, `/dev/loop1` are Docker Desktop ISOs (must never be touched).
- `kubectl` v1.36.1 in `/usr/local/bin`. `kind`, `helm`, `lvm2` missing.
- `CONFIG_BLK_DEV_LOOP=y`, `CONFIG_BLK_DEV_DM=y`, `CONFIG_DM_THIN_PROVISIONING=m`, `CONFIG_DM_SNAPSHOT=m`, `CONFIG_XFS_FS=y`; ext4 present.
- inotify already `max_user_instances=8192`, `max_user_watches=1048576` at runtime but **not persisted** in any sysctl.d file (set by something else, probably Docker Desktop). `ulimit -n` 1048576.

## Scope
- [ ] Install kind and helm (pinned, SHA-256 verified against upstream checksums) into `/usr/local/bin`
- [ ] Install `lvm2` and `thin-provisioning-tools` via apt
- [ ] `scripts/dev/host-storage.sh up|down|status` (idempotent): sparse 40 GiB file `/var/lib/airlock-dev/airlock-vg.img`, loop device, PV + VG `airlock-vg`; installs/removes a systemd unit that re-attaches the loop device at boot
- [ ] `/etc/sysctl.d/99-airlock-kind.conf` with the inotify limits; check cgroup v2 and ulimits
- [ ] Smoke test: kind cluster (1 control-plane + 1 worker), nodes Ready, test pod, LVM/loop visibility from inside a node with and without a `/dev` extraMount; delete cluster
- [ ] Work item docs: HANDOVER (versions, URLs, checksums, layout, usage, gotchas, make-target recipe, undo), SUMMARY, STATUS

## Out of scope
- Any Airlock product code, Helm chart, `deploy/dev`, Makefile changes (work item 10).
- Installing TopoLVM itself (the spike belongs to WI 10). Only the prerequisites and the visibility findings are delivered here.
- The running Docker Compose stack (`airlock-*` containers) is not touched; the kind smoke cluster uses its own name and no extraPortMappings (no clash with 8080/2222/8180).

## Approach / steps
1. Tool install: download `kind-linux-amd64` + `.sha256sum` and `helm-v4.3.2-linux-amd64.tar.gz` + `.sha256sum` from the official release locations; verify with `sha256sum -c`; `sudo -A install -m 0755` into `/usr/local/bin`.
   - **Location decision: `/usr/local/bin`** (not `.tools/`): kubectl already lives there, so all three cluster tools sit in one place on every shell's PATH (human terminal, agents, VS Code tasks) without PATH tweaks; the host setup needs `sudo` once anyway (lvm2, VG, sysctl). Reproducibility comes from a version check in WI 10's `make` targets (fail with a clear message on mismatch). Rejected: `.tools/` (git-ignored, no sudo) because it means a second kubectl and a PATH dance in every interactive session.
   - **Node image:** `kindest/node:v1.36.4@sha256:099e…` (digest-pinned): same minor as kubectl 1.36.1, a mature patch release, ≥ floor 1.31 (Q54). 1.37.0 (kind default) is also within the ±1 skew; WI 10 may switch.
2. `sudo -A apt-get install -y lvm2 thin-provisioning-tools` (thin tools only matter if TopoLVM thin device classes are used later; cheap to have).
3. Write `scripts/dev/host-storage.sh` (bash, `set -euo pipefail`, re-execs via `sudo -A` when needed, never touches loop devices it did not create: it finds its loop via `losetup -j <file>`). Unit `airlock-dev-storage.service` (oneshot, `RemainAfterExit`) installed to `/etc/systemd/system`; it calls a copy of the script installed at `/usr/local/sbin/airlock-dev-storage` so it does not depend on the repo path.
4. sysctl file + `sysctl --system` check.
5. Smoke test with `timeout` on every step, two node configs: plain, and with `extraMounts: /dev → /dev`. Check the loop device, `/dev/mapper`, and the LVM label from inside the nodes (kind node images don't ship lvm2; check by reading the PV label, and by installing lvm2 in a throwaway node if apt works there).
6. Docs + commits.

## Test strategy
- No Go code changes → no unit tests; `make test` unaffected.
- Script: `up` twice (idempotent), `status`, `down` + `up`, and a simulated reboot (detach the loop, restart the unit).
- Smoke cluster as above; logs under `work/09-kind-bootstrap/test-logs/` (git-ignored).

## Risks
- Docker Desktop: kind nodes run in the `docker-desktop` distro; `extraMounts` host paths are translated by Docker Desktop, and `/dev` there may differ from Ubuntu's `/dev`. The smoke test must answer this.
- WSL boot semantics: Ubuntu's systemd units run when the Ubuntu distro starts, not when Docker Desktop starts.

## Open questions / decisions needed
- None blocking. Tool location and node image version are decided above (reversible). Q49/Q54 already decided.
