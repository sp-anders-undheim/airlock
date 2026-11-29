#!/bin/sh
# Seeding helper: builds the sample images inside the DinD daemon and pushes them to registry:5000.
# It stands in for the external image pipeline (G9, C7); Airlock itself never builds images.
#
#   seed                     first run: base 1.0 + 1.1 (latest=1.1), net-tools 1.0, ansible 1.0, and base 1.1 in the
#                            second feed registry:5000/dev (registry key local-dev) (skips if present)
#   publish IMAGE VERSION    build images/IMAGE with VERSION, push it as VERSION and move latest to it
#   publish-tag IMAGE PATH TAGS [VERSION [DESCRIPTION]]
#                            build images/IMAGE (labels: VERSION, default the first tag; DESCRIPTION, default the
#                            Dockerfile's) and push it to registry:5000/airlock/PATH under each comma-separated tag,
#                            e.g. "2.1,latest" or "sha-1a2b3c" or "2.2-rc1" (tag discovery tests, work item 07)
set -eu
REG=registry:5000/airlock
DEV=registry:5000/dev

build_push() { # image version [also-latest]
  img=$1; ver=$2
  # Pull the base with the daemon first: BuildKit inside DinD can't always reach the host's DNS proxy.
  for base in $(sed -n 's/^FROM \([^ ]*\).*/\1/p' "/images/$img/Dockerfile"); do docker pull -q "$base" >/dev/null; done
  echo "seed: building $REG/$img:$ver"
  docker build -q --build-arg VERSION="$ver" -t "$REG/$img:$ver" "/images/$img" >/dev/null
  docker push -q "$REG/$img:$ver" >/dev/null
  if [ "${3:-}" = latest ]; then
    docker tag "$REG/$img:$ver" "$REG/$img:latest"
    docker push -q "$REG/$img:latest" >/dev/null
  fi
  echo "seed: pushed $REG/$img:$ver${3:+ (and latest)}"
}

present() { docker pull -q "$REG/$1" >/dev/null 2>&1; }

# The second feed on the same host (registry key local-dev, its own login in the Core's config).
dev_copy() {
  docker tag "$REG/base:1.1" "$DEV/base:1.1"
  docker push -q "$DEV/base:1.1" >/dev/null
  echo "seed: pushed $DEV/base:1.1"
}

login() {
  for i in 1 2 3 4 5 6 7 8 9 10; do docker info >/dev/null 2>&1 && break; sleep 2; done
  docker login -u airlock --password-stdin registry:5000 < /secrets/registry_password >/dev/null
}

case "${1:-seed}" in
  seed)
    login
    if present base:1.1 && present net-tools:1.0 && present ansible:1.0 && docker pull -q "$DEV/base:1.1" >/dev/null 2>&1; then
      echo "seed: sample images already in the registry, nothing to do"
      exit 0
    fi
    present base:1.0 || build_push base 1.0
    present base:1.1 || build_push base 1.1 latest
    present net-tools:1.0 || build_push net-tools 1.0 latest
    present ansible:1.0 || build_push ansible 1.0 latest
    docker pull -q "$DEV/base:1.1" >/dev/null 2>&1 || dev_copy
    echo "seed: done"
    ;;
  publish)
    [ $# -eq 3 ] || { echo "usage: publish IMAGE VERSION   (IMAGE: base | net-tools | ansible)"; exit 2; }
    [ -d "/images/$2" ] || { echo "seed: unknown image $2"; exit 2; }
    login
    build_push "$2" "$3" latest
    echo "seed: $2:latest now points to $3. Running sessions on $2:latest will show 'newer image' within a minute."
    echo "seed: add the tag to the catalogue (config file or admin UI) if users should be able to pin $3."
    ;;
  publish-tag)
    [ $# -ge 4 ] && [ $# -le 6 ] || { echo "usage: publish-tag IMAGE PATH TAGS [VERSION [DESCRIPTION]]"; exit 2; }
    img=$2; path=$3; tags=$4; desc=${6:-}
    [ -d "/images/$img" ] || { echo "seed: unknown image $img"; exit 2; }
    first=${tags%%,*}
    ver=${5:-$first}
    login
    for base in $(sed -n 's/^FROM \([^ ]*\).*/\1/p' "/images/$img/Dockerfile"); do docker pull -q "$base" >/dev/null; done
    set -- --build-arg VERSION="$ver"
    [ -n "$desc" ] && set -- "$@" --build-arg DESCRIPTION="$desc"
    docker build -q "$@" -t "$REG/$path:$first" "/images/$img" >/dev/null
    for t in $(echo "$tags" | tr ',' ' '); do
      docker tag "$REG/$path:$first" "$REG/$path:$t"
      docker push -q "$REG/$path:$t" >/dev/null
      echo "seed: pushed $REG/$path:$t (version $ver)"
    done
    ;;
  *)
    echo "usage: seed | publish IMAGE VERSION | publish-tag IMAGE PATH TAGS [VERSION [DESCRIPTION]]"; exit 2 ;;
esac
