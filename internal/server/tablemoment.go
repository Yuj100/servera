package server

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// When exactly did the tables go (ADR 0107)? The write-ahead log knows: the commit of a DROP or a
// TRUNCATE names the files it removes, a DELETE leaves a record for each row, and DROP DATABASE first
// marks the database as gone. walScript reads the segments between two rounds with the pg_waldump of
// the database's own image, a few at a time, and says which of the wanted files went where in the log.

//go:embed tablemoment.sh
var walScript string

const (
	walSegmentBytes = 16 << 20
	walWindow       = 16              // segments unpacked at a time
	walWindowsMost  = 200             // … and how often: two days of a quiet database, 50 GB of a busy one
	walTimeout      = 3 * time.Minute // for all of it; the alarm waits for this
	walWantedMost   = 6000            // files asked for; what fits in the environment of a command
)

// walEvent is a place in the log where wanted tables went.
type walEvent struct {
	lsn    uint64
	at     time.Time // of the commit
	before time.Time // of the commit before, for DROP DATABASE; zero when there was none
}

// walFindings are what the log says: by file ("16384/16392") the commit that removed it, by file the
// transactions that deleted many rows from it, by number the databases dropped.
type walFindings struct {
	files     map[string]walEvent
	deletes   map[string]map[uint64]walDelete // file → commit → rows
	databases map[int64]walEvent
	complete  bool            // the log was read to its end, or everything was found
	kept      map[string]bool // MySQL: by key, those it says are only renamed or altered
}

type walDelete struct {
	walEvent
	rows int64
}

func parseLSN(s string) (uint64, bool) {
	hi, lo, ok := strings.Cut(s, "/")
	h, err1 := strconv.ParseUint(hi, 16, 32)
	l, err2 := strconv.ParseUint(lo, 16, 32)
	return h<<32 | l, ok && err1 == nil && err2 == nil
}

func formatLSN(n uint64) string { return fmt.Sprintf("%X/%X", n>>32, n&0xFFFFFFFF) }

// walSegments names the segments from one position to another, on one timeline.
func walSegments(timeline string, from, to uint64) []string {
	var out []string
	for n := from / walSegmentBytes; n <= to/walSegmentBytes; n++ {
		out = append(out, fmt.Sprintf("%s%08X%08X", timeline, n/256, n%256))
	}
	return out
}

// searchWAL reads the log between two rounds for what became of the lost tables.
func (s *Server) searchWAL(ctx context.Context, t *dbTarget, was, now tableCensus, lost []lostTable) (walFindings, error) {
	return readWAL(was, now, lost, func(env map[string]string) (string, error) {
		res, err := s.dbExec(ctx, t, []string{"sh", "-c", walScript}, env, "", walTimeout)
		switch {
		case err != nil:
			return "", err
		case res.ExitCode != 0:
			return "", errors.New(strings.TrimSpace(res.Stderr))
		case res.Truncated:
			return "", errors.New("the log says too much")
		}
		return res.Stdout, nil
	})
}

// readWAL runs walScript over the log, window by window, until everything is found.
func readWAL(was, now tableCensus, lost []lostTable, run func(env map[string]string) (string, error)) (walFindings, error) {
	f := walFindings{files: map[string]walEvent{}, deletes: map[string]map[uint64]walDelete{}, databases: map[int64]walEvent{}}
	from, ok1 := parseLSN(was.LSN)
	to, ok2 := parseLSN(now.LSN)
	if !ok1 || !ok2 || to < from || len(was.Segment) != 24 || len(now.Segment) != 24 {
		return f, errors.New("the position in the log is not known")
	}
	if was.Segment[:8] != now.Segment[:8] {
		return f, errors.New("the database moved to its standby meanwhile")
	}
	timeline, err := strconv.ParseUint(was.Segment[:8], 16, 32)
	if err != nil {
		return f, err
	}
	var files, databases []string
	kinds := "-r Transaction"
	rows := false
	for _, l := range lost {
		if l.NoDatabase || l.Renewed {
			if d := strconv.FormatInt(l.DatabaseID, 10); !slices.Contains(databases, d) {
				databases = append(databases, d)
			}
			continue
		}
		rows = rows || l.Unsure
		for _, n := range l.Files {
			if len(files) < walWantedMost {
				files = append(files, walFile(l.DatabaseID, n))
			}
		}
	}
	if len(databases) > 0 {
		kinds += " -r Database"
	}
	if rows || len(databases) > 0 {
		kinds += " -r Heap"
	}
	segments := walSegments(was.Segment[:8], from, to)
	carry, start := "", was.LSN
	deadline := time.Now().Add(walTimeout)
	for i := 0; i < walWindowsMost; i++ {
		// One segment more than is read: a record can end in the next one. What begins there is read
		// again, in its place, with the next window.
		n := min(len(segments), walWindow+1)
		last := n == len(segments)
		env := map[string]string{"ARCHIVE": walArchiveDir, "SEGMENTS": strings.Join(segments[:n], " "), "TIMELINE": strconv.FormatUint(timeline, 10), "KINDS": kinds,
			"START": start, "END": now.LSN, "FILES": strings.Join(files, " "), "DATABASES": strings.Join(databases, " "), "CARRY": carry, "NEXT": ""}
		next := (from/walSegmentBytes + uint64((i+1)*walWindow)) * walSegmentBytes
		if !last {
			env["END"] = formatLSN(next + walSegmentBytes)
			env["NEXT"] = fmt.Sprintf("%X/%02X", next>>32, next&0xFFFFFFFF/walSegmentBytes)
		}
		out, err := run(env)
		if err != nil {
			return f, err
		}
		ended := f.read(out, &carry)
		if f.has(lost) || ended && last {
			f.complete = true
			return f, nil
		}
		if !ended {
			return f, errors.New("a part of the log is not in the archive")
		}
		if time.Now().After(deadline) {
			break
		}
		segments, start = segments[walWindow:], formatLSN(next)
	}
	return f, errors.New("there is too much of the log to read")
}

func walFile(database, file int64) string {
	return strconv.FormatInt(database, 10) + "/" + strconv.FormatInt(file, 10)
}

// read takes what the script printed for one window: tab-separated facts, and an "end" when
// pg_waldump got to the window's end. carry is what the next window has to know.
func (f *walFindings) read(out string, carry *string) (ended bool) {
	const clock = "2006-01-02 15:04:05.999999"
	var open []string
	for _, line := range strings.Split(out, "\n") {
		p := strings.Split(line, "\t")
		switch {
		case p[0] == "end":
			ended = true
		case p[0] == "open" && len(p) == 5:
			open = append(open, p[1:]...)
		case len(p) >= 4:
			lsn, ok := parseLSN(p[1])
			at, err := time.Parse(clock, p[2])
			if !ok || err != nil {
				continue
			}
			e := walEvent{lsn: lsn, at: at}
			switch p[0] {
			case "files":
				for _, name := range strings.Fields(p[3]) {
					if _, ok := f.files[name]; !ok {
						f.files[name] = e
					}
				}
			case "rows":
				n, _ := strconv.ParseInt(p[len(p)-1], 10, 64)
				if f.deletes[p[3]] == nil {
					f.deletes[p[3]] = map[uint64]walDelete{}
				}
				f.deletes[p[3]][lsn] = walDelete{e, n}
			case "database":
				e.before, _ = time.Parse(clock, p[len(p)-1])
				if d, err := strconv.ParseInt(p[3], 10, 64); err == nil {
					if _, ok := f.databases[d]; !ok {
						f.databases[d] = e
					}
				}
			}
		}
	}
	*carry = strings.Join(open, " ")
	return ended
}

// moment is when a lost table went.
func (f *walFindings) moment(l lostTable) (walEvent, bool) {
	if l.NoDatabase || l.Renewed {
		e, ok := f.databases[l.DatabaseID]
		return e, ok
	}
	var first walEvent
	found := false
	earlier := func(e walEvent) {
		if !found || e.lsn < first.lsn {
			first, found = e, true
		}
	}
	deleted := map[uint64]walDelete{}
	for _, n := range l.Files {
		name := walFile(l.DatabaseID, n)
		if e, ok := f.files[name]; ok {
			earlier(e)
		}
		for lsn, d := range f.deletes[name] {
			d.rows += deleted[lsn].rows
			deleted[lsn] = d
		}
	}
	if !found && l.Unsure {
		for _, d := range deleted {
			// One transaction took them, or nearly all: the count is an estimate.
			if d.rows >= emptiedFrom && d.rows*5 >= l.Rows*4 {
				earlier(d.walEvent)
			}
		}
	}
	return first, found
}

func (f *walFindings) has(lost []lostTable) bool {
	return !slices.ContainsFunc(lost, func(l lostTable) bool { _, ok := f.moment(l); return !ok })
}
