#!/usr/bin/env bash
# Deleted things can be put back (ADR 0100), against the local dev stack, with real data:
#
#   1. a deleted database comes back with every row, the ones written after its last backup too
#   2. an app comes back with its files, its domain and its variables, and answers at the same address
#   3. a volume, an environment and the whole project come back the same way
#   4. a domain another service took meanwhile stays there, and the answer says so
#   5. an API token can delete and put back, but not delete for good; a person can
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""
NAME="put-back-test"

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
with_token() { curl -sS -o "$WORK/out" -w '%{http_code}' -X "$1" "$URL/api/v1$2" -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
container() { docker ps --filter "label=dev.servera.service=$1" --format '{{.Names}}' | head -1; }
wait_active() { # service environment [not-this-deployment]
  local st="" id=""
  for _ in $(seq 1 150); do
    read -r id st < <(api GET "/services/$1/deployments?environment=$2&limit=1" | json '(d[0]["id"]+" "+d[0]["status"]) if d else "- -"')
    [ "$st" = active ] && [ "$id" != "${3:-}" ] && return 0
    case $st in failed | crashed) [ "$id" = "${3:-}" ] || fail "deployment of $1 is $st" ;; esac
    sleep 2
  done
  fail "deployment of $1 is $st"
}
live() { api GET "/services/$1/deployments?environment=$2&limit=1" | json 'd[0]["id"]'; }
wait_gone() { for _ in $(seq 1 60); do [ -z "$(docker ps -aq --filter "label=dev.servera.service=$1")" ] && return 0; sleep 1; done; fail "$1 still runs"; }
sql() { docker exec "$(container "$DB")" sh -c 'PGPASSWORD=$POSTGRES_PASSWORD psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$0"' "$1"; }
get() { curl -s -m 5 --resolve "$1:80:127.0.0.1" "http://$1/" || true; }
answers() { # host text
  for _ in $(seq 1 45); do [ "$(get "$1")" = "$2" ] && return 0; sleep 1; done
  fail "$1 answers '$(get "$1")', want '$2'"
}

cleanup() {
  if [ -n "$P" ]; then
    api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$P" >/dev/null 2>&1 || true
  fi
  [ -z "${TOKEN_ID:-}" ] || api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
START='[ -f /data/index.html ] || echo "written by $HOSTNAME" > /data/index.html; exec httpd -f -p 8080 -h /data'
app() { # name domain: a site on node 1 that serves what it wrote to its volume
  local id cfg
  id=$(api POST "/projects/$P/services" "{\"name\":\"$1\",\"source\":{\"type\":\"image\",\"image\":\"busybox:1.37\"},\"nodeId\":\"$N1\"}" | json 'd["id"]')
  api POST "/services/$id/volumes?environment=$ENV" '{"mountPath":"/data"}' >/dev/null
  cfg=$(api GET "/services/$id/config?environment=$ENV")
  api PUT "/services/$id/config?environment=$ENV" "$(echo "$cfg" | python3 -c "import sys,json; d=json.load(sys.stdin); d['deploy']['startCommand']=sys.argv[1]; print(json.dumps(d))" "$START")" >/dev/null
  api POST "/services/$id/domains?environment=$ENV" "{\"hostname\":\"$2\",\"targetPort\":8080}" >/dev/null || return 1
  api POST "/services/$id/deployments?environment=$ENV" >/dev/null
  echo "$id"
}
HOST=put-back-test.localhost
SITE=$(app site "$HOST")
DB=$(api POST "/projects/$P/services" "{\"name\":\"postgres\",\"template\":\"postgres\",\"nodeId\":\"$N1\",\"deploy\":true}" | json 'd["id"]')
wait_active "$DB" "$ENV"
wait_active "$SITE" "$ENV"
WROTE=$(docker exec "$(container "$SITE")" cat /data/index.html)
answers "$HOST" "$WROTE"
for _ in $(seq 1 30); do sql "select 1" >/dev/null 2>&1 && break; sleep 1; done
sql "create table orders(id int primary key, note text); insert into orders select g, md5(g::text) from generate_series(1,20000) g" >/dev/null
SUM="select count(*)||' '||md5(string_agg(note, '' order by id)) from orders"
ok "a database with 20000 rows and a site at $HOST"

step "1. A deleted database comes back with every row"
sql "insert into orders values (20001, 'the last one')" >/dev/null
BEFORE=$(sql "$SUM"); WAS=$(live "$DB" "$ENV")
api DELETE "/services/$DB" '{"confirmName":"postgres"}' >/dev/null
wait_gone "$DB"
expect "it can be put back" "$(api GET "/deleted?project=$P" | json 'd["items"][0]["name"]+" "+d["items"][0]["kind"]')" "postgres service"
T0=$(date +%s)
api POST "/deleted/$DB/restore" >"$WORK/back"
expect "nothing had to be left out" "$(json 'd["notes"]' <"$WORK/back")" "[]"
wait_active "$DB" "$ENV" "$WAS"
for _ in $(seq 1 30); do sql "select 1" >/dev/null 2>&1 && break; sleep 1; done
expect "with the same rows" "$(sql "$SUM")" "$BEFORE"
ok "$(($(date +%s) - T0)) s after asking"

step "2. An app comes back with its files, domain and variables"
api PATCH "/services/$SITE/variables?environment=$ENV" '{"set":{"COLOUR":"blue"}}' >/dev/null
wait_active "$SITE" "$ENV"
VARS=$(psql_cp "select count(*) from variables where service_id='$SITE'")
WAS=$(live "$SITE" "$ENV")
api DELETE "/services/$SITE" '{"confirmName":"site"}' >/dev/null
wait_gone "$SITE"
expect "its domain is free" "$(psql_cp "select count(*) from domains where hostname='$HOST'")" 0
api POST "/deleted/$SITE/restore" >"$WORK/back"
wait_active "$SITE" "$ENV" "$WAS"
answers "$HOST" "$WROTE"
ok "the same address answers with the same file"
expect "its variables are there" "$(psql_cp "select count(*) from variables where service_id='$SITE'")" "$VARS"

step "3. A volume, an environment and the project"
VOL=$(psql_cp "select id from volumes where service_id='$SITE' and deleted_at is null")
api POST "/deployments/$(live "$SITE" "$ENV")/cancel" >/dev/null
wait_gone "$SITE"
api DELETE "/services/$SITE/volumes/$VOL?environment=$ENV" >/dev/null
expect "the app has no volume" "$(psql_cp "select count(*) from volumes where service_id='$SITE' and deleted_at is null")" 0
api POST "/deleted/$VOL/restore" >/dev/null
WAS=$(live "$SITE" "$ENV")
api POST "/services/$SITE/deployments?environment=$ENV" >/dev/null
wait_active "$SITE" "$ENV" "$WAS"
answers "$HOST" "$WROTE"
ok "the volume is back under the app, with its file"

ENV2=$(api POST "/projects/$P/environments" "{\"name\":\"staging\",\"from\":\"$ENV\"}" | json 'd.get("environment", d)["id"]')
api DELETE "/projects/$P/environments/$ENV2" '{"confirmName":"staging"}' >/dev/null
expect "the environment is gone" "$(api GET "/projects/$P" | json 'len(d["environments"])')" 1
api POST "/deleted/$ENV2/restore" >/dev/null
expect "and back" "$(api GET "/projects/$P" | json 'sorted(e["name"] for e in d["environments"])')" "['production', 'staging']"

WAS=$(live "$DB" "$ENV"); WAS2=$(live "$SITE" "$ENV")
api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\"}" >/dev/null
wait_gone "$DB"; wait_gone "$SITE"
api POST "/deleted/$P/restore" >"$WORK/back"
wait_active "$DB" "$ENV" "$WAS"; wait_active "$SITE" "$ENV" "$WAS2"
for _ in $(seq 1 30); do sql "select 1" >/dev/null 2>&1 && break; sleep 1; done
expect "the project is back with the same rows" "$(sql "$SUM")" "$BEFORE"
answers "$HOST" "$WROTE"
ok "and the same site"

step "4. What someone else took meanwhile stays theirs"
api DELETE "/services/$SITE" '{"confirmName":"site"}' >/dev/null
wait_gone "$SITE"
OTHER=$(app other "$HOST")
api POST "/deleted/$SITE/restore" >"$WORK/back"
expect "the answer names the domain" "$(json "any('$HOST' in n for n in d['notes'])" <"$WORK/back")" True
expect "which stays with the other service" "$(psql_cp "select service_id from domains where hostname='$HOST'")" "$OTHER"

step "5. A token cannot delete for good; a person can"
RES=$(api POST /tokens "{\"name\":\"$NAME\",\"asks\":false}") # asking first is ask-first-test.sh
TOKEN=$(echo "$RES" | json 'd["token"]'); TOKEN_ID=$(echo "$RES" | json 'd["id"]')
expect "a token deletes" "$(with_token DELETE "/services/$OTHER" '{"confirmName":"other"}')" 204
expect "the list says it was a token" "$(api GET "/deleted?project=$P" | json 'd["items"][0]["byToken"]')" True
expect "deleting for good is refused to it" "$(with_token DELETE "/deleted/$OTHER")" 403
expect "putting back is not" "$(with_token POST "/deleted/$OTHER/restore")" 200
api DELETE "/services/$OTHER" '{"confirmName":"other"}' >/dev/null
wait_gone "$OTHER"
GONE=$(psql_cp "select id from volumes where service_id='$OTHER'")
api DELETE "/deleted/$OTHER" >/dev/null
api POST /system/volume-gc >/dev/null
expect "a person deletes for good, and the data goes at once" "$(docker volume inspect "servera-vol-$GONE" >/dev/null 2>&1 && echo there || echo gone)" gone

printf '\n\033[1;32mPut back test passed.\033[0m\n'
