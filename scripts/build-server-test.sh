#!/usr/bin/env bash
# Build servers (ADR 0120) against a running Servera with several servers: the dev stack plus node 2
# (scripts/dev-node.sh up). The last server is made a build server, and small apps that ask for one are
# deployed on the server Servera runs on.
#
#   1. the server Servera runs on is refused, and one that is made a build server takes no new services
#   2. an app is built on the build server, copied, and runs on its own server
#   3. of four builds two run at once; the third and the fourth wait, and all of them go live
#   4. an app without the setting is still built on its own server
#   5. while the build server is off a deployment waits for it, and goes on when it is back
#   6. one that stays off ends the deployment in one plain sentence, and what runs keeps running
#
# Afterwards the server is what it was, its agent runs and the project is gone. Takes about ten minutes:
# five of them are the wait of the last step.
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
NAME="build server $(date +%H%M%S)"
PID=""
BUILDER="" BUILDER_NAME="" TOOK=""

api() {
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*" >&2; exit 1; }
agent() { docker exec "servera-$BUILDER_NAME" docker "$1" servera-agent >/dev/null; } # start or stop, on the build server
cleanup() {
  if [ -n "$TOOK" ]; then
    agent start 2>/dev/null || true
    api PATCH "/nodes/$BUILDER" '{"buildServer":false}' >/dev/null 2>&1 || true
    [ "$TOOK" = True ] || api PATCH "/nodes/$BUILDER" '{"schedulable":false}' >/dev/null 2>&1 || true
  fi
  if [ -n "$PID" ] && [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    api DELETE "/projects/$PID" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

node() { api GET /nodes | json "[n['$2'] for n in d if n['id']=='$1'][0]"; }
online() { # server True|False: waits until it is
  for _ in $(seq 1 90); do [ "$(node "$1" online)" = "$2" ] && return 0; sleep 1; done
  fail "the server is not online: $2"
}
app() { # name buildServer → its id; it runs on the home
  local id
  id=$(api POST "/projects/$PID/services" "{\"name\":\"$1\",\"variables\":{\"PORT\":\"8080\"}}" | json 'd["id"]')
  api POST "/services/$id/move?environment=$ENV" "{\"nodeId\":\"$HOME_ID\"}" >/dev/null
  api GET "/services/$id/config?environment=$ENV" |
    json "json.dumps({**d, 'build': {**d.get('build', {}), 'buildServer': $2}})" >"$WORK/config.json"
  api PUT "/services/$id/config?environment=$ENV" "@$WORK/config.json" >/dev/null
  echo "$id"
}
upload() { # service seconds → the id of its deployment, whose build takes that long
  local dir sum
  dir=$(mktemp -d "$WORK/app.XXXXXX")
  # Its own Dockerfile, so that no layer of a build before it is used.
  cat >"$dir/Dockerfile" <<DOCKERFILE
FROM python:3.13-alpine
RUN echo "$dir $(date +%s)" > /nonce && sleep $2 && mkdir /www && cat /proc/sys/kernel/random/uuid > /www/buildid
CMD ["sh", "-c", "exec python -m http.server \${PORT:-8080} --directory /www"]
DOCKERFILE
  tar -czf "$dir.tgz" -C "$dir" .
  sum=$(shasum -a 256 "$dir.tgz" | cut -d' ' -f1)
  curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$1/uploads?environment=$ENV" -H "Origin: $URL" \
    -H "Content-Type: application/gzip" -H "X-Content-SHA256: $sum" --data-binary "@$dir.tgz" >/dev/null
  api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]'
}
of() { api GET "/deployments/$1" | json "d['deployment']['$2']"; } # deployment field
ends() { # deployment status [seconds]: waits for its end
  local st=""
  for _ in $(seq 1 $((${3:-300} / 2))); do
    st=$(of "$1" status)
    [ "$st" = "$2" ] && return 0
    case $st in active | failed | crashed | cancelled) fail "the deployment is $st, not $2: $(of "$1" statusDetail)" ;; esac
    sleep 2
  done
  fail "the deployment is still $st, not $2: $(of "$1" statusDetail)"
}
says() { # deployment detail: waits until it says so
  local now=""
  for _ in $(seq 1 60); do
    now=$(of "$1" statusDetail)
    [ "$now" = "$2" ] && return 0
    sleep 1
  done
  fail "the deployment says \"$now\", not \"$2\""
}
logs_of() { api GET "/deployments/$1/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])'; }
serves() { # host → the build it serves
  local out=""
  for _ in $(seq 1 45); do
    out=$(curl -s -m 5 "http://$1/buildid" || true)
    [[ "$out" =~ ^[0-9a-f-]{36}$ ]] && { echo "$out"; return 0; }
    sleep 1
  done
  fail "http://$1/buildid did not answer with a build id (last: ${out:0:80})"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
HOME_ID=$(api GET /nodes | json "[n['id'] for n in d if n['controlPlane']][0]")
HOME_NAME=$(node "$HOME_ID" name)
# The servers may still be reconnecting: a test before this one restarted Servera.
for _ in $(seq 1 60); do
  BUILDER=$(api GET /nodes | json "([''] + [n['id'] for n in d if n['online'] and n['canBuild'] and not n['buildServer']])[-1]")
  [ -n "$BUILDER" ] && [ "$(node "$HOME_ID" online)" = True ] && break
  sleep 1
done
[ -n "$BUILDER" ] || fail "no second server that can build: scripts/dev-node.sh up"
[ "$(api GET /nodes | json "sum(n['buildServer'] for n in d)")" = 0 ] || fail "there is a build server already: this test needs to be the one that makes it"
BUILDER_NAME=$(node "$BUILDER" name)
docker inspect "servera-$BUILDER_NAME" >/dev/null 2>&1 || fail "$BUILDER_NAME is no server of scripts/dev-node.sh: this test stops its agent"

step "1. $BUILDER_NAME becomes a build server"
if api PATCH "/nodes/$HOME_ID" '{"buildServer":true}' >"$WORK/refused" 2>/dev/null; then fail "the server Servera runs on was made a build server"; fi
grep -q "Servera itself runs on $HOME_NAME" "$WORK/refused" || fail "the refusal does not say why: $(cat "$WORK/refused")"
WAS=$(node "$BUILDER" schedulable)
TOOK=$WAS
api PATCH "/nodes/$BUILDER" '{"buildServer":true}' >/dev/null
[ "$(node "$BUILDER" buildServer) $(node "$BUILDER" schedulable)" = "True False" ] || fail "it still takes new services"
ok "it builds, and takes no new services; $HOME_NAME is refused"

P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(json 'd["project"]["id"]' <<<"$P")
ENV=$(json 'd["environment"]["id"]' <<<"$P")

step "2. Built on $BUILDER_NAME, running on $HOME_NAME"
WEB=$(app web True)
D=$(upload "$WEB" 0)
ends "$D" active
[ "$(of "$D" nodeId)" = "$HOME_ID" ] || fail "it does not run on $HOME_NAME"
LOG=$(logs_of "$D")
grep -q "^Building on $BUILDER_NAME$" <<<"$LOG" || fail "it was not built on $BUILDER_NAME: $(head -5 <<<"$LOG")"
grep -q "^Copying the image to $HOME_NAME$" <<<"$LOG" || fail "its log does not say that the image is copied: $(tail -5 <<<"$LOG")"
IMAGE=$(of "$D" image)
[ "$(docker exec "servera-$BUILDER_NAME" docker image inspect -f '{{.Id}}' "$IMAGE")" = "$(docker image inspect -f '{{.Id}}' "$IMAGE")" ] ||
  fail "the two servers do not have the same image"
HOST=$(api POST "/services/$WEB/domains?environment=$ENV" '{}' | json 'd["hostname"]')
FIRST=$(serves "$HOST")
ok "serving build $FIRST"

step "3. Two builds at once, and two that wait"
SERVICES=() DEPS=()
for n in 1 2 3 4; do SERVICES+=("$(app "app$n" True)"); done
for s in "${SERVICES[@]}"; do DEPS+=("$(upload "$s" 30)"); done
says "${DEPS[2]}" "Waiting for a build server"
says "${DEPS[3]}" "Waiting for a build server"
BUILDING=$(api GET "/nodes/$BUILDER/services" | json '" ".join(b["deploymentId"] for b in d["building"])')
[ "$BUILDING" = "${DEPS[0]} ${DEPS[1]}" ] || fail "it builds $BUILDING, not the two oldest: ${DEPS[0]} ${DEPS[1]}"
for d in "${DEPS[@]}"; do
  ends "$d" active 600
  [ "$(of "$d" nodeId)" = "$HOME_ID" ] || fail "$d does not run on $HOME_NAME"
done
[ "$(api GET "/nodes/$BUILDER/services" | json 'len(d["building"])')" = 0 ] || fail "it is still said to build"
ok "the third and the fourth waited; all four are live on $HOME_NAME"

step "4. Without the setting, nothing changes"
OWN=$(app own False)
D=$(upload "$OWN" 0)
ends "$D" active
if grep -q "^Building on" <<<"$(logs_of "$D")"; then fail "it was built on a build server"; fi
ok "built on $HOME_NAME"

step "5. A build server that comes back"
agent stop
online "$BUILDER" False
D=$(upload "$WEB" 0)
says "$D" "Waiting for a server to come online"
agent start
ends "$D" active
SECOND=$(serves "$HOST")
[ "$SECOND" != "$FIRST" ] || { sleep 5; SECOND=$(serves "$HOST"); }
[ "$SECOND" != "$FIRST" ] || fail "the new build does not serve"
ok "waited for it, then built: $SECOND"

step "6. A build server that stays off (five minutes)"
agent stop
online "$BUILDER" False
D=$(upload "$WEB" 0)
ends "$D" failed 420
[ "$(of "$D" statusDetail)" = "no build server is online: deploy again when one is back" ] || fail "it ends with: $(of "$D" statusDetail)"
[ "$(serves "$HOST")" = "$SECOND" ] || fail "what ran before does not serve any more"
agent start
online "$BUILDER" True
ok "it says so, and the version before keeps serving"

step "$BUILDER_NAME is an ordinary server again"
api PATCH "/nodes/$BUILDER" '{"buildServer":false}' >/dev/null
[ "$(node "$BUILDER" buildServer) $(node "$BUILDER" schedulable)" = "False True" ] || fail "it does not take new services again"
[ "$WAS" = True ] || api PATCH "/nodes/$BUILDER" '{"schedulable":false}' >/dev/null
TOOK=""
ok "it takes new services as before"

printf '\n\033[1;32mBuild servers work.\033[0m\n'
