package agent

import (
	"fmt"
	"path"
	"strings"
)

// The WAL a point-in-time recovery replays: which files of an archive it takes, and how Postgres
// reads them (ADR 0047).

// walWanted picks, from the files of an archive, what a recovery from the segment start on reads: the
// segments from there on, up to last where that is known, and the history files. Given what is
// missing, it picks only those segments, of whatever timeline.
func walWanted(files []string, start, last string, missing []string) []string {
	_, from, known := walOrdinal(start)
	_, to, ends := walOrdinal(last)
	only := map[uint64]bool{}
	for _, m := range missing {
		if _, o, ok := walOrdinal(m); ok {
			only[o] = true
		}
	}
	var out []string
	for _, f := range files {
		name := walBase(path.Base(f))
		if walHistoryName.MatchString(name) {
			out = append(out, f)
			continue
		}
		if _, o, ok := walOrdinal(name); ok && !(known && o < from) && !(ends && o > to) && (len(only) == 0 || only[o]) {
			out = append(out, f)
		}
	}
	return out
}

// takeWALScript unpacks a tar of WAL files into the directory $1, never half of a file. Where the
// stream breaks off between two files GNU tar sees no fault: the ones before it are then there.
const takeWALScript = `t="$1/.arriving"; rm -rf "$t"; mkdir -p "$t" || exit 1
tar xf - -C "$t" && find "$t" -type f -exec sh -c 'to=$1; shift; mv -f "$@" "$to"/' sh "$1" {} +
s=$?; rm -rf "$t"; exit $s`

// dropDamagedWALScript removes the compressed segments of $1 that cannot be read, so that they count as
// missing and are looked for elsewhere: replay would take them for the end of the archive.
const dropDamagedWALScript = `cd "$1" || exit 1
find . -maxdepth 1 -name '*.gz' -print0 | xargs -0 -n 32 -P 4 gzip -t 2>/dev/null && exit 0
find . -maxdepth 1 -name '*.gz' ! -exec gzip -t {} \; -print -exec rm -f {} \; 2>/dev/null; exit 0`

// lastCommitScript prints the time of the newest commit in the segments $2… of the directory $1.
const lastCommitScript = `cd "$1" || exit 1; shift; mkdir -p .read
for f in "$@"; do
  if [ -f "$f" ]; then cp "$f" ".read/$f"; else gzip -dc "$f.gz" > ".read/$f"; fi
  pg_waldump ".read/$f" 2>/dev/null; rm -f ".read/$f"
done | sed -n 's/.*desc: COMMIT \([0-9-]* [0-9:.]*\) UTC.*/\1/p' | tail -1
rm -rf .read`

// The lines a recovery stands between in postgresql.auto.conf.
const (
	recoveryBegins = "# Added by Servera for point-in-time recovery"
	recoveryEnds   = "# End of point-in-time recovery"
)

// recoveryConf are the settings of a recovery up to a time ("" for all there is), from the WAL in dir
// as it was archived: compressed or not. Nobody reads the database before it is where it was asked
// to be (hot_standby). Then the settings go, and the WAL with them: a standby or another recovery
// that starts from this database's files would stop at the same time.
func recoveryConf(dir, until string) string {
	if until == "" {
		return recoveryTo(dir)
	}
	return recoveryTo(dir, "recovery_target_time = '"+until+"'")
}

// recoveryConfBefore are those of a recovery that stops right before the record at a position of the log.
func recoveryConfBefore(dir, lsn string) string {
	return recoveryTo(dir, "recovery_target_lsn = '"+lsn+"'", "recovery_target_inclusive = off")
}

func recoveryTo(dir string, target ...string) string {
	lines := []string{"", recoveryBegins,
		fmt.Sprintf(`restore_command = 'f="%s/%%f"; if [ -f "$f" ]; then cp "$f" "%%p"; else [ -f "$f.gz" ] && gzip -dc "$f.gz" > "%%p"; fi'`, dir)}
	if len(target) > 0 {
		lines = append(append(lines, target...), "recovery_target_action = 'promote'")
	}
	lines = append(lines, "hot_standby = off",
		fmt.Sprintf(`recovery_end_command = 'awk "/^%s/{s=1} !s{print} /^%s/{s=0}" postgresql.auto.conf > postgresql.auto.conf.new && mv postgresql.auto.conf.new postgresql.auto.conf; rm -rf "%s"'`,
			recoveryBegins, recoveryEnds, dir),
		recoveryEnds, "")
	return strings.Join(lines, "\n")
}

// recoverScript has the database of the data directory $1 recover when it starts, with the settings on
// stdin in place of those an earlier recovery left behind.
const recoverScript = `cd "$1" && touch postgresql.auto.conf || exit 1
{ grep -Ev '^[[:space:]]*(restore_command|recovery_[a-z_]+)[[:space:]]*=|^# (Added by Servera for|End of) point-in-time recovery' postgresql.auto.conf; cat; } > postgresql.auto.conf.new &&
chmod 600 postgresql.auto.conf.new && mv postgresql.auto.conf.new postgresql.auto.conf && touch recovery.signal`
