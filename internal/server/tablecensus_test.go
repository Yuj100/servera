package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// round builds what one census saw, a minute after the other. A table is "name rows"; a leading #n sets
// its number, otherwise its name does, so the same name is the same table in every round.
var censusStart = time.Date(2026, 12, 22, 13, 0, 0, 0, time.UTC)

func round(minute int, tables ...string) tableCensus {
	c := tableCensus{At: censusStart.Add(time.Duration(minute) * time.Minute), Cluster: "c1", LSN: "0/1000000", Segment: "000000010000000000000001"}
	db := censusDB{OID: 5, Name: "app"}
	for _, t := range tables {
		f := strings.Fields(t)
		var oid, rows, deleted int64
		if n, ok := strings.CutPrefix(f[0], "#"); ok {
			fmt.Sscan(n, &oid)
			f = f[1:]
		}
		fmt.Sscan(f[1], &rows)
		schema, name := "public", f[0]
		if s, n, ok := strings.Cut(name, "."); ok {
			schema, name = s, n
		}
		if oid == 0 {
			for _, b := range []byte(f[0]) {
				oid = oid*31%100_000 + int64(b)
			}
			oid += 1000
		}
		file := oid
		var bytes int64
		if rows != 0 {
			bytes = max(rows, 1) * 100
		}
		for _, opt := range f[2:] {
			switch k, v, _ := strings.Cut(opt, "="); k {
			case "file":
				fmt.Sscan(v, &file)
			case "deleted":
				fmt.Sscan(v, &deleted)
			case "bytes":
				fmt.Sscan(v, &bytes)
			}
		}
		db.Tables = append(db.Tables, censusTable{OID: oid, Schema: schema, Name: name, Files: []int64{file}, Rows: rows, Bytes: bytes, Deleted: deleted})
	}
	c.DBs = []censusDB{db}
	return c
}

// watch runs rounds through weigh as the server does, and says what was lost first and in which round.
func watch(rounds ...tableCensus) (lost []lostTable, everything bool, minute int) {
	watchOn(rounds, func(v verdict, m int) bool {
		lost, everything, minute = v.lost, v.everything, m
		return false
	})
	return lost, everything, minute
}

// watchOn goes on after a loss while told says so.
func watchOn(rounds []tableCensus, told func(v verdict, minute int) bool) {
	var good, doubt *tableCensus
	var since time.Time
	var before []lostTable
	for _, now := range rounds {
		if good == nil {
			now.begin()
			good = &now
			continue
		}
		v := weigh(*good, doubt, since, now)
		doubt, since = v.doubt, v.doubtSince
		if len(v.lost) > 0 {
			v.keep.carry(*good, v.lost)
			before = append(before, v.lost...)
			if !told(v, int(now.At.Sub(censusStart).Minutes())) {
				return
			}
		}
		if v.keep != nil {
			if v.keep.hasNew() {
				v.keep.recall(before)
			}
			good = v.keep
		}
	}
}

// allLost is every loss of a course of rounds, each with its minute.
func allLost(rounds ...tableCensus) string {
	var out []string
	watchOn(rounds, func(v verdict, m int) bool {
		out = append(out, fmt.Sprintf("%d: %s", m, lostNames(v.lost)))
		return true
	})
	return strings.Join(out, "; ")
}

func lostNames(lost []lostTable) string {
	var out []string
	for _, l := range lost {
		n := l.Name
		if l.Emptied {
			n += " emptied"
		}
		if l.Unsure {
			n += "?"
		}
		if l.Together {
			n += " together"
		}
		if l.Database != "app" {
			n = l.Database + "/" + n
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func TestWhatIsALoss(t *testing.T) {
	const old = 200 // minutes: longer than anything here is "passing"
	base := func(m int) tableCensus {
		return round(m, "users 14310", "orders 90000", "_prisma_migrations 12", "drafts 0")
	}
	for _, c := range []struct {
		name       string
		rounds     []tableCensus
		lost       string
		everything bool
	}{
		{"nothing happens", []tableCensus{base(0), base(1), base(2), base(3)}, "", false},
		{"everything dropped", []tableCensus{base(0), base(1), round(2), round(3)}, "_prisma_migrations, orders, users", true},
		{"one table dropped", []tableCensus{base(0), base(1), round(2, "orders 90000", "_prisma_migrations 12"), round(3, "orders 90000", "_prisma_migrations 12")}, "users", false},
		{"only the migration tool's table stayed", []tableCensus{base(0), base(1), round(2, "_prisma_migrations 12"), round(3, "_prisma_migrations 12")}, "orders, users", true},
		{"an empty table dropped", []tableCensus{base(0), base(1), round(2, "users 14310", "orders 90000", "_prisma_migrations 12"), round(3, "users 14310", "orders 90000", "_prisma_migrations 12")}, "", false},
		{"gone in one round only", []tableCensus{base(0), base(1), round(2, "orders 90000"), base(3), base(4)}, "", false},
		{"created, and gone a minute later", []tableCensus{base(0), base(1), round(2, "users 14310", "orders 90000", "_prisma_migrations 12", "tmp 5000"), base(3), base(4)}, "", false},
		{"a renamed table", []tableCensus{round(0, "#7 users 100"), round(1, "#7 users 100"), round(2, "#7 people 100"), round(3, "#7 people 100")}, "", false},
		{"a renamed schema", []tableCensus{round(0, "#7 public.users 100"), round(1, "#7 public.users 100"), round(2, "#7 app.users 100"), round(3, "#7 app.users 100")}, "", false},
		{"swapped for a new table of its name", []tableCensus{round(0, "#7 users 100"), round(1, "#7 users 100"), round(2, "#8 users 104"), round(3, "#8 users 104")}, "", false},
		{"created again, empty", []tableCensus{round(0, "#7 users 3"), round(1, "#7 users 3"), round(2, "#8 users 0"), round(3, "#8 users 0")}, "users emptied", true},
		{"created again, with the seeds only", []tableCensus{round(0, "#7 users 14310", "#9 roles 4"), round(1, "#7 users 14310", "#9 roles 4"), round(2, "#8 users 3", "#10 roles 4"), round(3, "#8 users 3", "#10 roles 4")}, "users emptied", false},
		{"made again beside others that went, and written to already", []tableCensus{round(0, "#7 users 14310", "#9 notes 400"), round(1, "#7 users 14310", "#9 notes 400"), round(2, "#8 users 0", "#10 notes 90"), round(3, "#8 users 0", "#10 notes 200")}, "notes emptied, users emptied", true},
		{"made again on its own, with fewer rows", []tableCensus{round(0, "#7 users 14310", "#9 notes 400"), round(1, "#7 users 14310", "#9 notes 400"), round(2, "#7 users 14310", "#10 notes 90"), round(3, "#7 users 14310", "#10 notes 200")}, "", false},
		{"built anew once, and now empty", []tableCensus{round(0, "#7 report 5000", "users 9"), round(1, "#7 report 5000", "users 9"), round(2, "#8 report 5100", "users 9"), round(3, "#8 report 5100", "users 9"), round(4, "#9 report 0", "users 9"), round(5, "#9 report 0", "users 9")}, "report emptied", false},
		{"built anew over and over, and empty today", []tableCensus{round(0, "#7 report 5000", "users 9"), round(1, "#7 report 5000", "users 9"), round(2, "#8 report 5100", "users 9"), round(3, "#9 report 5100", "users 9"), round(4, "#10 report 5100", "users 9"), round(5, "#11 report 0", "users 9"), round(6, "#11 report 0", "users 9")}, "", false},
		{"all made anew with nearly the same rows", []tableCensus{round(0, "#7 users 1000", "#9 notes 400"), round(1, "#7 users 1000", "#9 notes 400"), round(2, "#8 users 990", "#10 notes 380"), round(3, "#8 users 990", "#10 notes 380")}, "", false},
		{"a reset with many seeds", []tableCensus{round(0, "#7 users 1000", "#9 notes 400", "#11 roles 4"), round(1, "#7 users 1000", "#9 notes 400", "#11 roles 4"), round(2, "#8 users 500", "#10 notes 40", "#12 roles 4"), round(3, "#8 users 500", "#10 notes 40", "#12 roles 4")}, "notes emptied together, users emptied together", false},
		{"a reset with a few seeds in all", []tableCensus{round(0, "#7 users 1000", "#9 notes 400", "#11 roles 4"), round(1, "#7 users 1000", "#9 notes 400", "#11 roles 4"), round(2, "#8 users 101", "#10 notes 3", "#12 roles 4"), round(3, "#8 users 101", "#10 notes 3", "#12 roles 4")}, "notes emptied, users emptied", false},
		{"filled again by one long transaction", []tableCensus{base(0), base(1), round(2, "users 0 file=99 bytes=2000000", "orders 90000", "_prisma_migrations 12"), round(3, "users 0 file=99 bytes=4000000", "orders 90000", "_prisma_migrations 12"), round(20, "users 0 file=99 bytes=9000000", "orders 90000", "_prisma_migrations 12"), round(21, "users 14310 file=99", "orders 90000", "_prisma_migrations 12")}, "", false},
		{"it never came to its end", []tableCensus{base(0), base(1), round(2, "users 0 file=99 bytes=2000000", "orders 90000", "_prisma_migrations 12"), round(3, "users 0 file=99 bytes=2000000", "orders 90000", "_prisma_migrations 12"), round(70, "users 0 file=99 bytes=2000000", "orders 90000", "_prisma_migrations 12")}, "users emptied?", false},
		{"truncated", []tableCensus{base(0), base(1), round(2, "users 0 file=99", "orders 90000", "_prisma_migrations 12"), round(3, "users 0 file=99", "orders 90000", "_prisma_migrations 12")}, "users emptied?", false},
		{"truncated while the app writes on", []tableCensus{base(0), base(1), round(2, "users 80 file=99", "orders 90000"), round(3, "users 240 file=99", "orders 90000", "_prisma_migrations 12")}, "users emptied?", false},
		{"rewritten in place", []tableCensus{base(0), base(1), round(2, "users 14310 file=99", "orders 90000", "_prisma_migrations 12"), round(3, "users 14310 file=99", "orders 90000", "_prisma_migrations 12")}, "", false},
		{"all rows deleted", []tableCensus{base(0), base(1), round(2, "users 0 deleted=14310", "orders 90000", "_prisma_migrations 12"), round(3, "users 0 deleted=14310", "orders 90000", "_prisma_migrations 12")}, "users emptied?", false},
		{"a queue that runs empty", []tableCensus{round(0, "users 9", "jobs 40 deleted=90000"), round(1, "users 9", "jobs 60 deleted=90100"), round(2, "users 9", "jobs 0 deleted=90160"), round(3, "users 9", "jobs 0 deleted=90160")}, "", false},
		{"a few rows deleted from a small table", []tableCensus{round(0, "users 900", "flags 4"), round(1, "users 900", "flags 4"), round(2, "users 900", "flags 0"), round(3, "users 900", "flags 0")}, "", false},
		{"tables rotated by date", []tableCensus{
			round(0, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"), round(1, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"),
			round(2, "ev_2026_11 100", "ev_2026_12 100"), round(3, "ev_2026_11 100", "ev_2026_12 100")}, "", false},
		{"the newest of the dated tables dropped", []tableCensus{
			round(0, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"), round(1, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"),
			round(2, "ev_2026_10 100", "ev_2026_11 100"), round(3, "ev_2026_10 100", "ev_2026_11 100")}, "ev_2026_12", false},
		{"old and new dated tables dropped together", []tableCensus{
			round(0, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"), round(1, "ev_2026_10 100", "ev_2026_11 100", "ev_2026_12 100"),
			round(2, "ev_2026_11 100"), round(3, "ev_2026_11 100")}, "ev_2026_10, ev_2026_12", false},
		{"a staging table beside old ones", []tableCensus{round(0, "users 900"), round(1, "users 900"), round(old, "users 900", "load 700"), round(old+1, "users 900", "load 700"), round(old+30, "users 900"), round(old+31, "users 900")}, "", false},
		{"a table of a day beside old ones", []tableCensus{round(0, "users 900"), round(1, "users 900"), round(old, "users 900", "load 700"), round(old+1, "users 900", "load 700"), round(old+1440, "users 900", "load 700"), round(old+1441, "users 900"), round(old+1442, "users 900")}, "load", false},
		{"a new database's tables, all of them", []tableCensus{round(0), round(5, "users 90", "orders 80"), round(6, "users 90", "orders 80"), round(7), round(8)}, "orders, users", true},
		{"rows nobody counted", []tableCensus{round(0, "users -1"), round(1, "users -1"), round(2), round(3)}, "users", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			lost, everything, _ := watch(c.rounds...)
			if got := lostNames(lost); got != c.lost || everything != c.everything {
				t.Errorf("lost %q (everything: %v), want %q (%v)", got, everything, c.lost, c.everything)
			}
		})
	}
}

// While tables go one after the other, one more round is waited for, but not for ever; and what goes last
// is not forgotten.
func TestALossThatTakesAWhile(t *testing.T) {
	all := []string{"a 100", "b 100", "c 100", "d 100", "e 100"}
	if got := allLost(round(0, all...), round(1, all...), round(2, all[1:]...), round(3, all[2:]...), round(4, all[2:]...), round(5, all[2:]...)); got != "4: a, b" {
		t.Errorf("two rounds: %s", got)
	}
	var rounds []tableCensus
	for m, left := range []int{5, 5, 4, 3, 2, 1, 1, 1} {
		rounds = append(rounds, round(m, all[5-left:]...))
	}
	if got := allLost(rounds...); got != "4: a, b; 6: c, d" {
		t.Errorf("one a minute: %s", got)
	}
}

// What happened once says nothing about the next time.
func TestEveryLossCounts(t *testing.T) {
	stays := "orders 100"
	for _, c := range []struct {
		name, want string
		rounds     []tableCensus
	}{
		{"reset, filled, reset again", "3: users emptied; 11: users emptied; 21: users emptied", []tableCensus{
			round(0, "#7 users 5000", stays), round(1, "#7 users 5000", stays), round(2, "#8 users 0", stays), round(3, "#8 users 0", stays), round(4, "#8 users 6000", stays), round(5, "#8 users 6000", stays),
			round(10, "#9 users 0", stays), round(11, "#9 users 0", stays), round(12, "#9 users 6000", stays), round(13, "#9 users 6000", stays), round(20, "#10 users 0", stays), round(21, "#10 users 0", stays)}},
		{"dropped, brought back, dropped again within the hour", "202: users; 206: users", []tableCensus{
			round(0, "users 5000", stays), round(1, "users 5000", stays), round(201, stays), round(202, stays), round(203, "#8 users 5000", stays), round(204, "#8 users 5000", stays), round(205, stays), round(206, stays)}},
		{"emptied, filled, emptied", "3: users emptied?; 7: users emptied?", []tableCensus{
			round(0, "users 5000", stays), round(1, "users 5000", stays), round(2, "users 0 file=8", stays), round(3, "users 0 file=8", stays), round(4, "users 5000 file=8", stays), round(5, "users 5000 file=8", stays),
			round(6, "users 0 file=9", stays), round(7, "users 0 file=9", stays)}},
	} {
		if got := allLost(c.rounds...); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestPartitionsAreNotLosses(t *testing.T) {
	with := func(c tableCensus, rows int64, files []int64, children ...int64) tableCensus {
		c.DBs[0].Tables = append(c.DBs[0].Tables, censusTable{OID: 50, Schema: "public", Name: "events", Rows: rows, Bytes: rows * 100, Files: files})
		c.DBs[0].Children = children
		return c
	}
	// The oldest partition is dropped.
	lost, _, _ := watch(with(round(0), 300, []int64{53, 52, 51}, 51, 52, 53), with(round(1), 300, []int64{53, 52, 51}, 51, 52, 53), with(round(2), 200, []int64{53, 52}, 52, 53), with(round(3), 200, []int64{53, 52}, 52, 53))
	if len(lost) != 0 {
		t.Errorf("dropped partition: %s", lostNames(lost))
	}
	// It is detached first, is a table of its own for a while, and is dropped then.
	lost, _, _ = watch(with(round(0), 300, []int64{53, 52, 51}, 51, 52, 53), with(round(1), 300, []int64{53, 52, 51}, 51, 52, 53),
		with(round(2, "#51 events_old 100"), 200, []int64{53, 52}, 52, 53), with(round(3, "#51 events_old 100"), 200, []int64{53, 52}, 52, 53),
		with(round(4), 200, []int64{53, 52}, 52, 53), with(round(5), 200, []int64{53, 52}, 52, 53))
	if len(lost) != 0 {
		t.Errorf("detached partition: %s", lostNames(lost))
	}
	// A table of its own becomes a partition.
	lost, _, _ = watch(with(round(0, "#51 loaded 100"), 200, []int64{53, 52}, 52, 53), with(round(1, "#51 loaded 100"), 200, []int64{53, 52}, 52, 53),
		with(round(2), 300, []int64{53, 52, 51}, 51, 52, 53), with(round(3), 300, []int64{53, 52, 51}, 51, 52, 53))
	if len(lost) != 0 {
		t.Errorf("attached table: %s", lostNames(lost))
	}
	// The partitioned table itself is dropped.
	lost, _, _ = watch(with(round(0, "users 9"), 300, []int64{53}, 53), with(round(1, "users 9"), 300, []int64{53}, 53), round(2, "users 9"), round(3, "users 9"))
	if lostNames(lost) != "events" {
		t.Errorf("the whole table: %q", lostNames(lost))
	}
}

func TestADatabaseIsGone(t *testing.T) {
	two := func(m int, dbs ...string) tableCensus {
		c := round(m)
		c.DBs = nil
		for i, name := range dbs {
			db := round(m, "users 100").DBs[0]
			db.OID, db.Name = int64(5+i), name
			c.DBs = append(c.DBs, db)
		}
		return c
	}
	lost, everything, _ := watch(two(0, "app", "shop"), two(1, "app", "shop"), two(2, "app"), two(3, "app"))
	if lostNames(lost) != "shop/users" || everything || !lost[0].NoDatabase {
		t.Errorf("dropped database: %q, everything %v", lostNames(lost), everything)
	}
	// Dropped and created again, empty: another number, the same name.
	empty := func(m int) tableCensus {
		c := two(m, "app")
		c.DBs[0].OID, c.DBs[0].Tables = 99, nil
		return c
	}
	lost, everything, _ = watch(two(0, "app"), two(1, "app"), empty(2), empty(3))
	if lostNames(lost) != "users" || !everything || lost[0].NoDatabase || !lost[0].Renewed {
		t.Errorf("database created again: %q, everything %v", lostNames(lost), everything)
	}
}

func TestParseCensus(t *testing.T) {
	out := `{"at": "2026-12-22T13:00:00.123456Z", "lsn": "0/1C7CB00", "bytes": 31457280, "cluster": "7586", "segment": "000000010000000000000001", "recovering": false}
{"oid": 5, "name": "app", "tables": [{"o": 16392, "s": "public", "n": "users", "f": [16392], "b": 8192, "r": 3}], "children": []}
@@end
`
	c, err := parseCensus(out, false)
	if err != nil || c.LSN != "0/1C7CB00" || c.At.Nanosecond() != 123456000 || len(c.DBs) != 1 || c.DBs[0].Tables[0].Name != "users" {
		t.Fatalf("%+v, %v", c, err)
	}
	for name, bad := range map[string]string{
		"cut off":    strings.TrimSuffix(out, "@@end\n"),
		"recovering": strings.Replace(out, `"recovering": false`, `"recovering": true`, 1),
		"empty":      "",
	} {
		if _, err := parseCensus(bad, false); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := parseCensus(out, true); err == nil {
		t.Error("truncated: accepted")
	}
}
