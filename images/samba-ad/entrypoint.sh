#!/bin/bash
# Provisions a Samba AD DC once (realm CORP.AIRLOCK.TEST), enables LDAPS with its own CA, seeds the test directory
# and runs samba in the foreground. Extended attributes (NT ACLs on sysvol) are kept in tdb files, so the container
# needs no CAP_SYS_ADMIN. Passwords come from the generated ./.secrets (mounted read-only at /secrets).
#
# Seeded people (all share the password in .secrets/ad_user_password):
#   dave.olsen    enabled; the E2E/README give him an Airlock account (pre-created by an admin)
#   carol.jensen  enabled, no Airlock account -> access request flow
#   erik.lund     enabled, no Airlock account -> second request (e.g. to reject)
#   mallory       DISABLED in AD (userAccountControl 514)
#   admin         collides with the local Airlock admin (Q39: can never log in as it)
#   svc-airlock   service account for Airlock's search-then-bind (.secrets/ldap_bind_password)
# Groups: airlock-users contains dave.olsen and the nested group airlock-dba (carol.jensen).
set -euo pipefail

REALM=CORP.AIRLOCK.TEST
DOMAIN=CORP
HOST=dc1
FQDN=dc1.corp.airlock.test
TLS=/var/lib/samba/private/airlock-tls
MARK=/var/lib/samba/.airlock-seeded

pw() { tr -d '\r\n' < "/secrets/$1"; }
log() { echo "samba-ad: $*"; }

for f in ad_admin_password ldap_bind_password ad_user_password; do
  [ -s "/secrets/$f" ] || { log "missing /secrets/$f (make up-ldap creates the dev-secrets Secret)"; exit 1; }
done

if [ ! -f /var/lib/samba/private/sam.ldb ]; then
  log "provisioning $REALM (first start, ~30-60 s)"
  rm -f /etc/samba/smb.conf
  samba-tool domain provision --realm="$REALM" --domain="$DOMAIN" --server-role=dc --dns-backend=NONE \
    --use-rfc2307 --host-name="$HOST" --adminpass="$(pw ad_admin_password)" \
    --option="vfs objects = dfs_samba4 acl_xattr xattr_tdb" --option="xattr_tdb:file = /var/lib/samba/private/xattr.tdb" \
    --option="posix:eadb = /var/lib/samba/private/eadb.tdb" >/tmp/provision.log 2>&1 \
    || { cat /tmp/provision.log; exit 1; }
fi

# On kind (deploy/dev) the LDAPS certificate comes from the dev CA (Secret samba-tls mounted at /tls), which the
# Airlock Core already trusts through its CA bundle.
if [ -f /tls/tls.crt ]; then
  mkdir -p "$TLS"
  cp /tls/tls.crt "$TLS/cert.pem" && cp /tls/tls.key "$TLS/key.pem" && cp /tls/ca.crt "$TLS/ca.pem"
  chmod 600 "$TLS/key.pem"
fi
if [ ! -f "$TLS/cert.pem" ]; then
  log "creating the auth-sim CA and the LDAPS certificate for $FQDN"
  mkdir -p "$TLS" && cd "$TLS"
  openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.pem -days 3650 -subj "/CN=Airlock auth-sim CA" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -keyout key.pem -out req.csr -subj "/CN=$FQDN" 2>/dev/null
  printf 'subjectAltName=DNS:%s,DNS:%s,DNS:samba\nextendedKeyUsage=serverAuth\nkeyUsage=digitalSignature,keyEncipherment\n' "$FQDN" "$HOST" > ext.cnf
  openssl x509 -req -in req.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out cert.pem -days 3650 -extfile ext.cnf 2>/dev/null
  chmod 600 key.pem ca.key
  cd /
fi
if ! grep -q "tls certfile" /etc/samba/smb.conf; then
  sed -i "/^\[global\]/a \\\\tserver services = -dns\n\tdns update command = /bin/true\n\ttls enabled = yes\n\ttls keyfile = $TLS/key.pem\n\ttls certfile = $TLS/cert.pem\n\ttls cafile = $TLS/ca.pem" /etc/samba/smb.conf
fi
if [ -d /export ]; then cp "$TLS/ca.pem" /export/ca.pem && chmod 644 /export/ca.pem; fi

if [ ! -f "$MARK" ]; then
  log "seeding test users and groups"
  samba-tool domain passwordsettings set --max-pwd-age=0 --min-pwd-age=0 >/dev/null
  samba-tool user create svc-airlock "$(pw ldap_bind_password)" --use-username-as-cn --description="Airlock LDAP service account" >/dev/null
  samba-tool user setexpiry svc-airlock --noexpiry >/dev/null
  U="$(pw ad_user_password)"
  mk() {
    samba-tool user create "$1" "$U" --given-name="$2" --surname="$3" --mail-address="$1@corp.airlock.test" >/dev/null
    samba-tool user setexpiry "$1" --noexpiry >/dev/null
  }
  mk dave.olsen Dave Olsen
  mk carol.jensen Carol Jensen
  mk erik.lund Erik Lund
  mk mallory Mallory Eve
  mk admin Directory Admin
  samba-tool user disable mallory >/dev/null
  samba-tool group add airlock-users >/dev/null
  samba-tool group add airlock-dba >/dev/null
  samba-tool group addmembers airlock-dba carol.jensen >/dev/null
  samba-tool group addmembers airlock-users dave.olsen,airlock-dba >/dev/null
  touch "$MARK"
fi

# Keep the service account's password in sync with the secret file (e.g. after `make reset` kept the volume).
samba-tool user setpassword svc-airlock --newpassword="$(pw ldap_bind_password)" >/dev/null 2>&1 || true

log "starting samba (LDAP 389 with StartTLS, LDAPS 636)"
exec samba -i --no-process-group
