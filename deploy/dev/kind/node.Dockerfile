# kind node image with lvm2 for TopoLVM (dev only; work items 09/10). TopoLVM's lvmd runs
# `nsenter -t 1 /sbin/lvm`, so LVM must exist in the node itself. kind nodes have no udev: LVM runs with udev
# sync off, and only loop devices are scanned (the WSL VHDs /dev/sd* must never be touched).
ARG KIND_NODE_IMAGE=kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
FROM ${KIND_NODE_IMAGE}
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends lvm2 xfsprogs \
 && rm -rf /var/lib/apt/lists/* \
 && printf 'devices {\n\tglobal_filter = [ "a|^/dev/loop[0-9]+$|", "r|.*|" ]\n\tobtain_device_list_from_udev = 0\n}\nactivation {\n\tudev_sync = 0\n\tudev_rules = 0\n}\n' > /etc/lvm/lvmlocal.conf \
 && (systemctl mask lvm2-monitor.service lvm2-lvmpolld.socket lvm2-lvmpolld.service dm-event.socket dm-event.service || true)
