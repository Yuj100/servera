#!/usr/bin/env bash
# A dropped folder goes online (ADR 0106), against the local dev stack, with folders that really build:
#
#   1. every folder of examples/ is planned without a question, deployed, and answers at its address
#   2. so do folders of other kinds: a page, a site, an API with its database, two apps in one
#      repository, a Compose file. What only a person knows is asked for, and until it is given
#      nothing is made
#   3. the one with Prisma has its tables, the one with SQLite keeps its file over a new version
#   4. an apply that fails half way leaves nothing behind, and works once the cause is gone
#   5. hostile archives are refused, soon, and secrets in a folder are never kept
#   6. `servera up` puts a directory online, and its next version: no secret is in what either sends
#
# Usage: scripts/drop-test.sh [folder ...]    only these, of examples/ and internal/plan/testdata/
# SERVERA_CLI is the servera command to try; without it, it is built here.
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
JAR=$WORK/cookies
MADE=()

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
send() { # archive name: the code, with the answer in $WORK/plan
  curl -sS -m "${LIMIT:-120}" -o "$WORK/plan" -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/plans?name=$2" -H "Origin: $URL" -H 'Content-Type: application/gzip' --data-binary "@$1"
}
apply() { # plan body: the code, with the answer in $WORK/made
  curl -sS -o "$WORK/made" -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/plans/$1/apply" -H "Origin: $URL" -H 'Content-Type: application/json' -d "$2"
}
plan() { # folder
  local dir=$ROOT/examples/$1
  [ -d "$dir" ] || dir=$ROOT/internal/plan/testdata/$1
  python3 "$ROOT/scripts/lib/folder.py" pack "$dir" "$WORK/$1.tar.gz"
  [ "$(send "$WORK/$1.tar.gz" "$1")" = 201 ] || fail "$1 is not planned: $(cat "$WORK/plan")"
  json 'd["id"]' <"$WORK/plan"
}
drop() { # folder [answers]: applies it, and remembers the project and its deployments
  local id want
  id=$(plan "$1")
  want=$(json '" ".join(v["name"] for v in d["plan"]["variables"] if v["from"]=="person" and not v.get("optional"))' <"$WORK/plan")
  if [ -n "$want" ]; then
    expect "$1 asks for $want" "$(apply "$id" '{}') $(json 'd["code"]+" "+" ".join(m["name"] for m in d["missing"])' <"$WORK/made")" "422 missing $want"
    expect "and nothing is made without it" "$(psql_cp "select count(*) from projects where name='$1' and deleted_at is null")" 0
  fi
  [ "$(apply "$id" "${2:-"{}"}")" = 201 ] || fail "$1 is not made: $(cat "$WORK/made")"
  MADE+=("$(json 'd["project"]["id"]' <"$WORK/made")")
  cp "$WORK/made" "$WORK/$1.made"
}
arrive() { # folder: waits until everything of it runs
  local n st=""
  n=$(json 'len(d["deployments"])' <"$WORK/$1.made")
  for _ in $(seq 1 600); do
    st=$(for id in $(json '" ".join(x["id"] for x in d["deployments"])' <"$WORK/$1.made"); do api GET "/deployments/$id" | json 'd["deployment"]["status"]+" "+(d["deployment"].get("statusDetail") or "")'; done)
    grep -Eq '^(failed|crashed|canceled|held)' <<<"$st" && fail "$1: $st"
    [ "$(grep -c '^active' <<<"$st")" = "$n" ] && return 0
    sleep 3
  done
  fail "$1 is still $st"
}
service() { json "[s['id'] for s in d['services'] if s['name'].lower()=='$2'][0]" <"$WORK/$1.made"; } # folder name
ask() { # folder query: what its own Postgres says
  docker exec "$(docker ps --filter "label=dev.servera.service=$(service "$1" postgres)" --format '{{.Names}}' | head -1)" \
    sh -c 'PGPASSWORD=$POSTGRES_PASSWORD psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$0"' "$2"
}
answers() { # folder text [name of the app]
  local id host got=""
  id=$(if [ -n "${3:-}" ]; then service "$1" "$3"; else json 'd["services"][0]["id"]' <"$WORK/$1.made"; fi)
  host=$(psql_cp "select hostname from domains where service_id='$id' order by hostname limit 1")
  [ -n "$host" ] || fail "$1 has no address"
  for _ in $(seq 1 40); do
    got=$(curl -s -m 10 --resolve "$host:80:127.0.0.1" "http://$host/" | tr -d '\000' || true)
    grep -qF -- "$2" <<<"$got" && { ok "$1 answers at $host: $(tr '\n' ' ' <<<"$got" | cut -c1-90)"; return 0; }
    sleep 2
  done
  fail "$1 answers '$(cut -c1-300 <<<"$got")' at $host, want '$2'"
}
forget() { # deletes every project made here, for good
  local p
  for p in "${MADE[@]}"; do
    [ -n "$p" ] || continue
    api DELETE "/projects/$p" "{\"confirmName\":\"$(psql_cp "select name from projects where id='$p'")\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$p" >/dev/null 2>&1 || true
  done
  MADE=()
}
unbreak() { psql_cp 'drop trigger if exists drop_test on deployments; drop function if exists drop_test()' >/dev/null 2>&1 || true; }
cleanup() {
  unbreak
  [ -n "${KEEP:-}" ] || forget
  [ -z "${TOKEN_ID:-}" ] || api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

# What each must answer, and what a person has to say first.
says() {
  case $1 in
    dockerfile) echo "Hello from a Dockerfile" ;;
    go) echo "Hello from Go" ;;
    java) echo "Hello from Java" ;;
    node) echo "Hello from Node.js" ;;
    php) echo "Hello from PHP" ;;
    python) echo "Hello from Python" ;;
    ruby) echo "Hello from Ruby" ;;
    rust) echo "Hello from Rust" ;;
    static) echo "Hello from a static site" ;;
    one-page) echo "Hello from a page with a name" ;;
    html-folder) echo "Hello from a folder" ;;
    vite-react) echo 'id="root"' ;;
    astro) echo "Hello from Astro" ;;
    express) echo "Hello from Express" ;;
    bun) echo "Hello from Bun" ;;
    deno) echo "Hello from Deno" ;;
    flask) echo "Hello from Flask" ;;
    django) echo "Hello from Django, 0 readers" ;;
    fastapi) echo "Hello from FastAPI with Postgres" ;;
    go-cmd) echo "Hello from Go" ;;
    worker-procfile) echo "Hello from a Procfile" ;;
    node-sqlite) echo "Hello from SQLite, visit" ;;
    compose) echo "Hello from Compose, the cache answers" ;;
    dockerfiles-two) echo "Hello from the" ;;
    pnpm-monorepo) echo "Hello from the API" ;;
    nextjs-prisma) echo "visits" ;;
    *) fail "nothing is known about $1" ;;
  esac
}
give() {
  case $1 in
    fastapi) echo '{"answers":{"WEATHER_API_KEY":"a-key"}}' ;;
    pnpm-monorepo) echo '{"without":["POSTMARK_TOKEN"]}' ;;
    nextjs-prisma) echo '{"answers":{"STRIPE_SECRET_KEY":"sk_test_drop"}}' ;;
    *) echo '{}' ;;
  esac
}
all() { # folders
  local f
  for f in "$@"; do drop "$f" "$(give "$f")"; done
  for f in "$@"; do arrive "$f"; answers "$f" "$(says "$f")"; done
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
if [ $# -gt 0 ]; then
  all "$@"
  exit 0
fi

step "1. The examples, one of each language"
EXAMPLES=()
for d in "$ROOT"/examples/*/; do EXAMPLES+=("$(basename "$d")"); done
all "${EXAMPLES[@]}"
ok "${#EXAMPLES[@]} of ${#EXAMPLES[@]} examples"
forget

step "2. Folders as people have them"
all one-page html-folder vite-react astro express bun deno
forget
all flask django fastapi go-cmd worker-procfile
expect "Django's migrations have run" "$(ask django "select count(*) > 10 from django_migrations")" t
expect "and the release command of a Procfile" "$(ask worker-procfile "select count(*) from jobs")" 0
forget
all compose dockerfiles-two pnpm-monorepo
answers dockerfiles-two "Hello from the site" site
answers dockerfiles-two "Hello from the API" api
answers pnpm-monorepo "Hello from the site. Hello from the API" web
forget

step "3. A database with its tables, and a file that stays"
all nextjs-prisma node-sqlite
expect "Prisma's migration has run" "$(ask nextjs-prisma "select count(*) from _prisma_migrations where finished_at is not null")" 1
cp -R "$ROOT/internal/plan/testdata/node-sqlite" "$WORK/again"
sed -i.bak 's/Hello from SQLite/Hello again from SQLite/' "$WORK/again/index.js" && rm "$WORK/again/index.js.bak"
python3 "$ROOT/scripts/lib/folder.py" pack "$WORK/again" "$WORK/again.tar.gz"
expect "the same folder again" "$(send "$WORK/again.tar.gz" node-sqlite) $(json '(d.get("update") or {}).get("project")' <"$WORK/plan")" "201 node-sqlite"
expect "a new version is made" "$(apply "$(json 'd["id"]' <"$WORK/plan")" '{"update":true}') $(json 'd["updated"]' <"$WORK/made")" "201 True"
expect "of the service that was there" "$(json 'd["services"][0]["id"]' <"$WORK/made")" "$(json 'd["services"][0]["id"]' <"$WORK/node-sqlite.made")"
cp "$WORK/made" "$WORK/node-sqlite.made"
arrive node-sqlite
answers node-sqlite "Hello again from SQLite, visit"
HOST=$(psql_cp "select hostname from domains where service_id='$(json 'd["services"][0]["id"]' <"$WORK/made")' limit 1")
SEEN=$(curl -s --resolve "$HOST:80:127.0.0.1" "http://$HOST/" | grep -Eo '[0-9]+$')
[ "$SEEN" -ge 3 ] && ok "with the visits of the one before ($SEEN)" || fail "the file is new: visit $SEEN"
forget

step "4. Half way is nowhere"
rows() { psql_cp "select (select count(*) from projects)||' '||(select count(*) from services)||' '||(select count(*) from variables)||' '||(select count(*) from volumes)||' '||(select count(*) from domains)||' '||(select count(*) from deployments)"; }
uploads() { docker exec servera-server sh -c 'find "/var/lib/servera-server" -path "*uploads*" -type f | wc -l' | tr -d ' '; }
ID=$(plan compose)
BEFORE="$(rows), $(uploads)"
psql_cp "create function drop_test() returns trigger language plpgsql as \$\$ begin raise exception 'the disk is full'; end \$\$; create trigger drop_test after insert on deployments for each row execute function drop_test()" >/dev/null
expect "the last step fails" "$(apply "$ID" '{}')" 500
expect "no project, service, value, volume, address, deployment or upload is left" "$(rows), $(uploads)" "$BEFORE"
unbreak
expect "the same plan works once the cause is gone" "$(apply "$ID" '{}')" 201
MADE+=("$(json 'd["project"]["id"]' <"$WORK/made")")
FIRST=$(json 'd["project"]["id"]' <"$WORK/made")
expect "and makes nothing twice" "$(apply "$ID" '{}') $(json 'd["project"]["id"]' <"$WORK/made")" "201 $FIRST"
forget

step "5. What nobody should send"
mkdir "$WORK/hostile"
while IFS='|' read -r name text; do
  code=$(LIMIT=20 send "$WORK/hostile/$name" x)
  { [ "$code" = 422 ] && grep -qF -- "$text" "$WORK/plan"; } || fail "$name: $code $(cat "$WORK/plan")"
  ok "$name: $(json 'd["error"]' <"$WORK/plan")"
done < <(python3 "$ROOT/scripts/lib/folder.py" hostile "$WORK/hostile")
mkdir "$WORK/secrets"
echo "<h1>a page beside secrets $$</h1>" >"$WORK/secrets/index.html"
echo 'API_KEY=canary-in-an-env-file' >"$WORK/secrets/.env"
printf -- '-----BEGIN PRIVATE KEY-----\ncanary-in-a-key\n' >"$WORK/secrets/server.key"
python3 "$ROOT/scripts/lib/folder.py" pack "$WORK/secrets" "$WORK/secrets.tar.gz"
expect "a folder with secrets is planned" "$(send "$WORK/secrets.tar.gz" secrets)" 201
holding() { docker exec servera-server sh -c 'n=0; for f in $(find /var/lib/servera-server/plans -type f); do gzip -dc "$f" | grep -q "$0" && n=$((n + 1)); done; echo $n' "$1"; }
expect "its page is kept" "$(holding "a page beside secrets $$")" 1
expect "and what is kept of it has none" "$(holding canary) $(psql_cp "select count(*) from plans where position('canary'::bytea in sealed) > 0")" "0 0"

step "6. From a terminal, twice"
CLI=${SERVERA_CLI:-$WORK/servera}
[ -x "$CLI" ] || (cd "$ROOT" && go build -o "$CLI" ./cmd/servera)
api POST /tokens '{"name":"drop-test"}' >"$WORK/token"
TOKEN_ID=$(json 'd["id"]' <"$WORK/token")
SERVERA_TOKEN=$(json 'd["token"]' <"$WORK/token")
export SERVERA_TOKEN SERVERA_URL=$URL SERVERA_CONFIG=$WORK/cli.json
mkdir "$WORK/from-a-terminal"
cd "$WORK/from-a-terminal"
echo '{"scripts":{"start":"node index.js"}}' >package.json
echo "require('http').createServer((_, r) => r.end('Hello from a terminal, version 1, ' + process.env.STRIPE_KEY?.length)).listen(process.env.PORT)" >index.js
echo 'STRIPE_KEY=' >.env.example
echo 'STRIPE_KEY=canary-in-an-env' >.env
printf -- '-----BEGIN OPENSSH PRIVATE KEY-----\ncanary-in-a-key\n' >deploy_key
cd ..
# uploads of this project that hold a text: other tests leave theirs behind
sent() {
  local ids
  ids=$(psql_cp "select string_agg(distinct d.source->>'upload', ' ') from deployments d join services s on s.id=d.service_id where s.project_id='$PROJECT'")
  docker exec servera-server sh -c 'n=0; for id in $1; do f=/var/lib/servera-server/uploads/$id.tar.gz; [ -s "$f" ] || { echo "no upload $id"; exit; }; [ "$(gzip -dc "$f" | grep -c "$0")" = 0 ] || n=$((n + 1)); done; echo $n' "$1" "$ids"
}
up() { "$CLI" up from-a-terminal --json </dev/null 2>"$WORK/said" | tail -1 >"$WORK/up" || fail "servera up: $(cat "$WORK/said" "$WORK/up")"; }
up
PROJECT=$(psql_cp "select id from projects where name='from-a-terminal' and deleted_at is null")
MADE+=("$PROJECT")
site() { # text
  local host
  host=$(psql_cp "select hostname from domains d join services s on s.id=d.service_id where s.project_id='$PROJECT' limit 1")
  expect "it answers at $host" "$(curl -s -m 10 --retry 20 --retry-delay 2 --retry-all-errors --resolve "$host:80:127.0.0.1" "http://$host/")" "$1"
}
expect "the directory is online" "$(json '(d["updated"], [s["status"] for s in d["services"]])' <"$WORK/up")" "(False, ['active'])"
site "Hello from a terminal, version 1, 16"
sed -i.bak 's/version 1/version 2/' from-a-terminal/index.js && rm from-a-terminal/index.js.bak
up
expect "and a new version of it" "$(json '(d["updated"], [s["status"] for s in d["services"]])' <"$WORK/up")" "(True, ['active'])"
site "Hello from a terminal, version 2, 16"
expect "both were sent without a secret" "$(sent "Hello from a terminal") $(sent canary)" "2 0"

printf '\n\033[1;32mDrop test passed.\033[0m\n'
