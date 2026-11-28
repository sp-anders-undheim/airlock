#!/bin/sh
# SSH_ASKPASS helper for the E2E tests: prints the password from $AIRLOCK_PWFILE.
cat "$AIRLOCK_PWFILE"
