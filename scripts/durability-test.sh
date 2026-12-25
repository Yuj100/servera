#!/usr/bin/env bash
# End-to-end durability test against the local dev stack:
#   1. configures an off-site SFTP target (a throwaway SFTP container on the system network)
#   2. creates Postgres, takes a base backup, writes row A, notes the time, writes row B
#   3. waits until the WAL is shipped off-site, and until the archive is compressed (ADR 0047)
#   4. point-in-time restores to between A and B into a new service: A present, B absent
#   5. deletes the local copy of a logical backup and restores it from the off-site copy
#   6. runs a restore drill, which must use the off-site copy
#   7. simulates losing the database and the node's backup files, then restores to the same
#      point in time from off-site storage only
#   8. on another database, deletes off-site WAL that falls outside a shortened recovery window
#   9. turns point-in-time recovery off on it: a change to deploy, after which it no longer
#      archives and its archive is deleted, on the server and off-site
#
# Usage: SERVERA_URL=http://servera.localhost scripts/durability-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
# Projects this test creates are deleted at the end; SERVERA_KEEP_TEST_PROJECTS=1 keeps them to
# look at after a failure.
CREATED=() # "id|name"
delete_created() {
  [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" = 1 ] && return
  local p
  for p in "${CREATED[@]:-}"; do
    [ -n "$p" ] || continue
    curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
      -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\"}" || true
  done
}
cleanup() { delete_created; rm -f "$JAR"; docker rm -f servera-test-sftp >/dev/null 2>&1 || true; }
trap cleanup EXIT

api() {
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
dev_nodes() { docker ps --format '{{.Names}}' -f name='^servera-node[0-9]+$'; }
# svc_exec <service-id> <cmd...>: runs a command in the service's container on whichever
# node runs it (the host, or a simulated node from scripts/dev-node.sh).
svc_exec() {
  local sid=$1 ct
  shift
  ct=$(docker ps --filter "label=dev.servera.service=$sid" --format '{{.Names}}' | head -1)
  if [ -n "$ct" ]; then docker exec "$ct" "$@"; return; fi
  local node
  for node in $(dev_nodes); do
    ct=$(docker exec "$node" docker ps --filter "label=dev.servera.service=$sid" --format '{{.Names}}' | head -1)
    if [ -n "$ct" ]; then docker exec "$node" docker exec "$ct" "$@"; return; fi
  done
  echo "no running container for service $sid" >&2
  return 1
}
# on_agents <cmd...>: runs a shell command in every node's agent container.
on_agents() {
  local node
  docker exec servera-agent sh -c "$1"
  for node in $(dev_nodes); do docker exec "$node" docker exec servera-agent sh -c "$1"; done
}
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }

wait_active() {
  local sid=$1 env=$2 status=""
  for _ in $(seq 1 120); do
    status=$(api GET "/services/$sid/deployments?environment=$env&limit=1" | json 'd[0]["status"] if d else "none"')
    case $status in active) return 0 ;; failed|crashed|cancelled) fail "deployment $status";; esac
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
psql_in() { # service-id sql
  svc_exec "$1" sh -c "PGPASSWORD=\$POSTGRES_PASSWORD psql -h 127.0.0.1 -U postgres -d app -tAc \"$2\""
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null

step "Off-site target (SFTP)"
docker rm -f servera-test-sftp >/dev/null 2>&1 || true
# An SSH server built for every architecture: one run emulated fails its own sandbox.
docker run -d --name servera-test-sftp --network servera-system -e PUID=1000 -e PGID=1000 -e PASSWORD_ACCESS=true \
  -e USER_NAME=servera -e USER_PASSWORD=servera lscr.io/linuxserver/openssh-server:latest >/dev/null
# By address: every node (including a simulated one) can reach it, like an internet host.
# The server takes a while to start: retry until it accepts the target.
SAVED=""
for _ in $(seq 1 30); do
  SFTP_IP=$(docker inspect servera-test-sftp -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}' 2>/dev/null || true)
  if [ -n "$SFTP_IP" ] && api PUT /settings/backup-target "{\"type\":\"sftp\",\"prefix\":\"backups/servera\",\"sftp\":{\"host\":\"$SFTP_IP\",\"port\":2222,\"user\":\"servera\",\"password\":\"servera\",\"insecureIgnoreHostKey\":true}}" >/dev/null 2>&1; then
    SAVED=1
    break
  fi
  sleep 2
done
[ -n "$SAVED" ] || fail "could not save the SFTP target"
ok "target saved after a write/read/delete test"
[ "$(api GET /settings/recovery-key | json 'd["identity"][:16]')" = "AGE-SECRET-KEY-1" ] && ok "recovery key available" || fail "recovery key available"

step "Postgres with WAL archiving"
NAME="durability $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
DB=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"Postgres"}' | json 'd["id"]')
wait_active "$DB" "$ENV"
for _ in $(seq 1 30); do psql_in "$DB" "select 1" >/dev/null 2>&1 && break; sleep 1; done
[ "$(psql_in "$DB" 'show archive_mode')" = "on" ] && ok "archive_mode=on" || fail "archive_mode=on"

step "Base backup, then writes A and B"
B=$(api POST "/services/$DB/base-backups?environment=$ENV&wait=true")
[ "$(echo "$B" | json 'd["status"]')" = "succeeded" ] || fail "base backup: $B"
ok "base backup $(echo "$B" | json 'd["sizeBytes"]') bytes, off-site: $(echo "$B" | json 'd["offsiteStatus"]')"
psql_in "$DB" "create table events(name text, at timestamptz default now()); insert into events(name) values ('A')" >/dev/null
sleep 2
TARGET=$(date -u +%Y-%m-%dT%H:%M:%SZ)
sleep 2
psql_in "$DB" "insert into events(name) values ('B')" >/dev/null
psql_in "$DB" "select pg_switch_wal()" >/dev/null
ok "A written, target time $TARGET, B written, WAL segment switched"

step "Wait for WAL shipping"
for _ in $(seq 1 50); do
  LAST=$(api GET "/services/$DB/recovery?environment=$ENV" | json '(d.get("walShipping") or {}).get("lastShipped","")')
  [ -n "$LAST" ] && break
  sleep 3
done
[ -n "$LAST" ] && ok "WAL shipped off-site (last segment $LAST)" || fail "WAL was not shipped"

step "The archive is compressed (ADR 0047)"
# A segment is compressed once it is a minute old, on the next shipping round.
GZ=0
for _ in $(seq 1 60); do
  GZ=$(svc_exec "$DB" sh -c 'find /var/lib/postgresql/wal-archive -name "*.gz" | wc -l' 2>/dev/null || echo 0)
  [ "${GZ:-0}" -gt 0 ] && break
  sleep 5
done
[ "${GZ:-0}" -gt 0 ] && ok "$GZ archived segments compressed" || fail "no archived segment was compressed"
SIZE=$(api GET "/services/$DB/recovery?environment=$ENV" | json '(d.get("walShipping") or {}).get("archiveBytes") or 0')
[ "$SIZE" -gt 0 ] && ok "the archive's size is reported: $SIZE bytes" || fail "the archive's size is not reported"

step "Point-in-time restore to $TARGET"
NEW=$(api POST "/services/$DB/pitr?environment=$ENV&wait=true" "{\"targetTime\":\"$TARGET\"}" | json 'd["id"]')
wait_active "$NEW" "$ENV"
for _ in $(seq 1 30); do psql_in "$NEW" "select 1" >/dev/null 2>&1 && break; sleep 1; done
ROWS=$(psql_in "$NEW" "select string_agg(name, ',' order by name) from events")
[ "$ROWS" = "A" ] && ok "restored database has A and not B" || fail "restored rows: '$ROWS' (want A)"
[ "$(psql_in "$NEW" 'select pg_is_in_recovery()')" = "f" ] && ok "restored database is promoted and writable" || fail "restored database is promoted and writable"
[ "$(psql_in "$DB" "select string_agg(name, ',' order by name) from events")" = "A,B" ] && ok "source database untouched (A,B)" || fail "source database untouched (A,B)"

step "Point-in-time restore to 'now' (no writes after the target)"
psql_in "$DB" "insert into events(name) values ('C')" >/dev/null
sleep 1
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
NEW3=$(api POST "/services/$DB/pitr?environment=$ENV&wait=true" "{\"targetTime\":\"$NOW\"}" | json 'd["id"]')
wait_active "$NEW3" "$ENV"
for _ in $(seq 1 30); do psql_in "$NEW3" "select 1" >/dev/null 2>&1 && break; sleep 1; done
ROWS=$(psql_in "$NEW3" "select string_agg(name, ',' order by name) from events")
[ "$ROWS" = "A,B,C" ] && ok "restored to the latest second: A,B,C" || fail "rows: '$ROWS' (want A,B,C)"

step "Restore a logical backup from the off-site copy only"
L=$(api POST "/services/$DB/backups?environment=$ENV&wait=true")
LOC=$(echo "$L" | json 'd["location"]'); LID=$(echo "$L" | json 'd["id"]')
[ "$(echo "$L" | json 'd["offsiteStatus"]')" = "uploaded" ] && ok "logical backup uploaded off-site" || fail "logical backup uploaded off-site"
on_agents "rm -f /var/lib/servera/backups/$LOC"
psql_in "$DB" "delete from events" >/dev/null
api POST "/backups/$LID/restore?wait=true" >/dev/null
[ "$(psql_in "$DB" "select string_agg(name, ',' order by name) from events")" = "A,B,C" ] && ok "restored from off-site after the local file was deleted" || fail "restored from off-site after the local file was deleted"

step "Restore drill from the off-site copy"
D=$(api POST "/services/$DB/backups/drills?environment=$ENV&wait=true")
[ "$(echo "$D" | json 'd["status"]')" = "succeeded" ] || fail "drill failed: $(echo "$D" | json 'd["detail"]')"
[ "$(echo "$D" | json 'd["source"]')" = "off-site" ] && ok "drill restored the off-site copy: $(echo "$D" | json 'd["detail"]')" || fail "drill did not use the off-site copy"
[ "$(echo "$D" | json 'd["tables"]')" -ge 1 ] && ok "drill found the restored tables" || fail "drill found the restored tables"

step "Disaster: database and local backup files lost, recover from off-site only"
SRC_DEP=$(api GET "/services/$DB/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]')
api POST "/deployments/$SRC_DEP/cancel" >/dev/null
for _ in $(seq 1 30); do svc_exec "$DB" true >/dev/null 2>&1 || break; sleep 1; done
on_agents "rm -rf /var/lib/servera/backups/$ENV/$DB"
ok "source database stopped and its local backups deleted"
NEW2=$(api POST "/services/$DB/pitr?environment=$ENV&wait=true" "{\"targetTime\":\"$TARGET\"}" | json 'd["id"]')
wait_active "$NEW2" "$ENV"
for _ in $(seq 1 30); do psql_in "$NEW2" "select 1" >/dev/null 2>&1 && break; sleep 1; done
ROWS=$(psql_in "$NEW2" "select string_agg(name, ',' order by name) from events")
[ "$ROWS" = "A" ] && ok "recovered from off-site storage only: A and not B" || fail "recovered rows: '$ROWS' (want A)"

step "The off-site archive keeps only the recovery window"
# On a database of its own: the disaster above stopped the first one.
DB4=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"Postgres off"}' | json 'd["id"]')
wait_active "$DB4" "$ENV"
for _ in $(seq 1 30); do psql_in "$DB4" "select 1" >/dev/null 2>&1 && break; sleep 1; done
psql_in "$DB4" "create table t(x int); insert into t values (1); select pg_switch_wal()" >/dev/null
psql_in "$DB4" "insert into t values (2); select pg_switch_wal()" >/dev/null
B4=$(api POST "/services/$DB4/base-backups?environment=$ENV&wait=true")
[ "$(echo "$B4" | json 'd["status"]')" = "succeeded" ] || fail "base backup: $B4"
psql_in "$DB4" "insert into t values (3); select pg_switch_wal()" >/dev/null
# The WAL files of DB4 on the SFTP server, by name.
# (grep finds nothing while nothing is shipped: not a failure.)
offsite_wal() { { docker exec servera-test-sftp sh -c "find /config -path '*/wal/$ENV/$DB4/*' -type f" 2>/dev/null || true; } | { grep -v partial || true; } | sed 's#.*/##' | sort; }
LABEL=""
for _ in $(seq 1 60); do
  LABEL=$(offsite_wal | { grep -E '^[0-9A-F]{24}\.[0-9A-F]{8}\.backup' || true; } | tail -1)
  [ -n "$LABEL" ] && break
  sleep 3
done
[ -n "$LABEL" ] || fail "the base backup's label was not shipped off-site"
KEEP=${LABEL:0:24}
before_keep() { offsite_wal | { grep -E '^[0-9A-F]{24}' || true; } | awk -v k="$KEEP" 'substr($0, 1, 24) < k' | wc -l | tr -d ' '; }
[ "$(before_keep)" -gt 0 ] && ok "off-site holds $(before_keep) WAL files from before the base backup ($KEEP)" || fail "no WAL from before the base backup was shipped"
# Make the base backup look three days old and the window one day: everything before it falls
# outside the window. The window needs no deploy.
svc_exec "$DB4" sh -c 'cd /var/lib/postgresql/wal-archive && for f in .shipped/*.backup* *.backup*; do [ -e "$f" ] && touch -d "3 days ago" "$f"; done; true'
CFG=$(api GET "/services/$DB4/config?environment=$ENV" | python3 -c 'import sys,json; c=json.load(sys.stdin); c.setdefault("backup",{})["pitrDays"]=1; print(json.dumps(c))')
api PUT "/services/$DB4/config?environment=$ENV" "$CFG" >/dev/null
for _ in $(seq 1 60); do [ "$(before_keep)" = 0 ] && break; sleep 5; done
[ "$(before_keep)" = 0 ] && ok "off-site WAL outside the window was deleted" || fail "$(before_keep) off-site WAL files outside the window remain"
grep -q "^$KEEP" < <(offsite_wal) && ok "the base backup the window starts from, and what follows, stay" || fail "the window's own WAL was deleted"

step "Turning point-in-time recovery off deletes the archive"
archived() { svc_exec "$DB4" sh -c 'find /var/lib/postgresql/wal-archive -type f | wc -l' 2>/dev/null || echo 0; }
for _ in $(seq 1 30); do [ "$(archived)" -gt 0 ] && break; sleep 2; done
[ "$(archived)" -gt 0 ] && ok "it archives" || fail "the new database archives nothing"
CFG=$(api GET "/services/$DB4/config?environment=$ENV" | python3 -c 'import sys,json; c=json.load(sys.stdin); c.setdefault("backup",{})["pitr"]=False; print(json.dumps(c))')
api PUT "/services/$DB4/config?environment=$ENV" "$CFG" >/dev/null
[ "$(api GET "/services/$DB4/changes?environment=$ENV" | json '"backup" in d["settings"]')" = "True" ] && ok "turning it off is a change to deploy" || fail "turning it off is not a pending change"
api POST "/services/$DB4/deployments?environment=$ENV" >/dev/null
sleep 3
wait_active "$DB4" "$ENV"
for _ in $(seq 1 30); do psql_in "$DB4" "select 1" >/dev/null 2>&1 && break; sleep 1; done
[ "$(psql_in "$DB4" 'show archive_mode')" = "off" ] && ok "archive_mode=off after the deploy" || fail "archive_mode is still on"
for _ in $(seq 1 40); do [ "$(archived)" = 0 ] && break; sleep 5; done
[ "$(archived)" = 0 ] && ok "the archive was deleted" || fail "the archive still has $(archived) files"
for _ in $(seq 1 24); do [ -z "$(offsite_wal)" ] && break; sleep 5; done
[ -z "$(offsite_wal)" ] && ok "its off-site WAL was deleted" || fail "off-site WAL remains: $(offsite_wal | wc -l | tr -d ' ') files"
[ "$(api GET "/services/$DB4/recovery?environment=$ENV" | json 'd["pitr"]')" = "False" ] && ok "recovery reports it off" || fail "recovery does not report it off"

api DELETE /settings/backup-target >/dev/null
printf '\n\033[1;32mDurability test passed.\033[0m\n'
