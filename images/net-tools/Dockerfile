# Sample Airlock image: network diagnostics that work without NET_RAW (Arch §4.4).
FROM alpine:3.22
ARG VERSION=1.0
RUN apk add --no-cache bash coreutils openssh-client curl bind-tools iputils-ping iputils-tracepath netcat-openbsd \
      traceroute less ca-certificates
RUN chmod u-s,g-s /bin/ping && echo "airlock/net-tools ${VERSION}" > /etc/airlock-image
# Contract labels (Arch §6 C5): airlock.* plus the OCI labels; DESCRIPTION lets the E2E publish other labels.
ARG DESCRIPTION="Network diagnostics without NET_RAW"
LABEL airlock.image="true" \
      airlock.description="${DESCRIPTION}" \
      org.opencontainers.image.description="${DESCRIPTION}" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/aundhe1m/linux-jumphost/tree/main/images/net-tools" \
      org.opencontainers.image.documentation="https://github.com/aundhe1m/linux-jumphost/blob/main/docs/03-architecture.md#6-image-contract" \
      airlock.tools="dig,ping,traceroute,netcat,curl,openssh-client" \
      airlock.version="${VERSION}"
