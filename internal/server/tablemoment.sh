# Which commits between $START and $END removed one of $FILES (database/file), deleted rows from one,
# or dropped one of $DATABASES. $SEGMENTS come from the archive, or from pg_wal when they are not there
# yet. Runs in the database's container, only reads what is the database's, and prints tab-separated
# facts.
dir=$(mktemp -d) && [ -d "$dir" ] || exit 1
trap 'rm -rf "${dir:?}"' EXIT
# Never with the last of the disk: without this, the time is the last look's.
free=$(df -Pk "$dir" | awk 'NR == 2 { print $4 }')
[ "${free:-0}" -gt 1048576 ] || { echo "there is too little room on the disk to read the log" >&2; exit 1; }
for n in $SEGMENTS; do
  for f in "$ARCHIVE/$n.gz" "$ARCHIVE/.shipped/$n.gz"; do
    if [ -f "$f" ] && gzip -dc "$f" >"$dir/part" 2>/dev/null; then mv "$dir/part" "$dir/$n"; continue 2; fi
  done
  for f in "$ARCHIVE/$n" "$ARCHIVE/.shipped/$n" "${PGDATA:-/var/lib/postgresql/data}/pg_wal/$n"; do
    # A copy, not a link: the archive compresses its files, and pg_wal uses its own again.
    if [ -f "$f" ] && cp "$f" "$dir/part" 2>/dev/null; then mv "$dir/part" "$dir/$n"; continue 2; fi
  done
  break # what is before it can still be read
done
export TZ=UTC LC_ALL=C
{
  # shellcheck disable=SC2086 # several options
  nice pg_waldump -p "$dir" -t "$TIMELINE" -s "$START" -e "$END" $KINDS 2>/dev/null
  echo "@@ $?"
} | awk '
BEGIN {
  n = split(ENVIRON["FILES"], a, " "); for (i = 1; i <= n; i++) want[a[i]] = 1
  n = split(ENVIRON["DATABASES"], a, " "); for (i = 1; i <= n; i++) dropped[a[i]] = 1
  n = split(ENVIRON["CARRY"], a, " ")
  for (i = 1; i + 3 <= n; i += 4) { del[a[i], a[i+1]] = a[i+3]; touched[a[i]] = touched[a[i]] " " a[i+1] }
  next_window = ENVIRON["NEXT"]
  time = "[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] [0-9][0-9]:[0-9][0-9]:[0-9][0-9][.0-9]* UTC"
}
# field returns what follows a word, up to the next comma or semicolon.
function field(word,   i, s) { i = index($0, word); if (!i) return ""; s = substr($0, i + length(word)); sub(/^ +/, "", s); sub(/[,;].*/, "", s); return s }
# rest returns what follows a word, up to the next semicolon.
function rest(word,   i, s) { i = index($0, word); if (!i) return ""; s = substr($0, i + length(word)); sub(/;.*/, "", s); return s }
# file returns the last two parts of a path: the database and the file.
function file(path,   p, n) { n = split(path, p, "/"); return p[n-1] "/" p[n] }
/^@@ / { if ($2 == 0) print "end"; next }
!/^rmgr: / { next }
{ lsn = field("lsn:"); if (next_window != "" && index(lsn, next_window) == 1) next }
/^rmgr: Heap / {
  if (!index($0, "desc: DELETE") && !index($0, "desc: INPLACE")) next
  s = substr($0, index($0, "rel ") + 4); split(s, p, " "); k = file(p[1]); tx = field("tx:")
  if (k == "0/1262") { # pg_database: a row marked as gone, then deleted
    if (!match($0, /off:? [0-9]+/)) next
    row = substr($0, RSTART, RLENGTH); sub(/off:? /, "", row); row = p[3] "." row
    if (index($0, "desc: INPLACE")) mark[row] = lsn "|" before
    else if (row in mark) dropat[tx] = mark[row]
    next
  }
  if ((k in want) && index($0, "desc: DELETE")) { if (!((tx, k) in del)) touched[tx] = touched[tx] " " k; del[tx, k]++ }
  next
}
/^rmgr: Database / {
  if (!match($0, /desc: DROP dir [0-9]+\/[0-9]+/)) next
  k = substr($0, RSTART, RLENGTH); sub(/.*\//, "", k); tx = field("tx:")
  if (k in dropped) { gone[tx] = gone[tx] " " k; if (!(tx in dropat)) dropat[tx] = lsn "|" before }
  next
}
/^rmgr: Transaction / {
  if (!index($0, "desc: COMMIT") || !match($0, time)) next
  when = substr($0, RSTART, RLENGTH - 4); tx = field("tx:"); out = ""
  n = split(rest("; rels:"), p, " "); for (i = 1; i <= n; i++) { k = file(p[i]); if (k in want) out = out " " k }
  if (out != "") print "files\t" lsn "\t" when "\t" out
  split("", sum)
  n = split(tx " " rest("; subxacts:"), p, " ")
  for (i = 1; i <= n; i++) if (p[i] in touched) { m = split(touched[p[i]], q, " "); for (j = 1; j <= m; j++) sum[q[j]] += del[p[i], q[j]]; delete touched[p[i]] }
  for (k in sum) print "rows\t" lsn "\t" when "\t" k "\t" sum[k]
  if (tx in gone) { split(dropat[tx], q, "|"); n = split(gone[tx], p, " "); for (i = 1; i <= n; i++) print "database\t" q[1] "\t" when "\t" p[i] "\t" q[2] }
  before = when
}
END { # what a transaction that goes on in the next window has deleted so far
  for (t in touched) { m = split(touched[t], q, " "); for (j = 1; j <= m; j++) print "open\t" t "\t" q[j] "\trows\t" del[t, q[j]] }
}'
