# Simulated Active Directory for the opt-in `auth-sim` compose profile (dev and E2E only, Q36). Not part of
# Airlock: Airlock never builds images; this one belongs to the dev stack like images/demo-target.
FROM debian:bookworm-slim
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      samba samba-ad-provision samba-ad-dc winbind samba-dsdb-modules samba-vfs-modules ldb-tools ldap-utils openssl ca-certificates procps \
 && rm -rf /var/lib/apt/lists/* \
 && rm -f /etc/samba/smb.conf
COPY entrypoint.sh /entrypoint.sh
EXPOSE 389 636
ENTRYPOINT ["/bin/bash", "/entrypoint.sh"]
