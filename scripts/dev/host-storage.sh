#!/usr/bin/env bash
# Airlock dev host storage: a loop-backed LVM volume group for TopoLVM on kind.
# Work item 09 (work/09-kind-bootstrap/HANDOVER.md). Idempotent; needs root (re-execs with sudo -A).
#
#   host-storage.sh up       create the backing file, loop device, PV, VG and the boot unit
#   host-storage.sh status   show what exists (exit 0 = VG ready, 1 = not ready)
#   host-storage.sh down     remove the unit, VG, loop device and backing file (refuses while LVs exist, unless --force)
#   host-storage.sh attach   boot path used by the systemd unit: re-attach the loop device and activate the VG
set -euo pipefail

DIR=/var/lib/airlock-dev
IMG="$DIR/airlock-vg.img"
VG=airlock-vg
SIZE="${AIRLOCK_VG_SIZE:-40G}"
UNIT=airlock-dev-storage.service
UNIT_PATH="/etc/systemd/system/$UNIT"
SBIN=/usr/local/sbin/airlock-dev-storage
SRC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

log() { printf 'host-storage: %s\n' "$*" >&2; }
die() { log "error: $*"; exit 1; }

if [[ $EUID -ne 0 ]]; then
  exec sudo -A --preserve-env=AIRLOCK_VG_SIZE "$0" "$@"
fi

# The loop device that backs $IMG, empty if none. Never guesses: only devices attached to our file count.
loop_dev() { losetup -j "$IMG" -O NAME -n 2>/dev/null | head -n1; }

vg_exists() { vgs --noheadings -o vg_name "$VG" >/dev/null 2>&1; }

# LVM run inside a kind node (no udev, udev_sync=0) creates /dev nodes the host's udev never removes.
# Drop stale /dev/mapper nodes and dangling /dev/$VG symlinks.
tidy() {
  timeout 30 dmsetup mknodes >/dev/null 2>&1 || true
  if [[ -d /dev/$VG ]]; then
    find "/dev/$VG" -maxdepth 1 -xtype l -delete
    rmdir "/dev/$VG" 2>/dev/null || true
  fi
}

attach() {
  [[ -f $IMG ]] || die "$IMG does not exist (run: $0 up)"
  local dev
  dev="$(loop_dev)"
  if [[ -z $dev ]]; then
    dev="$(timeout 30 losetup --find --show "$IMG")"
    log "attached $IMG to $dev"
  fi
  # Make LVM see the (possibly new) loop device, then activate.
  timeout 30 pvscan --cache "$dev" >/dev/null 2>&1 || true
  if vg_exists; then
    timeout 30 vgchange -ay "$VG" >/dev/null
  fi
  tidy
  printf '%s\n' "$dev"
}

up() {
  command -v vgcreate >/dev/null || die "lvm2 is not installed (apt-get install lvm2)"
  install -d -m 0700 "$DIR"
  if [[ ! -f $IMG ]]; then
    truncate -s "$SIZE" "$IMG"
    chmod 0600 "$IMG"
    log "created sparse $IMG ($SIZE)"
  fi
  local dev
  dev="$(attach)"
  if ! timeout 30 pvs "$dev" >/dev/null 2>&1; then
    timeout 30 pvcreate -y "$dev" >/dev/null
    log "pvcreate $dev"
  fi
  if ! vg_exists; then
    timeout 30 vgcreate -y "$VG" "$dev" >/dev/null
    log "vgcreate $VG on $dev"
  fi
  install -m 0755 "$SRC_DIR/host-storage.sh" "$SBIN"
  if ! cmp -s "$SRC_DIR/$UNIT" "$UNIT_PATH"; then
    install -m 0644 "$SRC_DIR/$UNIT" "$UNIT_PATH"
    systemctl daemon-reload
  fi
  systemctl enable --quiet "$UNIT"
  # Mark the unit active for this boot without re-running anything (attach is idempotent anyway).
  timeout 60 systemctl start "$UNIT"
  status
}

down() {
  local force=${1:-}
  local dev
  dev="$(loop_dev)"
  if vg_exists; then
    local lvs
    lvs="$(lvs --noheadings -o lv_name "$VG" 2>/dev/null | wc -l)"
    if [[ $lvs -gt 0 && $force != --force ]]; then
      die "$VG still has $lvs logical volume(s) (TopoLVM homes?). Delete the kind cluster first, or use: $0 down --force"
    fi
    timeout 30 vgchange -an "$VG" >/dev/null || true
    timeout 30 vgremove -y -f "$VG" >/dev/null
    log "vgremove $VG"
  fi
  if [[ -n $dev ]]; then
    timeout 30 pvremove -y -ff "$dev" >/dev/null 2>&1 || true
    timeout 30 losetup -d "$dev"
    log "detached $dev"
  fi
  if [[ -f $UNIT_PATH ]]; then
    systemctl disable --now --quiet "$UNIT" || true
    rm -f "$UNIT_PATH"
    systemctl daemon-reload
    log "removed $UNIT"
  fi
  tidy
  rm -f "$SBIN" "$IMG"
  rmdir "$DIR" 2>/dev/null || true
  log "down: done"
}

status() {
  local ok=0 dev
  dev="$(loop_dev)"
  if [[ -f $IMG ]]; then
    printf 'backing file : %s (apparent %s, allocated %s)\n' "$IMG" \
      "$(du -h --apparent-size "$IMG" | cut -f1)" "$(du -h "$IMG" | cut -f1)"
  else
    printf 'backing file : missing\n'; ok=1
  fi
  printf 'loop device  : %s\n' "${dev:-not attached}"; [[ -n $dev ]] || ok=1
  if vg_exists; then
    printf 'volume group : %s\n' "$(vgs --noheadings --units g -o vg_name,vg_size,vg_free,lv_count "$VG" | xargs)"
  else
    printf 'volume group : %s missing\n' "$VG"; ok=1
  fi
  local enabled
  enabled="$(systemctl is-enabled "$UNIT" 2>/dev/null || true)"
  printf 'boot unit    : %s / %s\n' "${enabled:-absent}" "$(systemctl is-active "$UNIT" 2>/dev/null || true)"
  return $ok
}

case "${1:-}" in
  up) up ;;
  down) down "${2:-}" ;;
  status) status ;;
  attach) attach >/dev/null ;;
  *) echo "usage: $0 up|down [--force]|status|attach" >&2; exit 2 ;;
esac
