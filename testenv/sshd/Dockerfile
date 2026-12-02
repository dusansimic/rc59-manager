FROM debian:stable-slim

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openssh-server openssh-client sudo coreutils findutils passwd libc-bin \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /run/sshd \
 && useradd -m -s /bin/bash -G sudo teacher \
 && useradd -m -s /bin/bash student \
 && useradd -m -s /bin/bash strictuser \
 && printf 'teacher:teacher\nstudent:student\nstrictuser:strictuser\n' | chpasswd \
 && printf 'PasswordAuthentication yes\nKbdInteractiveAuthentication yes\nPermitRootLogin no\n' > /etc/ssh/sshd_config.d/10-rcm.conf

COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
EXPOSE 22
# Host keys are made at the first start, so every container has its own keys.
ENTRYPOINT ["/entrypoint.sh"]
