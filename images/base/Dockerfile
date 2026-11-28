# Sample Airlock image (follows the image contract C1-C9 in docs/03-architecture.md §6).
FROM alpine:3.22
ARG VERSION=1.0
# C1 bash + coreutils, C8 OpenSSH client only (no server), C9 ping without file capabilities or setuid.
RUN apk add --no-cache bash coreutils openssh-client git curl less vim ca-certificates iputils-ping procps ncurses
RUN chmod u-s,g-s /bin/ping && echo "airlock/base ${VERSION}" > /etc/airlock-image
# C3: no required ENTRYPOINT/CMD behaviour (Airlock runs its own init).
LABEL airlock.image="true" \
      airlock.description="Small Alpine toolbox" \
      airlock.tools="bash,openssh-client,git,curl,vim,ping" \
      airlock.version="${VERSION}"
