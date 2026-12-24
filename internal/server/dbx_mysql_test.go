package server

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseMySQLXML(t *testing.T) {
	out := `<?xml version="1.0"?>

<resultset statement="select * from t" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <row>
	<field name="id">1</field>
	<field name="name">a	b</field>
	<field name="note" xsi:nil="true" />
	<field name="b">` + "\x00\xff" + `</field>
  </row>

  <row>
	<field name="id">2</field>
	<field name="name">NULL</field>
	<field name="note">line1
line2 &lt;&amp;&gt;</field>
	<field name="b"></field>
  </row>
</resultset>
<?xml version="1.0"?>

<resultset statement="select * from t where 1=0" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"></resultset>
`
	sets, err := parseMySQLXML(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 2 || sets[0].Statement != "select * from t" || len(sets[1].Rows) != 0 {
		t.Fatalf("sets: %+v", sets)
	}
	if !reflect.DeepEqual(sets[0].Columns, []string{"id", "name", "note", "b"}) {
		t.Fatalf("columns %v", sets[0].Columns)
	}
	r0, r1 := sets[0].Rows[0], sets[0].Rows[1]
	if *r0[1] != "a\tb" || r0[2] != nil || *r0[3] != "��" {
		t.Fatalf("row 0: %q %v %q", *r0[1], r0[2], *r0[3])
	}
	if *r1[1] != "NULL" || *r1[2] != "line1\nline2 <&>" || r1[3] == nil || *r1[3] != "" {
		t.Fatalf("row 1: %q %q", *r1[1], *r1[2])
	}
}

func TestSplitMySQL(t *testing.T) {
	stmts, exec, _ := splitMySQL("select 'a;b', \"c\\\";d\", `e;f`; -- x;y\n# z;\nselect 2 /* ; */;\n;")
	if exec || len(stmts) != 2 || stripMySQLComments(stmts[1]) != "select 2 /* ; */" {
		t.Fatalf("%q exec=%v", stmts, exec)
	}
	for sql, want := range map[string]bool{
		"/*!50000 delete from t */":         true,
		"select 1 /*M! + 1 */":              true,
		"select 1 /*M!100100 + 1 */":        true,
		"select 1 /* !not */":               false,
		"select '/*! text */', `/*M! c */`": false,
		"select 1 -- /*! note */":           false,
	} {
		if _, exec, _ := splitMySQL(sql); exec != want {
			t.Errorf("%q: an executable comment: %v", sql, exec)
		}
	}
	for sql, want := range map[string]int{"--\nselect 1; --": 1, "select 1; # end": 1, "select 1--1; select 2": 2, "select 1 --\n; select ';'": 2} {
		if stmts, _, open := splitMySQL(sql); len(stmts) != want || open >= 0 {
			t.Errorf("%q: %q, open %d", sql, stmts, open)
		}
	}
	if stmts, _, _ := splitMySQL("select 'it\\'s; fine'"); len(stmts) != 1 {
		t.Fatalf("a backslash-escaped quote split the statement: %q", stmts)
	}
}

func TestMyReadOnly(t *testing.T) {
	for _, ok := range []string{"select 1", "  (select 1) union (select 2)", "with x as (select 1) select * from x", "show tables", "explain select 1", "desc t", "-- c\nselect 1",
		"select(1)", "table t", "select 'into outfile', `load_file` from t", "select 1 /* into outfile */", "select outfile, into_x from load_file", "show create table triggers", "desc `update`"} {
		if kw := myReadOnly([]string{ok}); kw != "" {
			t.Errorf("%q refused: %s", ok, kw)
		}
	}
	for st, want := range map[string]string{"delete from t": "DELETE", "create table x(i int)": "CREATE", "select * from t into outfile '/tmp/x'": "SELECT … INTO OUTFILE", "set autocommit=1": "SET", "call p()": "CALL",
		"select 1 into\n\t outfile '/tmp/x'": "SELECT … INTO OUTFILE", "select 1 INTO/* a */DUMPFILE '/tmp/x'": "SELECT … INTO DUMPFILE", "(select 1) into -- a\n outfile 'x'": "SELECT … INTO OUTFILE",
		"table t into outfile 'x'": "SELECT … INTO OUTFILE", "select concat(load_file ('/x'))": "the function LOAD_FILE", "select Load_File/**/('/x')": "the function LOAD_FILE", "show triggers": "SHOW TRIGGERS",
		"explain update t set a = 1": "EXPLAIN UPDATE", "explain format=json delete from t": "EXPLAIN DELETE", "select `load_file` ('/x')": "the function LOAD_FILE"} {
		if kw := myReadOnly([]string{st}); kw != want {
			t.Errorf("%q: got %q, want %q", st, kw, want)
		}
	}
}

func TestMySQLError(t *testing.T) {
	err := mysqlError("--------------\ncreate table x\n--------------\n\nERROR 1792 (25006) at line 4: Cannot execute statement in a READ ONLY transaction\n")
	me, ok := asMyError(err)
	if !ok || me.Code != 1792 || me.Line != 4 || me.Message != "Cannot execute statement in a READ ONLY transaction" {
		t.Fatalf("%v", err)
	}
	if err := mysqlError("mysql: [Warning] Using a password on the command line interface can be insecure.\nsomething broke"); err.Error() != "something broke" {
		t.Fatalf("%v", err)
	}
}

func TestMyLit(t *testing.T) {
	if got := myLit("a'b\\"); got != "_utf8mb4 X'6127625c'" {
		t.Fatal(got)
	}
	if myLit("") != "''" || myIdent("we`ird") != "`we``ird`" {
		t.Fatal("empty literal or identifier")
	}
}

func TestMongoReadOnly(t *testing.T) {
	for _, ok := range []string{`db.users.find({ name: "insertOne(" })`, `db.users.aggregate([{ $match: { a: 1 } }])`, `db.users.countDocuments()`, `db.getCollectionNames()`, `{ createdAt: { $gt: new Date() } }`,
		`db.getCollection("a.b").find({ name: /^jo hn/i, n: { $in: [1, 2.5, -3] } }).sort({ _id: -1 }).limit(20)`, `show collections`, "db.users.find({ email: /@example\\.com$/ }).sort({ createdAt: -1 })",
		`{ _id: ObjectId("65a0f0f0f0f0f0f0f0f0f0f0") }`, `{ n: Long("9007199254740993"), d: Double(4) }`, `db.users.find() // the newest`, `{ "a.b": 1, 'c': "it's" }`} {
		if _, kw := mongoReadOnly(ok); kw != "" {
			t.Errorf("%q refused: %s", ok, kw)
		}
	}
	for code, want := range map[string]string{`db.users.insertOne({})`: "insertOne", `db.users.aggregate([{ $out: "x" }])`: "$out", `db.dropDatabase()`: "dropDatabase", `db.users.updateMany({}, { $set: { a: 1 } })`: "updateMany", `db.runCommand({ drop: "x" })`: "runCommand",
		// mongosh is Node: no way to a program, by name or around it.
		`require("child_process").execSync("id")`:                "require",
		`db.users.find(process.mainModule)`:                      "process",
		`db.users.find().constructor.constructor("return 1")()`:  "constructor",
		`db.users.find()["constructor"]`:                         "[",
		"db.users.find(`${1}`)":                                  "`",
		`db.users.find({ a: this })`:                             "this",
		`x = 1`:                                                  "x",
		`db.users.find({ a: 1 }) && db.users.find()`:             "&",
		`db.users.find({ $where: function () { return true } })`: "function",
		`db.getMongo()`:                                          "getMongo",
		// A stage is a stage in quotes too, and what mongosh would read on is not left open.
		`db.users.aggregate([{ "$out": "x" }])`:            "$out",
		`db.users.aggregate([{ '$merge': "x" }])`:          "$merge",
		`db.users.find({ a: /[/']/, b: process, c: "'" })`: "process",
		`db.users.find({ a: "b })`:                         `"`,
		`db.users.find({ a: /b })`:                         "/",
	} {
		if _, kw := mongoReadOnly(code); kw != want {
			t.Errorf("%q: got %q, want %q", code, kw, want)
		}
	}
}

// mongosh runs the query as it was read here: without its comments, on the same lines.
func TestMongoQueryAsRead(t *testing.T) {
	for code, want := range map[string]string{
		"db.a.find() // the newest":                     "db.a.find()              ",
		"db.a.find({ // one\r process\n b: 1 })":        "db.a.find({                \n b: 1 })",
		"db.a.find({ /* one\ntwo */ b: \"/* no */\" })": "db.a.find({       \n       b: \"/* no */\" })",
		`db.a.find({ url: "https://example.com" }) //`:  `db.a.find({ url: "https://example.com" })   `,
		`db.a.find({ a: /[/"]b\/[^\]/]/i }).limit(1)`:   `db.a.find({ a: /[/"]b\/[^\]/]/i }).limit(1)`,
		"db.a.find({ a: 1 // \u2028\n})":                "db.a.find({ a: 1       \n})",
	} {
		if got, refused := mongoReadOnly(code); got != want || refused != "" {
			t.Errorf("%q: got %q, refused %q", code, got, refused)
		}
	}
}

func TestSplitCollection(t *testing.T) {
	if d, c, err := splitCollection("app.users.archive"); err != nil || d != "app" || c != "users.archive" {
		t.Fatalf("%s %s %v", d, c, err)
	}
	for _, bad := range []string{"app", "a/b.c", ".c", "app."} {
		if _, _, err := splitCollection(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// U+2028 may stay as it is: JavaScript string literals take it since ES2019.
	in := "a\"\u2028\\"
	var back string
	if err := json.Unmarshal([]byte(jsLit(in)), &back); err != nil || back != in {
		t.Fatalf("%q %v", back, err)
	}
}
