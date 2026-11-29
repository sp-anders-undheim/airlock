# Sample Airlock image: Ansible toolbox.
FROM alpine:3.22
ARG VERSION=1.0
RUN apk add --no-cache bash coreutils openssh-client sshpass git curl less vim ansible-core py3-jmespath ca-certificates iputils-ping
RUN chmod u-s,g-s /bin/ping && echo "airlock/ansible ${VERSION}" > /etc/airlock-image
# Contract labels (Arch §6 C5): airlock.* plus the OCI labels; DESCRIPTION lets the E2E publish other labels.
ARG DESCRIPTION="Ansible automation toolbox"
LABEL airlock.image="true" \
      airlock.description="${DESCRIPTION}" \
      org.opencontainers.image.description="${DESCRIPTION}" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/aundhe1m/linux-jumphost/tree/main/images/ansible" \
      org.opencontainers.image.documentation="https://github.com/aundhe1m/linux-jumphost/blob/main/docs/03-architecture.md#6-image-contract" \
      airlock.tools="ansible-core,python3,sshpass,git,openssh-client" \
      airlock.version="${VERSION}"
