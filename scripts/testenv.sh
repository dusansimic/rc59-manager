#!/usr/bin/env bash
# Fake classroom: 3 sshd containers. Usage: scripts/testenv.sh up|down
# Needs RCM_INSTANCE and RCM_TEST_SSH_BASE_PORT (mise.local.toml, made by `mise run setup`).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
: "${RCM_INSTANCE:?run 'mise run setup' first}"
: "${RCM_TEST_SSH_BASE_PORT:?run 'mise run setup' first}"
count=3
image="rcm-sshd:dev"
hosts_file="$root/.dev/testhosts.json"

names() { for i in $(seq 1 "$count"); do echo "rcm-${RCM_INSTANCE}-sshd-$i"; done; }

down() {
  # shellcheck disable=SC2046
  docker rm -f $(names) >/dev/null 2>&1 || true
  rm -f "$hosts_file"
}

wait_ssh() { # wait_ssh <port>: sshd sends its banner when it is ready
  local port="$1" i banner
  for i in $(seq 1 60); do
    if banner="$(timeout 2 bash -c "exec 3<>/dev/tcp/127.0.0.1/$port && head -c 4 <&3" 2>/dev/null)" && [ "$banner" = "SSH-" ]; then
      return 0
    fi
    sleep 0.5
  done
  echo "sshd on port $port did not start" >&2
  return 1
}

up() {
  docker build -q -t "$image" "$root/testenv/sshd" >/dev/null
  down
  mkdir -p "$root/.dev"
  local json='{"hosts":[' i port
  for i in $(seq 1 "$count"); do
    port=$((RCM_TEST_SSH_BASE_PORT + i - 1))
    docker run -d --name "rcm-${RCM_INSTANCE}-sshd-$i" -p "127.0.0.1:${port}:22" "$image" >/dev/null
    [ "$i" -gt 1 ] && json+=','
    json+="{\"name\":\"rcm-${RCM_INSTANCE}-sshd-$i\",\"host\":\"127.0.0.1\",\"port\":$port}"
  done
  json+='],"manage":{"user":"teacher","password":"teacher"},"target":{"user":"student","password":"student"},"nosudo":{"user":"strictuser","password":"strictuser"}}'
  for i in $(seq 1 "$count"); do wait_ssh $((RCM_TEST_SSH_BASE_PORT + i - 1)); done
  echo "$json" >"$hosts_file"
  echo "testenv up: $hosts_file"
}

case "${1:-}" in
  up) up ;;
  down) down; echo "testenv down" ;;
  *) echo "usage: $0 up|down" >&2; exit 2 ;;
esac
