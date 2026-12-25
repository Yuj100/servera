#!/usr/bin/env bash
# Undo for dropped tables (ADR 0107), against the local dev stack, with real databases under steady
# writes. It counts what was found, missed and falsely called a loss, and prints the table.
#
#   1. what takes tables away is noticed, with its second: DROP SCHEMA CASCADE, DROP DATABASE, TRUNCATE,
#      a DELETE without WHERE, a reset by a migration tool, 500 tables at once, a DROP TABLE by an agent
#   2. what looks like it is not: a dbt run, tables built anew, partitions and dated tables that rotate,
#      a queue that runs empty, a reload in one transaction, renames, columns that go, VACUUM FULL
#   3. a deploy whose migration drops a table is a line, not an alarm; every alarm is told once
#   4. the tables open again in a copy, every row up to the last commit before they went, also when
#      Servera restarts in the middle
#   5. they come back into the live database with the same rows; what has rows there is left alone
#   6. what cannot be done is said before anything is started
#   7. what happened once does not hide the next time: tables that were brought back, that were called no
#      loss, a reset after a reset. Two losses in a minute have a copy each. The main database itself can go,
#      a drop by hand after a deploy is not the deploy's, and an agent that dies half way leaves nothing behind
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""
NAME="undo-tables-test"
MANY=${MANY_TABLES:-500}

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m  %s\n' "$*" "$(date +%H:%M:%S)"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
with_token() { curl -sS -o "$WORK/out" -w '%{http_code}' -X "$1" "$URL/api/v1$2" -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { if [ "$2" = "$3" ]; then ok "$1"; else fail "$1: got '$2', want '$3'"; fi; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
container() { docker ps --filter "label=dev.servera.service=$1" --format '{{.Names}}' | head -1; }

declare -A DB=() WRITER=() SUMS=()
sql() { # service [database] <<< statements
  docker exec -i "$(container "$1")" sh -c 'PGPASSWORD=$POSTGRES_PASSWORD exec psql -X -q -At -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "${1:-$POSTGRES_DB}"' sh "${2:-}"
}
status_of() { api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["status"] if d else "-"'; }
wait_active() { # a machine under load can fail a start: that is not what is tested here, so it gets a second one
  local st="" tries=2
  for _ in $(seq 1 400); do
    st=$(status_of "$1")
    case $st in
      active) return 0 ;;
      failed | crashed)
        tries=$((tries - 1))
        [ "$tries" -gt 0 ] || fail "deployment of $1 is $st: $(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0].get("statusDetail")')"
        api POST "/services/$1/deployments?environment=$ENV" >/dev/null
        ;;
    esac
    sleep 2
  done
  fail "deployment of $1 is $st"
}
config() { # service python-statement: changes d, the service's configuration
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV")
  api PUT "/services/$1/config?environment=$ENV" "$(printf '%s' "$cfg" | python3 -c "import sys,json; d=json.load(sys.stdin); $2; print(json.dumps(d))")" >/dev/null
}

# Every write goes through one session that stays open, some ten a second.
write_to() { # name table database
  local ct
  ct=$(container "${DB[$1]}")
  (while :; do echo "INSERT INTO $2 (body) VALUES (md5(random()::text));"; sleep 0.1; done |
    docker exec -i "$ct" sh -c 'PGPASSWORD=$POSTGRES_PASSWORD exec psql -X -q -U "$POSTGRES_USER" -d "${1:-$POSTGRES_DB}" >/dev/null 2>&1' sh "${3:-}") &
  WRITER[$1]=$!
}

cleanup() {
  local pid
  for pid in "${WRITER[@]}"; do kill "$pid" 2>/dev/null || true; done
  if [ -n "$P" ] && [ -z "${KEEP:-}" ]; then
    api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$P" >/dev/null 2>&1 || true
  fi
  [ -z "${TOKEN_ID:-}" ] || api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1 || true
  docker rm -f undo-test-hook >/dev/null 2>&1 || true
  rm -rf "${WORK:?}"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
NODE=$(api GET /nodes | json '[n["id"] for n in d if n["name"]=="local"][0]') # beside this script, which asks Docker
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
RES=$(api POST /tokens '{"name":"undo-test agent","asks":false}')
TOKEN=$(echo "$RES" | json 'd["token"]')
TOKEN_ID=$(echo "$RES" | json 'd["id"]')
# Somebody who is told: prints the message of each event it is sent.
docker rm -f undo-test-hook >/dev/null 2>&1 || true
docker run -d --name undo-test-hook --network servera-system python:3.13-alpine python -u -c '
import http.server, json
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        event = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        print(event["message"], flush=True)
        self.send_response(200); self.end_headers()
    def log_message(self, *a): pass
http.server.HTTPServer(("", 8080), H).serve_forever()' >/dev/null
api POST "/projects/$P/webhooks" '{"url":"http://undo-test-hook:8080/","events":["database.tables_gone"]}' >/dev/null

# ---- eight databases ------------------------------------------------------------------------------------

step "Eight databases, each with writes that never stop"
CASES="schema database truncate delete reset many agent calm"
for name in $CASES; do
  DB[$name]=$(api POST "/projects/$P/services" "{\"name\":\"$name\",\"template\":\"postgres\",\"nodeId\":\"$NODE\",\"deploy\":true}" | json 'd["id"]')
done
for name in $CASES; do wait_active "${DB[$name]}"; done
for name in $CASES; do
  for _ in $(seq 1 60); do sql "${DB[$name]}" <<<"SELECT 1" >/dev/null 2>&1 && break; sleep 1; done
done

# tools.sums says what is in a schema's tables, in the order of their names; two databases with the same
# rows say the same. It is in a schema of its own, which nothing here drops.
TOOLS="CREATE SCHEMA tools;
CREATE FUNCTION tools.sums(want text DEFAULT 'public', names text DEFAULT '.*') RETURNS SETOF text LANGUAGE plpgsql AS \$f\$
DECLARE t record; n bigint; h numeric; BEGIN
  FOR t IN SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = want AND c.relkind IN ('r', 'p') AND NOT c.relispartition AND c.relname ~ names ORDER BY 1 LOOP
    EXECUTE format('SELECT count(*), coalesce(sum(hashtextextended(x::text, 0)::numeric), 0) FROM %I.%I x', want, t.relname) INTO n, h;
    RETURN NEXT t.relname || ' ' || n || ' ' || h;
  END LOOP;
END \$f\$;"
# A shop: keys, an identity, a serial, an enum, views, a trigger, a partitioned table, rights.
SHOP="CREATE TYPE state AS ENUM ('new', 'paid', 'sent');
CREATE FUNCTION touch() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN NEW.changed = now(); RETURN NEW; END';
CREATE TABLE users (id serial PRIMARY KEY, email text UNIQUE NOT NULL, changed timestamptz);
CREATE TABLE orders (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, user_id int NOT NULL REFERENCES users (id), state state NOT NULL DEFAULT 'new', total numeric(10,2) CHECK (total >= 0), changed timestamptz);
CREATE INDEX orders_user ON orders (user_id) WHERE state <> 'sent';
CREATE TABLE \"Order Lines\" (order_id bigint REFERENCES orders (id) ON DELETE CASCADE, line int, body text, PRIMARY KEY (order_id, line));
CREATE TABLE visits (day date NOT NULL, body text) PARTITION BY RANGE (day);
CREATE TABLE visits_old PARTITION OF visits FOR VALUES FROM ('2020-01-01') TO ('2026-01-01');
CREATE TABLE visits_new PARTITION OF visits FOR VALUES FROM ('2026-01-01') TO ('2099-01-01');
CREATE TABLE notes (id serial PRIMARY KEY, body text, at timestamptz DEFAULT clock_timestamp());
CREATE TABLE never_used (id int PRIMARY KEY);
CREATE TRIGGER users_touch BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION touch();
CREATE VIEW open_orders AS SELECT o.*, u.email FROM orders o JOIN users u ON u.id = o.user_id WHERE o.state = 'new';
CREATE MATERIALIZED VIEW totals AS SELECT user_id, sum(total) AS total FROM orders GROUP BY 1;
INSERT INTO users (email) SELECT 'user' || i || '@example.com' FROM generate_series(1, 3000) i;
INSERT INTO orders (user_id, state, total) SELECT 1 + i % 3000, (ARRAY['new', 'paid', 'sent'])[1 + i % 3]::state, i % 977 FROM generate_series(1, 20000) i;
INSERT INTO \"Order Lines\" SELECT 1 + i % 20000, i / 20000, md5(i::text) FROM generate_series(0, 39999) i;
INSERT INTO visits SELECT date '2025-06-01' + i % 365, md5(i::text) FROM generate_series(1, 30000) i;
REFRESH MATERIALIZED VIEW totals;
CREATE ROLE reader; GRANT USAGE ON SCHEMA public TO reader; GRANT SELECT ON users, orders TO reader; CREATE PUBLICATION changes FOR TABLE users;"
for name in schema truncate delete reset agent; do sql "${DB[$name]}" <<<"$TOOLS $SHOP" >/dev/null; done
sql "${DB[database]}" <<<"$TOOLS CREATE TABLE kept (id serial PRIMARY KEY, body text);" >/dev/null
sql "${DB[database]}" <<<"CREATE DATABASE \"web shop\"" >/dev/null
sql "${DB[database]}" "web shop" <<<"$TOOLS $SHOP" >/dev/null
sql "${DB[many]}" <<<"$TOOLS CREATE TABLE notes (id serial PRIMARY KEY, body text);
DO \$d\$ BEGIN FOR i IN 1..$MANY LOOP
  EXECUTE format('CREATE TABLE t%s (id serial PRIMARY KEY, body text, before int REFERENCES t%s (id))', i, greatest(i - 1, 1));
  EXECUTE format('INSERT INTO t%s (body, before) SELECT md5(n::text), %s FROM generate_series(1, 20) n', i, CASE WHEN i = 1 THEN 'NULL::int' ELSE 'n' END);
END LOOP; END \$d\$;" >/dev/null
# The calm one: everything that takes tables away for a good reason.
sql "${DB[calm]}" <<<"CREATE TABLE notes (id serial PRIMARY KEY, body text);
CREATE TABLE customers AS SELECT i AS id, md5(i::text) AS body FROM generate_series(1, 5000) i;
CREATE TABLE legacy AS SELECT i AS id, 'x' AS note FROM generate_series(1, 500) i;
CREATE TABLE old_django AS TABLE legacy; CREATE TABLE old_rails AS TABLE legacy; CREATE TABLE old_drizzle AS TABLE legacy;
CREATE TABLE profiles AS SELECT i AS id, 'x' AS note, 'y' AS nick, 'z' AS bio FROM generate_series(1, 500) i;
CREATE SCHEMA dbt; CREATE TABLE dbt.revenue AS SELECT i AS day, i * 2 AS total FROM generate_series(1, 2000) i;
CREATE VIEW dbt.revenue_view AS SELECT * FROM dbt.revenue;
CREATE TABLE prices AS SELECT i AS id, 1 AS price FROM generate_series(1, 3000) i;
CREATE TABLE bloated AS SELECT i AS id FROM generate_series(1, 20000) i;
CREATE TABLE jobs (id serial PRIMARY KEY, body text); INSERT INTO jobs (body) SELECT 'job' FROM generate_series(1, 4000);
CREATE TABLE events (at int NOT NULL, body text) PARTITION BY LIST (at);
CREATE TABLE renamed_soon AS TABLE legacy; CREATE SCHEMA staging; CREATE TABLE staging.incoming AS TABLE customers;
DO \$d\$ BEGIN FOR i IN 1..9 LOOP
  EXECUTE format('CREATE TABLE events_%s PARTITION OF events FOR VALUES IN (%s)', i, i);
  EXECUTE format('INSERT INTO events SELECT %s, md5(n::text) FROM generate_series(1, 300) n', i);
  EXECUTE format('CREATE TABLE log_2026_0%s AS TABLE legacy', i);
END LOOP; END \$d\$;" >/dev/null
sql "${DB[calm]}" <<<"CREATE DATABASE scratch" >/dev/null
for name in schema truncate delete reset agent; do write_to "$name" notes; done
write_to database kept
write_to many notes
write_to calm notes
ok "a shop, a shop in a database of its own, $MANY tables, and one full of things that come and go"

step "Each has a backup to start from without anybody asking"
for name in $CASES; do
  for _ in $(seq 1 240); do
    st=$(psql_cp "SELECT status FROM backups WHERE service_id='${DB[$name]}' AND kind='base' ORDER BY created_at DESC LIMIT 1")
    [ "$st" = succeeded ] && break
    sleep 3
  done
  [ "$st" = succeeded ] || fail "$name has no base backup: ${st:-none}"
done
ok "the first base backup was taken by itself, for all eight"
seen_twice() { # every table is known from two rounds
  local n
  for _ in $(seq 1 120); do
    n=$(psql_cp "SELECT count(*) FROM table_census c WHERE environment_id='$ENV' AND NOT doubtful AND service_id IN ($(for i in "${DB[@]}"; do printf "'%s'," "$i"; done | sed 's/,$//'))
      AND NOT EXISTS (SELECT 1 FROM table_census o WHERE o.service_id = c.service_id AND o.doubtful)
      AND (SELECT bool_and(coalesce((t ->> 'w')::boolean, false)) FROM jsonb_array_elements(tables) d, jsonb_array_elements(d -> 'tables') t)")
    [ "$n" = 8 ] && return 0
    sleep 3
  done
  fail "only $n of 8 databases are known"
}
seen_twice
ok "their tables are known"

# ---- the disasters -------------------------------------------------------------------------------------------

step "Fourteen seconds in which everything goes"
# The sums are taken in the transaction that takes the tables, after it has locked them: exactly what the
# last commit before it left.
gone() { # name statement
  SUMS[$1]=$(sql "${DB[$1]}" <<<"BEGIN; DO \$l\$ DECLARE t text; BEGIN FOR t IN SELECT c.oid::regclass FROM pg_class c WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p') LOOP EXECUTE 'LOCK TABLE ' || t; END LOOP; END \$l\$;
SELECT tools.sums(); $2 COMMIT;" 2>/dev/null)
  [ -n "${SUMS[$1]}" ] || fail "$1: the statement failed"
}
gone schema 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;'
SUMS[database]=$(sql "${DB[database]}" "web shop" <<<"SELECT tools.sums()")
sql "${DB[database]}" <<<'DROP DATABASE "web shop" WITH (FORCE)'
gone truncate 'TRUNCATE users, visits CASCADE;'
gone delete 'DELETE FROM "Order Lines";'
# What `prisma migrate reset` sends: the schema goes, and its migrations make the tables again, empty.
gone reset "DROP SCHEMA IF EXISTS \"public\" CASCADE; CREATE SCHEMA \"public\"; $(echo "$SHOP" | sed '/^INSERT INTO/d; /^REFRESH/d; s/^CREATE ROLE reader; //; s/CREATE PUBLICATION changes FOR/ALTER PUBLICATION changes ADD/')"
gone many 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;'
code=$(with_token POST "/services/${DB[agent]}/database/query?environment=$ENV" '{"query":"DROP TABLE visits","write":true}')
expect "an agent drops a table through Servera" "$code" 200

step "Meanwhile, in the calm one, tables go for good reasons"
calm() {
  local i=$1
  sql "${DB[calm]}" >/dev/null 2>&1 <<SQL || echo "calm round $i failed" >>"$WORK/calm"
-- a dbt run: built beside, swapped by name, the old one dropped
CREATE TABLE dbt.revenue__dbt_tmp AS SELECT i AS day, i * $i AS total FROM generate_series(1, 2000) i;
BEGIN; ALTER TABLE dbt.revenue RENAME TO revenue__dbt_backup; ALTER TABLE dbt.revenue__dbt_tmp RENAME TO revenue; COMMIT;
DROP TABLE dbt.revenue__dbt_backup CASCADE; CREATE VIEW dbt.revenue_view AS SELECT * FROM dbt.revenue;
-- a table built anew under its name
BEGIN; DROP TABLE customers; CREATE TABLE customers AS SELECT i AS id, md5(i::text) AS body FROM generate_series(1, 5000) i; COMMIT;
-- a reload in one transaction, and one that is empty for a moment
BEGIN; TRUNCATE prices; INSERT INTO prices SELECT i, $i FROM generate_series(1, 3000) i; COMMIT;
-- partitions and dated tables that rotate
ALTER TABLE events DETACH PARTITION events_$i; DROP TABLE events_$i;
CREATE TABLE events_$((i + 9)) PARTITION OF events FOR VALUES IN ($((i + 9))); INSERT INTO events SELECT $((i + 9)), 'x' FROM generate_series(1, 300);
DROP TABLE log_2026_0$i; CREATE TABLE log_2026_$((i + 9)) AS TABLE legacy;
-- a staging table of one night, a temporary one, an unlogged one
CREATE TABLE staging_$i AS TABLE legacy; CREATE TEMP TABLE x AS TABLE legacy; DROP TABLE IF EXISTS cache; CREATE UNLOGGED TABLE cache AS TABLE legacy;
DROP TABLE IF EXISTS staging_$((i - 1));
VACUUM FULL bloated;
SQL
  # A queue that is worked off, a few at a time.
  for _ in 1 2 3 4 5 6 7 8; do sql "${DB[calm]}" <<<"DELETE FROM jobs WHERE id IN (SELECT id FROM jobs ORDER BY id LIMIT 250)"; sleep 2; done
}
( calm 1
  sql "${DB[calm]}" <<<"ALTER TABLE renamed_soon RENAME TO renamed; ALTER SCHEMA staging RENAME TO staged;"
  for i in 2 3 4 5 6; do sleep 25; calm "$i"; done
  sql "${DB[calm]}" scratch <<<"CREATE TABLE tried AS SELECT 1 AS id"; sql "${DB[calm]}" <<<"DROP DATABASE scratch" ) &
CALM=$!

step "What is noticed"
declare -A FOUND=() LOSS=()
WANT="schema database truncate delete reset many agent"
for _ in $(seq 1 100); do
  missing=""
  api GET "/projects/$P/losses?environment=$ENV" >"$WORK/losses"
  for name in $WANT; do
    FOUND[$name]=$(json "next(((l['title']+'|'+str(l['exact'])+'|'+l['happenedAt']+'|'+l['noticedAt']+'|'+l['id']+'|'+str(l['quiet'])) for l in d if l['serviceId']=='${DB[$name]}'), '')" <"$WORK/losses")
    [ -n "${FOUND[$name]}" ] || missing="$missing $name"
  done
  [ -z "$missing" ] && break
  sleep 3
done
for name in $WANT; do LOSS[$name]=$(echo "${FOUND[$name]}" | cut -d'|' -f5); done
for name in $WANT; do printf '  %-9s %s\n' "$name" "$(echo "${FOUND[$name]:-not seen}" | cut -d'|' -f1-4 | tr '|' '  ')"; done
detail() { json "next(l for l in d if l['id']=='${LOSS[$1]}')$2" <"$WORK/losses"; }
[ -z "$missing" ] || fail "not noticed:$missing"
expect "an agent's DROP says which token" "$(detail agent "['during'][0]['text']")" "The token undo-test agent ran a query that writes"
for _ in $(seq 1 15); do # it is worked out a moment after the last change
  listed=$(api GET /needs | json "len([r for r in d['rows'] if r['id'].startswith('tables:') and r['projectId']=='$P'])")
  [ "$listed" = 7 ] && break
  sleep 1
done
expect "the list of what needs somebody has them all" "$listed" 7

step "A deploy whose migration drops a column, and another that drops a table"
CLIENT=$(docker inspect -f '{{.Config.Image}}' "$(container "${DB[calm]}")")
APP=$(api POST "/projects/$P/services" "{\"name\":\"web\",\"source\":{\"type\":\"image\",\"image\":\"$CLIENT\"}}" | json 'd["id"]')
api PATCH "/services/$APP/variables?environment=$ENV" '{"set":{"DATABASE_URL":"${{calm.DATABASE_URL}}"}}' >/dev/null
deploy_with() { # migration
  config "$APP" "d['deploy']['startCommand']='exec sleep 100000'; d['deploy']['preDeployCommand']='''psql \"\$DATABASE_URL\" -v ON_ERROR_STOP=1 -c \"$1\"'''"
  api POST "/services/$APP/deployments?environment=$ENV" >/dev/null
  sleep 3
  wait_active "$APP"
}
quiet_tables() { api GET "/projects/$P/losses?service=${DB[calm]}" | json "sum(len(l['tables']) for l in d if l['quiet'])"; }
deploy_with 'ALTER TABLE profiles DROP COLUMN note CASCADE; DROP TABLE old_django CASCADE' # Django
wait_quiet() { for _ in $(seq 1 100); do [ "$(quiet_tables)" -ge "$1" ] && return 0; sleep 3; done; fail "only $(quiet_tables) of $1 tables that deploys dropped were recorded"; }
wait_quiet 1
deploy_with 'ALTER TABLE profiles DROP COLUMN nick; DROP TABLE old_rails' # Rails
deploy_with 'ALTER TABLE profiles DROP COLUMN bio; DROP TABLE old_drizzle CASCADE;' # Drizzle
wait_quiet 3
api GET "/projects/$P/losses?service=${DB[calm]}" >"$WORK/calm-losses"
expect "they are recorded with the deploy" "$(json "sorted({c['text'] for l in d for c in l['during'][:1]})" <"$WORK/calm-losses")" "['A deploy of web was running']"
expect "Django's, Rails's and Drizzle's tables, and nothing else" "$(json "sorted(t['name'] for l in d for t in l['tables'])" <"$WORK/calm-losses")" "['old_django', 'old_drizzle', 'old_rails']"

wait "$CALM"
[ ! -s "$WORK/calm" ] || fail "$(cat "$WORK/calm")"
sleep 150 # two more rounds
FALSE=$(api GET "/projects/$P/losses?service=${DB[calm]}" | json "len([l for l in d if not l['quiet']])")
if [ "$FALSE" != 0 ]; then api GET "/projects/$P/losses?service=${DB[calm]}" | json "[(l['title'], l['detail']) for l in d if not l['quiet']]"; fi
docker logs undo-test-hook 2>/dev/null >"$WORK/told"
expect "each alarm was told once, and nothing else" "$(wc -l <"$WORK/told" | tr -d ' '), $(sort -u "$WORK/told" | wc -l | tr -d ' ') different" "7, 7 different"
sed 's/^/  /' "$WORK/told"

# ---- the way back ------------------------------------------------------------------------------------------------

copy_of() { api GET "/losses/${LOSS[$1]}" | json "d['copy']['$2'] if d.get('copy') else ''"; }
step "All of them open again, and Servera restarts in the middle"
for name in schema database truncate delete reset many; do
  api POST "/losses/${LOSS[$name]}/reopen" >"$WORK/out" || fail "$name: $(cat "$WORK/out")"
  api POST "/losses/${LOSS[$name]}/reopen" >/dev/null # twice is once
done
sleep 5
docker restart servera-server >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && break; sleep 1; done
for name in schema database truncate delete reset many; do
  for _ in $(seq 1 300); do st=$(copy_of "$name" state 2>/dev/null || true); [ "$st" = preparing ] || [ -z "$st" ] || break; sleep 3; done
  [ "$st" = ready ] || fail "$name: the copy is $st: $(copy_of "$name" detail)"
done
expect "nobody has looked at them yet, so each is still on the list" "$(psql_cp "SELECT count(*) FROM data_losses WHERE environment_id='$ENV' AND copy_state='ready' AND state='open'")" 6
expect "one copy each, none left half made" "$(psql_cp "SELECT count(*) FROM services WHERE project_id='$P' AND deleted_at IS NULL AND restored_from IS NOT NULL")" 6
declare -A COPY=()
same() { # name what service [database]
  local got
  got=$(sql "$3" "${4:-}" <<<"SELECT tools.sums()")
  if [ "$got" = "${SUMS[$1]}" ]; then ok "$1: $2, $(echo "$got" | wc -l | tr -d ' ') tables, $(echo "$got" | awk '{n += $(NF - 1)} END {print n}') rows"; else
    diff <(echo "$got") <(echo "${SUMS[$1]}") | head -10; fail "$1: $2: the rows differ"; fi
}
for name in schema truncate delete reset many; do COPY[$name]=$(copy_of "$name" serviceId); same "$name" "every row is in the copy" "${COPY[$name]}"; done
COPY[database]=$(copy_of database serviceId); same database "every row is in the copy" "${COPY[database]}" "web shop"

step "And back into the live database"
bring_back() { # name
  local out st
  out=$(api POST "/losses/${LOSS[$1]}/bring-back") || fail "$1: $out"
  for _ in $(seq 1 200); do
    st=$(api GET "/losses/${LOSS[$1]}" | json "d['bringBack']['state']" 2>/dev/null || true)
    [ "$st" = running ] || [ -z "$st" ] || break
    sleep 2
  done
  echo "$st"
}
plan() { api GET "/losses/${LOSS[$1]}/bring-back" | json "$2"; }
expect "the plan creates what is gone" "$(plan schema "sorted({t['action'] for t in d['tables']})")" "['create']"
# The writer went on: in what was made again, notes has rows by now and is left alone.
expect "… fills what is there and empty" "$(plan reset "sorted((t['action'], t['name']) for t in d['tables'] if t['name'] != 'notes')")" "[('fill', 'Order Lines'), ('fill', 'orders'), ('fill', 'users'), ('fill', 'visits')]"
SUMS[reset]=$(echo "${SUMS[reset]}" | grep -v '^notes ')
sql "${DB[schema]}" <<<"CREATE TABLE unrelated (id int); INSERT INTO unrelated VALUES (1)"
for name in schema database truncate delete reset; do expect "$name: brought back" "$(bring_back "$name")" "done"; done
# The one with many tables, cut off by a restart of Servera: whole or not at all, and then again.
api POST "/losses/${LOSS[many]}/bring-back" >/dev/null
sleep 0.5 # it takes about three seconds
docker kill servera-server >/dev/null
expect "it is cut off half way" "$(psql_cp "SELECT back_state FROM data_losses WHERE id='${LOSS[many]}'")" running
docker start servera-server >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && break; sleep 1; done
for _ in $(seq 1 100); do st=$(api GET "/losses/${LOSS[many]}" | json "d['bringBack']['state']" 2>/dev/null || true); [ "$st" = running ] || [ -z "$st" ] || break; sleep 3; done
printf '  after the restart it is %s: %s\n' "$st" "$(api GET "/losses/${LOSS[many]}" | json "d['bringBack'].get('detail', '')")"
[ "$st" = "done" ] || expect "many: brought back at the second try" "$(bring_back many)" "done"
for name in schema truncate delete; do SUMS[$name]=$(echo "${SUMS[$name]}" | grep -v '^notes '); done
back() { # name [database]
  local got
  got=$(sql "${DB[$1]}" "${2:-}" <<<"SELECT tools.sums('public', '^(?!notes\$|unrelated\$)')")
  if [ "$got" = "$(echo "${SUMS[$1]}" | grep -v '^notes ')" ]; then ok "$1: the same rows are in the live database"; else diff <(echo "$got") <(echo "${SUMS[$1]}") | head; fail "$1: the rows differ"; fi
}
for name in schema truncate delete reset many; do back "$name"; done
back database "web shop"
expect "what had nothing to do with it was not touched" "$(sql "${DB[schema]}" <<<"SELECT count(*) FROM unrelated")" 1
sql "${DB[schema]}" <<<"INSERT INTO users (email) VALUES ('new@example.com'); INSERT INTO orders (user_id, total) VALUES (1, 1); UPDATE users SET email = 'x' WHERE id = 1;" || fail "the tables that came back do not work"
expect "keys, views, triggers, rights and the place in a publication came back" "$(sql "${DB[schema]}" <<<"SELECT (SELECT count(*) FROM pg_constraint WHERE contype = 'f' AND conparentid = 0 AND convalidated), (SELECT count(*) > 0 FROM open_orders), (SELECT count(*) FROM totals), (SELECT changed IS NOT NULL FROM users WHERE id = 1), has_table_privilege('reader', 'users', 'select'), has_schema_privilege('reader', 'public', 'usage'), (SELECT string_agg(tablename, ' ') FROM pg_publication_tables)")" "2|t|3000|t|t|t|users"
listed() { api GET /needs | json "[r['title'] for r in d['rows'] if r['id'].startswith('tables:') and r['projectId']=='$P']"; }
wait_listed() { for _ in $(seq 1 20); do [ "$(listed)" = "$1" ] && return 0; sleep 1; done; } # it is worked out a moment after a change
wait_listed "['The table visits disappeared from agent']"
expect "the list has only the one nobody has dealt with" "$(listed)" "['The table visits disappeared from agent']"
expect "an API token cannot say that it was meant" "$(with_token POST "/losses/${LOSS[agent]}/dismiss")" 403
api POST "/losses/${LOSS[agent]}/dismiss" >/dev/null
wait_listed "[]"
expect "… until somebody says that it was meant" "$(listed)" "[]"

step "Before anything is started"
psql_cp "UPDATE data_losses SET cluster_bytes = 9000000000000000 WHERE id='${LOSS[agent]}'" >/dev/null
out=$(api POST "/losses/${LOSS[agent]}/reopen" 2>/dev/null || true)
case $out in *"needs about"*"on the disk of"*) ok "too little room is said: $(echo "$out" | json 'd["error"]')" ;; *) fail "too little room: $out" ;; esac
code=$(with_token POST "/losses/${LOSS[schema]}/bring-back")
case $code in 409) ok "a second time there is nothing to do: $(json 'd["error"]' <"$WORK/out")" ;; *) fail "a second time: $code $(cat "$WORK/out")" ;; esac

# ---- once more ---------------------------------------------------------------------------------------------------

step "The next time"
for name in schema database truncate delete reset many; do api DELETE "/services/${COPY[$name]}" "{\"confirmName\":\"$(copy_of "$name" name)\",\"skipFinalBackup\":true}" >/dev/null; done
sql "${DB[agent]}" <<<"CREATE TABLE visits AS SELECT date '2025-06-01' + i % 365 AS day, md5(i::text) AS body FROM generate_series(1, 30000) i;" >/dev/null
MAIN=$(sql "${DB[delete]}" <<<"SELECT current_database()")
for name in delete truncate; do # their writers stop first: no transaction can count and drop a database
  sql "${DB[$name]}" <<<"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND application_name = 'psql' AND pid <> pg_backend_pid()" >/dev/null
  SUMS[$name]=$(sql "${DB[$name]}" <<<"SELECT tools.sums()")
done
seen_twice

# After a deploy, by hand: not its doing.
deploy_with 'SELECT 1'
sleep 5
sql "${DB[calm]}" <<<"DROP TABLE legacy"
# The main database itself, and once more with another of its name in its place, as `rails db:reset` does it.
sql "${DB[delete]}" postgres <<<"DROP DATABASE \"$MAIN\" WITH (FORCE)"
sql "${DB[truncate]}" postgres <<<"DROP DATABASE \"$MAIN\" WITH (FORCE)"
sql "${DB[truncate]}" postgres <<<"CREATE DATABASE \"$MAIN\""
sql "${DB[truncate]}" <<<"CREATE TABLE users (id serial PRIMARY KEY, email text); INSERT INTO users (email) VALUES ('admin@example.com');" >/dev/null
# A reset again, this time with seeds: a tenth to a third of the rows.
gone reset "DROP SCHEMA IF EXISTS \"public\" CASCADE; CREATE SCHEMA \"public\"; $(echo "$SHOP" | sed '/^REFRESH/d; s/^CREATE ROLE reader; //; s/CREATE PUBLICATION changes FOR/ALTER PUBLICATION changes ADD/; s/1, 3000) i/1, 600) i/; s/1 + i % 3000/1 + i % 600/; s/1, 20000) i/1, 4000) i/; s/1 + i % 20000, i \/ 20000/1 + i % 4000, i \/ 4000/; s/0, 39999) i/0, 7999) i/; s/1, 30000) i/1, 9000) i/')"
gone many 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;'
gone agent 'DROP TABLE visits;'
# Two in one minute, with work between them.
gone schema 'DROP TABLE "Order Lines";'
FIRST=${SUMS[schema]}
for _ in $(seq 1 15); do sql "${DB[schema]}" <<<"INSERT INTO visits VALUES ('2026-12-22', 'between')"; sleep 1; done
gone schema 'DROP TABLE visits;'
SECOND=${SUMS[schema]}

AGAIN="delete truncate reset many agent calm schema"
for _ in $(seq 1 100); do
  api GET "/projects/$P/losses?environment=$ENV" >"$WORK/again"
  missing=""
  for name in $AGAIN; do
    n=$(json "len([l for l in d if l['serviceId']=='${DB[$name]}' and l['state']=='open' and not l['quiet']])" <"$WORK/again")
    [ "$n" = "$([ "$name" = schema ] && echo 2 || echo 1)" ] || missing="$missing $name:$n"
  done
  [ -z "$missing" ] && break
  sleep 3
done
json "'\n'.join('  ' + l['title'] + '  ' + str(l['exact']) + '  ' + l['happenedAt'] + '  ' + l['detail'] for l in d if l['state']=='open' and not l['quiet'])" <"$WORK/again"
[ -z "$missing" ] || fail "not noticed the second time:$missing"
ok "all eight are noticed, each on its own"
expect "with their second" "$(json "len([l for l in d if l['state']=='open' and not l['quiet'] and l['exact']])" <"$WORK/again")" 8
newest() { json "[l['id'] for l in d if l['serviceId']=='${DB[$1]}' and l['state']=='open' and not l['quiet']][$2]" <"$WORK/again"; }
for name in delete truncate reset many agent calm; do LOSS[$name]=$(newest "$name" 0); done
LOSS[second]=$(newest schema 0) LOSS[first]=$(newest schema 1)
expect "a drop after a deploy is not said to be the deploy's" "$(json "next(l['during'][0]['text'] for l in d if l['id']=='${LOSS[calm]}')" <"$WORK/again")" "A deploy of web had just finished"

SUMS[first]=$FIRST SUMS[second]=$SECOND
open_again() { # name: opens it and waits
  local st=""
  api POST "/losses/${LOSS[$1]}/reopen" >"$WORK/out" || fail "$1: $(cat "$WORK/out")"
  for _ in $(seq 1 300); do st=$(copy_of "$1" state 2>/dev/null || true); [ "$st" = preparing ] || [ -z "$st" ] || break; sleep 3; done
  [ "$st" = ready ] || fail "$1: the copy is $st: $(copy_of "$1" detail)"
  COPY[$1]=$(copy_of "$1" serviceId)
}
for name in first second; do open_again "$name"; same "$name" "every row up to its own moment" "${COPY[$name]}"; done
for name in delete truncate reset many; do open_again "$name"; same "$name" "every row is in the copy" "${COPY[$name]}"; done
expect "the main database is brought back whole" "$(bring_back delete)" "done"
got=$(sql "${DB[delete]}" <<<"SELECT tools.sums()")
[ "$got" = "${SUMS[delete]}" ] || fail "the main database has other rows"
ok "with the same rows"

step "The agent dies while tables are brought back"
api POST "/losses/${LOSS[many]}/bring-back" >/dev/null
for _ in $(seq 1 100); do [ -n "$(docker ps -q --filter name=srv-bring-back-)" ] && break; sleep 0.1; done
docker kill servera-agent >/dev/null
sleep 2
expect "nothing is said while nobody knows" "$(api GET "/losses/${LOSS[many]}" | json "d['bringBack']['state']")" running
docker start servera-agent >/dev/null
for _ in $(seq 1 100); do st=$(api GET "/losses/${LOSS[many]}" | json "d['bringBack']['state']"); [ "$st" = running ] || break; sleep 3; done
printf '  then it is %s: %s\n' "$st" "$(api GET "/losses/${LOSS[many]}" | json "d['bringBack'].get('detail', '')")"
expect "what is said is so" "$(sql "${DB[many]}" <<<"SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname ~ '^t[0-9]+\$'")" "$([ "$st" = "done" ] && echo "$MANY" || echo 0)"
expect "its container is gone, and the passwords in it" "$(docker ps -aq --filter name=srv-bring-back- | wc -l | tr -d ' ')" 0
[ "$st" = "done" ] || expect "many: brought back at the second try" "$(bring_back many)" "done"
back many

step "The table"
{
  echo "case|what happened|found|exact time|noticed after"
  for name in $WANT; do
    IFS='|' read -r title exact at noticed _ _ <<<"${FOUND[$name]}"
    echo "$name|$title|yes|$exact|$(python3 -c "from datetime import datetime as D; import sys; a,b=[D.fromisoformat(x.replace('Z','+00:00')[:26].rstrip('+')+'+00:00' if len(x)>26 else x.replace('Z','+00:00')) for x in sys.argv[1:]]; print(int((b-a).total_seconds()), 's')" "$at" "$noticed")"
  done
} | column -t -s'|'
echo
echo "found 7 of 7, and 8 of 8 the second time, missed 0, false alarms $FALSE; $(quiet_tables) tables that three deploys dropped are a line in the activity"
[ "$FALSE" = 0 ] || fail "false alarms"
ok "undo for dropped tables"
