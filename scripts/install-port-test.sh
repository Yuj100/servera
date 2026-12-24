#!/usr/bin/env bash
# Tests the installer's check of port 8080, which the control plane of a first server needs at
# 127.0.0.1: what is in its way stops the installer before it changes anything, with a message that
# says what it is; what is not, a server that joins and an installation that exists are let through.
#
# Runs the real install.sh in a container, with real listeners. Its commands that would reach the
# internet or change the machine are stand-ins, and every run that is let through ends where the
# installer would install Docker.
#
# Usage: scripts/install-port-test.sh      (needs Docker)
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
NAME=servera-install-port-test
WORK=$(mktemp -d)
ok() { echo "✔ $*"; }
fail() { echo "✖ $*" >&2; exit 1; }
cleanup() {
  docker rm -f "$NAME" "$NAME-other" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT
docker rm -f "$NAME" "$NAME-other" >/dev/null 2>&1 || true

mkdir "$WORK/bin"
cp "$ROOT/scripts/install.sh" "$WORK/install.sh"
cat >"$WORK/Dockerfile" <<'FILE'
FROM ubuntu:24.04
RUN apt-get update -qq && apt-get install -y -qq iproute2 python3-minimal >/dev/null
WORKDIR /t
COPY . .
RUN chmod +x bin/*
FILE
# listen.py ADDRESS[%INTERFACE] [v6only]: listens on port 8080 until it is stopped.
cat >"$WORK/listen.py" <<'FILE'
import signal, socket, sys
addr, _, dev = sys.argv[1].partition("%")
s = socket.socket(socket.AF_INET6 if ":" in addr else socket.AF_INET)
if ":" in addr:
    s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, "v6only" in sys.argv[2:])
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
if dev:
    s.setsockopt(socket.SOL_SOCKET, 25, dev.encode())  # SO_BINDTODEVICE
s.bind((addr, 8080))
s.listen()
signal.pause()
FILE
# run.sh LISTENER ARGS…: the installer with ARGS while LISTENER is open ("-" for none).
cat >"$WORK/run.sh" <<'FILE'
#!/usr/bin/env bash
listener=$1; shift
if [ "$listener" != - ]; then
  # shellcheck disable=SC2086 # an address, and perhaps v6only
  python3 listen.py $listener &
  for _ in $(seq 1 50); do [ -z "$(ss -ltnH "sport = :8080")" ] || break; sleep 0.1; done
  [ -n "$(ss -ltnH "sport = :8080")" ] || { echo "nothing listens at $listener"; exit 1; }
fi
PATH=/t/bin:$PATH CLOUDFLARE_API_TOKEN=test bash install.sh "$@" --yes </dev/null
[ "$listener" = - ] || { kill %1; wait; }
FILE
cat >"$WORK/bin/curl" <<'FILE'
#!/bin/sh
case "$*" in
  *ipify*) echo 192.0.2.10 ;;
  */zones*) echo '{"result":[{"name":"example.com","account":{"id":"a"}}]}' ;;
  *cfd_tunnel*) echo '{}' ;;
  *) exit 22 ;;
esac
FILE
printf '#!/bin/sh\necho Avail; echo 100G\n' >"$WORK/bin/df"
printf '#!/bin/sh\necho "the test ends here"; exit 1\n' >"$WORK/bin/apt-get"
printf '#!/bin/sh\necho "${KERNEL:-6.8.0-90-generic}"\n' >"$WORK/bin/uname"

docker build -q -t "$NAME" "$WORK" >/dev/null
# Two containers on one network, as two distributions of WSL2 are: neither sees the other's processes.
docker run -d --init --name "$NAME-other" --sysctl net.ipv6.conf.all.disable_ipv6=0 "$NAME" sleep infinity >/dev/null
docker run -d --init --name "$NAME" --network "container:$NAME-other" "$NAME" sleep infinity >/dev/null
OWN=$(docker exec "$NAME" hostname -I | awk '{print $1}')

KERNEL=""
run() { docker exec -e KERNEL="$KERNEL" "$NAME" bash run.sh "$@" 2>&1 || true; }
# stopped DESC NEEDLE LISTENER ARGS…: the installer names the port and NEEDLE, and goes no further.
stopped() {
  local desc=$1 needle=$2 out
  shift 2
  out=$(run "$@")
  grep -qF "port 8080 is already in use" <<<"$out" && grep -qF -- "$needle" <<<"$out" || fail "$desc: expected '$needle' in: $out"
  ! grep -qF "Installing Docker" <<<"$out" || fail "$desc: the installer went on: $out"
  ok "$desc"
}
# let_through DESC LISTENER ARGS…: the installer gets to its first change.
let_through() {
  local desc=$1 out
  shift
  out=$(run "$@")
  grep -qF "Installing Docker" <<<"$out" && ! grep -qF "8080 is already" <<<"$out" || fail "$desc: expected it to go on: $out"
  ok "$desc"
}
FIRST=(--panel-domain servera.localhost --apps-domain servera.localhost --tls none)
JOIN=(--join https://servera.example.com --node-token srvnode_test)
KEY=$(head -c 32 /dev/zero | base64)
CODE=$(printf '1 %s 2 192.0.2.10:51820 1 %s - srvnode_test' "$KEY" "$KEY" | base64 | tr -d '\n')

let_through "a free port" - "${FIRST[@]}"
for at in 127.0.0.1 0.0.0.0 :: ::ffff:127.0.0.1 127.0.0.1%lo 0.0.0.0%eth0; do
  stopped "in the way: $at" "in use by python3 (process " "$at" "${FIRST[@]}"
done
for at in "$OWN" 127.0.0.2 ::1 ":: v6only"; do
  let_through "not in the way: $at" "$at" "${FIRST[@]}"
done

stopped "--private needs it too" "127.0.0.1:8080, not from the internet" 0.0.0.0 --private
stopped "--tunnel needs it too" "127.0.0.1:8080, not from the internet" 0.0.0.0 \
  --tunnel --panel-domain servera.example.com --apps-domain example.com
let_through "a server that joins does not" 0.0.0.0 "${JOIN[@]}"
let_through "nor one behind a router" 0.0.0.0 "${JOIN[@]}" --no-public-address
let_through "nor a witness" 0.0.0.0 "${JOIN[@]}" --witness
let_through "nor one that joins with a code" 0.0.0.0 --join-code "$CODE"

docker exec "$NAME" sh -c 'mkdir -p /opt/servera && echo SERVERA_PANEL_DOMAIN=servera.localhost >/opt/servera/.env'
let_through "run again, the port is Servera's own" 127.0.0.1 "${FIRST[@]}"
docker exec "$NAME" sh -c 'printf "#!/bin/sh\necho 0001-01-01T00:00:00Z\n" >bin/docker && chmod +x bin/docker'
stopped "run again after the control plane could not start" "in use by python3 (process " 127.0.0.1 "${FIRST[@]}"
docker exec "$NAME" sh -c 'rm -r /opt/servera bin/docker'

KERNEL=6.6.114.1-microsoft-standard-WSL2
out=$(run 0.0.0.0 "${FIRST[@]}")
! grep -qF WSL2 <<<"$out" || fail "WSL2 is named although the process is known: $out"
ok "in WSL2, a program of this distribution is named"
docker exec -d "$NAME-other" python3 listen.py ::
for _ in $(seq 1 50); do [ -z "$(docker exec "$NAME" ss -ltnH "sport = :8080")" ] || break; sleep 0.1; done
stopped "in WSL2, one of another distribution gets the hint" "a container of Docker Desktop or a program in another distribution" - "${FIRST[@]}"
KERNEL=""
out=$(run - "${FIRST[@]}")
grep -qF "port 8080 is already in use; " <<<"$out" && ! grep -qF WSL2 <<<"$out" || fail "elsewhere, expected no owner and no hint: $out"
ok "elsewhere, one that cannot be named gets no hint"
