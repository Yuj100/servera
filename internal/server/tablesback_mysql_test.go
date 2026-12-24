package server

import (
	"errors"
	"strconv"
	"strings"
	"testing"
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
		if strings.HasPrefix(script, "show binary log status") {
			return []myResult{mySet("File Position Binlog_Do_DB", "binlog.000042|1234|")}, nil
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
	first := myRound(t, nil, map[string]string{"fresh": "7", "big": "1001"},
		"10|app/users|1|5000|16384", "11|app/m@1o@4gteri|1|30|16384", "12|app/parts#p#p0|1|100|16384", "13|app/parts#P#p1|1|200|16384",
		"14|app/fresh|0|0|16384", "15|app/big|0|0|16384", "16|app/locked|1|0|16384", "17|app/FTS_00000000000004b7_CONFIG|1|3|16384", "18|app/queue|1|400|16384")
	if first.LSN != "2A/4D2" || first.Segment != "binlog.000042" || len(first.DBs) != 2 || first.DBs[1].Name != "empty" {
		t.Errorf("%+v", first)
	}
	got := map[string]int64{}
	for _, x := range first.DBs[0].Tables {
		got[x.Name] = x.Rows
	}
	for name, n := range map[string]int64{"users": 5000, "müşteri": 30, "parts": 300, "fresh": 7, "big": -1, "locked": -1, "queue": 400} {
		if got[name] != n {
			t.Errorf("%s: %d rows, want %d", name, got[name], n)
		}
	}
	if len(got) != 7 {
		t.Errorf("%v", got)
	}
	// The oldest partition goes and a new one comes, a partitioned table is renamed with it, and a queue
	// runs empty. The statistics say of users that it has no rows, which is not so.
	second := myRound(t, &first, map[string]string{"users": "1001", "queue": "0"}, "10|app/users|1|0|16384", "13|app/parts2#p#p1|1|200|16384", "20|app/parts2#p#p2|1|0|16384", "18|app/queue|1|0|16384")
	for _, x := range second.DBs[0].Tables {
		switch {
		case x.Name == "users" && x.Rows != -1, x.Name == "parts2" && x.OID != 12, x.Name == "queue" && (x.Rows != 0 || x.Deleted != 400):
			t.Errorf("%+v", x)
		}
	}
	if _, err := readMySQLCensus(false, nil, func(string, bool) ([]myResult, error) { return nil, errors.New("away") }); err == nil {
		t.Error("a server that does not answer has no tables")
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
			n, generated := strings.CutSuffix(n, "*")
			n, needed := strings.CutSuffix(n, "!")
			out = append(out, myBackColumn{n, generated, needed})
		}
		return out
	}
	base := func(name string, c ...string) myBackTable { return myBackTable{name, "BASE TABLE", 10, columns(c...)} }
	there := myBackSide{create: map[string]string{}, triggers: map[string][]string{"users": {"INSERT"}}, database: "CREATE DATABASE `app`", routines: true,
		tables: []myBackTable{base("users", "id"), base("orders", "id", "sum*"), base("full", "id"), base("jobs", "id", "sum*"), base("narrow", "id", "x"), base("wide", "id"), base("noisy", "id"), base("never", "id"), base("stayed", "id"),
			{"big", "VIEW", 0, nil}},
		keys: []myBackKey{{"k1", "orders", "app", "users", []string{"u"}, []string{"id"}}, {"k2", "orders", "app", "stayed", []string{"s"}, []string{"id"}}}}
	for _, x := range there.tables {
		there.create[x.name] = "CREATE TABLE " + myIdent(x.name) + " (\n  `id` int\n)"
	}
	there.create["orders"] = "CREATE TABLE `orders` (\n  `c` text COMMENT 'REFERENCES `stayed` (x)',\n  CONSTRAINT `k1` FOREIGN KEY (`u`) REFERENCES `users` (`id`) ON DELETE CASCADE,\n  CONSTRAINT `k2` FOREIGN KEY (`s`, `t`) REFERENCES `stayed` (`id`, `t`)\n)"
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
		"SWAP": "rename table `servera_back_1`.`users` to `app`.`users`, `servera_back_1`.`orders` to `app`.`orders`;",
	} {
		if step.values[name] != want {
			t.Errorf("%s: %s", name, step.values[name])
		}
	}
	for _, part := range []string{"COMMENT 'REFERENCES `stayed` (x)'", "(`u`) REFERENCES `users` (`id`) ON DELETE CASCADE", "(`s`, `t`) REFERENCES `app`.`stayed` (`id`, `t`)"} {
		if !strings.Contains(step.values["MAKE"], part) {
			t.Errorf("no %q in %s", part, step.values["MAKE"])
		}
	}
	if fill := step.values["FILL"]; !strings.Contains(fill, "insert into `app`.`jobs` (`id`) select `id` from `servera_back_1`.`jobs`;") || strings.Index(fill, "lock tables `app`.`jobs` write") > strings.Index(fill, "exists") {
		t.Error(fill)
	}

	// The whole database is gone: all it had comes back, whether or not it was known.
	in = myBackInput{name: "app", gone: true, there: there, tables: []lostTable{{Database: "app", Name: "users"}}}
	tables, others, step = in.decide()
	if len(tables) != 9 || len(others) != 2 || !step.whole || !strings.HasPrefix(step.values["SWAP"], "CREATE DATABASE `app`;\nrename table ") || step.values["VIEWS"] != "big" || step.values["FILL"] != "" {
		t.Errorf("%+v %v %+v", tables, others, step)
	}
}

func TestWhatIsBackMySQL(t *testing.T) {
	census := func(tables ...string) (c tableCensus) {
		db := censusDB{OID: nameNumber("app"), Name: "app"}
		for _, x := range tables {
			name, rows, _ := strings.Cut(x, " ")
			n, _ := strconv.ParseInt(rows, 10, 64)
			db.Tables = append(db.Tables, censusTable{Name: name, Rows: n})
		}
		return tableCensus{DBs: []censusDB{db}}
	}
	tables := []BackTable{{Database: "app", Name: "users", Action: backCreate}, {Database: "app", Name: "jobs", Action: backFill}}
	there := census("users 100", "jobs 200")
	for want, here := range map[string]tableCensus{
		"":                       census("users 90", "jobs 190"),
		"x. Nothing was changed": census("jobs 1"),
		"x. Back are users, not yet jobs: try again for those": census("users 100", "jobs 1"),
	} {
		got := ""
		if err := whatIsBackMySQL(tables, there, here, errors.New("x")); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
