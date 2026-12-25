#!/usr/bin/env bash
# A private image stays with the workspace that can pull it (ADR 0050), end to end against the local dev
# stack: Docker keeps one copy of an image for every workspace of a server, and a registry that asks for a
# login runs beside it.
#
#   1. a workspace with the registry's credentials deploys the image, by its tag and by its digest
#   2. another workspace on the same server gets it by neither, as if the server did not have it
#   3. with credentials of its own it does; and what it ran it can deploy again without them
#   4. with the registry off, the first workspace deploys what it ran again
#
# Usage: scripts/private-image-test.sh   (NODE_NAME is the stack's own server when it is not "local")
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
PORT=${REGISTRY_PORT:-5077}
REG=127.0.0.1:$PORT
WORK=$(mktemp -d)
STAMP=$(date +%H%M%S)
ADMIN=$WORK/admin MINE=$WORK/mine THEIRS=$WORK/theirs
PROJECTS=()

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$1" -c "$1" -X "$2" "$URL/api/v1$3" -H "Content-Type: application/json" -H "Origin: $URL" ${4:+-d "$4"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
psql() { docker exec -i servera-db psql -U servera -d servera -tAq "$@"; }

cleanup() {
  local p
  for p in ${PROJECTS[@]+"${PROJECTS[@]}"}; do
    api "${p%%:*}" DELETE "/projects/${p#*:}" "{\"confirmName\":\"private image $STAMP\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
  done
  psql -c "UPDATE workspaces SET deleted_at=now() WHERE name LIKE 'Images % $STAMP'; UPDATE users SET disabled_at=now() WHERE email LIKE 'images-%-$STAMP@example.com';" >/dev/null 2>&1 || true
  docker rm -f "servera-test-registry-$STAMP" >/dev/null 2>&1 || true
  docker rmi "$REG/acme/api:1" >/dev/null 2>&1 || true
  rm -rf "${WORK:?}"
}
trap cleanup EXIT

step "A registry that asks for a login, with one image"
SECRET=$(python3 -c 'import secrets; print(secrets.token_hex(12))')
docker run --rm --entrypoint htpasswd httpd:2.4-alpine -Bbn bot "$SECRET" >"$WORK/htpasswd" 2>/dev/null
docker run -d --name "servera-test-registry-$STAMP" -p "$REG:5000" -e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=test \
  -e REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd --mount "type=bind,source=$WORK,target=/auth,readonly" registry:2 >/dev/null
for _ in $(seq 1 30); do curl -s -o /dev/null "http://$REG/v2/" && break; sleep 1; done
export DOCKER_CONFIG=$WORK/docker
printf 'FROM nginx:alpine\nRUN echo %s > /private\n' "$STAMP" | docker build -q -t "$REG/acme/api:1" - >/dev/null
docker login "$REG" -u bot --password-stdin <<<"$SECRET" >/dev/null 2>&1
docker push -q "$REG/acme/api:1" >/dev/null
docker logout "$REG" >/dev/null
docker rmi "$REG/acme/api:1" >/dev/null
docker pull -q "$REG/acme/api:1" >/dev/null 2>&1 && fail "the registry gives the image to anyone"
ok "the registry refuses who has not signed in"

step "Two workspaces of people who do not administer the servers"
api "$ADMIN" POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
workspace() { # cookie jar, name: a workspace, its owner, a project; prints workspace, project, environment
  local w mail="images-$2-$STAMP@example.com" r
  w=$(api "$ADMIN" POST /workspaces "{\"name\":\"Images $2 $STAMP\"}" | json 'd["id"]')
  psql -c "INSERT INTO users (id,email,name,password_hash,admin) SELECT gen_random_uuid(),'$mail','$2',password_hash,false FROM users WHERE lower(email)=lower('$EMAIL');
           INSERT INTO workspace_members (workspace_id,user_id,role) SELECT '$w',id,'owner' FROM users WHERE email='$mail';
           DELETE FROM workspace_members WHERE workspace_id='$w' AND user_id=(SELECT id FROM users WHERE lower(email)=lower('$EMAIL'));" >/dev/null
  api "$1" POST /auth/login "{\"email\":\"$mail\",\"password\":\"$PASSWORD\"}" >/dev/null
  r=$(api "$1" POST /projects "{\"name\":\"private image $STAMP\",\"workspaceId\":\"$w\"}")
  echo "$w $(json 'd["project"]["id"]' <<<"$r") $(json 'd["environment"]["id"]' <<<"$r")"
}
read -r W1 P1 E1 <<<"$(workspace "$MINE" mine)"; PROJECTS+=("$MINE:$P1")
read -r W2 P2 E2 <<<"$(workspace "$THEIRS" theirs)"; PROJECTS+=("$THEIRS:$P2")
login() { api "$1" POST "/workspaces/$2/registries" "{\"registry\":\"$REG\",\"username\":\"bot\",\"password\":\"$SECRET\",\"skipCheck\":true}" | json 'd["registry"]["id"]'; }
login "$MINE" "$W1" >/dev/null
NODE=$(psql -c "SELECT id FROM nodes WHERE name='${NODE_NAME:-local}'") # beside the registry
ok "the first signs in to the registry, the second does not"

# deploy JAR PROJECT ENV NAME IMAGE: makes the service and deploys it; service in SV, outcome in GOT and WHY
await() {
  local d
  for _ in $(seq 1 120); do
    d=$(api "$1" GET "/services/$SV/deployments?environment=$2" | json 'json.dumps((d["deployments"] if isinstance(d, dict) else d)[0])')
    GOT=$(json 'd["status"]' <<<"$d"); WHY=$(json 'd["statusDetail"]' <<<"$d")
    case $GOT in active | failed | crashed) return ;; esac
    sleep 1
  done
  fail "no outcome: $GOT"
}
deploy() {
  SV=$(api "$1" POST "/projects/$2/services" "{\"name\":\"$4\",\"source\":{\"type\":\"image\",\"image\":\"$5\"},\"nodeId\":\"$NODE\",\"deploy\":true}" | json 'd["id"]')
  await "$1" "$3"
}
again() { api "$1" POST "/services/$SV/deployments?environment=$2" >/dev/null; sleep 1; await "$1" "$2"; }
expect() { [ "$GOT" = "$2" ] && ok "$1" || fail "$1: $GOT ($WHY)"; }

step "The workspace with the credentials"
deploy "$MINE" "$P1" "$E1" by-tag "$REG/acme/api:1"; expect "deploys it" active; FIRST=$SV
DIGEST=$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$REG/acme/api:1" | grep -m1 "^$REG")
ok "the server keeps it: ${DIGEST:0:60}…"

step "The other workspace, on the same server"
deploy "$THEIRS" "$P2" "$E2" by-tag "$REG/acme/api:1"; expect "is refused the tag" failed; SECOND=$SV
[[ $WHY == *"private or does not exist"* ]] && ok "and told what anyone is: $(cut -c1-90 <<<"$WHY")…" || fail "$WHY"
deploy "$THEIRS" "$P2" "$E2" by-digest "$DIGEST"; expect "and the digest" failed
deploy "$THEIRS" "$P2" "$E2" public nginx:alpine; expect "a public image runs" active
R=$(login "$THEIRS" "$W2"); SV=$SECOND; again "$THEIRS" "$E2"; expect "with credentials of its own it runs" active
api "$THEIRS" DELETE "/workspaces/$W2/registries/$R" >/dev/null
again "$THEIRS" "$E2"; expect "and what it ran runs again without them" active

step "The registry is off"
docker stop "servera-test-registry-$STAMP" >/dev/null
SV=$FIRST; again "$MINE" "$E1"; expect "the first workspace deploys again" active

printf '\n\033[1;32mPrivate images passed.\033[0m\n'
