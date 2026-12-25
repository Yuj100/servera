#!/usr/bin/env bash
# Undo for lost tables on MySQL and MariaDB (ADR 0126) end to end against the local dev stack, with a
# writer that never stops. What the Go tests (…OnMySQL) cannot have is a real agent that copies the log
# and replays it up to a position:
#
#   1. a DROP TABLE and, some seconds later, a DELETE without WHERE are noticed, each with its second
#   2. each opens again in a copy of its own that has every row committed before it, also those of the
#      same second, and none committed after it; the second replay passes over the first loss
#   3. both come back into the live database with the same rows, and what was written since stays
#
# Usage: scripts/undo-tables-mysql-test.sh [mysql[:VERSION]|mariadb[:VERSION]]...   (the newest of both by
# default). Each takes a database and two copies at once: about 1.5 GB of memory for a MySQL.
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WANT=("$@")
[ $# -gt 0 ] || WANT=(mysql mariadb)
WORK=$(mktemp -d)
JAR=$WORK/cookies
NAME="undo-tables-mysql-test"
P=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m  %s\n' "$*" "$(date +%H:%M:%S)"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { if [ "$2" = "$3" ]; then ok "$1"; else fail "$1: got '$2', want '$3'"; fi; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
container() { docker ps --filter "label=dev.servera.service=$1" --format '{{.Names}}' | head -1; }
sql() { # service <<< statements
  docker exec -i "$(container "$1")" sh -c 'MYSQL_PWD=$MYSQL_ROOT_PASSWORD exec "$(command -v mysql || command -v mariadb)" -h 127.0.0.1 -u root -N -B "$MYSQL_DATABASE"'
}

declare -A DB=() WRITER=() LOSS=() SUMS=()
cleanup() {
  local pid
  for pid in "${WRITER[@]}"; do kill "$pid" 2>/dev/null || true; done
  if [ -n "$P" ] && [ -z "${KEEP:-}" ]; then
    api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$P" >/dev/null 2>&1 || true
  fi
  rm -rf "${WORK:?}"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
NODE=$(api GET /nodes | json '[n["id"] for n in d if n["name"]=="local"][0]') # beside this script, which asks Docker
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')

step "${WANT[*]}: a shop with a backup, and writes that never stop"
for v in "${WANT[@]}"; do
  version=${v#"${v%%:*}"}
  DB[$v]=$(api POST "/projects/$P/services" "{\"name\":\"${v//[:.]/-}\",\"template\":\"${v%%:*}\",\"version\":\"${version#:}\",\"nodeId\":\"$NODE\",\"deploy\":true}" | json 'd["id"]')
done
for v in "${WANT[@]}"; do
  for _ in $(seq 1 150); do sql "${DB[$v]}" <<<"SELECT 1" >/dev/null 2>&1 && break; sleep 2; done
  sql "${DB[$v]}" <<<"CREATE TABLE users (id int PRIMARY KEY AUTO_INCREMENT, email varchar(80) NOT NULL UNIQUE);
CREATE TABLE orders (id int PRIMARY KEY AUTO_INCREMENT, user_id int NOT NULL, total decimal(10,2), FOREIGN KEY (user_id) REFERENCES users (id));
CREATE TABLE visits (id int PRIMARY KEY AUTO_INCREMENT, body varchar(40));
CREATE TABLE notes (id int PRIMARY KEY AUTO_INCREMENT, body varchar(40));
INSERT INTO users (email) WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 900) SELECT concat('user', i, '@example.com') FROM n;
INSERT INTO orders (user_id, total) SELECT a.id, b.id FROM users a JOIN users b ON b.id <= 10;
INSERT INTO visits (body) SELECT concat('page ', id) FROM orders;"
  api POST "/services/${DB[$v]}/backups?environment=$ENV&wait=true" >"$WORK/backup"
  expect "$v: $(sql "${DB[$v]}" <<<"SELECT version()") has a backup" "$(json 'd["status"]' <"$WORK/backup")" succeeded
  # Rows that are only in the log, in more than one of its files.
  sql "${DB[$v]}" <<<"UPDATE users SET email = concat('new', id, '@example.com') WHERE id <= 50; FLUSH BINARY LOGS;"
  (while :; do echo "INSERT INTO notes (body) VALUES (uuid());"; sleep 0.05; done | sql "${DB[$v]}" >/dev/null 2>&1) &
  WRITER[$v]=$!
done
for _ in $(seq 1 120); do # two rounds have seen every table
  n=$(psql_cp "SELECT count(*) FROM table_census c WHERE environment_id='$ENV' AND NOT doubtful AND NOT EXISTS (SELECT 1 FROM table_census o WHERE o.service_id = c.service_id AND o.doubtful)
    AND (SELECT count(*) = 4 AND bool_and(coalesce((t ->> 'w')::boolean, false)) FROM jsonb_array_elements(tables) d, jsonb_array_elements(d -> 'tables') t)")
  [ "$n" = ${#WANT[@]} ] && break
  sleep 3
done
expect "their tables are known" "$n" ${#WANT[@]}

step "Tables go, twice"
# The sums are taken while nobody else can write. The rows right before and right after are of the same
# second as the statement: only a replay up to its position can tell them apart.
gone() { # version loss tables statement
  SUMS[$1 $2]=$(sql "${DB[$1]}" <<<"LOCK TABLES ${3//,/ WRITE,} WRITE; INSERT INTO notes (body) VALUES ('right before $2'); CHECKSUM TABLE $3; $4; INSERT INTO notes (body) VALUES ('right after $2'); UNLOCK TABLES;")
}
for v in "${WANT[@]}"; do gone "$v" drop "users, orders, notes" "DROP TABLE orders, users"; done
sleep 15
for v in "${WANT[@]}"; do gone "$v" delete "visits, notes" "DELETE FROM visits"; done
for _ in $(seq 1 100); do
  api GET "/projects/$P/losses?environment=$ENV" >"$WORK/losses"
  [ "$(json 'len(d)' <"$WORK/losses")" -ge $((2 * ${#WANT[@]})) ] && break
  sleep 3
done
json "'\n'.join('  ' + l['title'] + '  ' + l['happenedAt'] + '  noticed ' + l['noticedAt'] for l in d)" <"$WORK/losses"
of() { json "[l['id'] for l in d if l['serviceId'] == '${DB[$1]}' and l['exact'] and sorted(t['name'] for t in l['tables']) == $2]" <"$WORK/losses" | tr -d "[]' "; }
for v in "${WANT[@]}"; do
  LOSS[$v drop]=$(of "$v" "['orders', 'users']") LOSS[$v delete]=$(of "$v" "['visits']")
  [ -n "${LOSS[$v drop]}" ] && [ -n "${LOSS[$v delete]}" ] || fail "$v: not noticed as two losses with their second"
done
expect "each is noticed on its own, with its second, and nothing else" "$(json 'len(d)' <"$WORK/losses")" $((2 * ${#WANT[@]}))

step "They open again, each as it was right before"
copy_of() { api GET "/losses/${LOSS[$1]}" | json "(d.get('copy') or {}).get('$2', '')"; }
for which in drop delete; do # a database has one restore at a time
  tables="users, orders, notes"
  [ $which = drop ] || tables="visits, notes"
  for v in "${WANT[@]}"; do api POST "/losses/${LOSS[$v $which]}/reopen" >"$WORK/out" || fail "$v $which: $(cat "$WORK/out")"; done
  for v in "${WANT[@]}"; do
    for _ in $(seq 1 200); do st=$(copy_of "$v $which" state); [ "$st" = preparing ] || [ -z "$st" ] || break; sleep 3; done
    [ "$st" = ready ] || fail "$v $which: the copy is $st: $(copy_of "$v $which" detail)"
    copy=$(copy_of "$v $which" serviceId)
    expect "$v $which: every row up to the statement, and none after it" "$(sql "$copy" <<<"CHECKSUM TABLE $tables")" "${SUMS[$v $which]}"
    expect "  the last one is the one right before it" "$(sql "$copy" <<<"SELECT body FROM notes ORDER BY id DESC LIMIT 1")" "right before $which"
  done
done

step "And back into the live database"
for v in "${WANT[@]}"; do
  for l in "$v drop" "$v delete"; do
    api POST "/losses/${LOSS[$l]}/bring-back" >"$WORK/out" || fail "$l: $(cat "$WORK/out")"
    for _ in $(seq 1 100); do st=$(api GET "/losses/${LOSS[$l]}" | json "d['bringBack']['state']"); [ "$st" = running ] || break; sleep 2; done
    [ "$st" = "done" ] || fail "$l: $st: $(api GET "/losses/${LOSS[$l]}" | json "d['bringBack'].get('detail')")"
  done
  expect "$v: the same rows are in the live database" "$(sql "${DB[$v]}" <<<"CHECKSUM TABLE users, orders, visits")" \
    "$(printf '%s\n%s' "${SUMS[$v drop]}" "${SUMS[$v delete]}" | grep -v 'notes')"
  expect "  what was written since is there, and the key holds" "$(sql "${DB[$v]}" <<<"SELECT count(*) FROM notes WHERE body LIKE 'right %'; SELECT count(*) FROM information_schema.referential_constraints WHERE constraint_schema = database()" | tr '\n' ' ')" "4 1 "
done

printf '\n\033[1;32mUndo for lost tables on %s passed.\033[0m\n' "${WANT[*]}"
