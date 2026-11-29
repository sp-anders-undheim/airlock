# Sample Airlock image (follows the image contract C1-C9 in docs/03-architecture.md §6).
FROM alpine:3.22
ARG VERSION=1.0
# C1 bash + coreutils, C8 OpenSSH client only (no server), C9 ping without file capabilities or setuid.
RUN apk add --no-cache bash coreutils openssh-client git curl less vim ca-certificates iputils-ping procps ncurses
RUN chmod u-s,g-s /bin/ping && echo "airlock/base ${VERSION}" > /etc/airlock-image
# C3: no required ENTRYPOINT/CMD behaviour (Airlock runs its own init).
# Contract labels (Arch §6 C5): airlock.* plus the OCI labels; DESCRIPTION lets the E2E publish other labels.
ARG DESCRIPTION="Small Alpine toolbox"
LABEL airlock.image="true" \
      airlock.description="${DESCRIPTION}" \
      org.opencontainers.image.description="${DESCRIPTION}" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/aundhe1m/linux-jumphost/tree/main/images/base" \
      org.opencontainers.image.documentation="https://github.com/aundhe1m/linux-jumphost/blob/main/docs/03-architecture.md#6-image-contract" \
      airlock.tools="bash,openssh-client,git,curl,vim,ping" \
      airlock.version="${VERSION}"
