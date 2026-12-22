#!/usr/bin/env bash
# The first visitor of every deploy is Servera (ADR 0105), against the local dev stack: a real service
# whose versions are good and broken in turn, and people who open its pages, each from an address of
# their own, during all of it. Not one of them may get a page of a version that was held back, and
# none may be sent away. A site nobody deploys to is visited beside it: when that fails too, the
# machine stood still, not the deploy.
#
#   good     good versions go live, and how much longer that takes than without the check
#   broken   held back: a page that throws, one that never answers, a key in a script, a .env and a .git
#            everybody can read; each with its sentence, its page, both answers and what the app printed,
#            without the key in it
#   busy     the agent, and Servera itself, restart while a broken version's pages are opened; a cancel
#   fine     not held back: a slow page, one that is gone, one that needs a sign-in, one that says "error"
#            with a 200
#   cold     not held back: a version that is slow or answers 500 until it has warmed up, one that needs
#            another service of the same push, or itself at its public address; the way back from a version that hangs waits for nothing
#   secrets  one that was always readable is told, not held; a new one is held, whatever its variable is
#            called, when it replaces an old one, and when the version before is too slow to compare
#   cli      servera up and redeploy: the sentence, the exit code; Deploy Anyway, which builds nothing; a
#            page that is broken on both versions
#   public   a key that is meant to be public
#   old      an agent from before the feature (OLD_AGENT_IMAGE and COMPOSE set): deploys go on and say so
#   apps     real apps, from examples/ and from templates, deployed twice, and two releases of one with
#            pages, a sign-in and a database: none is held back
#
# Usage: make build-cli && scripts/first-visitor-test.sh
#        ONLY="broken busy" …                        # some of the steps
#        EXAMPLES="node go" TEMPLATES="umami" …      # which real apps; "" for none
#        KEEP=1 …                                    # leave the projects and the visitors for a look
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CLI=${SERVERA_CLI:-$ROOT/bin/servera}
ONLY=${ONLY:-good broken busy fine cold secrets cli public old apps}
EXAMPLES=${EXAMPLES-node python static}
TEMPLATES=${TEMPLATES-excalidraw umami}
RELEASES=${RELEASES-ghcr.io/umami-software/umami:3.3.0 ghcr.io/umami-software/umami:3}
ROUNDS=${ROUNDS:-5} # good deploys measured with the check, and as many without it
IMAGE=node:22-alpine
WORK=$(mktemp -d)
JAR=$WORK/cookies
NAME=first-visitor-$RANDOM
HOST=$NAME.localhost
PROJECTS=()
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
wanted() { case " $ONLY " in *" $1 "*) return 0 ;; esac; return 1; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
holds() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: no '$3' in: $2" ;; esac; }
becomes() { # what, wanted, command…: until the command prints it, for a minute
  local got="" what=$1 want=$2
  shift 2
  for _ in $(seq 1 60); do
    got=$("$@" 2>/dev/null || true)
    [ "$got" != "$want" ] || { ok "$what"; return 0; }
    sleep 1
  done
  fail "$what: got '$got', want '$want'"
}
now() { python3 -c 'import time; print(int(time.time()*1000))'; }
container() { docker ps --filter "label=dev.servera.deployment=$1" --format '{{.Names}}' | head -1; }
visitors() { docker ps -a --filter "name=$NAME-visitor-" --format '{{.Names}}'; }

cleanup() {
  [ -z "${KEEP:-}" ] || return 0
  for c in $(visitors); do docker rm -f "$c" >/dev/null 2>&1 || true; done
  for p in ${PROJECTS[@]+"${PROJECTS[@]}"}; do
    name=$(api GET "/projects/$p" 2>/dev/null | json 'd["project"]["name"]' 2>/dev/null || true)
    [ -z "$name" ] || api DELETE "/projects/$p" "{\"confirmName\":\"$name\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
    api DELETE "/deleted/$p" >/dev/null 2>&1 || true
  done
  [ -z "${TOKEN_ID:-}" ] || api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

# ---- the app ------------------------------------------------------------------------------

# A site whose pages are its start command's last argument, so that every version is another deployment.
# Beside the pages: cold, how long the first opening of each keeps the whole app; warming, how long it
# answers 500 after its start; late, how long it takes to listen.
APP='const [v, pages] = [process.argv[1], JSON.parse(process.argv[2])], html = "text/html; charset=utf-8", born = Date.now(), seen = {};
const s = require("http").createServer((q, r) => {
  const path = q.url.split("?")[0], p = pages[path];
  r.setHeader("x-version", v);
  if (!p) { r.writeHead(404, {"content-type": html}); return r.end("<h1>Not found</h1>"); }
  const error = (says) => { console.error(says); r.writeHead(500, {"content-type": html}); r.end("<h1>Error</h1>"); };
  if (p.throws) return error((p.says || "TypeError: total is undefined") + " (" + path + ")");
  if (Date.now() - born < pages.warming) return error("Error: still warming up");
  if (p.silent) return;
  if (p.asks) return require("http").get(p.asks, {headers: p.host ? {host: p.host} : {}}, a => { a.resume(); a.statusCode === 200 ? r.end("ok") : error("Error: the API answered " + a.statusCode); }).on("error", e => error("Error: " + e.message));
  if (pages.cold && !seen[path]) { seen[path] = 1; Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, pages.cold); }
  if (p.session && !/session=/.test(q.headers.cookie || "")) { r.writeHead(302, {location: "/login"}); return r.end(); }
  setTimeout(() => { r.writeHead(200, {"content-type": p.type || html}); r.end(p.body || "<h1>" + path + "</h1>"); }, p.ms || 0);
});
setTimeout(() => s.listen(8080, () => console.log("version " + v + " listens")), pages.late || 0);
process.on("SIGTERM", () => s.close(() => process.exit(0)));'

config() { # service, the change in Python on d
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); $2; print(json.dumps(d))" "${@:3}")
  api PUT "/services/$1/config?environment=$ENV" "$cfg" >/dev/null
}
# deploy starts a version: its name, and what changes from the good pages in Python on p.
deploy() { # service version [changes]
  local start
  start=$(python3 - "$2" "$APP" "${3:-pass}" <<'PY'
import json, shlex, sys
p = {path: {} for path in ("/", "/checkout", "/cart", "/login", "/old")}
p["/account"] = {"session": True}
exec(sys.argv[3])
print("exec node -e " + shlex.quote(sys.argv[2]) + " " + sys.argv[1] + " " + shlex.quote(json.dumps(p)))
PY
  )
  config "$1" 'd["deploy"]["startCommand"]=sys.argv[1]' "$start"
  DEP=$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')
}
field() { api GET "/deployments/$1" | python3 -c "import sys,json,datetime; d=json.load(sys.stdin)['deployment']; c=d.get('check') or {}; at=lambda k: datetime.datetime.fromisoformat(d[k]).timestamp(); print($2)"; }
logs() { api GET "/deployments/$1/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])'; }
ends() { # deployment status: waits for its end
  local st=""
  for _ in $(seq 1 1800); do # an app's image is a gigabyte, on whatever line this runs
    st=$(field "$1" 'd["status"]' 2>/dev/null || true) # Servera itself may be restarting
    case $st in
      "$2") return 0 ;;
      active | failed | crashed | cancelled | removed) logs "$1" | tail -15; fail "the deployment is $st, want $2: $(field "$1" 'd["statusDetail"]')" ;;
    esac
    sleep 0.5
  done
  fail "the deployment is still $st, want $2"
}
held() { # deployment, the sentence between "Not switched: " and ". Visitors…"
  ends "$1" failed
  expect "held back: $2" "$(field "$1" 'd["statusDetail"]')" "Not switched: $2. Visitors still have the version before."
  expect "  its check says held" "$(field "$1" 'c.get("result")')" held
}
passed() { # deployment, the log's line
  ends "$1" active
  holds "live: $2" "$(logs "$1")" "$2"
}
silent() { # deployment: nothing was opened, and nothing said about it
  expect "$2" "$(field "$1" '"check" in d') $(logs "$1" | grep -ciE 'opened|not checked' || true)" "False 0"
}

# ---- people -------------------------------------------------------------------------------

# A line for each page: when it was asked for, how long it took (ms), the status, the version, the path.
VISIT='const http = require("http"), [host, every, ...pages] = process.argv.slice(1), agent = new http.Agent({keepAlive: true});
let i = 0;
const open = (path, at, again) => {
  const done = (...a) => console.log(at, Date.now() - at, ...a, path);
  const q = http.get({host: "servera-edge", path, agent: again ? false : agent, headers: {host, cookie: "session=1"}, timeout: 20000}, r => {
    r.resume(); r.on("end", () => done(r.statusCode, r.headers["x-version"] || "-")); });
  q.on("timeout", () => q.destroy(new Error("no-answer-in-20-s")));
  // As a browser does: once more, on a new connection, when the one it kept was closed just then.
  q.on("error", e => q.reusedSocket && !again ? open(path, at, true) : done("ERR", (e.code || e.message).replace(/ /g, "-")));
};
setInterval(() => open(pages[i++ % pages.length], Date.now()), +every);'
visitor() { # name, site, every ms, pages…
  docker run -d --name "$NAME-visitor-$1" --network servera-system --init "$IMAGE" node -e "$VISIT" "${@:2}" >/dev/null
}
# Nobody was sent to a version that was held back, and nobody was sent away. WANTED: a version that was
# held back and then deployed anyway. A page that asks another service (good-asks) can fail while that
# one is switched, check or no check: a private connection that is open just then is cut.
unharmed() {
  local c
  for c in $(visitors); do docker logs "$c" 2>/dev/null | sed "s/^/${c##*-} /"; done | python3 -c '
import collections, sys
wanted, rows = sys.argv[1], [l.split() for l in sys.stdin]
rows = [(who, int(at), int(at) + int(took), status, version, path) for who, at, took, status, version, path in rows]
most = lambda rs: ", ".join("%d× %s %s %s" % (n, *k) for k, n in collections.Counter(r[3:] for r in rs).most_common(4))
bad = [r for r in rows if r[4].startswith("bad") and r[4] != wanted]
if bad: sys.exit("%d answers came from a version that was held back: %s" % (len(bad), most(bad)))
still = [r for r in rows if r[0] == "still" and (r[3] != "200" or r[2] - r[1] > 3000)]
odd = [r for r in rows if r[0] != "still" and r[3] not in ("200", "404") and not (r[4].startswith("good-asks") and r[5] == "/cart")]
own = [r for r in odd if not any(r[1] < s[2] + 10000 and s[1] < r[2] + 10000 for s in still)]
if own: sys.exit("%d requests went wrong: %s" % (len(own), most(own)))
print("visitors: %d answers so far, none from a version that was held back, " % (len(rows) - len(odd)) +
      ("none failed" if not odd else "%d failed while the site nobody deploys to stood still too" % len(odd)))' "${WANTED:-}" >"$WORK/visits" 2>&1 || fail "$(cat "$WORK/visits")"
  ok "$(cat "$WORK/visits")"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null || fail "sign in"
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
PROJECTS+=("$P")
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
site() { # name domain
  local id
  id=$(api POST "/projects/$P/services" "{\"name\":\"$1\",\"source\":{\"type\":\"image\",\"image\":\"$IMAGE\"}}" | json 'd["id"]')
  api POST "/services/$id/domains?environment=$ENV" "{\"hostname\":\"$2\",\"targetPort\":8080}" >/dev/null
  echo "$id"
}
T=$(api POST /tokens '{"name":"first-visitor-test","expiresInDays":1}')
TOKEN_ID=$(echo "$T" | json 'd["id"]')
SERVERA_TOKEN=$(echo "$T" | json 'd["token"]')
export SERVERA_URL=$URL SERVERA_TOKEN

# A key that looks like one, in two pieces: this file is no place for one either.
KEY="sk_""live_$(python3 -c 'import secrets,string; print("".join(secrets.choice(string.ascii_letters+string.digits) for _ in range(32)))')"
SCRIPT='p["/"]={"body":"<h1>Shop</h1><script src=\"/assets/app.js\"></script>"}; p["/assets/app.js"]={"type":"text/javascript","body":"window.pay=\"'$KEY'\""}'
SENTENCE="STRIPE_SECRET_KEY can be read in /assets/app.js"
[ -x "$CLI" ] || { ! wanted cli && ! wanted apps; } || fail "build the CLI first: make build-cli"

# ---------------------------------------------------------------------------------------------
if wanted good || wanted broken || wanted busy || wanted fine || wanted public; then
  step "A first version, and people who open its pages"
  SHOP=$(site shop "$HOST")
  STILL=$(site still "$NAME-still.localhost")
  api PATCH "/services/$SHOP/variables?environment=$ENV" "{\"set\":{\"STRIPE_SECRET_KEY\":\"$KEY\"}}" >/dev/null
  deploy "$STILL" still
  ends "$DEP" active
  deploy "$SHOP" good-1
  ends "$DEP" active
  silent "$DEP" "the first version has nothing to be compared with, and nothing is said"
  sleep 5 # the edge has its address
  visitor still "$NAME-still.localhost" 250 /
  for i in 1 2 3 4; do visitor "$i" "$HOST" 250 / /checkout "/checkout?step=$i" /cart /account /old; done
  sleep 12
  unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted good; then
  step "Good versions, with the check and without"
  with=() without=()
  for i in $(seq 1 "$ROUNDS"); do
    config "$SHOP" 'd["deploy"]["pageCheck"]=True'
    deploy "$SHOP" "good-with-$i"
    passed "$DEP" "Opened 5 pages on both versions: the same"
    with+=("$(field "$DEP" 'at("liveAt")-at("createdAt")')")
    CHECKED=$DEP
    config "$SHOP" 'd["deploy"]["pageCheck"]=False'
    deploy "$SHOP" "good-without-$i"
    ends "$DEP" active
    silent "$DEP" "live: switched off, nothing is opened"
    without+=("$(field "$DEP" 'at("liveAt")-at("createdAt")')")
  done
  config "$SHOP" 'd["deploy"]["pageCheck"]=True'
  { docker logs servera-server 2>&1 | grep '"first visit"' | tail -"$ROUNDS" || true; } >"$WORK/took"
  python3 - "$WORK/took" "$ROUNDS" "${with[@]}" "${without[@]}" <<'PY'
import json, statistics, sys
n, v = int(sys.argv[2]), [float(x) for x in sys.argv[3:]]
show = lambda x: "%.1f s (%s)" % (statistics.median(x), " ".join("%.1f" % i for i in sorted(x)))
print("  from the click to live, the median of %d: %s with the check, %s without" % (n, show(v[:n]), show(v[n:])))
ms = lambda t: float(t[:-2]) if t.endswith("ms") else float(t[:-1]) * 1000
took = sorted(ms(json.loads(l)["took"]) for l in open(sys.argv[1]))
if took: print("  the visit itself: %d ms (%s)" % (statistics.median(took), " ".join("%d" % t for t in took)))
PY
  expect "opened signed out and without a query" "$(field "$CHECKED" 'sorted((p["path"],p["before"],p["after"]) for p in c["pages"])')" \
    "[('/', 200, 200), ('/account', 302, 302), ('/cart', 200, 200), ('/checkout', 200, 200), ('/old', 200, 200)]"
  unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted broken; then
  step "Broken versions are held back"
  deploy "$SHOP" bad-throws 'p["/checkout"]={"throws":True}'
  held "$DEP" "/checkout answers 500 on the new version"
  echo "  known $(field "$DEP" '"%.1f" % (at("finishedAt")-at("createdAt"))') s after the click"
  expect "  the page, what it answered before and now" "$(field "$DEP" '[(p["path"],p["before"],p["after"],p["lines"][0]) for p in c["pages"] if p.get("broken")]')" "[('/checkout', 200, 500, 'TypeError: total is undefined (/checkout)')]"
  holds "  the log says what the app printed" "$(logs "$DEP")" "  │ TypeError: total is undefined (/checkout)"
  becomes "  its containers are gone" "" container "$DEP"
  state() { api GET "/projects/$P/canvas?environment=$ENV" | json '[(s["state"]["is"],s["state"].get("lastFailed"),s["state"].get("lastHeld")) for s in d["services"] if s["service"]["name"]=="shop"][0]'; }
  becomes "  the service is online, its last deploy was held back" "('online', True, True)" state
  need() { api GET /needs | json '[(r["title"],r["detail"],r["action"]["label"]) for r in d["rows"] if r["action"].get("projectId")=="'"$P"'"]'; }
  becomes "  one row in what needs someone" "[('The last deployment of shop was held back', '/checkout answers 500 on the new version. Visitors still have the version before.', 'See Why')]" need
  unharmed

  deploy "$SHOP" bad-silent 'p["/cart"]={"silent":True}'
  held "$DEP" "/cart answers nothing on the new version"
  echo "  known $(field "$DEP" '"%.1f" % (at("finishedAt")-at("createdAt"))') s after the click"

  # What a program prints can hold anything: a zero byte, which Postgres takes in no text, and a key.
  deploy "$SHOP" bad-prints 'p["/checkout"]={"throws":True,"says":"Error: \0 refused '"$KEY"'"}'
  held "$DEP" "/checkout answers 500 on the new version"
  expect "  what it printed, with the key's name in its place" "$(field "$DEP" '[p["lines"][0] for p in c["pages"] if p.get("broken")][0]')" 'Error:  refused ${STRIPE_SECRET_KEY} (/checkout)'
  PRINTED=$DEP

  deploy "$SHOP" bad-many 'p["/"]={"throws":True}; p["/cart"]={"throws":True}; p["/checkout"]={"throws":True}'
  held "$DEP" "/ answers 500 on the new version, and 2 other pages are broken too"

  deploy "$SHOP" bad-key "$SCRIPT"
  held "$DEP" "$SENTENCE"
  KEYED=$DEP
  # The settings have this test's start command, with the key in it: they are not looked at.
  { for d in "$DEP" "$PRINTED"; do
      field "$d" 'json.dumps([c, d["statusDetail"]])'; logs "$d"
      docker exec servera-db psql -U servera -Atc "SELECT page_check, status_detail FROM deployments WHERE id='$d'"
    done
    docker logs servera-server 2>&1; docker logs servera-agent 2>&1; } >"$WORK/said"
  expect "  the key itself is nowhere: not in the answer, the log, the database or what Servera prints" "$(grep -cF "$KEY" "$WORK/said" || true)" 0

  deploy "$SHOP" bad-env 'p["/.env"]={"body":"NODE_ENV=production\nSTRIPE_SECRET_KEY='"$KEY"'\n"}'
  held "$DEP" "STRIPE_SECRET_KEY can be read in /.env"

  deploy "$SHOP" bad-git 'p["/.git/config"]={"type":"text/plain","body":"[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = https://example.com/shop.git\n"}'
  held "$DEP" "the source code can be read in /.git"
  unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted busy; then
  step "A version is broken, and Servera is busy with itself"
  opened() { # waits until the broken page of a deployment was opened once
    local c
    for _ in $(seq 1 600); do
      c=$(container "$DEP")
      [ -z "$c" ] || [[ "$(docker logs "$c" 2>&1)" != *TypeError* ]] || return 0
      sleep 0.1
    done
    fail "nobody opened the broken page"
  }
  deploy "$SHOP" bad-agent 'p["/checkout"]={"throws":True}'
  opened
  docker restart -t 0 servera-agent >/dev/null
  ok "the agent restarted while it opened the pages"
  held "$DEP" "/checkout answers 500 on the new version"

  deploy "$SHOP" bad-quiet 'p={path: {"silent": True} for path in p}'
  sleep 6
  docker restart -t 0 servera-agent >/dev/null
  ok "the agent restarted while it waited for a version that answers nothing"
  ends "$DEP" failed
  holds "  held back all the same" "$(field "$DEP" 'd["statusDetail"]')" "answers nothing on the new version"

  deploy "$SHOP" bad-server 'p["/checkout"]={"throws":True}'
  opened
  docker restart -t 0 servera-server >/dev/null
  ok "Servera restarted while the pages were opened"
  held "$DEP" "/checkout answers 500 on the new version"

  deploy "$SHOP" bad-cancelled 'p["/checkout"]={"throws":True}'
  opened
  api POST "/deployments/$DEP/cancel" >/dev/null
  sleep 8
  expect "cancelled while the pages were opened: cancelled it is" "$(field "$DEP" 'd["status"], "check" in d')" "cancelled False"
  unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted fine; then
  step "Good versions that look a little broken are not held back"
  deploy "$SHOP" good-slow 'p["/slow"]={"ms":7000}'
  passed "$DEP" "Opened 5 pages on both versions: the same"
  for i in 1 2 3; do visitor "slow$i" "$HOST" 1500 /slow; done # three addresses, as with every page
  sleep 14
  deploy "$SHOP" good-changed 'p["/slow"]={"ms":7000}; del p["/old"]; p["/cart"]={"body":"<h1>An error occurred</h1>"}'
  passed "$DEP" "/old not found now"
  holds "  its line counts what was not compared" "$(logs "$DEP")" "Opened 5 pages on both versions: /old not found now. Not compared for want of time: 1"
  expect "  the slow one was not compared, the gone one is a note, one that says error is as good as any" \
    "$(field "$DEP" 'sorted((p["path"],p["before"],p["after"],p.get("note","")) for p in c["pages"] if p["path"] in ("/slow","/old","/cart"))')" \
    "[('/cart', 200, 200, ''), ('/old', 200, 404, 'Not found now.'), ('/slow', 0, 200, 'Not compared: the version before took too long.')]"
  unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted cold; then
  step "Good versions that are slow to start, and the way back from a bad one"
  # One request at a time, and a second for the first opening of each page, as many a framework does.
  deploy "$SHOP" good-cold 'p["cold"]=1000'
  passed "$DEP" "on both versions: the same"
  deploy "$SHOP" good-warming 'p["warming"]=8000'
  passed "$DEP" "answered 500 at first"
  sleep 12 # until it serves, and has warmed up for whoever opens it
  API=$(api POST "/projects/$P/services" "{\"name\":\"prices\",\"source\":{\"type\":\"image\",\"image\":\"$IMAGE\"}}" | json 'd["id"]')
  config "$API" 'd["networking"]["port"]=8080'
  deploy "$API" good-api-1
  ends "$DEP" active
  deploy "$SHOP" good-asks 'p["/cart"]={"asks":"http://prices:8080/checkout"}'
  passed "$DEP" "on both versions: the same"
  # A push to a repository of both: the site is ready long before the API it needs.
  deploy "$API" good-api-2 'p["/v2"]={}; p["late"]=25000'
  APIDEP=$DEP
  deploy "$SHOP" good-asks-2 'p["/cart"]={"asks":"http://prices:8080/v2"}'
  passed "$DEP" "Waiting for prices, then looking again"
  ends "$APIDEP" active
  unharmed

  # The site's own public address leads to the version before until the switch.
  deploy "$SHOP" good-asks-itself 'p["/v3"]={}; p["/cart"]={"asks":"http://servera-edge/v3","host":"'"$HOST"'"}'
  passed "$DEP" "/cart answers 500, but asks its own address for /v3"
  unharmed

  BACK=$(site back "$NAME-back.localhost")
  deploy "$BACK" good-1
  ends "$DEP" active
  GOOD=$DEP
  config "$BACK" 'd["deploy"]["pageCheck"]=False'
  deploy "$BACK" hangs 'p={path: {"silent": True} for path in p}'
  ends "$DEP" active
  DEP=$(api POST "/deployments/$GOOD/redeploy?rollback=true" | json 'd["id"]')
  ends "$DEP" active
  expect "back to a version that was live: nothing is opened first" "$(field "$DEP" 'c["why"],c["pages"]')" "It was live before. []"
  TOOK=$(field "$DEP" '"%.1f" % (at("liveAt")-at("createdAt"))')
  python3 -c "import sys; sys.exit(float('$TOOK') > 10)" || fail "the way back from a version that hangs took $TOOK s"
  ok "  live after $TOOK s"
fi

# ---------------------------------------------------------------------------------------------
if wanted secrets; then
  step "Secrets everybody can read"
  VAULT=$(site vault "$NAME-vault.localhost")
  vary() { api PATCH "/services/$VAULT/variables?environment=$ENV" "$1" >/dev/null; }
  random() { python3 -c 'import secrets; print(secrets.token_urlsafe(30))'; }
  shows() { echo 'p["/"]={"ms":'"${2:-0}"',"body":"<script src=/app.js></script>"}; p["/app.js"]={"type":"text/javascript","body":"window.k=\"'"$1"'\""}'; }
  rows() { api GET /needs | json '[(r["title"],r["detail"]) for r in d["rows"] if r["action"].get("projectId")=="'"$P"'" and "vault" in r["title"]]'; }
  leaks() { field "$DEP" '[(l["name"],l.get("before",False)) for l in c.get("leaks",[])]'; }
  OLD=$(random) NEW=$(random) MAIL=$(random)
  vary "{\"set\":{\"SIGNING_KEY\":\"$OLD\"}}"
  deploy "$VAULT" always "$(shows "$OLD")"
  ends "$DEP" active
  becomes "readable from the first version on: it is live, and there is a row" "[('vault shows everybody a secret', 'SIGNING_KEY can be read in /app.js.')]" rows
  holds "  and a line in its log" "$(logs "$DEP")" "warning: SIGNING_KEY can be read in /app.js"
  deploy "$VAULT" still "$(shows "$OLD")"
  ends "$DEP" active
  expect "the next version shows it too: nothing is held back for it" "$(leaks)" "[('SIGNING_KEY', True)]"
  vary "{\"set\":{\"SIGNING_KEY\":\"$NEW\"}}"
  deploy "$VAULT" bad-replaced "$(shows "$NEW")"
  held "$DEP" "SIGNING_KEY can be read in /app.js"
  deploy "$VAULT" fixed "$(shows nothing 6000)"
  ends "$DEP" active
  becomes "a version without it: the row is gone" "[]" rows
  vary "{\"set\":{\"EMAIL_ID\":\"$MAIL\"},\"seal\":[\"EMAIL_ID\"]}"
  deploy "$VAULT" bad-sealed "$(shows "$MAIL")"
  held "$DEP" "EMAIL_ID can be read in /app.js" # sealed is secret enough; and the front page before took 6 s
fi

# ---------------------------------------------------------------------------------------------
if wanted cli; then
  step "The command line, and Deploy Anyway"
  AT=(--project "$NAME" --environment production --service desk)
  DESK=$NAME-desk.localhost
  DESKID=$(api POST "/projects/$P/services" '{"name":"desk"}' | json 'd["id"]')
  api POST "/services/$DESKID/domains?environment=$ENV" "{\"hostname\":\"$DESK\",\"targetPort\":8080}" >/dev/null
  mkdir "$WORK/desk"
  printf '%s' "$APP" >"$WORK/desk/app.js"
  cat >"$WORK/desk/Dockerfile" <<DOCKER
FROM $IMAGE
WORKDIR /app
COPY . .
CMD ["sh", "-c", "exec node -e \"\$(cat app.js)\" \"\$(cat version)\" \"\$(cat pages.json)\""]
DOCKER
  up() { # version, pages: servera up of a folder with a Dockerfile, its output in $WORK/up
    printf '%s' "$1" >"$WORK/desk/version"
    printf '%s' "$2" >"$WORK/desk/pages.json"
    (cd "$WORK/desk" && "$CLI" up "${AT[@]}" --ci) >"$WORK/up" 2>&1
  }
  code() { "$@" && echo 0 || echo $?; }
  answers() { curl -s -o /dev/null -m 5 -w '%{http_code}' --resolve "$DESK:80:127.0.0.1" "http://$DESK/" || true; }

  up good-1 '{"/":{}}' || { tail -30 "$WORK/up"; fail "servera up"; }
  becomes "servera up: a site built from a Dockerfile is live" 200 answers
  expect "servera up of a broken one: the exit code" "$(code up bad-1 '{"/":{"throws":true}}')" 1
  expect "  its last lines" "$(tail -2 "$WORK/up")" "✖ Not switched: / answers 500 on the new version. Visitors still have the version before.
Deploy it all the same: servera redeploy --anyway"
  expect "  the sentence stands there once" "$(grep -c "Not switched" "$WORK/up")" 1
  holds "  and what the app printed" "$(cat "$WORK/up")" "TypeError: total is undefined (/)"
  holds "  the list says so" "$("$CLI" deployment list "${AT[@]}" | sed -n 2p)" "Held back"
  again() { "$CLI" redeploy "${AT[@]}" --yes --json >"$WORK/redeploy" 2>/dev/null; }
  expect "servera redeploy --json of it: the exit code, and the page with both answers" \
    "$(code again) $(json '[(p["path"],p["before"],p["after"]) for p in d["check"]["pages"] if p.get("broken")]' <"$WORK/redeploy")" "1 [('/', 200, 500)]"
  expect "visitors still have the version before" "$(answers)" 200
  T0=$(now)
  "$CLI" redeploy "${AT[@]}" --yes --anyway >"$WORK/anyway" 2>&1 || { cat "$WORK/anyway"; fail "servera redeploy --anyway"; }
  ok "servera redeploy --anyway: live after $((($(now) - T0) / 1000)) s"
  holds "  nothing was built" "$(cat "$WORK/anyway")" "nothing to build"
  holds "  the log says it was not checked" "$(cat "$WORK/anyway")" "Deployed without the check."
  becomes "  as somebody wanted" 500 answers
  DEP=$(api GET "/services/$DESKID/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]')
  expect "  the activity log says so" "$(docker exec servera-db psql -U servera -Atc "SELECT data->>'unchecked' FROM audit_log WHERE action='deployment.redeploy' AND data->>'unchecked' IS NOT NULL AND created_at > now() - interval '5 minutes' ORDER BY created_at DESC LIMIT 1")" true

  up good-2 '{"/":{"throws":true},"/new":{}}' || { tail -30 "$WORK/up"; fail "a page that is broken on both versions held a deploy"; }
  holds "a page that is broken on both versions holds nothing" "$(cat "$WORK/up")" "/ does not work on the version before either"
fi

# ---------------------------------------------------------------------------------------------
if wanted public; then
  step "A key that is meant to be public"
  if [ -z "${KEYED:-}" ]; then
    deploy "$SHOP" bad-key "$SCRIPT"
    held "$DEP" "$SENTENCE"
    KEYED=$DEP
  fi
  api POST "/services/$SHOP/public-variables" '{"name":"STRIPE_SECRET_KEY"}' >/dev/null
  DEP=$(api POST "/deployments/$KEYED/redeploy?rollback=true" | json 'd["id"]')
  passed "$DEP" "on both versions"
  expect "  it holds nothing back any more" "$(field "$DEP" 'c["result"], c.get("leaks")')" "passed None"
  expect "  and is read back with the variables" "$(api GET "/services/$SHOP/variables?environment=$ENV" | json 'd["public"]')" "['STRIPE_SECRET_KEY']"
  WANTED=bad-key unharmed
fi

# ---------------------------------------------------------------------------------------------
if wanted old && [ -n "${OLD_AGENT_IMAGE:-}" ] && [ -n "${COMPOSE:-}" ]; then
  step "An agent from before the feature"
  OLD=$(site old-agent "$NAME-old.localhost")
  deploy "$OLD" good-1
  ends "$DEP" active
  SERVERA_AGENT_IMAGE=$OLD_AGENT_IMAGE $COMPOSE up -d --no-build --no-deps servera-agent >/dev/null 2>&1
  sleep 8
  deploy "$OLD" bad-1 'p["/"]={"throws":True}'
  passed "$DEP" "Pages not checked. The server local runs an older Servera: upgrade it to have deploys checked there."
  expect "  its check says skipped" "$(field "$DEP" 'c.get("result")')" skipped
  $COMPOSE up -d --no-build --no-deps servera-agent >/dev/null 2>&1
  sleep 8
elif wanted old; then
  echo "  (an agent from before the feature: not tried, OLD_AGENT_IMAGE and COMPOSE are not set)"
fi

# ---------------------------------------------------------------------------------------------
if wanted apps && [ -n "$EXAMPLES$TEMPLATES" ]; then
  step "Real apps, deployed twice"
  for ex in $EXAMPLES; do
    cp -R "$ROOT/examples/$ex" "$WORK/$ex"
    ID=$(api POST "/projects/$P/services" "{\"name\":\"$ex\"}" | json 'd["id"]')
    api POST "/services/$ID/domains?environment=$ENV" '{}' >/dev/null
    for round in 1 2; do
      echo "$round" >"$WORK/$ex/round.txt"
      (cd "$WORK/$ex" && "$CLI" up --project "$NAME" --environment production --service "$ex" --ci) >"$WORK/up" 2>&1 || { tail -30 "$WORK/up"; fail "example $ex, round $round"; }
    done
    DEP=$(api GET "/services/$ID/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]')
    expect "example $ex" "$(field "$DEP" 'c.get("result")') $(logs "$DEP" | grep Opened)" "passed Opened / on both versions: the same"
  done
  for key in $TEMPLATES; do
    RES=$(api POST /projects "{\"name\":\"$NAME-$key\"}")
    TP=$(echo "$RES" | json 'd["project"]["id"]')
    TE=$(echo "$RES" | json 'd["environment"]["id"]')
    PROJECTS+=("$TP")
    api POST "/projects/$TP/stacks/$key?environment=$TE" >/dev/null || fail "template $key"
    for _ in $(seq 1 400); do
      ALL=$(api GET "/projects/$TP/canvas?environment=$TE" | json '" ".join(sorted({(s.get("deployment") or {}).get("status","none") for s in d["services"]}))')
      case $ALL in active) break ;; *failed* | *crashed*) fail "template $key is $ALL" ;; esac
      sleep 2
    done
    [ "$ALL" = active ] || fail "template $key is $ALL"
    api GET "/projects/$TP/canvas?environment=$TE" | json '"\n".join(s["service"]["id"]+" "+s["service"]["name"] for s in d["services"] if s["service"]["kind"]=="app" and s.get("domains"))' >"$WORK/apps"
    while read -r id name; do
      DEP=$(api GET "/services/$id/deployments?environment=$TE&limit=1" </dev/null | json 'd[0]["id"]')
      DEP=$(api POST "/deployments/$DEP/redeploy" </dev/null | json 'd["id"]')
      ends "$DEP" active </dev/null
      ok "template $key, $name: $(field "$DEP" 'c.get("result", "live, and nothing to compare: it has a volume")' </dev/null) $(logs "$DEP" </dev/null | grep Opened || true)"
    done <"$WORK/apps"
  done
  # Umami again, with people on its pages: another release, and back to the newest.
  if [ -n "$RELEASES" ] && [ "${key:-}" = umami ]; then
    read -r id name <"$WORK/apps"
    ENV=$TE
    SITE=$(api GET "/services/$id/domains?environment=$TE" | json 'd[0]["hostname"]')
    for i in 1 2 3; do visitor "umami$i" "$SITE" 500 / /login /dashboard /websites /api/heartbeat /script.js; done
    sleep 20
    for image in $RELEASES; do
      config "$id" 'd["source"]["image"]=sys.argv[1]' "$image"
      DEP=$(api POST "/services/$id/deployments?environment=$TE" | json 'd["id"]')
      ends "$DEP" active
      N=$(field "$DEP" 'sum(1 for p in c["pages"] if p["before"] and p["after"])')
      [ "$N" -ge 4 ] || fail "only $N pages of umami were compared: $(logs "$DEP" | grep Opened)"
      ok "$name ${image##*:}: $(logs "$DEP" | grep Opened)"
    done
  fi
fi

printf '\n\033[1;32mThe first visitor of every deploy was Servera.\033[0m\n'
