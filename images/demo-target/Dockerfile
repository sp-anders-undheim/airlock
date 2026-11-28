# A throwaway SSH server on the sessions network, to try onward SSH from a session:
#   ssh demo@demo-target      (password: demo)
# This is a stand-in for a target system in the admin zone. It is NOT part of Airlock.
FROM alpine:3.22
RUN apk add --no-cache openssh-server bash \
 && adduser -D -s /bin/bash demo && echo "demo:demo" | chpasswd \
 && ssh-keygen -A \
 && sed -i 's/^#\?PasswordAuthentication.*/PasswordAuthentication yes/' /etc/ssh/sshd_config \
 && echo "Welcome to demo-target, a pretend server in the admin zone." > /etc/motd
EXPOSE 22
CMD ["/usr/sbin/sshd", "-D", "-e"]
