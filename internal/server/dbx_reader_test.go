package server

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/secretbox"
)

func TestRedisReads(t *testing.T) {
	flags := map[string]string{
		"get": `["readonly","fast"]`, "set": `["write"]`, "publish": `["pubsub","fast"]`, "info": `["loading","stale"]`,
		"config": `[]`, "config|set": `["admin"]`, "config|help": `["loading"]`, "object": `[]`, "object|encoding": `["readonly"]`,
		"client": `[]`, "client|id": `["noscript"]`, "client|reply": `["noscript"]`, "memory": `[]`, "memory|purge": `[]`, "memory|stats": `[]`,
		"script": `[]`, "script|flush": `["noscript"]`, "multi": `["noscript"]`, "eval_ro": `["noscript","readonly"]`,
		"pubsub": `["pubsub","random"]`, "ping": `["fast"]`, "cluster": `[]`, "cluster|info": `["stale"]`,
	}
	ask := func(line string) (bool, bool) {
		f := strings.Fields(line)
		name, sub := f[0], ""
		if len(f) > 1 {
			sub = f[1]
		}
		var info [][]json.RawMessage
		for _, n := range []string{name, name + "|" + sub} {
			var c []json.RawMessage
			if fl, ok := flags[n]; ok {
				c = []json.RawMessage{json.RawMessage(`"` + n + `"`), json.RawMessage(`-2`), json.RawMessage(fl)}
			}
			info = append(info, c)
		}
		return redisReads(name, sub, info)
	}
	for _, line := range []string{"get a", "info", "info memory", "object encoding a", "client id", "memory stats", "config help",
		"eval_ro x", "pubsub channels", "ping", "ping hello", "cluster info"} {
		if reads, _ := ask(line); !reads {
			t.Errorf("%q does not read", line)
		}
	}
	for line, writes := range map[string]bool{"set a": true, "set help": true, "config set": true, "publish news": false, "publish help": false,
		"client reply": false, "memory purge": false, "script flush": false, "multi": false} {
		if reads, w := ask(line); reads || w != writes {
			t.Errorf("%q: reads %v, writes %v", line, reads, w)
		}
	}
}

// A statement reaches the server whole: nothing in it stands in psql's script as it was written, and
// one that holds a semicolon is run only when PostgreSQL finds a single statement in it.
func TestPgWhole(t *testing.T) {
	run := func(hex string) string {
		return "select convert_from(decode('" + hex + "', 'hex'), getdatabaseencoding()) \\gexec\n"
	}
	if got := pgWhole(`select '\', :x`); got != run("73656c65637420275c272c203a78") {
		t.Fatal(got)
	}
	if got := pgOne(`select 1`) + pgWhole(`select 1`); got != run("73656c6563742031") {
		t.Fatal(got)
	}
	if got := pgOne(`select ';'`); !strings.HasPrefix(got, "do $$ declare c refcursor; begin open c for execute convert_from(decode('73656c65637420273b27'") {
		t.Fatal(got)
	}
	// What PostgreSQL says as it looks is said as if the statement had run.
	if got := psqlError("psql:<stdin>:4: WARNING:  nonstandard use\nLINE 1: a\nQUERY:  select 'a'\nCONTEXT:  PL/pgSQL function inline_code_block line 1 at OPEN\n" +
		"psql:<stdin>:4: ERROR:  column \"nme\" does not exist\nLINE 2:   nme\n          ^\nHINT:  Perhaps.\nQUERY:  select ';',\n  nme\nCONTEXT:  PL/pgSQL function inline_code_block line 1 at OPEN\n"); got != "column \"nme\" does not exist\nLINE 2:   nme\nHINT:  Perhaps." {
		t.Fatal(got)
	}
}

func TestMyWhole(t *testing.T) {
	for st, want := range map[string]string{
		"select 1":            "select 1;\n",
		"select 1 -- all":     "select 1 -- all\n;\n",
		"select ';'":          "SET @servera_query = _utf8mb4 X'73656c65637420273b27';\nPREPARE servera_query FROM @servera_query;\nEXECUTE servera_query;\n",
		`select '\'`:          "SET @servera_query = _utf8mb4 X'73656c65637420275c27';\nPREPARE servera_query FROM @servera_query;\nEXECUTE servera_query;\n",
		"select 1\nDelimiter": "SET @servera_query = _utf8mb4 X'73656c65637420310a44656c696d69746572';\nPREPARE servera_query FROM @servera_query;\nEXECUTE servera_query;\n",
	} {
		if got := myWhole(st); got != want {
			t.Errorf("%q: %q", st, got)
		}
	}
}

// What information_schema keeps from a login that owns nothing is said, not shown as nothing.
func TestUnseen(t *testing.T) {
	for st, want := range map[string]string{
		"select * from information_schema.table_constraints tc join information_schema.key_column_usage using (constraint_name)": "information_schema.table_constraints pg_constraint",
		`select 1 from "information_schema" . "triggers"`:                                                                        "information_schema.triggers pg_trigger",
		"select table_name, View_Definition from INFORMATION_SCHEMA.VIEWS":                                                       "view_definition pg_get_viewdef()",
		"select routine_definition from information_schema.routines":                                                             "routine_definition pg_get_functiondef()",
		"select table_name from information_schema.views":                                                                        " ",
		"select * from information_schema.columns -- .triggers":                                                                  " ",
		"select 'information_schema.triggers', triggers from public.triggers":                                                    " ",
		"select * from information_schema.tables, information_schema.sequences":                                                  " ",
	} {
		what, instead := pgUnseen(pgWords(st))
		if got := what + " " + instead; got != want {
			t.Errorf("%s: %q", st, got)
		}
	}
	for st, want := range map[string]string{
		"select * from information_schema.TRIGGERS": "triggers", "select 1 from `information_schema`.`EVENTS`": "events",
		"select * from information_schema.tables": "", "select * from app.triggers": "", "select 'information_schema.triggers'": "",
	} {
		if got := myUnseen(myWords(st)); got != want {
			t.Errorf("%s: %q", st, got)
		}
	}
}

func TestReaderLogin(t *testing.T) {
	var logins readerLogins
	db := &dbTarget{sv: Service{ID: uuid.New()}, env: Environment{ID: uuid.New()}}
	l := logins.at(db)
	made := 0
	// It takes a moment, as in a database: a clock that counts microseconds may say the same twice.
	create := func() error { made++; time.Sleep(time.Millisecond); return nil }
	never := time.Time{}
	for range 2 {
		if _, err := logins.at(db).renew(never, never, create); err != nil || made != 1 {
			t.Fatalf("made %d times, %v", made, err)
		}
	}
	began := time.Now()
	if renewed, _ := l.renew(began, began, create); !renewed || made != 2 {
		t.Fatal("a refused login was not made again")
	}
	// Another query was refused at the same moment: the login made meanwhile is for it, too.
	if renewed, _ := l.renew(began, began, create); !renewed || made != 2 {
		t.Fatal("made once more")
	}
	// What asks for more than reading does not make it again and again.
	if renewed, _ := l.renew(time.Now().Add(-time.Minute), time.Now(), create); renewed || made != 2 {
		t.Fatal("made for a query that is not one")
	}
	if _, err := l.renew(time.Now(), never, func() error { return errors.New("no") }); err == nil {
		t.Fatal("no error")
	}
	if db.env.ID = uuid.New(); logins.at(db) == l {
		t.Fatal("two environments share a login")
	}
}

// The password is the same after a restart, and another one in every database.
func TestReaderPassword(t *testing.T) {
	server := func(key string) *Server {
		box, err := secretbox.New([]byte(key))
		if err != nil {
			t.Fatal(err)
		}
		return &Server{store: &Store{box: box}}
	}
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	db := &dbTarget{sv: Service{ID: uuid.New()}, env: Environment{ID: uuid.New()}}
	password := server(a).readerPassword(db)
	if len(password) != 52 || password != server(a).readerPassword(db) {
		t.Fatalf("%d characters, or another one", len(password))
	}
	other := *db
	other.env.ID = uuid.New()
	if password == server(a).readerPassword(&other) || password == server(b).readerPassword(db) {
		t.Fatal("two databases or installations share a password")
	}
}

func TestReaderUnknown(t *testing.T) {
	for said, want := range map[string]bool{
		`psql: error: connection to server at "127.0.0.1", port 5432 failed: FATAL:  password authentication failed for user "servera_reader"`: true,
		`psql: error: connection to server at "127.0.0.1", port 5432 failed: FATAL:  role "servera_reader" does not exist`:                     true,
		"psql: error: connection to server at \"127.0.0.1\", port 5432 failed: FATAL:  permission denied for database \"app\"":                 true,
		`psql: error: connection to server at "127.0.0.1", port 5432 failed: FATAL:  sorry, too many clients already`:                          false,
		`permission denied for function pg_read_file`: false,
		"MongoServerError: Authentication failed.":    true,
	} {
		if got := readerUnknown(validationError{errors.New(said)}); got != want {
			t.Errorf("%s: %v", said, got)
		}
	}
	for said, want := range map[string]bool{
		"ERROR 1045 (28000): Access denied for user 'servera_reader'@'127.0.0.1' (using password: YES)":          true,
		"ERROR 1044 (42000): Access denied for user 'servera_reader'@'127.0.0.1' to database 'app'":              true,
		"ERROR 1044 (42000) at line 4: Access denied for user 'servera_reader'@'127.0.0.1' to database 'app'":    false,
		"ERROR 1142 (42000) at line 4: DELETE command denied to user 'servera_reader'@'127.0.0.1' for table 't'": false,
	} {
		if got := readerUnknown(mysqlError(said)); got != want {
			t.Errorf("%s: %v", said, got)
		}
	}
	if readerUnknown(nil) {
		t.Error("no error is none")
	}
}

func TestReaderRefused(t *testing.T) {
	const more = "\nThis query does more than read data: turn on Allow Writes to run it."
	for said, want := range map[string]string{
		"permission denied for function pg_read_file":                         "the function pg_read_file cannot run read-only: turn on Allow Writes to run it",
		"permission denied to examine \"data_directory\"\nDETAIL:  Only …":    "permission denied to examine \"data_directory\"\nDETAIL:  Only …" + more,
		"column \"nme\" does not exist\nLINE 1: select nme":                   "column \"nme\" does not exist\nLINE 1: select nme",
		"cannot open DELETE query as cursor":                                  "cannot open DELETE query as cursor" + more,
		`not authorized on shop to execute command { aggregate: "a", x: "b"}`: "not authorized on shop" + more,
	} {
		if got := readerRefused(validationError{errors.New(said)}).Error(); got != want {
			t.Errorf("%s: %q", said, got)
		}
	}
	for said, want := range map[string]string{
		"ERROR 1370 (42000) at line 4: execute command denied to user 'servera_reader'@'127.0.0.1' for routine 'app.f'": "the function app.f cannot run read-only: turn on Allow Writes to run it",
		"ERROR 1142 (42000) at line 4: DELETE command denied to user 'servera_reader'@'127.0.0.1' for table 't'":        "DELETE command denied to user 'servera_reader'@'127.0.0.1' for table 't'" + more,
		"ERROR 1146 (42S02) at line 4: Table 'app.x' doesn't exist":                                                     "Table 'app.x' doesn't exist",
	} {
		if got := readerRefused(mysqlError(said)).Error(); got != want {
			t.Errorf("%s: %q", said, got)
		}
	}
}

// A standby takes no login: it is made in its database, and the standby has it a moment later.
func TestReaderOnAStandby(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	f.exec(t, `UPDATE services SET template='postgres', kind='database' WHERE id=$1`, f.service.ID)
	db, err := f.store.GetService(ctx, f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "standby", Kind: "database", Template: "postgres", StandbyOf: &db.ID})
	if err != nil {
		t.Fatal(err)
	}
	node := *f.deployment.NodeID
	standby := &dbTarget{sv: sb, env: f.env, engine: "postgres", dep: Deployment{ID: uuid.New(), NodeID: &node, Status: StatusActive}}
	var mu sync.Mutex
	password, behind, down, asked := "", 2, false, []string{}
	fakeAgent(t, f.s, node, func(_ string, payload json.RawMessage) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		var req protocol.ExecCaptureRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if req.Container == workloadName(db.Slug, f.deployment.ID, 0) {
			if down {
				return nil, errors.New("the server is not connected")
			}
			asked = append(asked, "database")
			_, rest, _ := strings.Cut(req.Stdin, "bypassrls password '")
			password, _, _ = strings.Cut(rest, "'")
			return protocol.ExecCaptureResult{}, nil
		}
		asked = append(asked, "standby")
		if req.Env["SERVERA_READER"] == "" {
			t.Error("the standby was asked as its superuser")
		}
		if password != "" && req.Env["SERVERA_READER"] == password {
			if behind == 0 {
				return protocol.ExecCaptureResult{Stdout: "n\n7\n"}, nil
			}
			behind--
		}
		return protocol.ExecCaptureResult{ExitCode: 2, Stderr: `psql: error: connection to server at "127.0.0.1", port 5432 failed: FATAL:  password authentication failed for user "servera_reader"`}, nil
	})
	rs, err := f.s.pgQuery(ctx, standby, "select 7 as n", false)
	if err != nil || len(rs.Rows) != 1 || *rs.Rows[0][0] != "7" {
		t.Fatalf("%+v %v", rs, err)
	}
	if got := strings.Join(asked, " "); got != "standby database standby standby standby" {
		t.Errorf("asked: %s", got)
	}
	// Its database may be the one that is down: what the standby knows is enough, after a restart of the
	// control plane too.
	f.s.readers = readerLogins{}
	down, asked = true, nil
	if _, err := f.s.pgQuery(ctx, standby, "select 7 as n", false); err != nil || len(asked) != 1 {
		t.Errorf("%v, asked: %v", err, asked)
	}
	// It is made before anybody asks: the watch over standbys sees to it.
	down, asked, f.s.readers = false, nil, readerLogins{}
	for range 2 {
		f.s.keepReader(ctx, &dbTarget{sv: db, env: f.env, engine: "postgres", dep: f.deployment})
	}
	if got := strings.Join(asked, " "); got != "database" {
		t.Errorf("asked: %s", got)
	}
}

// A login somebody took rights from is given them back; what asks for more than reading is told so.
func TestReaderWithoutRights(t *testing.T) {
	f := newKeptFixture(t)
	node := *f.deployment.NodeID
	db := &dbTarget{sv: f.service, env: f.env, engine: "postgres", dep: Deployment{ID: uuid.New(), NodeID: &node, Status: StatusActive}}
	rights, made, asked := false, 0, 0
	fakeAgent(t, f.s, node, func(_ string, payload json.RawMessage) (any, error) {
		var req protocol.ExecCaptureRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if req.Env["SERVERA_READER"] == "" {
			made++
			rights = made > 1
			return protocol.ExecCaptureResult{}, nil
		}
		if asked++; rights {
			return protocol.ExecCaptureResult{Stdout: "n\n7\n"}, nil
		}
		return protocol.ExecCaptureResult{ExitCode: 3, Stderr: "psql:<stdin>:9: ERROR:  permission denied for table orders"}, nil
	})
	if _, err := f.s.pgQuery(t.Context(), db, "select 7 as n", false); err == nil || !strings.Contains(err.Error(), "turn on Allow Writes") || made != 1 || asked != 1 {
		t.Fatalf("%v, made %d times, asked %d times", err, made, asked)
	}
	l := f.s.readers.at(db)
	l.made = l.made.Add(-2 * time.Minute)
	if rs, err := f.s.pgQuery(t.Context(), db, "select 7 as n", false); err != nil || *rs.Rows[0][0] != "7" || made != 2 || asked != 3 {
		t.Fatalf("%v, made %d times, asked %d times", err, made, asked)
	}
}
