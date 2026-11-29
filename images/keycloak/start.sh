#!/bin/bash
# Keycloak for the opt-in auth-sim dev tools in kind (deploy/dev/auth-sim.yaml; dev and E2E only, Q36). Not part of Airlock.
# The browser reaches it at http://localhost:8180 (issuer and login pages); the Airlock Core reaches it at
# http://keycloak:8080 on the internal network (discovery, token and JWKS endpoints: back-channel is dynamic).
set -euo pipefail
export KC_BOOTSTRAP_ADMIN_USERNAME=admin
KC_BOOTSTRAP_ADMIN_PASSWORD="$(tr -d '\r\n' < /secrets/kc_admin_password)"
export KC_BOOTSTRAP_ADMIN_PASSWORD
exec /opt/keycloak/bin/kc.sh start-dev --http-port=8080 --hostname=http://localhost:8180 \
  --hostname-backchannel-dynamic=true --health-enabled=true
