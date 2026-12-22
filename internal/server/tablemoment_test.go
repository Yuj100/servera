package server

import (
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Lines as pg_waldump 16 to 18 print them: a DELETE of twelve rows of users (two of them under a
// savepoint), a TRUNCATE of orders, a DROP DATABASE.
const walLines = `rmgr: Transaction len (rec/tot):     34/    34, tx:        754, lsn: 0/017E3880, prev 0/017E3840, desc: COMMIT 2026-12-22 03:33:40.092321 UTC
rmgr: Heap        len (rec/tot):     54/    54, tx:        755, lsn: 0/017E4490, prev 0/017E3880, desc: DELETE xmax: 755, off: 44, infobits: [KEYS_UPDATED], flags: 0x00, blkref #0: rel 1663/5/16384 blk 64
%srmgr: Heap        len (rec/tot):     54/    54, tx:        756, lsn: 0/017E5490, prev 0/017E3880, desc: DELETE off: 44, flags: 0x00, blkref #0: rel 1663/5/16384 blk 65
rmgr: Heap        len (rec/tot):     54/    54, tx:        756, lsn: 0/017E5590, prev 0/017E3880, desc: DELETE off: 45, flags: 0x00, blkref #0: rel 1663/5/16384 blk 65
rmgr: Heap        len (rec/tot):     54/    54, tx:        757, lsn: 0/017E5690, prev 0/017E3880, desc: DELETE off: 46, flags: 0x00, blkref #0: rel 1663/5/99999 blk 65
rmgr: Transaction len (rec/tot):     34/    34, tx:        757, lsn: 0/017E5790, prev 0/017E3840, desc: COMMIT 2026-12-22 03:33:41.000001 UTC
rmgr: Transaction len (rec/tot):    934/   934, tx:        755, lsn: 0/017E6000, prev 0/017E5790, desc: COMMIT 2026-12-22 03:33:42.5 UTC; subxacts: 756; inval msgs: catcache 38
rmgr: Transaction len (rec/tot):    901/   901, tx:        763, lsn: 0/01C7CB00, prev 0/01C7CAC8, desc: COMMIT 2026-12-22 03:33:43.585150 UTC; rels: base/5/16392 base/5/16396; dropped stats: 2/5/16396 2/5/16392; inval msgs: catcache 19
rmgr: Transaction len (rec/tot):    361/   361, tx:        764, lsn: 0/01C7D650, prev 0/01C7D5C0, desc: ABORT 2026-12-22 03:33:43.591069 UTC; rels: base/5/16390
rmgr: Heap        len (rec/tot):    205/   205, tx:          0, lsn: 0/01C7ECE8, prev 0/01C7ECA8, desc: INPLACE off: 4; inval msgs: catcache 21, blkref #0: rel 1664/0/1262 blk 0
rmgr: Heap        len (rec/tot):     54/    54, tx:        766, lsn: 0/01C7ED80, prev 0/01C7ECE8, desc: DELETE xmax: 766, off: 4, infobits: [KEYS_UPDATED], flags: 0x00, blkref #0: rel 1664/0/1262 blk 0
rmgr: Database    len (rec/tot):     38/    38, tx:        766, lsn: 0/01C7EEC0, prev 0/01C7EE48, desc: DROP dir 1663/16414
rmgr: Transaction len (rec/tot):     66/    66, tx:        766, lsn: 0/01C7F000, prev 0/01C7EEC0, desc: COMMIT 2026-12-22 03:33:44.100000 UTC; inval msgs: catcache 21; sync
`

// runWALScript runs the real script with a pg_waldump that prints what it is given.
func runWALScript(t *testing.T, lines string, code int, env map[string]string) (out, seen string) {
	t.Helper()
	dir := t.TempDir()
	bin, archive := filepath.Join(dir, "bin"), filepath.Join(dir, "archive")
	for _, d := range []string{bin, filepath.Join(archive, ".shipped"), filepath.Join(dir, "data", "pg_wal")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// One segment is compressed, one lies plain in the archive, the last is still the database's.
	var gz strings.Builder
	z := gzip.NewWriter(&gz)
	_, _ = z.Write([]byte("first"))
	_ = z.Close()
	write(filepath.Join(archive, ".shipped", "000000010000000000000001.gz"), gz.String())
	write(filepath.Join(archive, "000000010000000000000002"), "second")
	write(filepath.Join(dir, "data", "pg_wal", "000000010000000000000003"), "third")
	write(filepath.Join(dir, "lines"), lines)
	write(filepath.Join(bin, "pg_waldump"), fmt.Sprintf("#!/bin/sh\n[ \"$1\" = -p ] && (cd \"$2\" && for f in *; do echo \"$f $(cat \"$f\")\"; done) > %q\necho \"$@\" >> %q\ncat %q\nexit %d\n",
		filepath.Join(dir, "seen"), filepath.Join(dir, "seen"), filepath.Join(dir, "lines"), code))
	cmd := exec.Command("sh", "-c", walScript)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "ARCHIVE="+archive, "PGDATA="+filepath.Join(dir, "data"), "TIMELINE=1",
		"SEGMENTS=000000010000000000000001 000000010000000000000002 000000010000000000000003", "START=0/1000000", "END=0/3000000", "KINDS=-r Transaction", "CARRY=", "NEXT=")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("the script: %v", err)
	}
	s, _ := os.ReadFile(filepath.Join(dir, "seen"))
	return string(raw), string(s)
}

func manyDeletes(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "rmgr: Heap        len (rec/tot):     54/    54, tx:        755, lsn: 0/017E4%03X, prev 0/017E3880, desc: DELETE off: %d, flags: 0x00, blkref #0: rel 1663/5/16384 blk 64\n", 0x4A0+i, i)
	}
	return b.String()
}

func TestTheLogSaysWhen(t *testing.T) {
	if _, err := exec.LookPath("awk"); err != nil {
		t.Skip("no awk here")
	}
	out, seen := runWALScript(t, fmt.Sprintf(walLines, manyDeletes(9)), 0, map[string]string{"FILES": "5/16384 5/16392 5/16390", "DATABASES": "16414"})
	if want := "000000010000000000000001 first\n000000010000000000000002 second\n000000010000000000000003 third\n"; !strings.HasPrefix(seen, want) {
		t.Errorf("it read %q", seen)
	}
	f := walFindings{files: map[string]walEvent{}, deletes: map[string]map[uint64]walDelete{}, databases: map[int64]walEvent{}}
	carry := ""
	if !f.read(out, &carry) || carry != "" {
		t.Fatalf("not read to the end, or something is left over (%q):\n%s", carry, out)
	}
	at := func(l lostTable) string {
		e, ok := f.moment(l)
		if !ok {
			return "unknown"
		}
		s := formatLSN(e.lsn) + " " + e.at.Format("15:04:05.999999")
		if !e.before.IsZero() {
			s += " after " + e.before.Format("15:04:05.999999")
		}
		return s
	}
	for _, c := range []struct {
		what string
		lost lostTable
		want string
	}{
		{"twelve rows deleted by one transaction, two of them in a savepoint", lostTable{DatabaseID: 5, Files: []int64{16384}, Rows: 12, Unsure: true}, "0/17E6000 03:33:42.5"},
		{"the same, but the table had a hundred", lostTable{DatabaseID: 5, Files: []int64{16384}, Rows: 100, Unsure: true}, "unknown"},
		{"truncated", lostTable{DatabaseID: 5, Files: []int64{16392}, Rows: 100, Unsure: true}, "0/1C7CB00 03:33:43.58515"},
		{"dropped by a transaction that was rolled back", lostTable{DatabaseID: 5, Files: []int64{16390}, Rows: 100}, "unknown"},
		{"another table", lostTable{DatabaseID: 5, Files: []int64{99999}, Rows: 1}, "unknown"},
		// The position is that of the mark in pg_database: after it, the database cannot be opened.
		{"the database dropped", lostTable{DatabaseID: 16414, NoDatabase: true}, "0/1C7ECE8 03:33:44.1 after 03:33:43.58515"},
	} {
		if got := at(c.lost); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	// pg_waldump stops where a segment is missing: what was found counts, "end" is not said.
	if out, _ := runWALScript(t, fmt.Sprintf(walLines, ""), 1, map[string]string{"FILES": "5/16392"}); f.read(out, &carry) || !strings.Contains(out, "files\t0/01C7CB00") {
		t.Errorf("a log that breaks off: %s", out)
	}
}

// A transaction that deletes in one window and commits in the next.
func TestTheLogInWindows(t *testing.T) {
	first, _ := runWALScript(t, manyDeletes(9), 0, map[string]string{"FILES": "5/16384"})
	f := walFindings{files: map[string]walEvent{}, deletes: map[string]map[uint64]walDelete{}, databases: map[int64]walEvent{}}
	carry := ""
	if !f.read(first, &carry) || carry != "755 5/16384 rows 9" {
		t.Fatalf("carried: %q", carry)
	}
	second, _ := runWALScript(t, manyDeletes(3)+"rmgr: Transaction len (rec/tot): 66/ 66, tx: 755, lsn: 0/017F0000, prev 0/0, desc: COMMIT 2026-12-22 03:33:42.500000 UTC\n", 0, map[string]string{"FILES": "5/16384", "CARRY": carry})
	f.read(second, &carry)
	if e, ok := f.moment(lostTable{DatabaseID: 5, Files: []int64{16384}, Rows: 12, Unsure: true}); !ok || e.lsn != 0x17F0000 {
		t.Errorf("not put together: %+v\n%s", f.deletes, second)
	}
	// What begins in the next window is left to it.
	if out, _ := runWALScript(t, "rmgr: Transaction len (rec/tot): 901/ 901, tx: 763, lsn: 0/01C7CB00, prev 0/0, desc: COMMIT 2026-12-22 03:33:43.585150 UTC; rels: base/5/16392\n", 0, map[string]string{"FILES": "5/16392", "NEXT": "0/01"}); strings.Contains(out, "files") {
		t.Errorf("read twice: %s", out)
	}
}

func TestReadWAL(t *testing.T) {
	at := func(lsn, segment string) tableCensus { return tableCensus{LSN: lsn, Segment: segment} }
	was, now := at("0/1000028", "000000010000000000000001"), at("0/28A00000", "000000010000000000000028")
	lost := []lostTable{{DatabaseID: 5, Files: []int64{16392}, Rows: 10}}
	var asked []string
	line := "files\t0/1C7CB00\t2026-12-22 03:33:43.585150\t5/16392\n"
	run := func(answers ...string) func(map[string]string) (string, error) {
		asked = nil
		return func(env map[string]string) (string, error) {
			s := strings.Fields(env["SEGMENTS"])
			asked = append(asked, fmt.Sprintf("%s..%s %s-%s %q", s[0][16:], s[len(s)-1][16:], env["START"], env["END"], env["NEXT"]))
			if len(asked) > len(answers) {
				return "", errors.New("asked too often")
			}
			return answers[len(asked)-1], nil
		}
	}
	f, err := readWAL(was, now, lost, run("end\n", "end\n", "end\n"))
	if err != nil || !f.complete || f.has(lost) {
		t.Errorf("a log without them: %v, %+v", err, f)
	}
	if want := []string{`00000001..00000011 0/1000028-0/12000000 "0/11"`, `00000011..00000021 0/11000000-0/22000000 "0/21"`, `00000021..00000028 0/21000000-0/28A00000 ""`}; !slices.Equal(asked, want) {
		t.Errorf("the windows are\n%s", strings.Join(asked, "\n"))
	}
	if f, err := readWAL(was, now, lost, run("end\n", line)); err != nil || !f.complete || !f.has(lost) || len(asked) != 2 {
		t.Errorf("found in the second window: %v after %d", err, len(asked))
	}
	if f, err := readWAL(was, now, lost, run("end\n", "")); err == nil || f.complete {
		t.Error("a gap in the log is not its end")
	}
	for name, other := range map[string]tableCensus{"another timeline": at("0/28A00000", "000000020000000000000028"), "backwards": at("0/28", "000000010000000000000000"), "nothing": {}} {
		if _, err := readWAL(was, other, lost, run()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLossesOf(t *testing.T) {
	clock := time.Date(2026, 12, 22, 14, 2, 11, 0, time.UTC)
	was := tableCensus{At: clock.Add(-40 * time.Second), LSN: "0/1000028"}
	table := func(name string, file int64) lostTable {
		return lostTable{DatabaseID: 5, Database: "app", Name: name, Files: []int64{file}, Rows: 5}
	}
	lost := []lostTable{table("late", 3), table("b", 2), table("a", 1)}
	f := walFindings{files: map[string]walEvent{"5/1": {lsn: 0x1000, at: clock}, "5/2": {lsn: 0x2000, at: clock.Add(time.Second)}, "5/3": {lsn: 0x3000, at: clock.Add(15 * time.Second)}}}
	out := lossesOf(lost, &f, was, clock.Add(40*time.Second))
	if len(out) != 2 || lostNames(out[0].tables) != "a, b" || !out[0].exact || !out[0].happened.Equal(clock) || out[0].targetLSN != "0/1000" || !out[0].targetAt.Equal(clock.Add(-time.Microsecond)) ||
		lostNames(out[1].tables) != "late" || out[1].targetLSN != "0/3000" || !out[1].tables[0].Went.Equal(clock.Add(15*time.Second)) {
		t.Errorf("%+v", out)
	}
	// One of them is not in the log: only what the last round saw is certain.
	delete(f.files, "5/3")
	out = lossesOf(lost, &f, was, clock.Add(20*time.Second))
	if len(out) != 1 || len(out[0].tables) != 3 || out[0].exact || !out[0].happened.Equal(clock.Add(20*time.Second)) || out[0].targetLSN != "0/1000028" || !out[0].targetAt.Equal(was.At) {
		t.Errorf("not in the log: %+v", out)
	}
	// A database that was dropped and created again is asked for by its old number.
	d := lostTable{DatabaseID: 7, Database: "app", Name: "a", Renewed: true, Emptied: true}
	f.databases = map[int64]walEvent{7: {lsn: 0x4000, at: clock, before: clock.Add(-time.Second)}}
	if out = lossesOf([]lostTable{d}, &f, was, clock); len(out) != 1 || !out[0].exact || !out[0].targetAt.Equal(clock.Add(-time.Second-time.Microsecond)) {
		t.Errorf("a database made anew: %+v", out)
	}
}

func TestProvenLosses(t *testing.T) {
	gone := lostTable{Name: "gone", Rows: 5}
	small, large := lostTable{Name: "small", Rows: 40, Unsure: true, Emptied: true}, lostTable{Name: "large", Rows: 4000, Unsure: true, Emptied: true}
	names := func(l []lostTable) string { return strings.ReplaceAll(lostNames(l), "/", "") }
	if got := names(provenLosses([]lostTable{gone, small, large}, &walFindings{complete: true})); got != "gone" {
		t.Errorf("the whole log without a trace: %s", got)
	}
	if got := names(provenLosses([]lostTable{gone, small, large}, &walFindings{})); got != "gone, large emptied?" {
		t.Errorf("without the log: %s, want the dropped one and the large one", got)
	}
	// All with fewer rows than before: one transaction, a reset. One by one, somebody's nightly job.
	a, b := lostTable{DatabaseID: 5, Name: "a", Files: []int64{1}, Rows: 9, Emptied: true, Together: true}, lostTable{DatabaseID: 5, Name: "b", Files: []int64{2}, Rows: 9, Emptied: true, Together: true}
	f := walFindings{files: map[string]walEvent{"5/1": {lsn: 0x1000}, "5/2": {lsn: 0x1000}}, complete: true}
	if got := provenLosses([]lostTable{a, b}, &f); len(got) != 2 {
		t.Errorf("one commit: %v", got)
	}
	f.files["5/2"] = walEvent{lsn: 0x2000}
	if got := provenLosses([]lostTable{a, b}, &f); len(got) != 0 {
		t.Errorf("two commits: %v", got)
	}
	if got := provenLosses([]lostTable{a, b}, &walFindings{}); len(got) != 0 {
		t.Errorf("without the log: %v", got)
	}
}
