#!/bin/sh
# E2E smoke test against the running kind cluster. Needs Python 3, the OpenSSH client and kubectl on the host.
#   scripts/e2e.sh            (or: make e2e)
# Bring the cluster up first: make up (or make up-ldap / make up-oidc)
set -eu
cd "$(dirname "$0")/.."
command -v ssh >/dev/null || { echo "e2e: the OpenSSH client (ssh) is required"; exit 2; }
command -v python3 >/dev/null || { echo "e2e: python3 is required"; exit 2; }
command -v kubectl >/dev/null || { echo "e2e: kubectl is required"; exit 2; }
[ -f .secrets/admin_password ] || { echo "e2e: no .secrets/admin_password; is the cluster up? (make up)"; exit 2; }
kubectl --context kind-airlock -n airlock get deploy airlock-core >/dev/null 2>&1 || { echo "e2e: no Airlock in kind-airlock; run make up"; exit 2; }
exec timeout "${E2E_TIMEOUT:-1800}" python3 scripts/e2e/e2e.py "$@"
