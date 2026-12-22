#!/usr/bin/env bash
# What a restart of the whole machine leaves behind. It runs on the server itself, in two halves with
# the restart between them (a virtual machine is enough):
#
#   scripts/reboot-test.sh before     makes the project
#   reboot
#   scripts/reboot-test.sh after      waits for Servera and looks
#
#   1. a web server that closes cleanly, and so ends with 0, answers again (Docker alone would leave it down)
#   2. an app that ends with an error answers again
#   3. a function answers, awake or asleep when the machine went down
#   4. the database has the row that was written just before
#   5. a service that was stopped by hand stays stopped
#   6. everything is said to be online, nothing crashed
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
KEPT=${REBOOT_STATE:-/var/tmp/servera-reboot-test}
JAR=$(mktemp)
trap 'rm -f "$JAR"' EXIT

api() { # method path [json]
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
login() { api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null; }
sql() { docker exec "$(docker ps -q --filter "label=dev.servera.service=$DB")" sh -c "psql -U \"\$POSTGRES_USER\" -d \"\$POSTGRES_DB\" -Atc \"$1\""; }
wait_active() { # service
  local st=""
  for _ in $(seq 1 120); do
    st=$(api GET "/services/$1/deployments?environment=$E&limit=1" | json 'd[0]["status"] if d else ""')
    case $st in active) return 0 ;; failed) fail "a deployment failed: $(api GET "/services/$1/deployments?environment=$E&limit=1" | json 'd[0]["statusDetail"]')" ;; esac
    sleep 2
  done
  fail "a deployment did not become active ($st)"
}
domain() { # service: its address, made when it has none
  local h
  h=$(api GET "/services/$1/domains?environment=$E" | json 'd[0]["hostname"] if d else ""')
  [ -n "$h" ] || h=$(api POST "/services/$1/domains?environment=$E" '{}' | json 'd["hostname"]')
  echo "$h"
}
answers() { # hostname seconds: prints after how many seconds it answered 200
  local began=$SECONDS
  while [ $((SECONDS - began)) -lt "$2" ]; do
    [ "$(curl -s -o /dev/null -m 10 -w '%{http_code}' "http://$1/")" = 200 ] && { echo $((SECONDS - began)); return 0; }
    sleep 1
  done
  return 1
}

case ${1:-} in
before)
  login || fail "cannot sign in to $URL"
  NAME="reboot-$(date +%s)"
  read -r P E < <(api POST /projects "{\"name\":\"$NAME\"}" | json 'd["project"]["id"]+" "+d["environment"]["id"]')
  service() { api POST "/projects/$P/services" "$1" | json 'd["id"]'; }
  CLEAN=$(service '{"name":"clean","source":{"type":"image","image":"nginx:1.29-alpine"},"deploy":true}')
  ERROR=$(service '{"name":"error","source":{"type":"image","image":"traefik/whoami:v1.10"},"deploy":true}')
  STOPPED=$(service '{"name":"stopped","source":{"type":"image","image":"traefik/whoami:v1.10"},"deploy":true}')
  AWAKE=$(service '{"name":"awake","source":{"type":"code","runtime":"node"},"deploy":true}')
  ASLEEP=$(service '{"name":"asleep","source":{"type":"code","runtime":"node"},"deploy":true}')
  DB=$(service '{"name":"postgres","template":"postgres","deploy":true}')
  for s in "$CLEAN" "$ERROR" "$STOPPED" "$AWAKE" "$ASLEEP" "$DB"; do wait_active "$s"; done
  api GET "/services/$ASLEEP/config?environment=$E" >"$JAR.cfg"
  python3 -c 'import json,sys; c=json.load(open(sys.argv[1])); c["deploy"]["scale"]={"minInstances":0,"maxInstances":1,"concurrency":2,"pauseAfterSeconds":3,"stopAfterSeconds":10,"timeoutSeconds":30}; json.dump(c,open(sys.argv[1],"w"))' "$JAR.cfg"
  api PUT "/services/$ASLEEP/config?environment=$E" "$(cat "$JAR.cfg")" >/dev/null; rm -f "$JAR.cfg"
  api POST "/services/$ASLEEP/deployments?environment=$E" '{}' >/dev/null; sleep 2; wait_active "$ASLEEP"
  HOSTS="$(domain "$CLEAN") $(domain "$ERROR") $(domain "$AWAKE") $(domain "$ASLEEP")"
  for h in $HOSTS; do answers "$h" 60 >/dev/null || fail "$h does not answer before the restart"; done
  api POST "/deployments/$(api GET "/services/$STOPPED/deployments?environment=$E&limit=1" | json 'd[0]["id"]')/cancel" >/dev/null
  for _ in $(seq 1 60); do [ -z "$(docker ps -q --filter "label=dev.servera.service=$ASLEEP")" ] && break; sleep 1; done
  [ -z "$(docker ps -q --filter "label=dev.servera.service=$ASLEEP")" ] || fail "the function did not fall asleep"
  curl -s -o /dev/null "http://$(domain "$AWAKE")/"
  sql "CREATE TABLE t (v text); INSERT INTO t VALUES ('just before')" >/dev/null
  printf 'P=%s\nE=%s\nNAME=%s\nCLEAN=%s\nERROR=%s\nSTOPPED=%s\nAWAKE=%s\nASLEEP=%s\nDB=%s\nHOSTS="%s"\nBOOT=%s\n' \
    "$P" "$E" "$NAME" "$CLEAN" "$ERROR" "$STOPPED" "$AWAKE" "$ASLEEP" "$DB" "$HOSTS" "$(cat /proc/sys/kernel/random/boot_id)" >"$KEPT"
  sync "$KEPT" # the power may be pulled next
  ok "$NAME is ready: restart the machine, then scripts/reboot-test.sh after"
  ;;
after)
  # shellcheck disable=SC1090
  . "$KEPT"
  [ "$(cat /proc/sys/kernel/random/boot_id)" != "$BOOT" ] || fail "the machine was not restarted"
  for _ in $(seq 1 120); do curl -sf "$URL/healthz" >/dev/null && break; sleep 1; done
  login || fail "cannot sign in after the restart"
  ok "Servera answers, $(cut -d. -f1 /proc/uptime) s after the machine started"
  read -r H_CLEAN H_ERROR H_AWAKE H_ASLEEP <<<"$HOSTS"
  t=$(answers "$H_CLEAN" 120) || fail "the web server that closed cleanly stays down"
  ok "the web server that closed cleanly answers (waited $t s)"
  t=$(answers "$H_ERROR" 60) || fail "the app that ended with an error stays down"
  ok "the app that ended with an error answers (waited $t s)"
  t=$(answers "$H_AWAKE" 60) || fail "the function that was awake does not answer"
  ok "the function that was awake answers (waited $t s)"
  t=$(answers "$H_ASLEEP" 60) || fail "the function that slept does not answer"
  ok "the function that slept answers (waited $t s)"
  for _ in $(seq 1 60); do [ "$(sql 'SELECT v FROM t' 2>/dev/null)" = "just before" ] && break; sleep 1; done
  [ "$(sql 'SELECT v FROM t')" = "just before" ] || fail "the row written just before is gone"
  ok "the database has the row that was written just before"
  [ -z "$(docker ps -q --filter "label=dev.servera.service=$STOPPED")" ] || fail "the stopped service runs again"
  ok "the stopped service stays stopped"
  said=""
  for _ in $(seq 1 30); do
    said=$(api GET "/projects/$P/canvas?environment=$E" | json '" ".join(sorted(s["service"]["name"]+"="+s["state"]["is"] for s in d["services"]))')
    [ "$said" = "asleep=online awake=online clean=online error=online postgres=online stopped=stopped" ] && break
    sleep 2
  done
  [ "$said" = "asleep=online awake=online clean=online error=online postgres=online stopped=stopped" ] || fail "their states: $said"
  ok "each is said to be what it is"
  api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null
  rm -f "$KEPT"
  printf '\033[1;32mReboot test passed.\033[0m\n'
  ;;
*) sed -n 2,15p "$0"; exit 2 ;;
esac
