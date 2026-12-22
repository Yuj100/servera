#!/usr/bin/env bash
# A database whose address another container took while it was stopped, as happens when a server
# starts and Docker hands out addresses in any order, against the local dev stack:
#
#   1. a database deployed twice keeps its container's address (it is pinned)
#   2. stopped, with its address taken, it starts again by itself on another one, with its data
#   3. and its name still leads to it
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""
NAME="address-taken-test"
THIEF=servera-address-thief

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
container() { docker ps -a --filter "label=dev.servera.service=$DB" --format '{{.Names}}' | head -1; }
address() { docker inspect "$(container)" --format "{{with index .NetworkSettings.Networks \"$NET\"}}{{.IPAddress}}{{end}}"; }
sql() { docker exec "$(container)" sh -c 'PGPASSWORD=$POSTGRES_PASSWORD psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$0"' "$1"; }
ready() { for _ in $(seq 1 90); do sql "select 1" >/dev/null 2>&1 && return 0; sleep 1; done; fail "the database does not answer: $(docker inspect "$(container)" --format '{{.State.Status}} {{.State.Error}}')"; }
wait_active() { # [not-this-deployment]
  local id="" st=""
  for _ in $(seq 1 120); do
    read -r id st < <(api GET "/services/$DB/deployments?environment=$ENV&limit=1" | json '(d[0]["id"]+" "+d[0]["status"]) if d else "- -"')
    [ "$st" = active ] && [ "$id" != "${1:-}" ] && { echo "$id"; return 0; }
    sleep 2
  done
  fail "the deployment is $st"
}
cleanup() {
  docker rm -f "$THIEF" >/dev/null 2>&1 || true
  if [ -n "$P" ]; then
    api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$P" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
NET="servera-env-${ENV//-/}"
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
DB=$(api POST "/projects/$P/services" "{\"name\":\"postgres\",\"template\":\"postgres\",\"nodeId\":\"$N1\",\"deploy\":true}" | json 'd["id"]')
FIRST=$(wait_active); ready
sql "create table kept(v text); insert into kept values ('still here')" >/dev/null
api POST "/services/$DB/deployments?environment=$ENV" >/dev/null
wait_active "$FIRST" >/dev/null; ready
WAS=$(address)
PIN=$(docker inspect "$(container)" --format "{{with index .NetworkSettings.Networks \"$NET\"}}{{with .IPAMConfig}}{{.IPv4Address}}{{end}}{{end}}")
[ "$PIN" = "$WAS" ] && ok "after a second deployment the database's address $WAS is pinned" || fail "the address is not pinned ('$PIN', has $WAS)"

# The agent starts a stopped database again within seconds, so the address must go at once.
docker stop -t 5 "$(container)" >/dev/null
docker run -d --name "$THIEF" --network "$NET" --ip "$WAS" alpine:3.22 sleep 600 >/dev/null || fail "could not take the address"
ok "another container has it now"
ready
NOW=$(address)
[ "$NOW" != "$WAS" ] && ok "the database started again, at $NOW" || fail "the database still claims $WAS"
[ "$(sql "select v from kept")" = "still here" ] && ok "with its data" || fail "its data is gone"
for _ in $(seq 1 30); do
  [ "$(docker exec "$THIEF" sh -c 'nc -z -w 2 postgres 5432 && echo yes' 2>/dev/null)" = yes ] && { ok "and its name leads to it"; NAMED=1; break; }
  sleep 1
done
[ -n "${NAMED:-}" ] || fail "its name does not lead to it"

printf '\n\033[1;32mAddress taken test passed.\033[0m\n'
