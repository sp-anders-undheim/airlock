#!/bin/bash
# Runs kcadm.sh against the auth-sim Keycloak as its bootstrap admin: bash /seed/kc.sh <kcadm args…>
# Used by seed.sh and by the E2E (kubectl -n airlock-dev exec -i deploy/keycloak -- bash /seed/kc.sh …).
set -euo pipefail
KC=/opt/keycloak/bin/kcadm.sh
export HOME=/tmp/kcadm-home
mkdir -p "$HOME"
for i in $(seq 1 60); do
  if $KC config credentials --server "${KC_URL:-http://localhost:8080}" --realm master --user admin \
       --password "$(tr -d '\r\n' < /secrets/kc_admin_password)" >/dev/null 2>&1; then
    exec $KC "$@"
  fi
  sleep 2
done
echo "kc.sh: cannot log in to Keycloak" >&2
exit 1
