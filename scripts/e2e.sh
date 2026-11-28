#!/bin/sh
# E2E smoke test against the running Compose stack. Needs only Docker, Python 3 and the OpenSSH client on the host.
#   scripts/e2e.sh            (or: make e2e)
# Bring the stack up first: docker compose up -d --build
set -eu
cd "$(dirname "$0")/.."
command -v ssh >/dev/null || { echo "e2e: the OpenSSH client (ssh) is required"; exit 2; }
command -v python3 >/dev/null || { echo "e2e: python3 is required"; exit 2; }
[ -f .secrets/admin_password ] || { echo "e2e: no .secrets/admin_password; is the stack up? (docker compose up -d --build)"; exit 2; }
exec timeout "${E2E_TIMEOUT:-1200}" python3 scripts/e2e/e2e.py "$@"
