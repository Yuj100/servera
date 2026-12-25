#!/usr/bin/env bash
# End-to-end test of cron jobs that send a request (ADR 0118) against a running Servera (default: the
# local dev stack). A small server in the same project is called over the private network, and says back
# what it got:
#   1. method, headers, body and variables arrive as they were written, quotes and all;
#   2. the schedule sends it by itself;
#   3. a status of 400 or more, a redirect, an answer that is late and a Retry-After of an hour fail the
#      run, and a retry after a 503 makes it succeed;
#   4. an answer of one long line keeps its end and its status;
#   5. a variable that spoils the request fails the deployment, and is named without its value;
#   6. a redeploy sends the request as it is now, not as it was;
#   7. `servera add --url` runs in one environment of two;
#   8. on another server than the one it calls, a pre-deploy command finds it too.
#
# With several servers, the job and the server it calls are on different ones (ADR 0028).
#
# Usage: make build-cli && scripts/cron-request-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
CLI=${SERVERA_CLI:-$(cd "$(dirname "$0")/.." && pwd)/bin/servera}
WORK=$(mktemp -d)
JAR=$WORK/cookies
PID=""
TOKEN_ID=""
NAME="cron-request-test-$(date +%s)"

api() { # method path [json]
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}
}
cleanup() {
  [ -z "$TOKEN_ID" ] || api DELETE "/tokens/$TOKEN_ID" >/dev/null || true
  if [ -n "$PID" ] && [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    api DELETE "/projects/$PID" "{\"confirmName\":\"$NAME\"}" >/dev/null || true
  fi
  rm -f "$JAR"
}
trap cleanup EXIT
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
ok() { echo "✔ $*"; }
fail() { echo "✖ $*" >&2; exit 1; }

deploy() { # service [expected status]: deploys it and waits for the end
  local dep st want=${2:-active}
  dep=$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 120); do
    st=$(api GET "/deployments/$dep" | json 'd.get("deployment", d)["status"]')
    [ "$st" = "$want" ] && { DEP=$dep; return 0; }
    case $st in active | failed | crashed) fail "the deployment is $st, not $want: $(api GET "/deployments/$dep")" ;; esac
    sleep 1
  done
  fail "the deployment did not become $want"
}
configure() { # service request-json [schedule]
  api PUT "/services/$1/config?environment=$ENV" "$(python3 -c '
import json, sys
print(json.dumps({"source": {"type": "http", "request": json.loads(sys.argv[1])}, "build": {}, "networking": {}, "backup": {},
                  "deploy": {"cronSchedule": sys.argv[2]}}))' "$2" "${3:-0 0 1 1 *}")" >/dev/null
}
run() { # service status: runs it by hand and leaves the finished run in RUN
  local before st=""
  before=$(api GET "/services/$1/cron-runs?environment=$ENV" | json '" ".join(r["id"] for r in d["runs"])')
  api POST "/services/$1/cron/run?environment=$ENV" >/dev/null
  for _ in $(seq 1 90); do
    RUN=$(api GET "/services/$1/cron-runs?environment=$ENV" |
      json "json.dumps(next((r for r in d['runs'] if r['trigger'] == 'manual' and r['id'] not in '$before'), {'status': 'running'}))")
    st=$(json 'd["status"]' <<<"$RUN")
    [ "$st" = running ] || break
    sleep 1
  done
  [ "$st" = "$2" ] || fail "the run is $st, not $2: $(head -c 1500 <<<"$RUN")"
}
says() { # python expression over the run r and the called server's answer a
  python3 -c '
import json, sys
r = json.load(sys.stdin)
try: a = json.loads(r["output"].splitlines()[0])
except (ValueError, IndexError): a = {}
sys.exit(0 if eval(sys.argv[1]) else 1)' "$1" <<<"$RUN" || fail "$2: $(head -c 1500 <<<"$RUN")"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(json 'd["project"]["id"]' <<<"$P")
ENV=$(json 'd["environment"]["id"]' <<<"$P")

# Two servers to put them on, or the only one twice.
read -r HERE THERE < <(api GET /nodes | json '" ".join((lambda n: [n[0], n[-1]])([x["id"] for x in d if x.get("online") and x.get("schedulable", True)]))')

cat >"$WORK/target.py" <<'PY'
import http.server, json, time
hits = {}
class H(http.server.BaseHTTPRequestHandler):
    def any(self):
        path = self.path.split("?")[0]
        hits[path] = hits.get(path, 0) + 1
        got = {"method": self.command, "path": self.path, "headers": {k.lower(): v for k, v in self.headers.items()},
               "body": self.rfile.read(int(self.headers.get("Content-Length") or 0)).decode(), "hits": hits}
        code, extra, out = 200, {}, json.dumps(got)
        if path == "/flaky" and hits[path] % 3: code = 503
        if path == "/broken": code, out = 500, "it is broken"
        if path == "/moved": code, extra = 302, {"Location": "/echo"}
        if path == "/later": code, extra = 503, {"Retry-After": "3600"}
        if path == "/slow": time.sleep(20)
        if path == "/long": out = "x" * 70000 + "THE-END"
        if path == "/huge": out = "y" * 1500000 + "THE-END"
        self.send_response(code)
        for k, v in {**extra, "Content-Length": str(len(out.encode()))}.items(): self.send_header(k, v)
        self.end_headers()
        self.wfile.write(out.encode())
    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = any
http.server.ThreadingHTTPServer(("0.0.0.0", 8080), H).serve_forever()
PY
TARGET=$(api POST "/projects/$PID/services" '{"name":"target","nodeId":"'"$HERE"'","source":{"type":"image","image":"python:3.13-alpine"},"startCommand":"exec python -u -c \"$TARGET_CODE\""}' | json 'd["id"]')
api PATCH "/services/$TARGET/variables?environment=$ENV" "$(python3 -c '
import json, sys
print(json.dumps({"set": {"TARGET_CODE": open(sys.argv[1]).read()}}))' "$WORK/target.py")" >/dev/null
deploy "$TARGET"
AT=http://target.servera.internal:8080

# 1. What arrives.
JOB=$(api POST "/projects/$PID/services" "{\"name\":\"job\",\"nodeId\":\"$THERE\",\"source\":{\"type\":\"http\",\"request\":{\"url\":\"$AT/echo\"}},\"cronSchedule\":\"0 0 1 1 *\"}" | json 'd["id"]')
api PATCH "/services/$JOB/variables?environment=$ENV" '{"set":{"TOKEN":"it'"'"'s $(id) `id` \"secret\"","PART":"a&b=1","SPOILT":"x y\n"}}' >/dev/null
configure "$JOB" "{\"url\":\"$AT/echo?q=\${{PART}}\",\"method\":\"POST\",\"headers\":[\"Authorization: Bearer \${{TOKEN}}\",\"X-Two: a: b\"],\"body\":\"{\\\"it's\\\": \\\"\$(id) \\\\\\\\ é\\\"}\"}"
deploy "$JOB"
run "$JOB" succeeded
says 'a["method"] == "POST" and a["path"] == "/echo?q=a&b=1" and a["headers"]["authorization"] == "Bearer it'"'"'s $(id) `id` \"secret\"" and a["headers"]["x-two"] == "a: b"' "method, URL or headers did not arrive as written"
says 'json.loads(a["body"]) == {"it'"'"'s": "$(id) \\ é"} and a["headers"]["content-type"] == "application/json" and "HTTP 200" in r["output"]' "the body did not arrive as written"
ok "method, headers, body and variables arrive as they were written"
configure "$JOB" "{\"url\":\"$AT/echo\",\"method\":\"PUT\"}"
# 6, on the way: a redeploy of what runs sends the request as it is saved now.
api POST "/deployments/$DEP/redeploy" >/dev/null
for _ in $(seq 1 60); do
  [ "$(api GET "/services/$JOB/deployments?environment=$ENV&limit=1" | json 'd[0]["id"] != "'"$DEP"'" and d[0]["status"] == "active"')" = True ] && break
  sleep 1
done
run "$JOB" succeeded
says 'a["method"] == "PUT" and a["headers"]["content-length"] == "0" and "content-type" not in a["headers"] and "authorization" not in a["headers"]' "the redeploy sent the old request, or an empty body was sent wrongly"
ok "a redeploy sends the request as it is now, and an empty body says so"

# 2. By itself.
configure "$JOB" "{\"url\":\"$AT/echo\"}" "* * * * *"
deploy "$JOB"
for _ in $(seq 1 75); do
  by=$(api GET "/services/$JOB/cron-runs?environment=$ENV" | json 'any(r["trigger"] == "schedule" and r["status"] == "succeeded" for r in d["runs"])')
  [ "$by" = True ] && break
  sleep 1
done
[ "$by" = True ] || fail "the schedule sent nothing: $(api GET "/services/$JOB/cron-runs?environment=$ENV" | head -c 1500)"
ok "the schedule sends it"

# 3 and 4. How it can end.
try() { # request-json status expression what
  configure "$JOB" "$1"
  deploy "$JOB"
  run "$JOB" "$2"
  says "$3" "$4"
  ok "$4"
}
try "{\"url\":\"$AT/broken\"}" failed '"it is broken" in r["output"] and "HTTP 500" in r["output"]' "an error status fails the run and shows the answer"
try "{\"url\":\"$AT/moved\"}" failed '"HTTP 302" in r["output"]' "a redirect fails the run"
try "{\"url\":\"$AT/slow\",\"timeoutSeconds\":2}" failed '"timed out" in r["output"]' "a late answer fails the run"
try "{\"url\":\"$AT/flaky\",\"retries\":3}" succeeded '"HTTP 200" in r["output"]' "a retry makes it after two 503s"
try "{\"url\":\"$AT/later\",\"retries\":3}" failed '"HTTP 503" in r["output"]' "a Retry-After of an hour is not waited for"
try "{\"url\":\"$AT/long\"}" succeeded '"THE-END" in r["output"] and "HTTP 200" in r["output"]' "a line of 70 KB keeps its end and the status"
try "{\"url\":\"$AT/huge\"}" succeeded '"THE-END" in r["output"] and "HTTP 200" in r["output"]' "a line of 1.5 MB keeps its end and the status"

# 5. A variable that spoils it.
configure "$JOB" "{\"url\":\"$AT/echo?q=\${{SPOILT}}\"}"
why=$( (deploy "$JOB" failed; api GET "/deployments/$DEP") )
grep -q 'uses ${{SPOILT}} in its URL' <<<"$why" || fail "the variable is not named: $why"
grep -q 'x y' <<<"$why" && fail "its value is told: $why"
ok "a variable that spoils the URL is named, not told"

# 7. One environment of two.
STAGING=$(api POST "/projects/$PID/environments" '{"name":"staging"}' | json 'd.get("environment", d)["id"]')
TOKEN=$(api POST /tokens '{"name":"cron-request-test"}')
TOKEN_ID=$(json 'd.get("apiToken", d)["id"]' <<<"$TOKEN")
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1 SERVERA_URL=$URL
SERVERA_TOKEN=$(json 'd["token"]' <<<"$TOKEN")
export SERVERA_TOKEN
(cd "$WORK" && "$CLI" add --url "$AT/echo" --cron "0 0 1 1 *" -s once -p "$PID" -e staging) >"$WORK/add.log" 2>&1 || fail "servera add: $(cat "$WORK/add.log")"
ONCE=$(api GET "/projects/$PID/canvas?environment=$STAGING" | json 'next(s["service"]["id"] for s in d["services"] if s["service"]["name"] == "once")')
[ "$(api GET "/services/$ONCE/deployments?environment=$STAGING" | json 'len(d)')" = 1 ] || fail "it was not deployed in staging: $(cat "$WORK/add.log")"
[ "$(api GET "/services/$ONCE/deployments?environment=$ENV" | json 'len(d)')" = 0 ] || fail "it was deployed in production too"
ok "servera add --url runs in the one environment it was asked for"

# 8. Before anything else of the project runs on a server.
BEFORE=$(api POST "/projects/$PID/services" "{\"name\":\"before\",\"nodeId\":\"$THERE\",\"source\":{\"type\":\"image\",\"image\":\"alpine:3.22\"}}" | json 'd["id"]')
api DELETE "/services/$JOB" '{"confirmName":"job"}' >/dev/null
api PUT "/services/$BEFORE/config?environment=$ENV" "{\"source\":{\"type\":\"image\",\"image\":\"alpine:3.22\"},\"build\":{},\"networking\":{},\"backup\":{},\"deploy\":{\"preDeployCommand\":\"wget -T 5 -qO- $AT/echo\",\"startCommand\":\"sleep 3600\"}}" >/dev/null
deploy "$BEFORE"
ok "a pre-deploy command reaches a service on another server"
echo "cron request test passed"
