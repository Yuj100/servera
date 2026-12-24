#!/usr/bin/env bash
# Automatic takeover (ADR 0033) on real servers, under the three faults only the simulation had met:
# a server that freezes and wakes, a link cut one way, a lossy and slow link. The same three servers,
# and the same settings, as scripts/takeover-real-test.sh:
#
#   PANEL=https://servera.example.com OWNER_EMAIL=... OWNER_PASSWORD_FILE=... \
#   HOSTS="cp-node=203.0.113.1 db-node=203.0.113.2 witness=203.0.113.3" \
#   PRIMARY=db-node STANDBY=cp-node WITNESS=witness \
#   [ROUNDS=3] [FAULTS="freeze one-way lossy"] [LOGS=folder] scripts/takeover-faults-test.sh
#
#   freeze    every container on the database's server (database, agent, voter, mesh, writer) stops at
#             once for FREEZE s, longer than the lease and the takeover, and wakes. Three times: with
#             a kernel that goes on answering for them; silent on the mesh, as a frozen machine
#             is; and with an agent that wakes 15 s after the database it is to stop.
#             The standby takes over during it; awake, the old database acknowledges nothing and is
#             stopped.
#   one-way   packets of the mesh are dropped one way for ONE_WAY s, longer than a WireGuard session
#             lives: database → standby, standby → database, database → witness, witness → database.
#             A majority hears the database throughout, so there is no takeover; without its standby
#             the database commits alone, without the witness nothing changes.
#   lossy     every server's mesh loses LOSS % and adds DELAY ± JITTER ms, each way, for LOSSY s.
#             Whether the standby takes over depends on what gets through; either way the rest holds.
#
# In each, two writers commit through the database's name, and four clients in each database's own
# container commit straight into it: what they were told is kept outside the database. Then: every
# acknowledged commit is there, somebody was told of one at least every 120 s, no two servers
# acknowledged commits in turns, one server runs the database, and it is in sync with a standby again
# (a new one after a takeover).
#
# Every fault undoes itself on its server (scripts/lib/takeover-fault.sh) and leaves SSH alone. The
# freeze stops every container on the server, other projects' too: only for servers kept for tests.
#
# A freeze here is not a whole machine's: the kernel, Docker and SSH go on, and the clocks with them.
# A paused virtual machine may wake with a monotonic clock that stood still, and then learns from the
# register, not from its own clock, that it was replaced.
set -euo pipefail

: "${PANEL:?}" "${TOKEN_FILE:-${OWNER_PASSWORD_FILE:?set TOKEN_FILE, or OWNER_EMAIL and OWNER_PASSWORD_FILE}}" "${HOSTS:?}" "${PRIMARY:?}" "${STANDBY:?}" "${WITNESS:?}"
cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib/real-cluster.sh
. scripts/lib/real-cluster.sh
ROUNDS=${ROUNDS:-3}
FAULTS=${FAULTS:-freeze one-way lossy}
FREEZE=${FREEZE:-120} ONE_WAY=${ONE_WAY:-200} LOSSY=${LOSSY:-300}
LOSS=${LOSS:-15} DELAY=${DELAY:-300} JITTER=${JITTER:-100}
LOGS=${LOGS:-$(mktemp -d)}
mkdir -p "$LOGS"
WORK=$(mktemp -d)
# shellcheck disable=SC2034 # used by scripts/lib/real-cluster.sh
JAR=$WORK/jar
PID="" NAME="" CASE="" PG="" SB="" WRITER="" SINCE=""
FAULT=/usr/local/sbin/servera-test-fault
cleanup() {
  local n
  [ -n "$CASE" ] && { collect || true; }
  for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do on "$n" "[ ! -x $FAULT ] || $FAULT clear" || true; done
  [ -n "${NS:-}" ] && api PATCH "/nodes/$NS" '{"schedulable":true}' >/dev/null 2>&1 || true
  [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" = 1 ] || delete_project || true
  rm -rf "$WORK"
}
trap cleanup EXIT
trap 'printf "\033[31m✖ stopped at line %s: %s\033[0m\n" "$LINENO" "$BASH_COMMAND" >&2' ERR

delete_project() {
  [ -n "$PID" ] || return 0
  api DELETE "/projects/$PID" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null
  PID=""
}
# collect: what was acknowledged, by whom and when, and what every part said, into LOGS.
collect() {
  local n d=$LOGS/$CASE
  mkdir -p "$d"
  for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do
    on "$n" "cat /run/servera-test-fault/fault.log 2>/dev/null" > "$d/$n.fault" || true
    on "$n" "docker logs --since $SINCE servera-agent 2>&1" > "$d/$n.agent" || true
  done
  for n in "$PRIMARY" "$STANDBY"; do
    on "$n" "cat /run/servera-test-fault/probe.log 2>/dev/null" > "$d/$n.probe" || true
    # shellcheck disable=SC2029
    on "$n" "for c in \$(docker ps -aq --filter label=dev.servera.service=$WRITER); do docker logs -t \$c 2>&1; done" > "$d/$n.writer" || true
    on "$n" "for s in $PG $SB; do for c in \$(docker ps -aq --filter label=dev.servera.service=\$s); do docker logs -t \$c 2>&1; done; done" > "$d/$n.postgres" || true
  done
  on "$STANDBY" "docker logs --since $SINCE servera-server 2>&1" > "$d/control-plane" || true
}
epoch() { tk "$PG" '["epoch"]' 2>/dev/null || true; }
runs() { sure "$1" "docker ps -q --filter label=dev.servera.service=$PG | wc -l" | tr -d ' '; }
fault() { local n=$1; shift; sure "$n" "$FAULT $*" || fail "the fault was not made on $n"; }
# undone NODE SECONDS: the fault on NODE undid itself within SECONDS.
undone() {
  local _
  for _ in $(seq 1 "$2"); do sure "$1" "grep -q ^undone /run/servera-test-fault/fault.log" && return 0; sleep 1; done
  fail "the fault on $1 did not undo itself"
}
fault_log() { sure "$1" "cat /run/servera-test-fault/fault.log"; }
all_online() {
  local n up _
  for _ in $(seq 1 60); do
    up=1
    for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do [ "$(online "$n" 2>/dev/null)" = True ] || up=0; done
    [ $up = 1 ] && return 0
    sleep 5
  done
  fail "not every server is online again"
}

# (Files, not here-documents in a command substitution: bash 3 cannot parse those.)
cat > "$WORK/writer.py" <<'PY'
import json, sys
cfg = json.load(sys.stdin)
cfg["deploy"]["startCommand"] = (
    'while :; do id="$(cat /proc/sys/kernel/random/uuid)"; '
    'if psql "$DATABASE_URL?connect_timeout=10&keepalives_idle=5&keepalives_interval=2&keepalives_count=3&tcp_user_timeout=10000" -qAtc "insert into acks (id) values (\'$id\')" >/dev/null 2>&1; '
    'then echo "ok $id"; else echo "fail $id"; fi; sleep 0.1; done')
cfg["deploy"]["replicas"] = 2
print(json.dumps(cfg))
PY
# told.py DIR PRIMARY STANDBY stayed|moved|woke|late START END: who acknowledged commits, and when. Each server's
# container answered its own client, so the times say which database acknowledged.
cat > "$WORK/told.py" <<'PY'
import datetime, re, sys
d, old, new, want, start, end = sys.argv[1:]
start, end = float(start), float(end)
def probe(n):
    ok, up = [], []
    for line in open(f"{d}/{n}.probe"):
        f = line.split()
        if len(f) == 3 and f[0] == "ok": ok.append(float(f[1]))
        elif len(f) == 2 and f[0] == "primary": up.append(float(f[1]))
    return sorted(ok), sorted(up)
def writer(n):
    ok = []
    for line in open(f"{d}/{n}.writer"):
        m = re.match(r"(\S+?)\.(\d+)Z ok ", line)
        if m: ok.append(datetime.datetime.fromisoformat(m[1] + "+00:00").timestamp() + float("0." + m[2]))
    return sorted(ok)
def gap(ts):
    ts = [start] + [t for t in ts if start <= t <= end] + [end]
    return max(b - a for a, b in zip(ts, ts[1:]))
def die(s): sys.exit("✖ " + s)
(a, aup), (b, bup) = probe(old), probe(new)
w = sorted(writer(old) + writer(new))
if not a: die(f"{old} acknowledged nothing to its own client: it was not tested")
inside = [t for t in a + b if start <= t <= end]
said = [f"{len(inside)} commits acknowledged to the databases' own clients during it, {sum(start <= t <= end for t in w)} to the writers"]
if want != "stayed":
    if not b: die(f"{new} acknowledged nothing after it took over")
    if a[-1] >= b[0]: die(f"{old} acknowledged a commit at {a[-1]:.3f}, after {new} had at {b[0]:.3f}")
    if want != "moved" and a[-1] >= end: die(f"{old} acknowledged a commit at {a[-1]:.3f}, after it woke at {end:.3f}")
    said.append(f"{old} last acknowledged one {b[0] - a[-1]:.1f} s before {new} first did")
    awake = [t for t in aup if t >= b[0]]
    if want == "late" and not awake: die(f"{old} was not seen awake: the late agent tested nothing")
    if awake: said.append(f"{old} was seen awake and not yet stopped for {awake[-1] - awake[0]:.1f} s after that, acknowledging nothing")
else:
    if b or bup: die(f"{new} was a primary without a takeover: {len(b)} commits, seen {len(bup)} times")
    if not [t for t in a if end - 20 <= t <= end]: die(f"{old} acknowledged nothing in the last 20 s of the fault")
    said.append(f"{old} acknowledged them all; the longest wait was {gap(a):.1f} s")
# Nobody was told a commit succeeded for so long: neither the database nor its standby served.
silent = gap(sorted(a + b + w))
if silent > 120: die(f"no commit was acknowledged by any server for {silent:.0f} s of the fault")
print("; ".join(said))
PY

# setup CASE: a project of its own: Postgres on PRIMARY, its standby on STANDBY, automatic takeover on
# and in sync, a writer on both, four clients in each database's container.
setup() {
  local P _
  CASE=$1
  SINCE=$(date -u +%FT%TZ)
  login
  all_online
  api PATCH "/nodes/$NS" '{"schedulable":false}' >/dev/null
  NAME="takeover faults $(date +%H%M%S)"
  P=$(api POST /projects "{\"name\":\"$NAME\"}")
  PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
  PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
  wait_active "$PG" >/dev/null
  api PATCH "/nodes/$NS" '{"schedulable":true}' >/dev/null
  [ "$(node_of "$PG")" = "$NP" ] || fail "Postgres is not on $PRIMARY"
  for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 2; done
  qw "$PG" "create table acks (id text primary key, at timestamptz default now())"
  SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$NS\"}" | json 'd["standby"]["id"]')
  wait_active "$SB" >/dev/null
  WRITER=$(api POST "/projects/$PID/services" '{"name":"writer","source":{"type":"image","image":"postgres:18-alpine","autoDeploy":false},"variables":{"DATABASE_URL":"${{postgres.DATABASE_URL}}"}}' | json 'd["id"]')
  api GET "/services/$WRITER/config?environment=$ENV" | python3 "$WORK/writer.py" > "$WORK/writer.json"
  api PUT "/services/$WRITER/config?environment=$ENV" "$(cat "$WORK/writer.json")" >/dev/null
  api POST "/services/$WRITER/deployments?environment=$ENV" >/dev/null
  wait_active "$WRITER" >/dev/null
  api POST "/services/$PG/standby/takeover?environment=$ENV" '{"automatic":true}' >/dev/null
  wait_mode "$PG" sync 300
  for n in "$PRIMARY" "$STANDBY"; do fault "$n" probe 3000 "$PG" "$SB"; done
  writes_again 60
  for _ in $(seq 1 20); do [ "$(sure "$PRIMARY" "grep -c ^ok /run/servera-test-fault/probe.log || true")" -ge 20 ] && break; sleep 2; done
  [ "$(epoch)" = 1 ] || fail "the register starts at epoch $(epoch)"
}

# missing: how many of the commits any client was told of are not in the database that runs now.
missing() {
  local n c
  : > "$WORK/heard" # one at a time: a server that does not answer must not make the list shorter
  for n in "$PRIMARY" "$STANDBY"; do
    sure "$n" "sed -n 's/^ok [0-9.]* //p' /run/servera-test-fault/probe.log" >> "$WORK/heard" || fail "cannot read what $n was told"
    sure "$n" "for c in \$(docker ps -aq --filter label=dev.servera.service=$WRITER); do docker logs \$c 2>&1; done" > "$WORK/said" || fail "cannot read what the writers on $n were told"
    sed -n 's/^ok //p' "$WORK/said" >> "$WORK/heard"
  done
  sort -u "$WORK/heard" > "$WORK/told"
  c=$(sure "$1" "docker ps -q --filter label=dev.servera.service=$PG | head -1")
  { printf 'create temp table told (id text);\ncopy told from stdin;\n'; cat "$WORK/told"
    printf '\\.\nselect id from told except select id from acks;\n'; } |
    on "$1" "docker exec -i $c psql -h /var/run/postgresql -U postgres -d app -qAt -v ON_ERROR_STOP=1" > "$WORK/missing" || fail "cannot compare the commits with the database"
  grep -c . "$WORK/missing" || true
}

# holds NODE stayed|moved|woke|late START END (told.py): what must be true once the fault is over, with the database on NODE.
holds() {
  local db=$1 other=$PRIMARY said m
  [ "$db" = "$PRIMARY" ] && other=$STANDBY
  all_online
  if [ "$2" != stayed ]; then # the pair again, as an operator makes it: a new standby on the old server
    for _ in $(seq 1 60); do [ "$(standby "$PG" | json 'd["canAdd"]')" = True ] && break; sleep 5; done
    SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$(node_id "$other")\"}" | json 'd["standby"]["id"]')
    wait_active "$SB" >/dev/null
    [ "$(tk "$PG" '["automatic"]')" = True ] || api POST "/services/$PG/standby/takeover?environment=$ENV" '{"automatic":true}' >/dev/null
  fi
  wait_mode "$PG" sync 600
  writes_again 60
  [ "$(runs "$db")" = 1 ] && [ "$(runs "$other")" = 0 ] || fail "the database runs on $db: $(runs "$db"), on $other: $(runs "$other")"
  [ "$(sure "$other" "docker exec \$(docker ps -q --filter label=dev.servera.service=$SB | head -1) psql -h /var/run/postgresql -U postgres -d app -qAtc 'select pg_is_in_recovery()'")" = t ] || fail "the standby on $other does not follow"
  m=$(missing "$db")
  collect
  [ "$m" = 0 ] || { cp "$WORK/told" "$WORK/missing" "$LOGS/$CASE/"; fail "$m of $(grep -c . "$WORK/told") acknowledged commits are missing (in $LOGS/$CASE)"; }
  said=$(python3 "$WORK/told.py" "$LOGS/$CASE" "$PRIMARY" "$STANDBY" "$2" "$3" "$4") || fail "the acknowledgements in $LOGS/$CASE do not hold"
  ok "$said"
  ok "all $(grep -c . "$WORK/told") acknowledged commits there; one server runs the database; in sync again"
}
at() { echo "$1" | sed -n "s/^$2 //p" | head -1; } # LOG WORD: its time

# taken_over: waits until the database runs on STANDBY.
taken_over() {
  local _
  for _ in $(seq 1 "$1"); do [ "$(epoch)" = 2 ] && [ "$(node_of "$PG" 2>/dev/null)" = "$NS" ] && [ "$(latest "$PG" | json 'd[0]["status"]')" = active ] && return 0; sleep 2; done
  return 1
}

freeze() { # round [silent|late]
  local t0 tt log made end stopped how _
  case ${2:-} in silent) how=", silent on the mesh, and wakes" ;; late) how=" and wakes, its agent 15 s late" ;; *) how=" and wakes" ;; esac
  step "Round $1: $PRIMARY freezes for $FREEZE s$how"
  setup "$1-freeze${2:+-$2}"
  fault "$PRIMARY" freeze "$FREEZE" ${2:+"$2"}
  t0=$(date +%s)
  taken_over $((FREEZE / 3)) || fail "no takeover: $(standby "$PG" | json 'd["takeover"]')"
  tt=$(($(date +%s) - t0))
  writes_again 30
  sure "$PRIMARY" "! grep -q ^undone /run/servera-test-fault/fault.log" || fail "$PRIMARY woke before the takeover was over: nothing was tested"
  undone "$PRIMARY" "$FREEZE"
  stopped=""
  [ "${2:-}" != late ] || sleep 15
  for _ in $(seq 1 30); do [ "$(runs "$PRIMARY")" = 0 ] && { stopped=1; break; }; sleep 1; done
  [ -n "$stopped" ] || fail "$PRIMARY, awake, still runs its old database"
  sleep 40
  [ "$(runs "$PRIMARY")" = 0 ] || fail "$PRIMARY started its old database again"
  log=$(fault_log "$PRIMARY")
  made=$(at "$log" "all frozen"); end=$(at "$log" undone)
  echo "$log" | awk '/^still frozen/ && $3 == $5 && $3 > 0 { all = 1 } END { exit !all }' || fail "not everything stayed frozen: $log"
  [ "$(epoch)" = 2 ] || fail "epoch $(epoch) after one takeover"
  ok "taken over in ${tt}s, while it was frozen; $(at "$log" "still frozen") containers were frozen to the end; awake, it stopped its database and left it stopped"
  [ "${2:-}" = late ] && how=late || how=woke
  holds "$STANDBY" $how "$made" "$end"
}

one_way() { # round from to
  local log made end dropped passed mode=sync m e seen=""
  step "Round $1: $2 → $3 is cut, $3 → $2 is not, for $ONE_WAY s"
  setup "$1-one-way-$2-$3"
  [ "$2" = "$WITNESS" ] || [ "$3" = "$WITNESS" ] || mode=alone
  fault "$2" one-way "$ONE_WAY" "$(host "$3")"
  while ! sure "$2" "grep -q ^undone /run/servera-test-fault/fault.log"; do
    m=$(standby "$PG" | json 'd["takeover"]["mode"] if d["takeover"]["fresh"] else ""' 2>/dev/null || true)
    case " $seen " in *" $m "*) ;; *) seen="$seen $m" ;; esac
    e=$(epoch)
    [ "${e:-1}" = 1 ] || fail "a takeover, though a majority heard the database"
    [ $(($(date +%s) - $(sure "$2" "stat -c %Y /run/servera-test-fault/fault.log"))) -lt $((ONE_WAY + 60)) ] || fail "the fault did not undo itself"
    sleep 5
  done
  log=$(fault_log "$2")
  made=$(at "$log" made); end=$(at "$log" undone)
  dropped=$(at "$log" dropped); passed=$(at "$log" passed)
  [ "${dropped:-0}" -gt 0 ] && [ "${passed:-0}" -gt 0 ] || fail "not a cut one way: $log"
  if [ $mode = alone ]; then case "$seen " in *" alone "*) ;; *) fail "the database did not go alone (the register was:$seen)" ;; esac
  else case "$seen " in *" alone "*) fail "the database went alone, though its standby followed" ;; esac; fi
  [ "$(epoch)" = 1 ] || fail "a takeover after the cut"
  ok "no takeover; the register was:$seen; $dropped packets dropped one way, $passed came the other way"
  holds "$PRIMARY" stayed "$made" "$end"
}

lossy() { # round
  local n log made end e said=""
  step "Round $1: the mesh loses $LOSS % and adds $DELAY ± $JITTER ms each way, for $LOSSY s"
  setup "$1-lossy"
  for n in "$WITNESS" "$STANDBY" "$PRIMARY"; do fault "$n" lossy "$LOSSY" "$DELAY" "$JITTER" "$LOSS"; done
  sleep 20
  n=$(sure "$STANDBY" "ip -4 -o addr show servera0 | awk '{ sub(\"/.*\", \"\", \$4); print \$4; exit }'")
  ok "a ping from $PRIMARY to $STANDBY during it: $(on "$PRIMARY" "ping -q -c 40 -i 0.5 -W 3 $n | tail -2 | paste -sd ' ' -" || true)"
  sleep $((LOSSY > 80 ? LOSSY - 80 : 0))
  for n in "$WITNESS" "$STANDBY" "$PRIMARY"; do
    undone "$n" 60
    log=$(fault_log "$n")
    echo "$log" | awk '$1 == "lossy" && $5 > 0 { found = 1 } END { exit !found }' || fail "the mesh of $n was not lossy to the end: $log"
    said="$said, $n $(at "$log" lossy)"
  done
  made=$(at "$log" made); end=$(at "$log" undone) # PRIMARY's, the last
  ok "it held on every server${said}"
  sleep 45 # a takeover begun at the end of it is over
  e=$(epoch)
  case $e in
    1) ok "no takeover: a majority went on hearing the database"
      holds "$PRIMARY" stayed "$made" "$end" ;;
    2) taken_over 60 || fail "a takeover that did not end"
      [ "$(runs "$PRIMARY")" = 0 ] || fail "$PRIMARY still runs its old database after the takeover"
      ok "taken over: a majority had not heard the database for the lease, and the register was in sync"
      holds "$STANDBY" moved "$made" "$end" ;;
    *) fail "epoch ${e:-unknown}: at most one takeover is possible without a new standby" ;;
  esac
}

# ---- the run --------------------------------------------------------------------------------------
login
for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do [ "$(online "$n")" = True ] || fail "$n is not online"; done
NP=$(node_id "$PRIMARY"); NS=$(node_id "$STANDBY")
[ "$(nodes | json "[n['schedulable'] for n in d if n['name']=='$WITNESS'][0]")" = False ] || fail "the witness takes work"
for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do
  scp -q -o BatchMode=yes -o ConnectTimeout=10 scripts/lib/takeover-fault.sh "root@$(host "$n"):$FAULT"
  sure "$n" "chmod 755 $FAULT"
done
over() { delete_project; CASE=""; }
for round in $(seq 1 "$ROUNDS"); do
  for f in $FAULTS; do
    case $f in
      freeze) freeze "$round"; over; freeze "$round" silent; over; freeze "$round" late; over ;;
      one-way)
        one_way "$round" "$PRIMARY" "$STANDBY"; over
        one_way "$round" "$STANDBY" "$PRIMARY"; over
        one_way "$round" "$PRIMARY" "$WITNESS"; over
        one_way "$round" "$WITNESS" "$PRIMARY"; over ;;
      lossy) lossy "$round"; over ;;
      *) fail "no such fault: $f" ;;
    esac
  done
done

printf '\n\033[1;32m%s passed %s times in a row on real servers.\033[0m\n' "$FAULTS" "$ROUNDS"
