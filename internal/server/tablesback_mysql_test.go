package server

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// What TestUndoOnMySQL checks on real servers, as far as it can be checked without them.

func mySet(columns string, rows ...string) myResult {
	r := myResult{Columns: strings.Fields(columns)}
	for _, row := range rows {
		var values []*string
		for _, v := range strings.Split(row, "|") {
			values = append(values, &v)
		}
		r.Rows = append(r.Rows, values)
	}
	return r
}

// myRound is a round against a server with these tables ("id|name|initialized|rows|bytes"), whose tables
// have so many rows when they are looked into; one that is not among them does not answer.
func myRound(t *testing.T, was *tableCensus, rows map[string]string, tables ...string) tableCensus {
	t.Helper()
	c, err := readMySQLCensus(true, was, func(script string, _ bool) (sets []myResult, err error) {
		if strings.HasPrefix(script, "select version()") {
			return []myResult{mySet("version()", "10.4.34-MariaDB"), mySet("File Position Binlog_Do_DB", "binlog.000042|5000000000|")}, nil
		}
		if strings.Contains(script, "innodb_sys_tables") {
			return []myResult{mySet("at cluster version bytes", "2026-12-24T14:00:00.000000Z|c|10.4|1000"), mySet("d", "app", "empty"),
				mySet("i n c r b", tables...)}, nil
		}
		for _, l := range strings.Split(script, "\n") {
			if l, ok := strings.CutPrefix(l, "select "); ok {
				i, l, _ := strings.Cut(l, " as i")
				for name, n := range rows {
					if strings.Contains(l, "`"+name+"`") {
						sets = append(sets, mySet("i n", i+"|"+n))
					}
				}
			}
		}
		return sets, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMySQLCensus(t *testing.T) {
	first := myRound(t, nil, map[string]string{"fresh": "7", "big": "1001", "loaded": "500"},
		"10|app/users|1|5000|16384", "11|app/m@1o@4gteri|1|30|16384", "12|app/parts#p#p0|1|100|16384", "13|app/parts#P#p1|1|200|16384",
		"14|app/fresh|0|0|16384", "15|app/big|0|0|16384", "16|app/locked|1|0|16384", "17|app/FTS_00000000000004b7_CONFIG|1|3|16384", "18|app/queue|1|400|16384", "19|app/loaded|1|6|16384")
	if at, _ := parseLSN(first.LSN); at != binlogAt("binlog.000042", 5_000_000_000) || first.Segment != "binlog.000042" || len(first.DBs) != 2 || first.DBs[1].Name != "empty" {
		t.Errorf("%+v", first)
	}
	got := map[string]int64{}
	for _, x := range first.DBs[0].Tables {
		got[x.Name] = x.Rows
	}
	for name, n := range map[string]int64{"users": 5000, "müşteri": 30, "parts": 300, "fresh": 7, "big": -1, "locked": -1, "queue": 400, "loaded": 500} {
		if got[name] != n {
			t.Errorf("%s: %d rows, want %d", name, got[name], n)
		}
	}
	if len(got) != 8 {
		t.Errorf("%v", got)
	}
	// The oldest partition goes and a new one comes, a partitioned table is renamed with it, and a queue
	// runs empty. The statistics say of users that it has no rows, which is not so.
	second := myRound(t, &first, map[string]string{"users": "1001", "queue": "0", "loaded": "0"}, "10|app/users|1|0|16384", "13|app/parts2#p#p1|1|200|16384", "20|app/parts2#p#p2|1|0|16384", "18|app/queue|1|0|16384", "19|app/loaded|1|90|16384")
	for _, x := range second.DBs[0].Tables {
		switch {
		case x.Name == "users" && x.Rows != -1, x.Name == "parts2" && x.OID != 12, x.Name == "loaded" && x.Rows != 0, x.Name == "queue" && (x.Rows != 0 || x.Deleted != 400):
			t.Errorf("%+v", x)
		}
	}
	if _, err := readMySQLCensus(false, nil, func(string, bool) ([]myResult, error) { return nil, errors.New("away") }); err == nil {
		t.Error("a server that does not answer has no tables")
	}
	if _, err := readMySQLCensus(false, nil, func(string, bool) ([]myResult, error) { return []myResult{mySet("version()", "5.7.44-log")}, nil }); !errors.Is(err, errNoInnoLists) {
		t.Errorf("MySQL 5.7: %v", err)
	}
}

func TestMySQLName(t *testing.T) {
	for file, want := range map[string]string{"users": "users", "my@002dapp": "my-app", "m@1o@4gteri": "müşteri", "@1or@1on@002f@00231@0020@0040x": "ürün/#1 @x",
		"@4e2d@6587": "中文", "@": "@", "a@zz": "a@zz", "a@00": "a@00"} {
		if got := mysqlName(file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
	if len(mysqlLetter()) != 1511 {
		t.Error(len(mysqlLetter()))
	}
}

func TestMySQLBackPlan(t *testing.T) {
	columns := func(names ...string) (out []myBackColumn) {
		for _, n := range names {
			n, float := strings.CutSuffix(n, "~")
			n, generated := strings.CutSuffix(n, "*")
			n, needed := strings.CutSuffix(n, "!")
			out = append(out, myBackColumn{n, float, generated, needed})
		}
		return out
	}
	base := func(name string, c ...string) myBackTable { return myBackTable{name, "BASE TABLE", 10, columns(c...)} }
	there := myBackSide{create: map[string]string{}, triggers: map[string][]string{"users": {"INSERT"}}, database: "CREATE DATABASE `app`", routines: true,
		tables: []myBackTable{base("users", "id"), base("orders", "id", "sum*", "price~"), base("full", "id"), base("jobs", "id", "sum*"), base("narrow", "id", "x"), base("wide", "id"), base("noisy", "id"), base("never", "id"), base("stayed", "id"),
			{"big", "VIEW", 0, nil}},
		keys: []myBackKey{{"k1", "orders", "app", "users", []string{"u"}, []string{"id"}}, {"k2", "orders", "app", "stayed", []string{"s"}, []string{"id"}}}}
	for _, x := range there.tables {
		there.create[x.name] = "CREATE TABLE " + myIdent(x.name) + " (\n  `id` int\n)"
	}
	there.create["orders"] = "CREATE TABLE `orders` (\n  `c` text COMMENT 'REFERENCES `stayed` (x)',\n  CONSTRAINT `k1` FOREIGN KEY (`u`) REFERENCES `users` (`id`) ON DELETE CASCADE,\n  CONSTRAINT `k2` FOREIGN KEY (`s`, `t`) REFERENCES `stayed` (`id`, `t`),\n  CONSTRAINT `k3` FOREIGN KEY (`o`) REFERENCES `other`.`x` (`id`)\n)"
	there.create["jobs"] = "CREATE TABLE `jobs` (\n  `id` int,\n  CONSTRAINT `j1` FOREIGN KEY (`id`) REFERENCES `users` (`id`)\n)"
	here := myBackSide{full: map[string]bool{"full": true}, triggers: map[string][]string{"noisy": {"INSERT"}, "jobs": {"DELETE"}},
		tables: []myBackTable{base("full", "id"), base("jobs", "id", "sum*", "new"), base("narrow", "id"), base("wide", "id", "must!"), base("noisy", "id"), base("never", "id"), base("stayed", "id")}}
	in := myBackInput{name: "app", there: there, here: here}
	for _, n := range strings.Fields("users orders full jobs narrow wide noisy lost big") {
		in.tables = append(in.tables, lostTable{Database: "app", Name: n})
	}
	in.tables = append(in.tables, lostTable{Database: "app", Name: "never", Empty: true})
	tables, others, step := in.decide()
	got := map[string]string{}
	for _, x := range tables {
		got[x.Name] = x.Action + " " + x.Why
	}
	for name, want := range map[string]string{"users": "create ", "orders": "create ", "jobs": "fill ", "full": "skip It has rows now, and is left alone.", "narrow": "skip Its column x is gone, so its rows do not fit.",
		"wide": "skip Its new column must needs a value that the rows do not have.", "noisy": "skip It has a trigger that would run for every row that comes back.", "lost": "skip It is not in the copy.", "big": "skip " + backOdd} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if len(got) != 9 || len(others) != 0 || step == nil || step.whole {
		t.Fatalf("%v %v %+v", got, others, step)
	}
	for name, want := range map[string]string{
		"TABLES": "users\norders\njobs", "TRIGGERS": "users", "VIEWS": "",
		"SWAP": "alter table `servera_back_1`.`orders` add CONSTRAINT `k2` FOREIGN KEY (`s`, `t`) REFERENCES `app`.`stayed` (`id`, `t`), add CONSTRAINT `k3` FOREIGN KEY (`o`) REFERENCES `other`.`x` (`id`);\n" +
			"rename table `servera_back_1`.servera_made to `servera_back_1`.servera_swapped, `servera_back_1`.`users` to `app`.`users`, `servera_back_1`.`orders` to `app`.`orders`;",
	} {
		if step.values[name] != want {
			t.Errorf("%s: %s", name, step.values[name])
		}
	}
	for _, part := range []string{"COMMENT 'REFERENCES `stayed` (x)'", "(`u`) REFERENCES `users` (`id`) ON DELETE CASCADE\n)", "CREATE TABLE `jobs` (\n  `id` int\n)", "insert into servera_made values (" + myLit("app") + ", 0);"} {
		if !strings.Contains(step.values["MAKE"], part) {
			t.Errorf("no %q in %s", part, step.values["MAKE"])
		}
	}
	if after := step.values["AFTER"]; strings.Count(after, "analyze table") != 3 || !strings.Contains(after, myLit("servera-note: the FLOAT values of orders are rounded to six digits, as in every dump of MySQL. The copy can have more")) {
		t.Error(after)
	}
	if fill := step.values["FILL"]; !strings.Contains(fill, "update `servera_back_1`.servera_swapped set filled = 1;\ncommit;") || !strings.Contains(fill, "insert into `app`.`jobs` (`id`) select `id` from `servera_back_1`.`jobs`;") || strings.Index(fill, "lock tables `app`.`jobs` write") > strings.Index(fill, "exists") {
		t.Error(fill)
	}

	// The whole database is gone: all it had comes back, whether or not it was known.
	in = myBackInput{name: "app", gone: true, there: there, tables: []lostTable{{Database: "app", Name: "users"}}}
	tables, others, step = in.decide()
	if len(tables) != 9 || len(others) != 2 || !step.whole || !strings.HasPrefix(step.values["SWAP"], "alter table ") || !strings.Contains(step.values["SWAP"], "\nCREATE DATABASE `app`;\nrename table ") || step.values["VIEWS"] != "big" || step.values["FILL"] != "" {
		t.Errorf("%+v %v %+v", tables, others, step)
	}
}

func TestWhatIsBackMySQL(t *testing.T) {
	tables := []BackTable{{Database: "app", Name: "users", Action: backCreate}, {Database: "app", Name: "jobs", Action: backFill}}
	made := tables[:1]
	first := []BackTable{{Database: "one", Name: "a", Action: backDone}, {Database: "two", Name: "b", Action: backCreate}}
	for _, c := range []struct {
		tables []BackTable
		said   []string
		want   string
	}{
		{tables, []string{"filled 617070"}, ""},
		{tables, nil, "x. Nothing was changed"},
		{tables, []string{"swapped 617070"}, "x. Back are users, not yet jobs: try again for those"},
		{made, []string{"swapped 617070"}, ""},
		{made, []string{"swapped 6F6E65"}, "x. Nothing was changed"}, // another database's
		{first, []string{"swapped 6F6E65"}, "x. Back are a, not yet b: try again for those"},
		{nil, nil, "x. Nothing was changed"},
	} {
		got := ""
		if err := whatIsBackMySQL(c.tables, c.said, errors.New("x")); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.said, got, c.want)
		}
	}
}

func TestBackRoom(t *testing.T) {
	tables := []BackTable{{Action: backCreate, Bytes: 100}, {Action: backFill, Bytes: 1000}, {Action: backSkip, Bytes: 5}}
	if pg, my := backRoom(tables, "postgres"), backRoom(tables, "mysql"); pg != 2420 || my != 6930 {
		t.Error(pg, my)
	}
}

func TestMyBackSizes(t *testing.T) {
	side, err := parseMyBackSide("my-app", []myResult{mySet("t k b", "parts|BASE TABLE|10", "small|BASE TABLE|70"), {}, {}, {}, mySet("n", "0"),
		mySet("n b", "my@002dapp/parts#p#p0|100", "my@002dapp/parts#P#p1|200", "shop/parts|5000", "my@002dapp/small|60")})
	if err != nil || side.tables[0].bytes != 300 || side.tables[1].bytes != 70 {
		t.Errorf("%+v %v", side.tables, err)
	}
}

// What MySQL's log says and does not say of tables that are gone or empty.
func TestBinlogSays(t *testing.T) {
	keys := mySet("d t pd p", "shop|orders|shop|users", "shop|lines|shop|orders", "shop|users|shop|orders", "shop|x|shop|y")
	table := func(n string) protocol.BinlogTable { return protocol.BinlogTable{Database: "shop", Name: n} }
	if got := above(keys, table("lines")); !slices.Equal(got, []protocol.BinlogTable{table("orders"), table("users")}) {
		t.Errorf("%v", got)
	}
	once, twice := protocol.BinlogWent{File: "b.000002", Pos: 900, Share: 1}, protocol.BinlogWent{File: "b.000002", Pos: 800, Share: 0.9}
	if got := tookAlong(protocol.BinlogWent{}, []protocol.BinlogWent{once, twice, {File: "b.000001", Share: 0.1}, {File: "b.000001"}, {}}); got != twice {
		t.Errorf("%+v", got)
	}
	gone := lostTable{Name: "t", Rows: 5000, Files: []int64{7}}
	empty := lostTable{Name: "t", Rows: 5000, Files: []int64{7}, Emptied: true, Unsure: true}
	for _, c := range []struct {
		what           string
		l              lostTable
		same, complete bool
		says           protocol.BinlogWent
		lost           bool
	}{
		{"dropped", gone, false, true, protocol.BinlogWent{File: "b.000002", Pos: 5}, true},
		{"gone, and nothing says why", gone, false, true, protocol.BinlogWent{}, true},
		{"renamed and written anew", gone, false, true, protocol.BinlogWent{Kept: true}, false},
		{"altered, then dropped", gone, false, true, protocol.BinlogWent{File: "b.000002", Pos: 5, Kept: true}, true},
		{"deleted at once", empty, true, true, once, true},
		{"a queue", empty, true, true, protocol.BinlogWent{File: "b.000002", Pos: 5, Share: 0.05}, false},
		{"a queue, and the log is not readable", empty, true, false, protocol.BinlogWent{}, false},
		{"truncated, and the log is not readable", empty, false, false, protocol.BinlogWent{}, true},
	} {
		f := walFindings{files: map[string]walEvent{}, deletes: map[string]map[uint64]walDelete{}, databases: map[int64]walEvent{}, kept: map[string]bool{}, complete: c.complete}
		f.tookFrom(c.l, c.says)
		if lost := !f.meant(c.l, c.same) && len(provenLosses([]lostTable{c.l}, &f)) == 1; lost != c.lost {
			t.Errorf("%s: lost %v", c.what, lost)
		}
	}
	if file, pos := binlogPlace(binlogAt("binlog.000006", 5_000_000_000)); file != 6 || pos != 5_000_000_000 {
		t.Error(file, pos)
	}
}
