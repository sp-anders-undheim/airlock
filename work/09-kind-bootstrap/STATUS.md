# STATUS — 09-kind-bootstrap

**State:** done
**Last updated:** 2026-11-29 17:20 by Implementer

## Checklist
- [x] Plan written
- [x] kind v0.33.0 + helm v4.3.2 installed in `/usr/local/bin` (SHA-256 verified against the official checksum files)
- [x] lvm2 2.03.16 + thin-provisioning-tools 0.9.0 installed
- [x] `scripts/dev/host-storage.sh` + `airlock-dev-storage.service`; VG `airlock-vg` (40 GiB sparse) up, enabled at boot (reboot simulated, not real)
- [x] sysctl persisted (`/etc/sysctl.d/99-airlock-kind.conf`); cgroup v2 / ulimits checked (no change needed)
- [x] Smoke cluster: nodes Ready, test pod Completed, LVM visibility checked (needs `/dev` extraMount), cluster deleted
- [x] HANDOVER.md and SUMMARY.md updated
- [ ] Real WSL restart check (`wsl --shutdown`): for the human, see HANDOVER next step 1

## Blockers
- none

## Log
- 2026-11-29 17:20 Docs written; state done.
- 2026-11-29 17:10 Smoke cluster created/deleted; found `/dev` mount and udev_sync requirements; added `tidy` to the script.
- 2026-11-29 17:00 Storage script, unit, sysctl done; up/down/up and simulated reboot tested.
- 2026-11-29 16:58 kind, helm, lvm2, thin-provisioning-tools installed.
- 2026-11-29 16:55 Plan written; host facts verified (Docker is Docker Desktop).
