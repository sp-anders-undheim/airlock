# Sample Airlock image: network diagnostics that work without NET_RAW (Arch §4.4).
FROM alpine:3.22
ARG VERSION=1.0
RUN apk add --no-cache bash coreutils openssh-client curl bind-tools iputils-ping iputils-tracepath netcat-openbsd \
      traceroute less ca-certificates
RUN chmod u-s,g-s /bin/ping && echo "airlock/net-tools ${VERSION}" > /etc/airlock-image
LABEL airlock.image="true" \
      airlock.description="Network diagnostics without NET_RAW" \
      airlock.tools="dig,ping,traceroute,netcat,curl,openssh-client" \
      airlock.version="${VERSION}"
