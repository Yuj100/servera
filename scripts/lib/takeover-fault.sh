#!/bin/sh
# Run on a server by scripts/takeover-faults-test.sh, as root: makes one fault that undoes itself, and
# keeps clients committing straight into the database's container, their acknowledgements kept here.
#
#   takeover-fault.sh freeze SECONDS [silent|late]   every container on this server stops, as one;
#                                                    late: the agent wakes 15 s after the others
#   takeover-fault.sh one-way SECONDS ADDRESS        nothing of the mesh leaves here for ADDRESS
#   takeover-fault.sh lossy SECONDS DELAY JITTER LOSS   (ms, ms, percent) on what leaves by the mesh
#   takeover-fault.sh undo                           now, instead of when the timer says
#   takeover-fault.sh probe SECONDS SERVICE...       commits in the services' containers, for SECONDS
#   takeover-fault.sh clear                          undo, and leave nothing of the test behind
#
# The undo is a systemd timer set before the fault: it needs neither SSH nor the machine that runs the
# test. A reboot undoes every fault too, as none is written to disk. Only the mesh (WireGuard's port,
# or its interface) is touched, never SSH.
set -u
self=/usr/local/sbin/servera-test-fault
dir=/run/servera-test-fault
chain=SERVERA-TEST-FAULT
mesh=servera0
port=51820
mkdir -p "$dir"

now() { date +%s.%3N; }
note() { echo "$*" >> "$dir/fault.log"; }
scopes() { cat "$dir/frozen" 2>/dev/null; }
arm() { # SECONDS
  systemctl stop servera-test-undo.timer >/dev/null 2>&1
  systemctl reset-failed servera-test-undo.service >/dev/null 2>&1
  : > "$dir/fault.log"
  systemd-run --quiet --unit=servera-test-undo --on-active="$1" --timer-property=AccuracySec=100ms "$self" undo &&
    systemctl is-active --quiet servera-test-undo.timer || { echo "no timer to undo the fault: not made" >&2; exit 1; }
}
new_chain() {
  iptables -N $chain 2>/dev/null || iptables -F $chain
}
undo() {
  # What the fault did, before it goes: a fault that did not hold is not one that was passed.
  if iptables -nL $chain >/dev/null 2>&1; then
    iptables -nvxL $chain | awk 'NR > 2 { print ($3 == "DROP" ? "dropped" : "passed"), $1 }' >> "$dir/fault.log"
    for c in INPUT OUTPUT; do while iptables -D $c -j $chain 2>/dev/null; do :; done; done
    iptables -F $chain
    iptables -X $chain
  fi
  if tc qdisc show dev $mesh 2>/dev/null | grep -q netem; then
    tc -s qdisc show dev $mesh | sed -n 's/^ *Sent [0-9]* bytes \([0-9]*\) pkt (dropped \([0-9]*\),.*/lossy sent \1 dropped \2/p' >> "$dir/fault.log"
    tc qdisc del dev $mesh root
  fi
  if [ -s "$dir/frozen" ]; then
    n=0
    for s in $(scopes); do
      [ "$(sed -n 's/^frozen //p' "$s/cgroup.events" 2>/dev/null)" = 1 ] && n=$((n + 1))
    done
    note "still frozen $n of $(scopes | wc -l)"
    note "undone $(now)" # the last moment before anything runs again
    agent=$(cat "$dir/late" 2>/dev/null)
    for s in $(scopes); do [ "$s" = "$agent" ] || echo 0 > "$s/cgroup.freeze" 2>/dev/null; done
    if [ -n "$agent" ]; then
      sleep 15
      note "agent awake $(now)"
      echo 0 > "$agent/cgroup.freeze"
    fi
    rm -f "$dir/frozen" "$dir/late"
  else
    note "undone $(now)"
  fi
}

case ${1:-} in
  freeze)
    # Together: the list first, then one write each. The clock, the kernel, Docker and SSH go on.
    docker ps -q --no-trunc | sed 's|.*|/sys/fs/cgroup/system.slice/docker-&.scope|' > "$dir/list"
    [ -s "$dir/list" ] || { echo "no containers to freeze" >&2; exit 1; }
    for s in $(cat "$dir/list"); do [ -w "$s/cgroup.freeze" ] || { echo "cannot freeze $s" >&2; exit 1; }; done
    rm -f "$dir/late"
    arm "$2"
    [ "${3:-}" != late ] || docker inspect -f '/sys/fs/cgroup/system.slice/docker-{{.Id}}.scope' servera-agent > "$dir/late" || exit 1
    mv "$dir/list" "$dir/frozen"
    if [ "${3:-}" = silent ]; then # a server whose kernel stopped too answers nothing on the mesh
      new_chain
      iptables -A $chain -p udp --dport $port -j DROP
      iptables -I INPUT 1 -j $chain
      iptables -I OUTPUT 1 -j $chain
    fi
    note "made $(now)"
    for s in $(scopes); do echo 1 > "$s/cgroup.freeze"; done
    note "all frozen $(now)" ;;
  one-way)
    arm "$2"
    new_chain
    iptables -A $chain -p udp -d "$3" --dport $port -j DROP
    iptables -A $chain -p udp -s "$3" --dport $port # counts what still comes the other way
    note "made $(now)"
    iptables -I INPUT 1 -j $chain
    iptables -I OUTPUT 1 -j $chain ;;
  lossy)
    modprobe sch_netem || exit 1
    arm "$2"
    note "made $(now)"
    tc qdisc replace dev $mesh root netem delay "$3ms" "$4ms" loss "$5%" limit 20000 || { undo; exit 1; } ;;
  undo) undo ;;
  probe)
    secs=$2
    shift 2
    systemctl stop servera-test-probe.service >/dev/null 2>&1
    systemctl reset-failed servera-test-probe.service >/dev/null 2>&1
    rm -f "$dir/probe.log"
    systemd-run --quiet --unit=servera-test-probe --property=RuntimeMaxSec="$secs" "$self" probing "$(($(date +%s) + secs))" "$@" ;;
  probing)
    # Four clients in every container of the services, for as long as the container runs. They live in
    # the container: frozen with the database, they are there the moment the database wakes.
    # Over the socket: the container's PGHOST is the database's name, which leads to the other server
    # once that one took over. No statement_timeout: PostgreSQL answers a commit whose wait for the
    # standby is cancelled as committed. A client that waits too long is killed instead, and was told
    # nothing.
    end=$2
    shift 2
    # shellcheck disable=SC2016 # expanded in the container
    client='for i in 1 2 3 4; do while [ "$(date +%s)" -lt "$END" ]; do
      if [ "$(timeout -s KILL 5 psql -h /var/run/postgresql -U postgres -d app -qAtc "select pg_is_in_recovery()" 2>/dev/null)" = f ]; then
        echo "primary $(date +%s.%3N)"
        id="probe-$(cat /proc/sys/kernel/random/uuid)"
        timeout -s KILL 8 psql -h /var/run/postgresql -U postgres -d app -qAtc "insert into acks (id) values ('"'"'$id'"'"')" >/dev/null 2>&1 &&
          echo "ok $(date +%s.%3N) $id"
      fi
      sleep 0.2
    done & done; wait'
    while [ "$(date +%s)" -lt "$end" ]; do
      for sv in "$@"; do
        for c in $(docker ps -q --filter "label=dev.servera.service=$sv"); do
          pid=$(cat "$dir/client-$c" 2>/dev/null)
          [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && continue
          docker exec -e END="$end" "$c" bash -c "$client" >> "$dir/probe.log" 2>/dev/null &
          echo $! > "$dir/client-$c"
        done
      done
      sleep 1
    done ;;
  clear)
    systemctl stop servera-test-probe.service servera-test-undo.timer >/dev/null 2>&1
    undo
    rm -rf "$dir" "$self" ;;
  *) echo "usage: see the top of this file" >&2; exit 2 ;;
esac
