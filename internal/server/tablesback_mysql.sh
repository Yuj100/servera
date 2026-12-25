# Copies lost tables from the copy into the live MySQL or MariaDB database (ADR 0126). Runs once, in a
# container of the database's own image beside both. The tables are made and counted in a schema of their
# own, $SIDE, and take their place with one RENAME. What is done is written down there by the same
# statement that does it: servera_made becomes servera_swapped, and says "filled". With REPORT it only says
# how far the last attempt came, with CLEAN it removes what is left of it. Longer values come packed (gzip,
# base64) and in pieces: NAME_0, …
set -euo pipefail
work=$(mktemp -d)
MYSQL=$(command -v mysql || command -v mariadb)
MYSQLDUMP=$(command -v mysqldump || command -v mariadb-dump)
own=(--set-gtid-purged=OFF) tls=()
if "$MYSQL" --version | grep -qi mariadb; then own=() tls=(--skip-ssl-verify-server-cert); fi
value() {
  local i=0 v all=
  while v="$1_$i"; [ -n "${!v+x}" ]; do all+=${!v}; i=$((i + 1)); done
  [ -z "$all" ] || printf '%s' "$all" | base64 -d | gzip -dc
}
session="SET SESSION foreign_key_checks = 0, sql_mode = 'NO_AUTO_VALUE_ON_ZERO', time_zone = '+00:00', lock_wait_timeout = 20, innodb_lock_wait_timeout = 20"
args=("${tls[@]}" --connect-timeout=15 --default-character-set=utf8mb4)
live() { MYSQL_PWD=$LIVE_PASSWORD "$MYSQL" "${args[@]}" -h "$LIVE_HOST" -u "$LIVE_USER" -N -B --binary-mode --max-allowed-packet=1G --init-command="$session" "$@"; }
copy() { MYSQL_PWD=$COPY_PASSWORD "$MYSQL" "${args[@]}" -h "$COPY_HOST" -u "$COPY_USER" -N -B --binary-mode "$@"; }
dump() { # [option]... -- <database> [table]...: a name may begin with a dash
  MYSQL_PWD=$COPY_PASSWORD "$MYSQLDUMP" "${tls[@]}" "${own[@]}" -h "$COPY_HOST" -u "$COPY_USER" --default-character-set=utf8mb4 --no-tablespaces --single-transaction --quick \
    --hex-blob --max-allowed-packet=1G --skip-add-locks --skip-disable-keys --skip-add-drop-table "$@"
}
die() { echo "servera-error: $*" >&2; exit 4; }
lines() { # <value> <array>: one name a line
  local -n into=$2
  while IFS= read -r t; do [ -z "$t" ] || into+=("$t"); done < <(value "$1"; echo)
}
there() { live -e "SELECT 1 FROM information_schema.tables WHERE table_schema = '$SIDE' AND table_name = '$1'"; }

if [ -n "${REPORT:-}" ]; then
  # The server may still be at work on a RENAME nobody waits for: it is waited for here, or cannot happen any more.
  live -e "RENAME TABLE $SIDE.servera_made TO $SIDE.servera_ended" 2>/dev/null || true
  made=$(there servera_made) # on its own: a server that does not answer ends the script
  [ -z "$made" ] || die "the last attempt is still at work"
  swapped=$(there servera_swapped)
  [ -z "$swapped" ] || live -e "SELECT concat('servera-note: ', if(filled, 'filled ', 'swapped '), hex(name)) FROM $SIDE.servera_swapped"
  echo "servera-done"
  exit 0
fi
# What an earlier attempt left goes. The name alone does not say that it is one: it is empty, or has our table.
foreign=$(live -e "SELECT 1 FROM dual WHERE NOT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = '$SIDE' AND table_name IN ('servera_made', 'servera_ended', 'servera_swapped'))
  AND (EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = '$SIDE') OR EXISTS (SELECT 1 FROM information_schema.routines WHERE routine_schema = '$SIDE') OR EXISTS (SELECT 1 FROM information_schema.events WHERE event_schema = '$SIDE'))")
[ -z "$foreign" ] || [ -n "${CLEAN:-}" ] || die "a database named $SIDE is there that Servera did not make: rename or remove it first"
[ -n "$foreign" ] || live -e "DROP DATABASE IF EXISTS $SIDE"
[ -z "${CLEAN:-}" ] || { echo "servera-done"; exit 0; }

tables=() triggers=() views=()
lines TABLES tables
lines TRIGGERS triggers
lines VIEWS views
value MAKE >"$work/make"
value COUNTS >"$work/count"
value EMPTY >"$work/empty"
value SWAP >"$work/swap"
value FILL >"$work/fill"
live -e "CREATE DATABASE $SIDE"
live -D "$SIDE" <"$work/make"
if [ ${#tables[@]} -gt 0 ]; then
  dump --no-create-info --skip-triggers -- "$DATABASE" "${tables[@]}" | live -D "$SIDE"
  copy -D "$DATABASE" <"$work/count" >"$work/there"
  live -D "$SIDE" <"$work/count" >"$work/here"
  # In the shell: the mysql image has no cmp and no diff.
  [ "$(<"$work/there")" = "$(<"$work/here")" ] || die "the rows do not add up"
fi

full() { # a subquery with two rows, where one has to be empty: MySQL has no other way to stop a script
  if grep -q "ERROR 1242 " "$work/error"; then die "a table has rows now"; fi
  cat "$work/error" >&2
  exit 1
}
live <"$work/empty" >/dev/null 2>"$work/error" || full
live <"$work/swap"
live <"$work/fill" >/dev/null 2>"$work/error" || full

# The tables are back. What is left belongs to them, and cannot take them away again.
belongs() { # <what> <arguments of the dump>
  local what=$1
  shift
  if ! dump --no-data "$@" 2>"$work/error" | live --force -D "$DATABASE" 2>>"$work/error" >/dev/null || grep -v "already exists" "$work/error" | grep -q "ERROR"; then
    echo "servera-note: $what could not all be made again: $(grep -v "already exists" "$work/error" | grep -m1 -i error | sed -E 's/^ERROR [0-9]+ \([0-9A-Z]+\)( at line [0-9]+)?: //')"
  fi
}
[ ${#triggers[@]} -eq 0 ] || belongs "the triggers" --no-create-info --triggers -- "$DATABASE" "${triggers[@]}"
[ -z "${ROUTINES:-}" ] || belongs "the procedures, functions and events" --no-create-info --skip-triggers --routines --events -- "$DATABASE"
[ ${#views[@]} -eq 0 ] || belongs "the views" --skip-triggers -- "$DATABASE" "${views[@]}"
value AFTER | live --force 2>/dev/null || true
echo "servera-done"
