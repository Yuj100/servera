#!/usr/bin/env bash
# Tests Servera's edge image (ADR 0063, 0096): it has its modules, runs as the edge runs, takes a
# configuration with a rate limit and the stream guard through the admin API, and turns away the
# requests beyond the limit with 429 while it serves the others.
#
# Usage: scripts/edge-image-test.sh IMAGE      e.g. scripts/edge-image-test.sh servera/edge:dev
set -euo pipefail
IMAGE=${1:?image}
NAME=servera-edge-image-test
ok() { echo "✔ $*"; }
fail() { echo "✖ $*" >&2; exit 1; }
cleanup() { docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

MODULES=$(docker run --rm "$IMAGE" caddy list-modules)
for m in http.handlers.rate_limit dns.providers.acmedns http.handlers.servera_stream_guard servera_streams; do
  grep -qx "$m" <<<"$MODULES" || fail "no $m module"
done
ok "$(docker run --rm "$IMAGE" caddy version | cut -d' ' -f1) with rate_limit, acmedns and Servera's stream guard"

docker run -d --name "$NAME" "$IMAGE" caddy run >/dev/null
for _ in $(seq 1 30); do docker exec "$NAME" wget -qO- http://127.0.0.1:2019/config/ >/dev/null 2>&1 && break; sleep 1; done
# Three requests per minute for a.test, none for b.test; the client is the connection's address.
CONFIG='{"apps":{"servera_streams":{},"http":{"servers":{"edge":{"listen":[":8080"],"automatic_https":{"disable":true},"routes":[
  {"match":[{"host":["a.test"]}],"handle":[
    {"handler":"servera_stream_guard","key":"a.test"},
    {"handler":"rate_limit","rate_limits":{"a.test":{"key":"{http.vars.client_ip}","window":"60s","max_events":3}}},
    {"handler":"static_response","body":"ok"}],"terminal":true},
  {"match":[{"host":["b.test"]}],"handle":[{"handler":"static_response","body":"ok"}],"terminal":true}]}}}}}'
docker exec "$NAME" sh -c "wget -qO- --header 'Content-Type: application/json' --post-data '$(echo "$CONFIG" | tr -d '\n')' http://127.0.0.1:2019/load" >/dev/null ||
  fail "the edge refused a configuration with a rate limit"
code() { docker exec "$NAME" sh -c "wget -S -O /dev/null --header 'Host: $1' http://127.0.0.1:8080/ 2>&1 || true" | { grep -o 'HTTP/1.1 [0-9]*' || true; } | tail -1 | cut -d' ' -f2; }
for _ in $(seq 1 20); do [ "$(code b.test)" = "200" ] && break; sleep 0.5; done
got=""
for _ in 1 2 3 4 5; do got="$got $(code a.test)"; done
[ "$got" = " 200 200 200 429 429" ] || fail "a.test answered$got, want 200 200 200 429 429"
ok "a limited host turns away what is over its limit (429)"
[ "$(code b.test)" = "200" ] || fail "an unlimited host was limited"
ok "other hosts are not limited"
echo "image test passed: $IMAGE"
