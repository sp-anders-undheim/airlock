# HANDOVER — 09-kind-bootstrap

> Audience: the next AI agent, assumed to have **zero context**. Branch: `stage-e`. Date: 2026-11-29.

## TL;DR
- The WSL2 host now has **kind v0.33.0**, **helm v4.3.2** (both SHA-256 verified, in `/usr/local/bin`), kubectl v1.36.1 (pre-existing), **lvm2 2.03.16** and **thin-provisioning-tools 0.9.0**.
- A loop-backed LVM volume group **`airlock-vg`** (40 GiB sparse file) exists and is re-attached at every distro boot by `airlock-dev-storage.service`. Managed by [`scripts/dev/host-storage.sh`](../../scripts/dev/host-storage.sh) `up|down|status`.
- inotify limits are persisted in `/etc/sysctl.d/99-airlock-kind.conf`.
- A throwaway kind cluster (1 cp + 1 worker, `kindest/node:v1.36.4`) came up in ~50 s, ran a pod, and was deleted.
- **Most important finding:** every kind node that runs TopoLVM must have the extraMount `/dev → /dev`; without it, LVs created after the node started are invisible. LVM inside a node needs `udev_sync = 0`/`udev_rules = 0`. Docker here is **Docker Desktop**, and both findings hold through it.
- No Airlock product code was changed; the Compose stack was not touched.

## Current state
All checklist items in [STATUS.md](STATUS.md) are done. The host is ready for work item 10 (`work/10-kind-conversion`). The VG `airlock-vg` exists, is empty (0 LVs) and is active.

## What was installed

### Binaries (`/usr/local/bin`, owner root, mode 0755)

| Tool | Version | Download URL | Official checksum URL | SHA-256 (download) |
|------|---------|--------------|-----------------------|--------------------|
| kind | v0.33.0 (go1.26.7) | `https://github.com/kubernetes-sigs/kind/releases/download/v0.33.0/kind-linux-amd64` | `…/v0.33.0/kind-linux-amd64.sha256sum` | `aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d` |
| helm | v4.3.2 (`+g8346aaa`) | `https://get.helm.sh/helm-v4.3.2-linux-amd64.tar.gz` | `https://get.helm.sh/helm-v4.3.2-linux-amd64.tar.gz.sha256sum` (also matches the GitHub release notes) | tarball `d1c0278d46beab79582d7e50f5b3dc206944ba8e577cde618513fd07daa53983`; extracted `helm` binary `876242ea89b1fc07692e179d9abdc47028979fb64b20d85448e85193c8b04931` |
| kubectl | v1.36.1 (Kustomize v5.8.1) | pre-existing, not reinstalled | n/a | n/a |

Verification was `sha256sum -c` against the official `.sha256sum` files before `install`.

### Kind node image (to pin in WI 10)

`kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed` (from the kind v0.33.0 release notes; Debian 13 based).

- Why 1.36.4: same minor as kubectl 1.36.1, a mature patch release, above the 1.31 floor (Q54). kubectl's skew policy (±1 minor) also allows the kind default `v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5` and `v1.35.8@sha256:07b2536e30b803ed61d1677a79df6115f798ce64c80f9e22f6ed45afd09323c0`, which are candidates for a version matrix (§E1).
- Note for kubeadm patches: kubeadm config API `v1beta4` applies to Kubernetes ≥ 1.36 (`v1beta3` for ≤ 1.35); TopoLVM's kind config carries both.

### apt packages

| Package | Version | Why |
|---------|---------|-----|
| `lvm2` | 2.03.16-3ubuntu3.2 | PV/VG management on the host; enables `lvm2-monitor.service`, `lvm2-lvmpolld.socket`, `blk-availability.service` |
| `thin-provisioning-tools` | 0.9.0-2ubuntu5.1 | Only needed if a TopoLVM `type: thin` device class (snapshots) is used later; cheap to have. Thick LVs (the default) don't need it |

### Host tuning

| Item | Value / state | Where |
|------|---------------|-------|
| `fs.inotify.max_user_instances` | 8192 | `/etc/sysctl.d/99-airlock-kind.conf` (was already 8192 at runtime, but not persisted anywhere; probably set by Docker Desktop) |
| `fs.inotify.max_user_watches` | 1048576 | same file |
| cgroup | v2 (`cgroup2fs`), controllers `cpuset cpu io memory hugetlb pids rdma`; Docker cgroup driver `cgroupfs` | nothing to change |
| `ulimit -n` | 1048576 soft and hard | nothing to change |
| `kernel.pid_max` / `user.max_user_namespaces` | 4194304 / 63432 | nothing to change |
| Kernel | `6.18.58.1-microsoft-standard-WSL2`: `BLK_DEV_LOOP=y`, `BLK_DEV_DM=y`, `DM_THIN_PROVISIONING=m`, `DM_SNAPSHOT=m`, `XFS_FS=y`, ext4 | nothing to change |
| `/etc/wsl.conf` | `[boot] systemd=true` | already set |

Values seen inside kind nodes were identical (shared kernel).

## Storage layout

```
/var/lib/airlock-dev/            (0700 root)
  airlock-vg.img                 40 GiB sparse file (0600 root), ~128 KiB allocated when empty
      └─ /dev/loopN              N is NOT fixed (2 on this host today; 0 and 1 are Docker Desktop ISOs)
           └─ PV  → VG airlock-vg (40.00g, extent 4 MiB, no LVs yet)
                    └─ LVs created later by TopoLVM, visible as /dev/airlock-vg/<lv> and /dev/mapper/airlock--vg-<lv>
/etc/systemd/system/airlock-dev-storage.service   oneshot, RemainAfterExit, WantedBy=multi-user.target
/usr/local/sbin/airlock-dev-storage               installed copy of host-storage.sh (the unit runs "… attach")
/etc/sysctl.d/99-airlock-kind.conf                inotify limits
```

Repo files:

| Path | Purpose |
|------|---------|
| [`scripts/dev/host-storage.sh`](../../scripts/dev/host-storage.sh) | Idempotent `up` / `down [--force]` / `status` / `attach`; re-execs itself with `sudo -A` when not root; `AIRLOCK_VG_SIZE` overrides 40G (only used when the file is first created) |
| [`scripts/dev/airlock-dev-storage.service`](../../scripts/dev/airlock-dev-storage.service) | The boot unit source; `up` installs it (only rewritten when it changed) |

## Script usage

```bash
scripts/dev/host-storage.sh up        # create file + loop + PV + VG, install & enable the boot unit; prints status
scripts/dev/host-storage.sh status    # exit 0 = ready, 1 = something missing (needs sudo for vgs)
scripts/dev/host-storage.sh down      # refuses while airlock-vg has LVs (delete the kind cluster / PVCs first)
scripts/dev/host-storage.sh down --force   # removes LVs too: destroys every home stored in TopoLVM
```

Behaviour details:
- The loop device is found with `losetup -j <file>`; the script never touches loop devices it didn't attach (Docker Desktop's `/dev/loop0`, `/dev/loop1`).
- `attach` (boot path, also called by `up`): attach if needed, `pvscan --cache`, `vgchange -ay`, then `tidy` (see gotcha 4).
- `status` example:
  ```
  backing file : /var/lib/airlock-dev/airlock-vg.img (apparent 40G, allocated 128K)
  loop device  : /dev/loop2
  volume group : airlock-vg 40.00g 40.00g 0
  boot unit    : enabled / active
  ```

Tested: `up` twice (second run no-op), `down` refusal with an LV present, `down --force` (removes file, unit, sbin copy, dir), `up` again, and a simulated reboot (`vgchange -an`, `losetup -d`, `systemctl restart airlock-dev-storage.service` → re-attached and active). A real `wsl --shutdown` was **not** done from the session (it would kill it); see next steps.

## Smoke test (what was run)

Cluster `wi09-smoke`, config (temporary, deleted afterwards):

```yaml
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
name: wi09-smoke
nodes:
- role: control-plane
  image: kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
  extraMounts:
  - {hostPath: /tmp/wi09-smoke/mnt, containerPath: /mnt/wi09}
- role: worker
  image: kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
  extraMounts:
  - {hostPath: /dev, containerPath: /dev}
  - {hostPath: /tmp/wi09-smoke/mnt, containerPath: /mnt/wi09}
```

| Check | Control-plane (no `/dev` mount) | Worker (`/dev → /dev`) |
|-------|-------------------------------|------------------------|
| `kind create cluster --wait 180s` | OK, total 49 s | |
| Node Ready (v1.36.4) | yes | yes |
| Test pod `busybox:1.37` | | Completed, `pod-ok` |
| Bind mount from an Ubuntu path (via Docker Desktop) | marker file visible | visible |
| `/dev/loop2` + its backing file in `/sys/block/loop2/loop/backing_file` | visible (existed at node start) | visible |
| LVM2 PV label readable on `/dev/loop2` | yes | yes |
| **LV created on the host after node start** (`/dev/dm-0`, `/dev/mapper/…`, `/dev/airlock-vg/…`) | **not visible** (`/dev` is a static tmpfs snapshot) | visible |
| `lvm` binary in node | absent | absent (kind images don't ship lvm2) |
| After `apt-get install lvm2` in node (2.03.31): `vgs`, `lvs` | n/a | OK, sees the host's LVs |
| `lvcreate` in node, default config | n/a | **fails**: "not found: device not cleared … Failed to wipe start of new LV" |
| `lvcreate --config 'activation { udev_sync = 0 udev_rules = 0 }'` + `mkfs.ext4` | n/a | OK; the host sees the new LV |
| Unix socket created on Ubuntu in a bind-mounted dir, `curl --unix-socket` from node | | OK (host-side lvmd model works) |
| `kind delete cluster` | OK, no context left in kubeconfig | |

Logs: `work/09-kind-bootstrap/test-logs/` (git-ignored): `apt.log`, `storage.log`, `kind-create.log`, `kind-delete.log`, `node-lvm.log`.

## Decisions made
- **Tools in `/usr/local/bin`, not repo-local `.tools/`.** kubectl was already there; one place on every shell's PATH (human terminal, VS Code, agents); host setup needs sudo once anyway. Reproducibility moves to a version check in WI 10's make targets. Rejected `.tools/`: duplicate kubectl and PATH juggling in interactive use.
- **Helm 4** (v4.3.2) instead of 3.22.x: current major; charts in apiVersion v2 work unchanged. If a Helm 3 incompatibility shows up, v3.22.1 is the fallback.
- **Node image v1.36.4**, digest-pinned (see above).
- **Thick VG, no thin pool** created. Thin pools are only needed for TopoLVM snapshots, which Airlock doesn't use (backups are a separate stage, Q11).
- **Boot unit calls a copy in `/usr/local/sbin`**, so it works even if the repo moves or is on another branch.
- **`down` refuses while LVs exist** to protect homes; `--force` is explicit.

## Design changes
- None. (Findings below are inputs for the TopoLVM spike in §E4, work item 10.)

## Plan changes
- Added `tidy` to the script after the smoke test showed stale device nodes (gotcha 4).
- The LVM-in-node and Unix-socket probes were added to decide between the two lvmd models up front.

## Known issues / gotchas
1. **Docker is Docker Desktop (WSL integration), not a native engine.** `/usr/bin/docker` → `/mnt/wsl/docker-desktop/cli-tools/usr/bin/docker`; the engine runs in the `docker-desktop` distro on the same kernel. Bind mounts from Ubuntu paths, `/dev` (shared devtmpfs) and Unix sockets all work through it (tested). Don't install `docker-ce` next to it.
2. **`/dev → /dev` extraMount is mandatory** on every node that runs topolvm-node/lvmd. Without it the node's `/dev` is a tmpfs populated once at container start, so new `dm-N` nodes (every new LV) never appear. TopoLVM's own kind config does the same. Downside: nodes see all host block devices; restrict LVM scanning in the node (gotcha 6).
3. **No udev inside kind nodes.** LVM run inside a node must use `activation { udev_sync = 0 udev_rules = 0 }` (lvm.conf or `--config`), otherwise `lvcreate` fails with "device not cleared".
4. **Stale device nodes.** LVs created inside a node with udev sync off get `/dev/mapper/*` nodes and `/dev/airlock-vg/*` symlinks that the host's udev doesn't remove when the LV goes away. `host-storage.sh attach|up|down` runs `tidy` (`dmsetup mknodes` + delete dangling symlinks in `/dev/airlock-vg`). `vgmknodes` alone does **not** remove the dangling symlink. A reboot clears them too (devtmpfs).
5. **kind node images have no `lvm2`.** TopoLVM's containerised lvmd runs `nsenter -m -u -i -n -p -t 1 /sbin/lvm` (v0.42.1, `internal/lvmd/command/lvm_command.go`), i.e. LVM must exist in the **kind node** (PID 1's mount namespace). Options for WI 10: (a) custom node image `FROM kindest/node:v1.36.4@…` with `lvm2` and an lvm.conf (udev off, filter), built and used by `kind create`; (b) lvmd on the WSL host as a systemd service (`systemd-run`, TopoLVM's own kind e2e model) with its socket dir bind-mounted into the nodes, plus `/dev`. (a) keeps "dev = production" (lvmd in-cluster as a DaemonSet) and is recommended; (b) is the fallback. Also: both lvmd models mean **two LVM instances** (host and node) touch the same VG with **separate lock dirs** (`/run/lock/lvm` is per mount namespace): while the cluster runs, only read-only LVM commands (`vgs`, `lvs`, `host-storage.sh status`) on the host.
6. **Restrict LVM scanning in nodes** to loop devices, e.g. `devices { global_filter = [ "a|^/dev/loop[0-9]+$|", "r|.*|" ] }` (Docker Desktop's ISO loops are scanned but harmless; `/dev/sd*` are the WSL VHDs and must never be touched). Don't filter on `/dev/loop2`: the loop number is not stable across boots.
7. **Loop number varies.** Use the VG name everywhere (TopoLVM `volume-group: airlock-vg`), never `/dev/loopN`.
8. **Boot order.** The unit runs when the *Ubuntu* distro boots. Docker Desktop can start (and restart kind node containers) independently. If a kind cluster is running and Ubuntu was not started yet, TopoLVM won't find the VG until the distro starts. With the `/dev` mount, the loop device appears live in the nodes once attached; lvmd/topolvm-node may need a pod restart. `make up` should run `host-storage.sh status` first.
9. **Sparse file vs. VHDX growth.** The WSL ext4.vhdx grows with real writes and does not shrink by itself. lvm2's `issue_discards` is 0 by default, so deleting LVs does not return blocks to the sparse file. If disk usage matters: `issue_discards = 1` in the host lvm.conf or `fstrim` inside filesystems before deletion; reclaiming the VHDX needs a Windows-side compact. Today: 945 GiB free, so not urgent.
10. **lvm2 versions differ** (host 2.03.16, Debian 13 node 2.03.31). Same metadata format; no issue seen.
11. kind's default node restart policy brings clusters back after a Docker Desktop restart; WI 10's `make down` should delete the cluster explicitly (`kind delete cluster --name airlock`).
12. `kind create` writes the context into `~/.kube/config` and switches the current context; `make` targets should always pass `--context kind-<name>`.

## Host prerequisites as `make` targets (input for WI 10)

Proposed targets (all bounded with `timeout`, all idempotent). Pinned values go in one place, e.g. the top of the Makefile:

```make
KIND_VERSION      := v0.33.0
KIND_SHA256       := aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d
HELM_VERSION      := v4.3.2
HELM_SHA256       := d1c0278d46beab79582d7e50f5b3dc206944ba8e577cde618513fd07daa53983   # tarball
KUBECTL_MINOR     := 1.36
KIND_NODE_IMAGE   := kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
KIND_CLUSTER      := airlock
```

| Target | Does | Needs sudo |
|--------|------|-----------|
| `host-check` | Read-only: `docker info` works; `kind version` = `$(KIND_VERSION)`; `helm version --short` starts with `$(HELM_VERSION)`; `kubectl version --client` minor within ±1 of the node image; `lvm2` installed; `sysctl -n fs.inotify.max_user_instances` ≥ 8192 and `max_user_watches` ≥ 524288; `scripts/dev/host-storage.sh status`. Prints a fix hint per failure (`make host-tools`, `make host-storage`). Run as the first step of `make up`. | only for the `status` part (vgs) |
| `host-tools` | Download kind/helm to a temp dir, `echo "$(SHA)  file" \| sha256sum -c`, `sudo -A install -m 0755 … /usr/local/bin/` | yes |
| `host-packages` | `sudo -A apt-get install -y lvm2 thin-provisioning-tools` | yes |
| `host-sysctl` | Write `/etc/sysctl.d/99-airlock-kind.conf` (two lines above), `sudo -A sysctl --system` | yes |
| `host-storage` | `scripts/dev/host-storage.sh up` | yes |
| `host-setup` | `host-packages host-tools host-sysctl host-storage` | yes |
| `host-teardown` | `kind delete cluster --name $(KIND_CLUSTER)`, then `scripts/dev/host-storage.sh down` (fails safely if LVs remain) | yes |

The kind cluster config in `deploy/dev/` must, for every node that hosts sessions (and TopoLVM): `extraMounts: [{hostPath: /dev, containerPath: /dev}]`; use `$(KIND_NODE_IMAGE)` (or the custom lvm2 node image built on it); keep `extraPortMappings` 8080/2222/8180 on the control-plane only after the Compose stack is gone (ports are in use by Compose today).

## How to undo everything

Run in this order (each step is safe to repeat):

```bash
kind get clusters                                   # delete any Airlock kind cluster first
kind delete cluster --name <name>
scripts/dev/host-storage.sh down                    # or: down --force (destroys LVs)
#   removes: VG airlock-vg, PV label, loop device, /var/lib/airlock-dev/, the unit and /usr/local/sbin/airlock-dev-storage
sudo -A rm -f /etc/sysctl.d/99-airlock-kind.conf && sudo -A sysctl --system >/dev/null
#   runtime values stay until reboot; they were 8192/1048576 before this work item anyway
sudo -A rm -f /usr/local/bin/kind /usr/local/bin/helm   # kubectl was pre-existing: keep it
sudo -A apt-get remove -y lvm2 thin-provisioning-tools  # optional; `apt-get autoremove` for deps (dmeventd, libaio, …)
docker image rm kindest/node:v1.36.4                    # optional, ~1 GB in Docker Desktop
rm -rf ~/.cache/helm ~/.config/helm ~/.local/share/helm # optional, only if helm was used
```

## Next steps (work item 10)
1. Ask the human to do one real WSL restart (`wsl --shutdown` from Windows, reopen Ubuntu) and run `scripts/dev/host-storage.sh status` → expect exit 0, loop attached, unit active. (Simulated only in this item.)
2. Add the pins and the `host-*` targets above to the Makefile; make `make up` start with `host-check`.
3. TopoLVM spike (§E4): build a node image `FROM $(KIND_NODE_IMAGE)` that installs `lvm2` and writes `/etc/lvm/lvm.conf` overrides (`udev_sync = 0`, `udev_rules = 0`, the loop-only `global_filter`); `kind load` isn't needed for node images, pass it via `image:` in the kind config. Install the TopoLVM chart (latest seen: app v0.42.1, chart `topolvm-chart-v17.3.1`, 2026-11-05) with an lvmd DaemonSet and device class `volume-group: airlock-vg`, `spare-gb: 1`, StorageClass `topolvm-airlock`, `volumeBindingMode: WaitForFirstConsumer`, `allowVolumeExpansion: true`. Check: PVC binds, pod writes, `ENOSPC` at the size limit, online expansion.
4. Single VG, several nodes: with one `airlock-vg` shared through `/dev`, **every worker would see the same VG**, and two lvmd instances on two nodes would both manage it (no shared locking → corruption risk, and TopoLVM would double-count capacity). For the 2-worker tests (§E1), give each worker its own VG (e.g. `airlock-vg-w1`, `airlock-vg-w2`, extend `host-storage.sh` to N files/VGs) and restrict each node's lvm.conf filter/`volume_list` to its own VG, or run lvmd on one worker only for the single-worker setup. Decide this in the spike.
5. Fallback order if TopoLVM fails: host-side lvmd (gotcha 5b) → OpenEBS LVM LocalPV → `local-path-provisioner` with `hard_quota: false` (§E4).

## References
- Design docs: `docs/roadmap/E-kubernetes.md` §E0, §E1, §E4; `docs/03-architecture.md` §7.1; `docs/04-open-questions.md` Q18, Q49, Q54
- Upstream: kind v0.33.0 release notes; TopoLVM v0.42.1 `test/e2e/topolvm-cluster.yaml`, `test/e2e/Makefile` (host lvmd via `systemd-run`, loop-backed VGs with `truncate` + `losetup -f` + `vgcreate`)
- Related work items: none before (first stage E item); next: `work/10-kind-conversion`
