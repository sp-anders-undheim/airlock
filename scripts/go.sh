#!/bin/sh
# Runs the Go toolchain inside golang:1.27-alpine so only Docker is needed on the host.
# Usage: scripts/go.sh <go args...>     e.g. scripts/go.sh test ./...
# GO_TIMEOUT (seconds, default 600) bounds the run.
set -eu
cd "$(dirname "$0")/.."
GO_IMAGE="${GO_IMAGE:-golang:1.27-alpine}"
exec timeout "${GO_TIMEOUT:-600}" docker run --rm -i \
  -u "$(id -u):$(id -g)" \
  -e HOME=/tmp -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod -e GOFLAGS="${GOFLAGS:--mod=vendor}" \
  -e CGO_ENABLED=0 -e GOTOOLCHAIN=local \
  -v airlock-go-cache:/cache \
  -v "$PWD":/src -w /src \
  "$GO_IMAGE" go "$@"
