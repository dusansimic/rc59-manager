#!/bin/sh
set -eu
# New keys for each container, but the same keys after docker stop / start.
if [ ! -e /etc/ssh/.rcm-keys ]; then
  rm -f /etc/ssh/ssh_host_*
  ssh-keygen -A >/dev/null
  touch /etc/ssh/.rcm-keys
fi
mkdir -p /run/sshd
exec /usr/sbin/sshd -D -e
