# Copies lost tables from the copy into the live database (ADR 0107). Runs once, in a container of the
# database's own image beside both. Longer values come packed (gzip, base64) and in pieces: NAME_0, …
set -euo pipefail
export PGCONNECT_TIMEOUT=15 PGCLIENTENCODING=UTF8 PGAPPNAME=servera-bring-back
no_limits="-c statement_timeout=0 -c idle_in_transaction_session_timeout=0"
work=$(mktemp -d)
value() {
  local i=0 v all=
  while v="$1_$i"; [ -n "${!v+x}" ]; do all+=${!v}; i=$((i + 1)); done
  [ -z "$all" ] || printf '%s' "$all" | base64 -d | gzip -dc
}
from_copy() { PGHOST=$COPY_HOST PGUSER=$COPY_USER PGPASSWORD=$COPY_PASSWORD PGOPTIONS="$no_limits" "$@"; }
to_live() { PGHOST=$LIVE_HOST PGUSER=$LIVE_USER PGPASSWORD=$LIVE_PASSWORD PGOPTIONS="$no_limits -c lock_timeout=20s" "$@"; }
# A dump turns the lock timeout off. Behind a lock that waits for long, everybody else would wait too.
bounded() { sed "1,60s/^SET lock_timeout = 0;\$/SET lock_timeout = '20s';/"; }
die() { echo "servera-error: $*" >&2; exit 4; }

if [ -n "${CLEAN:-}${WHOLE:-}" ]; then
  at=postgres
  to_live psql -X -qAt -d postgres -c 'SELECT 1' >/dev/null 2>&1 || at=template1
  sql() { to_live psql -X -qAt -v ON_ERROR_STOP=1 -d "$at" -c "$1"; }
  # What an attempt left that was cut off.
  sql "SELECT datname FROM pg_database WHERE datname ~ '^servera_back_[0-9]+\$'" >"$work/left"
  while IFS= read -r old; do sql "DROP DATABASE IF EXISTS $old WITH (FORCE)"; done <"$work/left"
  [ -n "${WHOLE:-}" ] || { echo "servera-done"; exit 0; }
fi

# One snapshot of the copy for the counts and the dumps: somebody may be writing to it.
coproc COPY { from_copy psql -X -qAt -v ON_ERROR_STOP=1 -d "$DATABASE"; }
to_copy=${COPY[1]} of_copy=${COPY[0]}
echo "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY; SELECT pg_export_snapshot();" >&"$to_copy"
IFS= read -r snapshot <&"$of_copy" || die "the copy does not answer"
{ printf '\\o %s\n' "$work/counts"; value COUNTS; printf "\n\\\\o\nSELECT 'counted';\n"; } >&"$to_copy"
{ IFS= read -r line <&"$of_copy" && [ "$line" = counted ]; } || die "the rows of the copy could not be counted"
dump() { from_copy pg_dump --snapshot="$snapshot" --lock-wait-timeout=20000 -d "$DATABASE" "$@"; }

if [ -n "${WHOLE:-}" ]; then
  # The database itself is gone. It is filled under another name and takes its own at the end, so that
  # nobody meets it half full.
  name=$(to_live psql -X -qAt -d "$at" -v n="$DATABASE" <<<"SELECT quote_ident(:'n')")
  tmp="servera_back_${RANDOM}${RANDOM}"
  dump -C -s >"$work/database"
  create=$(grep -m1 "^CREATE DATABASE " "$work/database" || true)
  [ -n "$create" ] || die "the copy does not say how $DATABASE was made"
  sql "CREATE DATABASE $tmp ${create#"CREATE DATABASE $name "}"
  trap 'sql "DROP DATABASE IF EXISTS $tmp WITH (FORCE)" >/dev/null 2>&1 || true' EXIT
  dump | bounded | to_live psql -X -q -v ON_ERROR_STOP=1 -1 -d "$tmp" >/dev/null
  value COUNTS | to_live psql -X -qAt -v ON_ERROR_STOP=1 -d "$tmp" >"$work/here"
  cmp -s "$work/counts" "$work/here" || die "the rows do not add up"
  sql "ALTER DATABASE $tmp RENAME TO $name"
  trap - EXIT
  # Its owner, its settings and who may connect.
  { grep -E "^(ALTER DATABASE|GRANT .* ON DATABASE|REVOKE .* ON DATABASE|COMMENT ON DATABASE) " "$work/database" || true; } | to_live psql -X -q -d "$at" >/dev/null || true
  to_live psql -X -q -d "$DATABASE" -c 'ANALYZE' >/dev/null 2>&1 || true
  echo "servera-done"
  exit 0
fi

dump -Fc -s -f "$work/schema"
[ "$(pg_restore -l -v "$work/schema" | grep -v '^;' | sha256sum | cut -d' ' -f1)" = "$CONTENTS" ] || die "the copy was changed a moment ago, try again"
value ENTRIES >"$work/entries"
value LAST >"$work/last"
part() { # <list> [section]: these entries as SQL
  [ -s "$work/$1" ] || return 0
  pg_restore -f - ${2:+--section=$2} -L "$work/$1" "$work/schema" | bounded
}
tables=() sequences=()
while IFS= read -r t; do [ -z "$t" ] || tables+=(-t "$t"); done < <(value DATA; echo)
while IFS= read -r t; do [ -z "$t" ] || sequences+=("--exclude-table-data=$t"); done < <(value SEQUENCES; echo)
{
  echo "BEGIN; CREATE TEMP TABLE servera_counted (k text, i int, n bigint) ON COMMIT DROP;"
  sed 's/.*/INSERT INTO pg_temp.servera_counted VALUES &;/' "$work/counts"
  value BEFORE
  part entries pre-data
  if [ ${#tables[@]} -gt 0 ]; then
    # A table that is filled has its triggers and keys already. They were obeyed when the rows were
    # written; the keys are checked below.
    echo "SET session_replication_role = replica;"
    dump --data-only --load-via-partition-root "${tables[@]}" "${sequences[@]}" | bounded
    echo "SET session_replication_role = origin;"
  fi
  part entries post-data
  value AFTER
  part last
  echo "COMMIT;"
} | to_live psql -X -q -v ON_ERROR_STOP=1 -d "$DATABASE" >/dev/null
value ANALYZE | to_live psql -X -q -d "$DATABASE" >/dev/null 2>&1 || true
echo "servera-done"
