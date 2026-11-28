#!/bin/bash
# Seeds the auth-sim Keycloak (idempotent): realm "airlock", confidential client "airlock" (code flow + PKCE S256,
# secret from .secrets/oidc_client_secret) and test people sharing .secrets/kc_user_password:
#   olivia.oidc   has an Airlock account once an admin adds her (README / E2E)
#   nora.noacct   no Airlock account -> access request flow
#   admin         collides with the local Airlock admin (Q39: can never sign in as it)
set -euo pipefail
export KC_URL=http://keycloak:8080
kc() { bash /seed/kc.sh "$@"; }
pw() { tr -d '\r\n' < "/secrets/$1"; }

if ! kc get realms/airlock >/dev/null 2>&1; then
  kc create realms -s realm=airlock -s enabled=true -s displayName=Airlock -s loginWithEmailAllowed=false >/dev/null
  echo "keycloak-seed: realm airlock created"
fi
CID=$(kc get clients -r airlock -q clientId=airlock --fields id --format csv --noquotes)
if [ -z "$CID" ]; then
  kc create clients -r airlock -s clientId=airlock -s enabled=true -s publicClient=false -s standardFlowEnabled=true \
    -s directAccessGrantsEnabled=false -s implicitFlowEnabled=false -s 'redirectUris=["http://localhost:8080/login/oidc/callback"]' \
    -s 'webOrigins=["http://localhost:8080"]' -s 'attributes."pkce.code.challenge.method"=S256' \
    -s "secret=$(pw oidc_client_secret)" >/dev/null
  echo "keycloak-seed: client airlock created"
else
  kc update "clients/$CID" -r airlock -s "secret=$(pw oidc_client_secret)" >/dev/null
fi
user() {
  if [ -z "$(kc get users -r airlock -q "username=$1" -q exact=true --fields id --format csv --noquotes)" ]; then
    kc create users -r airlock -s "username=$1" -s enabled=true -s "firstName=$2" -s "lastName=$3" \
      -s "email=$1@idp.airlock.test" -s emailVerified=true >/dev/null
  fi
  kc set-password -r airlock --username "$1" --new-password "$(pw kc_user_password)" >/dev/null
}
user olivia.oidc Olivia Ortiz
user nora.noacct Nora Nilsen
user admin Idp Admin
echo "keycloak-seed: done"
