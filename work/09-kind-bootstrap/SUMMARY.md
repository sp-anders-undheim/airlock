# 09-kind-bootstrap — the short version

> For the human. Details live in [HANDOVER.md](HANDOVER.md).

## What happened
- Your laptop is now kind-ready. No Airlock code was harmed, and the Compose stack kept running, blissfully unaware of its impending doom.
- Installed, pinned and checksum-verified into `/usr/local/bin`: **kind v0.33.0**, **helm v4.3.2** (kubectl v1.36.1 was already there).
- apt: **lvm2** and **thin-provisioning-tools**.
- A 40 GiB (sparse, ~128 KiB actually used) LVM volume group **`airlock-vg`** on a loop device, re-attached at boot by a systemd unit.
- inotify limits persisted in `/etc/sysctl.d/99-airlock-kind.conf`. cgroup v2 and ulimits were already fine.
- Smoke test: kind cluster (1 control-plane + 1 worker, Kubernetes **1.36.4**) up in 49 s, pod ran, cluster deleted.

## What it looks like
```mermaid
flowchart TB
  img[/var/lib/airlock-dev/airlock-vg.img<br/>40 GiB sparse/] --> loop[/dev/loopN/]
  loop --> vg[(VG airlock-vg)]
  unit[airlock-dev-storage.service<br/>at every boot] -. re-attaches .-> loop
  vg -->|"/dev → /dev extraMount"| node[kind worker<br/>TopoLVM, work item 10]
  vg -. "no /dev mount = new LVs invisible" .-x cp[kind control-plane]
```

## The script
```bash
scripts/dev/host-storage.sh up       # create everything (idempotent)
scripts/dev/host-storage.sh status   # exit 0 = ready
scripts/dev/host-storage.sh down     # refuses while LVs (homes!) exist; --force to nuke
```

## Plot twists found along the way
- **Your "Docker" is Docker Desktop**, not a native engine. It works anyway: bind mounts, `/dev` and Unix sockets all make it into kind nodes.
- **Nodes need `/dev` mounted from the host**, or they never see new LVs. TopoLVM's own kind setup does the same.
- **kind images ship without LVM**, and there's no udev inside a node. LVM works there with `udev_sync = 0`. TopoLVM's lvmd calls LVM *inside the node*, so work item 10 needs a small custom node image (or lvmd on the host).
- LVM inside a node leaves stale `/dev` entries on the host. The script now tidies them up.

## Things you need to decide / look at
- ⚠️ **Please do one real WSL restart** (`wsl --shutdown` in Windows, reopen Ubuntu), then run `scripts/dev/host-storage.sh status`. I could only simulate a reboot: restarting WSL from inside it would have killed my own session. No pressure.
- ⚠️ **Multi-worker storage (for work item 10):** with `/dev` shared, *every* node sees the *same* `airlock-vg`. Two workers must not both manage it. The likely fix is one VG per worker; the TopoLVM spike decides.
- Tools live in `/usr/local/bin`, next to kubectl, rather than a repo-local `.tools/`. Say so if you'd rather have them in the repo.
- Helm 4 rather than Helm 3. Fallback v3.22.1 if a chart complains.

## What's next
- Work item 10: `make host-*` targets (recipe in the handover), the TopoLVM spike with an lvm2 node image, then the big conversion.
- How to undo all of this: see "How to undo everything" in the handover. Seven commands, no regrets.
