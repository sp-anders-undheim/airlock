# Sample Airlock image: Ansible toolbox.
FROM alpine:3.22
ARG VERSION=1.0
RUN apk add --no-cache bash coreutils openssh-client sshpass git curl less vim ansible-core py3-jmespath ca-certificates iputils-ping
RUN chmod u-s,g-s /bin/ping && echo "airlock/ansible ${VERSION}" > /etc/airlock-image
LABEL airlock.image="true" \
      airlock.description="Ansible automation toolbox" \
      airlock.tools="ansible-core,python3,sshpass,git,openssh-client" \
      airlock.version="${VERSION}"
