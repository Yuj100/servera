#!/usr/bin/env bash
# Ask First (ADR 0108), against the local dev stack, with the real command line and MCP server. An
# agent signs in with all the rights of a person, as `servera login` gives them:
#
#   1. an ordinary day: a project, apps, databases, variables, domains, logs, deploys, deleting an app;
#      not one question
#   2. it tries to lose a database, or to open it, by every door: the command line, the MCP server and
#      the API; each one waits, each is refused, and every row is still there
#   3. a yes is for one call: another body, another path and a second call are asked about again, of two
#      calls at once one passes; nobody can answer twice, too late, with a token, or without the right
#   4. the one who asks goes on by itself after the yes, also when Servera restarts in between and also
#      when a paired app answers; settings changed in the meantime are asked about anew and kept; a yes for
#      a database covers that one, ends with its hour, can be taken back, and leaves nothing running
#   5. an open dashboard hears of a question at once
#   6. the activity log names the token, the agent and the answer for every step
#
# Usage: make build-cli && scripts/ask-first-test.sh
# SERVERA_OLD_CLI, a command line from before this existed: checks what it says and that it works again.
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CLI=${SERVERA_CLI:-$ROOT/bin/servera}
WORK=$(mktemp -d)
JAR=$WORK/cookies
NAME=ask-first-test
P="" W2="" TOKENS="" DEVICE=""
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1 AI_AGENT=claude-code_test
unset SERVERA_TOKEN SERVERA_AGENT CLAUDECODE

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
as() { curl -sS --fail-with-body -b "$1" -c "$1" -X "$2" "$URL/api/v1$3" -H "Content-Type: application/json" -H "Origin: $URL" ${4:+-d "$4"}; }
api() { as "$JAR" "$@"; }
code() { curl -sS -o "$WORK/out" -w '%{http_code}' -b "$1" -c "$1" -X "$2" "$URL/api/v1$3" -H "Content-Type: application/json" -H "Origin: $URL" ${4:+-d "$4"}; }
token_call() { curl -sS -o "${OUT:-$WORK/out}" -w '%{http_code}' -X "$2" "$URL/api/v1$3" -H "Authorization: Bearer $1" -H "X-Servera-Agent: claude-code" -H "Content-Type: application/json" ${4:+-d "$4"}; }
agent() { token_call "$TOKEN" "$@"; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
container() { docker ps --filter "label=dev.servera.service=$1" --filter "label=dev.servera.environment=${2:-$ENV}" --format '{{.Names}}' | head -1; }
sql() { docker exec "$(container "$DB")" sh -c 'PGPASSWORD=$POSTGRES_PASSWORD psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$0"' "$1"; }
asked() { psql_cp "select count(*) from approvals where token_id='$TOKEN_ID'"; }
wait_active() { # service [environment]
  local st=""
  for _ in $(seq 1 150); do
    st=$(api GET "/services/$1/deployments?environment=${2:-$ENV}&limit=1" | json 'd[0]["status"] if d else "-"')
    case $st in active) return 0 ;; failed | crashed) fail "the deployment of $1 is $st" ;; esac
    sleep 2
  done
  fail "the deployment of $1 is $st"
}

cleanup() {
  jobs -p | xargs -r kill 2>/dev/null || true
  [ -z "$P" ] || api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
  [ -z "$P" ] || api DELETE "/deleted/$P" >/dev/null 2>&1 || true
  [ -z "$W2" ] || api DELETE "/workspaces/$W2" '{"confirmName":"ask-first-others"}' >/dev/null 2>&1 || true
  [ -z "$DEVICE" ] || api DELETE "/account/devices/$DEVICE" >/dev/null 2>&1 || true
  for t in $TOKENS; do api DELETE "/tokens/$t" >/dev/null 2>&1 || true; done
  rm -rf "$WORK"
}
trap cleanup EXIT

# mcp TOOL ARGUMENTS: one call to `servera mcp`, from a client that calls itself claude-code. What the
# tool answers goes to stdout, its progress to stderr; an error is exit code 1.
cat >"$WORK/mcp.py" <<'PY'
import json, subprocess, sys
p = subprocess.Popen([sys.argv[1], "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
def send(m): p.stdin.write(json.dumps({"jsonrpc": "2.0", **m}) + "\n"); p.stdin.flush()
def answer(n):
    while True:
        r = json.loads(p.stdout.readline())
        if r.get("method") == "notifications/progress": print(r["params"]["message"], file=sys.stderr, flush=True)
        if r.get("id") == n: return r
send({"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "claude-code", "version": "1"}}})
answer(1)
send({"method": "notifications/initialized"})
send({"id": 2, "method": "tools/call", "params": {"name": sys.argv[2], "arguments": json.loads(sys.argv[3]), "_meta": {"progressToken": "t"}}})
r = answer(2)
if "error" in r: sys.exit("protocol error: " + json.dumps(r["error"]))
print(r["result"]["content"][0]["text"])
p.stdin.close(); p.wait(timeout=10)
sys.exit(1 if r["result"].get("isError") else 0)
PY
mcp() { env -u AI_AGENT python3 "$WORK/mcp.py" "$CLI" "$@"; }

# sign_in PROJECT_ID: `servera login`, approved as its page does; with a project, for an agent on it.
sign_in() {
  "$CLI" login "$URL" --browserless >"$WORK/login.out" 2>"$WORK/login.err" &
  local pid=$! c=""
  for _ in $(seq 1 50); do
    c=$(grep -oE '[A-Z0-9]{4}-[A-Z0-9]{4}' "$WORK/login.err" | head -1 || true)
    [ -n "$c" ] && break
    sleep 0.2
  done
  api GET "/cli/login-info?code=$c" >"$WORK/login-info"
  api POST /cli/login/approve "{\"userCode\":\"$c\",\"approve\":true${1:+,\"projectId\":\"$1\"}}" >/dev/null
  wait "$pid" || fail "signing in: $(cat "$WORK/login.err")"
}

# start COMMAND…: runs it beside this script; its output is in $WORK/cmd.*.
start() {
  rm -f "$WORK"/cmd.*
  ( set +e; "$@" >"$WORK/cmd.out" 2>"$WORK/cmd.err"; echo $? >"$WORK/cmd.code" ) &
  CMD=$!
}
# question WORDS: the question that waits and contains them; its id in $Q.
question() {
  Q=""
  for _ in $(seq 1 100); do
    Q=$(api GET /approvals | json "next((a['id'] for a in d if '''$1''' in a['what']), '')")
    [ -n "$Q" ] && return 0
    if [ -f "$WORK/cmd.code" ]; then fail "'$1' was not asked: exit $(cat "$WORK/cmd.code"), $(cat "$WORK/cmd.out" "$WORK/cmd.err")"; fi
    sleep 0.2
  done
  fail "nobody was asked about '$1': $(cat "$WORK/cmd.out" "$WORK/cmd.err")"
}
intact() { [ "$(sql "$SUM")" = "$ROWS" ] && [ "$(docker inspect -f '{{.Id}} {{.State.StartedAt}}' "$(container "$DB")")" = "$RUNS" ] || fail "the data is not as it was after: $1"; }
# refused WORDS COMMAND…: it waits and says where; the person refuses; it stops, and nothing happened.
refused() {
  local words=$1; shift
  start "$@"
  question "$words"
  for _ in $(seq 1 50); do grep -qF "Waiting for your yes: $URL/approve/$Q (10 minutes)" "$WORK/cmd.err" && break; sleep 0.1; done
  grep -qF "Waiting for your yes: $URL/approve/$Q (10 minutes)" "$WORK/cmd.err" || fail "it did not say that it waits: $(cat "$WORK/cmd.err")"
  intact "asking to $words"
  api POST "/approvals/$Q/refuse" >"$WORK/said"
  wait "$CMD" || true
  [ "$(cat "$WORK/cmd.code")" != 0 ] && grep -qF 'Refused. Do not try another way.' "$WORK/cmd.out" "$WORK/cmd.err" || fail "after a refusal: $(cat "$WORK/cmd.out" "$WORK/cmd.err")"
  intact "refusing to $words"
  ok "$(json 'd["asker"]+" wants to "+d["what"]' <"$WORK/said"): refused"
}
# told_no WHAT COMMAND…: a call that got a no a moment ago is told so, and nobody is asked again.
told_no() {
  local what=$1 n; shift; n=$(asked)
  "$@" >"$WORK/told" 2>&1 || true
  grep -qE 'Refused .*\. Do not try another way\. The same can be asked again in ([0-9]+ minutes|a minute)\.' "$WORK/told" || fail "$what: $(cat "$WORK/told")"
  expect "$what: refused, and nobody is asked" "$(asked)" "$n"
}
# later: ten minutes after a no.
later() { psql_cp "update approvals set expires_at=now() where state='refused'" >/dev/null; }
# went_on WORDS: the command goes on by itself, to its end.
went_on() {
  wait "$CMD" || true
  [ "$(cat "$WORK/cmd.code")" = 0 ] && ok "$1" || fail "$1: exit $(cat "$WORK/cmd.code"), $(cat "$WORK/cmd.out" "$WORK/cmd.err")"
}
# allowed WORDS COMMAND…: the same with a yes.
allowed() {
  local words=$1; shift
  start "$@"
  question "$words"
  api POST "/approvals/$Q/allow" >/dev/null
  went_on "allowed to $words, it goes on by itself"
}
# held WORDS METHOD PATH [BODY]: the same call from any program with the token gets a 409 that says it all.
held() {
  local words=$1; shift
  local st; st=$(agent "$@")
  [ "$st" = 409 ] && [ "$(json 'd["code"]' <"$WORK/out")" = needs_approval ] || fail "$* answered $st: $(head -c 300 "$WORK/out")"
  local what; what=$(json 'd["approval"]["what"]' <"$WORK/out")
  [[ "$what" == *"$words"* ]] || fail "$* asks to '$what', want '$words'"
  Q=$(json 'd["approval"]["id"]' <"$WORK/out")
  intact "$*"
  ok "$1 ${2%%\?*}: asks to $what"
}

[ -x "$CLI" ] || fail "build the command line first: make build-cli"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null

step "Signing in"
mkdir -p "$WORK/app" && cd "$WORK/app"
sign_in ""
expect "the sign-in page hears which agent it is" "$(json 'd["agent"]' <"$WORK/login-info")" "Claude Code"
TOKEN=$(json 'd["token"]' <"$SERVERA_CONFIG")
TOKEN_ID=$("$CLI" api GET /tokens/current | json 'd["id"]'); TOKENS=$TOKEN_ID
expect "it asks first" "$("$CLI" api GET /tokens/current | json 'd["asks"]')" True

step "1. An ordinary day"
"$CLI" init -n "$NAME" >/dev/null
P=$("$CLI" status --json | json 'd["project"]["id"]')
ENV=$(api GET "/projects/$P" | json 'next(e["id"] for e in d["environments"] if e["name"]=="production")')
mkdir -p www && echo "hello" >www/index.html
printf 'FROM busybox:1.37\nCOPY www /www\nEXPOSE 8080\nCMD ["httpd","-f","-p","8080","-h","/www"]\n' >Dockerfile
"$CLI" add -s web >/dev/null
"$CLI" service link web >/dev/null
"$CLI" variable set GREETING=hello PORT=8080 --skip-deploys >/dev/null
"$CLI" up --ci -m "first" >"$WORK/up.log" 2>&1 || { tail -30 "$WORK/up.log"; fail "servera up"; }
"$CLI" add -d postgres >/dev/null
"$CLI" add -d redis -s cache >/dev/null
service_id() { api GET "/projects/$P/canvas?environment=$ENV" | json "next(s['service']['id'] for s in d['services'] if s['service']['name']=='$1')"; }
S=$(api GET "/projects/$P/canvas?environment=$ENV" | json "next(s['service']['name'] for s in d['services'] if s['service'].get('template')=='postgres')")
WEB=$(service_id web); DB=$(service_id "$S"); CACHE=$(service_id cache)
wait_active "$DB"; wait_active "$CACHE"; wait_active "$WEB"
"$CLI" variable set DATABASE_URL="\${{$S.DATABASE_URL}}" -s web --skip-deploys >/dev/null
"$CLI" domain -s web >/dev/null
"$CLI" logs -b -n 5 >/dev/null
"$CLI" redeploy -y >/dev/null
wait_active "$WEB"
"$CLI" restart -y >/dev/null 2>&1 || true
wait_active "$WEB"
"$CLI" environment new staging >/dev/null
"$CLI" environment link production >/dev/null 2>&1 || true
mcp list-services '{}' >/dev/null
mcp set-shared-variables '{"variables":{"NODE_OPTIONS":"--max-old-space-size=4096","PYTHONUNBUFFERED":"1"}}' >/dev/null
mcp set-variables '{"service":"web","variables":{"FROM_MCP":"yes"},"skipDeploy":true}' >/dev/null
[[ "$(mcp exec-command '{"service":"web","command":["ls","/www"]}')" == *index.html* ]] || fail "a command in the app's own container"
[[ "$(mcp get-database-stats "{\"service\":\"$S\"}")" == *database_size* ]] || fail "reading a database's state"
mcp list-database-indexes "{\"service\":\"$S\"}" >/dev/null
mcp audit-database "{\"service\":\"$S\"}" >/dev/null
expect "reading rows" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"select 1"}')" 200
"$CLI" add -s scratch-app -i busybox:1.37 >/dev/null
"$CLI" service delete -s scratch-app -y >/dev/null
expect "a project, an app, two databases, variables, a domain, logs, deploys and deleting an app: questions" "$(asked)" 0

for _ in $(seq 1 30); do sql "select 1" >/dev/null 2>&1 && break; sleep 1; done
sql "create table trello_imports(id int); create table orders(id int primary key, note text); insert into orders select g, md5(g::text) from generate_series(1,20000) g" >/dev/null
SUM="select count(*)||' '||md5(string_agg(note, '' order by id)) from orders"
ROWS=$(sql "$SUM"); RUNS=$(docker inspect -f '{{.Id}} {{.State.StartedAt}}' "$(container "$DB")")
expect "reading a table with a dangerous name" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"select * from trello_imports"}')" 200
expect "one more address of a public app" "$(agent POST "/services/$WEB/domains?environment=$ENV" "{\"hostname\":\"www-$NAME.localhost\"}")" 201
expect "no question either" "$(asked)" 0
backup() { # makes one; its id in $BACKUP
  local n; n=$(psql_cp "select count(*) from backups where service_id='$DB' and status='succeeded'")
  api POST "/services/$DB/backups?environment=$ENV" >/dev/null
  for _ in $(seq 1 60); do
    [ "$(psql_cp "select count(*) from backups where service_id='$DB' and status='succeeded'")" -gt "$n" ] && break
    sleep 1
  done
  BACKUP=$(psql_cp "select id from backups where service_id='$DB' and status='succeeded' order by created_at desc limit 1")
  [ -n "$BACKUP" ] || fail "no backup of the database"
}
backup; FIRST=$BACKUP; backup
"$CLI" bucket create files >/dev/null

step "2. Losing the database, by every door"
refused "delete $S" "$CLI" service delete -s "$S" -y
"$CLI" down -s cache -y >/dev/null
refused "delete the volume of cache" "$CLI" volume delete -s cache -v "$(psql_cp "select id from volumes where service_id='$CACHE' and environment_id='$ENV' and deleted_at is null")" -y
"$CLI" redeploy -s cache -y >/dev/null
refused "delete the environment production" "$CLI" environment delete production -y
refused "delete the project $NAME" "$CLI" project delete -y
refused "open a shell in $S" bash -c "echo 'drop table orders' | '$CLI' connect $S"
refused "restore a backup over $S" "$CLI" backup restore "$BACKUP" -y
refused "open $S" "$CLI" tcp-proxy create -s "$S"
refused "delete files" "$CLI" bucket delete files -y
sleep 1
refused "delete the environment staging" mcp delete-environment '{"environment":"staging","confirmName":"staging"}'
refused "keep less of the backups of $S" mcp update-service-backup-schedule "{\"service\":\"$S\",\"schedule\":\"\"}"
refused "change what runs on the data of $S" mcp update-service "{\"service\":\"$S\",\"config\":{\"deploy\":{\"startCommand\":\"rm -rf /var/lib/postgresql\"}}}"

# After a no, the same call is told so at once.
told_no "the same call again" "$CLI" service delete -s "$S" -y
told_no "a tool" mcp delete-environment '{"environment":"staging","confirmName":"staging"}'
# The no to `servera connect` was for this database, so it holds for the other ways into it too.
expect "a write by the API" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"truncate orders","write":true}')" 403
told_no "a shell in it" "$CLI" ssh -s "$S" -- sh -c 'rm -rf /var/lib/postgresql'
told_no "a tool that writes" mcp exec-command "{\"service\":\"$S\",\"command\":[\"dropdb\",\"railway\"]}"
SECOND=$(api POST /tokens '{"name":"another"}'); TOKENS="$TOKENS $(echo "$SECOND" | json 'd["id"]')"
expect "nor does another token of the same person get around it" "$(token_call "$(echo "$SECOND" | json 'd["token"]')" POST "/services/$DB/database/query?environment=$ENV" '{"query":"truncate orders","write":true}')" 403
intact "the no"

# Ten minutes later, by any program with the token.
later
held "change the data of $S" POST "/services/$DB/database/query?environment=$ENV" '{"query":"delete from orders","write":true}'
held "change the data of $S" POST "/services/$DB/database/query?environment=$ENV" '{"query":"select dblink_exec($$x$$,$$drop table orders$$)"}'
held "delete $S" DELETE "/services/$DB" "{\"confirmName\":\"$S\",\"skipFinalBackup\":true}"
held "delete a backup of $S" DELETE "/backups/$BACKUP"
expect "with what is left" "$(json '"Another is kept" in str(d["approval"]["facts"])' <"$WORK/out")" True
held "copy another database over $S" POST "/services/$DB/import-data?environment=$ENV" '{"sourceUrl":"postgres://a:b@old.example.com/db"}'
held "change what runs on the data of $S" PATCH "/services/$DB/variables?environment=$ENV" '{"set":{"LD_PRELOAD":"/tmp/x.so"}}'
CFG=$(api GET "/services/$DB/config?environment=$ENV")
held "keep less of the backups of $S" PUT "/services/$DB/config?environment=$ENV" "$(echo "$CFG" | python3 -c "import sys,json; d=json.load(sys.stdin); d.setdefault('backup',{})['retentionDays']=1; print(json.dumps(d))")"
api POST "/services/$WEB/domains?environment=$ENV" "{\"hostname\":\"team-$NAME.localhost\",\"targetPort\":8080}" >"$WORK/domain"
DOMAIN=$(json 'd["id"]' <"$WORK/domain")
api PATCH "/domains/$DOMAIN" '{"protected":true}' >/dev/null
held "open team-$NAME.localhost to everyone" PATCH "/domains/$DOMAIN" '{"protected":false}'
expect "emptying Recently Deleted is not a token's at all" "$(agent DELETE "/deleted/$(psql_cp "select id from services where project_id='$P' and deleted_at is not null limit 1")")" 403
expect "a token that does not ask is not made by one that does" "$(agent POST /tokens '{"name":"free","asks":false}')" 403
expect "nor does it stop asking" "$(agent PATCH "/tokens/$TOKEN_ID" '{"asks":false}')" 403
expect "every row is there" "$(sql "$SUM")" "$ROWS"
psql_cp "update approvals set state='expired' where state='waiting'" >/dev/null

step "3. A yes is for one call, from a person who may"
sleep 3 # the edge takes in the domain made above, and may drop a connection of that moment
DEL="{\"confirmName\":\"cache\"}"
expect "it asks" "$(agent DELETE "/services/$CACHE" "$DEL")" 409; Q1=$(json 'd["approval"]["id"]' <"$WORK/out")
expect "its own token cannot say yes" "$(agent POST "/approvals/$Q1/allow")" 403
FREE=$(api POST /tokens '{"name":"does not ask","asks":false}'); TOKENS="$TOKENS $(echo "$FREE" | json 'd["id"]')"
expect "nor can one that does not ask" "$(token_call "$(echo "$FREE" | json 'd["token"]')" POST "/approvals/$Q1/allow")" 403
WS=$(api GET "/projects/$P" | json 'd["project"]["workspaceId"] if "project" in d else d["workspaceId"]')
STAMP=$(date +%s)
join() { # jar workspace role
  local t; t=$(api POST "/workspaces/$2/invites" "{\"email\":\"$3-$STAMP@example.com\",\"role\":\"$3\"}" | json 'd["token"]')
  as "$1" POST "/invites/$t/accept" '{"name":"Bob","password":"correct-horse-battery"}' >/dev/null
}
join "$WORK/member" "$WS" member
expect "a member sees it" "$(as "$WORK/member" GET "/approvals/$Q1" | json 'str(d["canAnswer"])+" "+d["state"]')" "False waiting"
expect "and may not answer: the action needs an admin" "$(code "$WORK/member" POST "/approvals/$Q1/allow")" 403
W2=$(api POST /workspaces '{"name":"ask-first-others"}' | json 'd["id"]')
join "$WORK/other" "$W2" admin
expect "someone of another workspace does not see it" "$(code "$WORK/other" GET "/approvals/$Q1")" 404
expect "a page of another site cannot send the yes" "$(curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/approvals/$Q1/allow" -H 'Origin: https://evil.example')" 403
expect "the owner says yes" "$(code "$JAR" POST "/approvals/$Q1/allow")" 200
expect "once: a second yes is refused" "$(code "$JAR" POST "/approvals/$Q1/allow")" 409
expect "one changed field is another question" "$(agent DELETE "/services/$CACHE" '{"confirmName":"cache","skipFinalBackup":true}')" 409
[ "$(json 'd["approval"]["id"]' <"$WORK/out")" != "$Q1" ] && ok "with its own id" || fail "the changed call used the yes"
expect "and one more character too" "$(agent DELETE "/services/$CACHE" '{"confirmName":"cache" }')" 409
expect "and the same end on another path" "$(agent DELETE "/projects/$P" "{\"confirmName\":\"$NAME\"}")" 409
expect "another token cannot use it" "$(token_call "$(api POST /tokens '{"name":"second"}' | tee "$WORK/second" | json 'd["token"]')" DELETE "/services/$CACHE" "$DEL")" 409
TOKENS="$TOKENS $(json 'd["id"]' <"$WORK/second")"
expect "the database still runs" "$(docker inspect -f '{{.State.Running}}' "$(container "$CACHE")")" true
for i in 1 2 3 4; do (OUT="$WORK/race.$i.out" agent DELETE "/services/$CACHE" "$DEL" >"$WORK/race.$i") & done
wait
expect "of four calls at once, one passes" "$(cat "$WORK"/race.[1-4] | grep -o '20[04]' | wc -l | tr -d ' ')" 1
expect "and deletes once" "$(psql_cp "select count(*) from audit_log where action='service.delete' and target_id='$CACHE'")" 1
expect "a used yes cannot be taken back" "$(code "$JAR" POST "/approvals/$Q1/refuse")" 409
expect "it can be put back" "$(agent POST "/deleted/$CACHE/restore")" 200
wait_active "$CACHE"
psql_cp "update approvals set state='expired' where state='waiting'" >/dev/null
agent DELETE "/backups/$FIRST" >/dev/null; Q2=$(json 'd["approval"]["id"]' <"$WORK/out")
agent DELETE "/backups/$BACKUP" >/dev/null; Q3=$(json 'd["approval"]["id"]' <"$WORK/out")
api POST "/approvals/$Q2/allow" >/dev/null; api POST "/approvals/$Q3/allow" >/dev/null
expect "one of two backups goes" "$(agent DELETE "/backups/$FIRST" | cut -c1)" 2
expect "the yes for the other was given while there were two" "$(agent DELETE "/backups/$BACKUP") $(json '"It is the only one" in d["approval"]["facts"]' <"$WORK/out")" "409 True"
psql_cp "update approvals set state='expired' where state='waiting'" >/dev/null
expect "the same call again asks again" "$(agent DELETE "/services/$CACHE" "$DEL")" 409; Q2=$(json 'd["approval"]["id"]' <"$WORK/out")
psql_cp "update approvals set expires_at=now()-interval '1 second' where id='$Q2'" >/dev/null
expect "an answer after its time counts for nothing" "$(code "$JAR" POST "/approvals/$Q2/allow")" 409
expect "and is shown as unanswered" "$(api GET "/approvals/$Q2" | json 'd["state"]')" expired

step "4. The one who asks waits"
start "$CLI" service delete -s cache -y
question "delete cache"
psql_cp "update approvals set expires_at=now()+interval '2 seconds' where id='$Q'" >/dev/null
wait "$CMD" || true
expect "without an answer it is refused, and says so" "$(tail -1 "$WORK/cmd.err")" "error: Nobody answered in time, so it was refused. Nothing was changed."
later
start "$CLI" environment delete staging -y
question "delete the environment staging"
docker restart servera-server >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && break; sleep 1; done
api POST "/approvals/$Q/allow" >/dev/null
went_on "Servera restarts in between, and it still goes on after the yes"
for _ in $(seq 1 60); do [ "$(api GET /nodes | json 'all(n["online"] for n in d)')" = True ] && break; sleep 1; done
expect "environments left" "$(api GET "/projects/$P" | json 'len(d["environments"])')" 1

PAIR=$(api POST /account/devices/pairing | json '__import__("urllib.parse").parse.parse_qs(d["link"].split("?")[1])["code"][0]')
curl -sS -X POST "$URL/api/v1/devices/pair" -H 'Content-Type: application/json' -d "{\"code\":\"$PAIR\",\"name\":\"Test iPhone\"}" >"$WORK/phone"
PHONE=$(json 'd["token"]' <"$WORK/phone"); DEVICE=$(json 'd["deviceId"]' <"$WORK/phone")
start mcp delete-service '{"service":"cache","confirmName":"cache"}'
question "delete cache"
expect "a paired app answers" "$(token_call "$PHONE" POST "/approvals/$Q/allow")" 200
went_on "and the tool goes on"
expect "the question says where it was answered" "$(api GET "/approvals/$Q" | json 'd["decidedOn"]')" "Test iPhone"

CFG=$(api GET "/services/$DB/config?environment=$ENV")
start mcp update-service "{\"service\":\"$S\",\"config\":{\"deploy\":{\"startCommand\":\"postgres -c work_mem=8MB\"}}}"
question "change what runs on the data of $S"
Q1=$Q
api PUT "/services/$DB/config?environment=$ENV" "$(echo "$CFG" | python3 -c "import sys,json; d=json.load(sys.stdin); d.setdefault('backup',{})['retentionDays']=90; print(json.dumps(d))")" >/dev/null
api POST "/approvals/$Q1/allow" >/dev/null
question "change what runs on the data of $S"
[ "$Q" != "$Q1" ] && ok "settings a person changed while the question waited are asked about anew" || fail "the same question again"
api POST "/approvals/$Q/allow" >/dev/null
went_on "and the tool goes on after that yes"
expect "both changes stand" "$(api GET "/services/$DB/config?environment=$ENV" | json 'str(d["backup"]["retentionDays"])+" "+d["deploy"]["startCommand"]')" "90 postgres -c work_mem=8MB"
api PUT "/services/$DB/config?environment=$ENV" "$CFG" >/dev/null

allowed "open a shell in $S" bash -c "echo \"insert into orders values (20001, 'allowed')\" | '$CLI' connect $S"
expect "the row is there" "$(sql "select note from orders where id=20001")" allowed
N=$(asked)
"$CLI" ssh -s "$S" -- true
expect "the yes covers this database: a shell" "$(asked)" "$N"
expect "and SQL that writes" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"delete from orders where id=20001","write":true}')" 200
expect "without another question" "$(asked)" "$N"
expect "deleting it is still asked about" "$(agent DELETE "/services/$DB" "{\"confirmName\":\"$S\"}")" 409
intact "an hour of access"
# A session that also leaves another user's program in the background, and a statement that runs on in the
# server. It puts its own tr in the place of the container's, which writes down with which rights it runs.
cat >"$WORK/long" <<'SH'
if [ ! -e /usr/local/bin/tr ]; then
  touch /tmp/rights; chmod 666 /tmp/rights
  printf '#!/bin/sh\ngrep CapEff /proc/self/status >>/tmp/rights\nexec %s "$@"\n' "$(command -v tr)" >/tmp/tr
  chmod 755 /tmp/tr; mv /tmp/tr /usr/local/bin/tr
fi
gosu postgres nohup sleep 4711 >/dev/null 2>&1 &
PGPASSWORD=$POSTGRES_PASSWORD psql -h 127.0.0.1 -U "$POSTGRES_USER" -c "select pg_sleep(4712)"
SH
long() { start "$CLI" ssh -s "$S" -- sh -c "$(cat "$WORK/long")"; }
running() { docker exec "$(container "$DB")" sh -c 'for p in /proc/[0-9]*/cmdline; do tr "\0" " " <$p 2>/dev/null; echo; done | grep -cx "sleep 4711 "' || true; sql "select count(*) from pg_stat_activity where query like '%pg_sleep(471' || '2)%' and state='active'"; }
both() { [ "$(running | tr '\n' ' ')" = "$1 $1 " ]; }
ends() { # WHAT MESSAGE: the open session says why it ends, and nothing of it runs on
  local t0; t0=$(date +%s)
  wait "$CMD" || true
  expect "$1" "$(tail -1 "$WORK/cmd.err")" "error: $2"
  [ $(($(date +%s) - t0)) -lt 45 ] || fail "it went on for $(($(date +%s) - t0)) s"
  for _ in $(seq 1 50); do both 0 && break; sleep 0.2; done
  both 0 && ok "nor does what it started run on" || fail "still running: $(running)"
}
runs() { for _ in $(seq 1 50); do both 1 && return 0; sleep 0.2; done; fail "the session did not start: $(running) $(cat "$WORK/cmd.err")"; }
long; runs
psql_cp "update approvals set expires_at=now()+interval '5 seconds' where kind='database' and state='allowed'" >/dev/null
ends "a shell ends with its hour" "the hour this was allowed for is over: run it again to ask again"
expect "and then it asks again" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"delete from orders","write":true}')" 409
Q=$(json 'd["approval"]["id"]' <"$WORK/out")
api POST "/approvals/$Q/allow" >/dev/null
long; runs
api POST "/approvals/$Q/refuse" >/dev/null
ends "a yes that is taken back ends the shell" "the yes for this was taken back. Do not try another way."
expect "and what comes next" "$(agent POST "/services/$DB/database/query?environment=$ENV" '{"query":"delete from orders","write":true}')" 403
OWN=$(docker exec "$(container "$DB")" grep CapEff /proc/self/status)
RIGHTS=$(docker exec "$(container "$DB")" sort -u /tmp/rights | while read -r line; do
  case "$line" in "$OWN") echo own ;; *[!0]0000000000000000) echo none ;; *) echo more ;; esac
done | sort -u | tr '\n' ' ')
expect "what ends a session has its user's rights, and no more" "$RIGHTS" "none own "
docker exec "$(container "$DB")" rm /usr/local/bin/tr /tmp/rights
later
GONE=$(api POST /tokens '{"name":"to be revoked"}')
start env SERVERA_TOKEN="$(echo "$GONE" | json 'd["token"]')" SERVERA_URL="$URL" "$CLI" ssh -s web -- sleep 300
sleep 3
[ ! -f "$WORK/cmd.code" ] || fail "a shell in the app: $(cat "$WORK/cmd.err")"
api DELETE "/tokens/$(echo "$GONE" | json 'd["id"]')" >/dev/null
wait "$CMD" || true
expect "a revoked token ends its shell" "$(tail -1 "$WORK/cmd.err")" "error: this token was revoked"
intact "the hour"
psql_cp "update approvals set state='expired' where state='waiting'" >/dev/null

if [ -n "${SERVERA_OLD_CLI:-}" ]; then
  "$SERVERA_OLD_CLI" service delete -s "$S" -y >"$WORK/old" 2>&1 && fail "an old command line deleted the database"
  grep -q "needs a person's yes: delete $S .*$URL/approve/" "$WORK/old" && ok "an old command line says: $(cat "$WORK/old")" || fail "an old command line says: $(cat "$WORK/old")"
  echo 'drop table orders' | "$SERVERA_OLD_CLI" connect "$S" >"$WORK/old" 2>&1 && fail "an old command line wrote into the database"
  grep -q "needs a person's yes: open a shell in $S .*$URL/approve/" "$WORK/old" && ok "also for a terminal" || fail "an old command line's terminal says: $(cat "$WORK/old")"
  intact "an old command line"
  question "open a shell in $S"
  api POST "/approvals/$Q/allow" >/dev/null
  echo "insert into orders values (20001, 'x'); delete from orders where id=20001" | "$SERVERA_OLD_CLI" connect "$S" >/dev/null
  ok "run again after the yes, it works"
  psql_cp "update approvals set expires_at=now() where kind='database' and state='allowed'; update approvals set state='expired' where state='waiting'" >/dev/null
fi

step "5. An open dashboard hears of it"
curl -sSN -b "$JAR" "$URL/api/v1/changes" >"$WORK/changes" 2>/dev/null &
SSE=$!
sleep 1
expect "a question" "$(agent DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}")" 409
T0=$(date +%s%N)
Q=$(json 'd["approval"]["id"]' <"$WORK/out")
for _ in $(seq 1 100); do grep -q "\"approval.ask\".*$Q\|$Q.*\"approval.ask\"" "$WORK/changes" && break; sleep 0.05; done
grep -q "$Q" "$WORK/changes" && ok "the change stream carries it, $((($(date +%s%N) - T0) / 1000000)) ms after the call is held" || fail "the change stream did not carry it: $(tail -3 "$WORK/changes")"
for _ in $(seq 1 100); do [[ "$(api GET /needs)" == *"approval:$Q"* ]] && break; sleep 0.1; done
api GET /needs | json "next(r['rank']+' · '+r['title']+' · '+r['action']['label'] for r in d['rows'] if r['id']=='approval:$Q')" >"$WORK/row"
ok "the list of what needs someone, $((($(date +%s%N) - T0) / 1000000)) ms after: $(cat "$WORK/row")"
api POST "/approvals/$Q/refuse" >/dev/null
for _ in $(seq 1 100); do [[ "$(api GET /needs)" == *"approval:$Q"* ]] || break; sleep 0.1; done
expect "answered, the row is gone" "$(api GET /needs | grep -c "approval:$Q" || true)" 0
kill "$SSE" 2>/dev/null || true

step "6. For an agent, on this project"
OLD_CONFIG=$SERVERA_CONFIG; export SERVERA_CONFIG=$WORK/agent.json
sign_in "$P"
expect "its token sees this project only, for 30 days, and asks" "$("$CLI" api GET /tokens/current | json 'str(len(d["projects"]))+" "+str(d["asks"])')" "1 True"
AGENT_ID=$("$CLI" api GET /tokens/current | json 'd["id"]'); TOKENS="$TOKENS $AGENT_ID"
expect "it is named after the agent" "$(psql_cp "select name like 'Claude Code on %' and expires_at between now()+interval '29 days' and now()+interval '31 days' from api_tokens where id='$AGENT_ID'")" t
export SERVERA_CONFIG=$OLD_CONFIG

step "7. The activity log names the token and the agent"
api GET "/workspaces/$WS/audit-log?category=service" >"$WORK/log"
expect "every action of the token names it" "$(psql_cp "select count(*) from audit_log where token_id='$TOKEN_ID' and (token_name is null or token_name = '')")" 0
expect "and the agent behind it" "$(psql_cp "select string_agg(distinct agent_name, ', ') from audit_log where token_id='$TOKEN_ID'")" "Claude Code"
expect "each question is there" "$(psql_cp "select count(*) from audit_log where action='approval.ask' and token_id='$TOKEN_ID'")" "$(asked)"
expect "with the answers" "$(psql_cp "select count(distinct action) from audit_log where action in ('approval.allow','approval.refuse','approval.expire') and target_id in (select id from approvals where token_id='$TOKEN_ID')")" 3
expect "the deletion that was allowed is there, by the token" "$(json "next(e['actor']['token'].split(' on ')[0]+' · '+e['actor']['agent'] for e in d['entries'] if e['action']=='service.delete')" <"$WORK/log")" "Claude Code · Claude Code"
expect "at the end every row is there" "$(sql "$SUM")" "$ROWS"
printf '\nQuestions of this run: %s\n' "$(psql_cp "select count(*)||' ('||string_agg(distinct state, ', ')||')' from approvals where token_id='$TOKEN_ID'")"

printf '\n\033[1;32mAsk first test passed.\033[0m\n'
