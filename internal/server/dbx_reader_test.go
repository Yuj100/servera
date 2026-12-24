package server

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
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

// A statement reaches the server whole: nothing in it stands in psql's script as it was written.
func TestPgWhole(t *testing.T) {
	if got := pgWhole(`select '\', :x`); got != "select convert_from(decode('73656c65637420275c272c203a78', 'hex'), 'UTF8') \\gexec\n" {
		t.Fatal(got)
	}
}

func TestReaderLogin(t *testing.T) {
	var logins readerLogins
	db := &dbTarget{sv: Service{ID: uuid.New()}, env: Environment{ID: uuid.New()}}
	l := logins.at(db)
	made := 0
	create := func(string) error { made++; return nil }
	first, _ := l.get("", create)
	if again, _ := logins.at(db).get("", create); again != first || made != 1 {
		t.Fatalf("made %d times", made)
	}
	second, _ := l.get(first, create)
	if second == first || made != 2 {
		t.Fatal("a refused password was kept")
	}
	// Another query was refused the first one too: it takes what was made meanwhile.
	if third, _ := l.get(first, create); third != second || made != 2 {
		t.Fatal("made once more")
	}
	if _, err := l.get(second, func(string) error { return errors.New("no") }); err == nil {
		t.Fatal("no error")
	}
	if db.env.ID = uuid.New(); logins.at(db) == l {
		t.Fatal("two environments share a login")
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
	// Its database may be the one that is down: what the standby knows is enough.
	down, asked = true, nil
	if _, err := f.s.pgQuery(ctx, standby, "select 7 as n", false); err != nil || len(asked) != 1 {
		t.Errorf("%v, asked: %v", err, asked)
	}
}
