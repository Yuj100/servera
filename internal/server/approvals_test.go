package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
)

// Every route that changes something says whether a call to it waits for a person, and why not when
// it never does (ADR 0108). A new route that deletes, restores, exposes or runs something fails here
// until somebody has decided.
func TestEveryRouteDecidesWhetherItAsks(t *testing.T) {
	reasons := []string{onlyAdds, changesBack, shipsCode, worksOnCopy, changesNone, ownAccount, personOnly, runsSchedule, enteredAgain, serverGone}
	for _, rt := range declaredRoutes {
		key := rt.Method + " " + rt.Path
		decided := rt.Ask != nil || rt.NoAsk != ""
		switch {
		case rt.Ask != nil && rt.NoAsk != "":
			t.Errorf("%s has two decisions", key)
		case rt.Access == accessPublic && decided:
			t.Errorf("%s is public: a token means nothing there, so neither does a decision", key)
		case rt.Access != accessPublic && rt.Method != http.MethodGet && !decided:
			t.Errorf("%s changes something and does not say whether it asks: give it Ask, or NoAsk with the reason (ADR 0108)", key)
		case rt.NoAsk != "" && !slices.Contains(reasons, rt.NoAsk):
			t.Errorf("%s: %q is not one of the reasons in routes.go", key, rt.NoAsk)
		}
	}
	// Streams are mounted by hand (routesOutOfScope). One of them runs commands: its handler asks.
	if !slices.Contains(routesOutOfScope, "GET /services/{serviceID}/exec") {
		t.Error("the terminal moved: check that it still asks")
	}
}

func TestCleanAgent(t *testing.T) {
	for raw, want := range map[string]string{
		"claude-code":                       "Claude Code",
		"Claude Code":                       "Claude Code",
		"cursor-vscode":                     "Cursor Vscode",
		"codex-mcp-client":                  "Codex",
		"Servera Backup Check":              "Backup Check",
		"mcp":                               "",
		"":                                  "",
		"gpt 5.1":                           "Gpt 5.1",
		"<b>me</b>\n\"wants\" to; say yes ": "B Me B Wants To Say Yes",
		strings.Repeat("a", 90):             "A" + strings.Repeat("a", 39),
	} {
		if got := cleanAgent(raw); got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
}

// Only the database of a measure read as empty counts as empty: in doubt a person is asked.
func TestParsePgHolds(t *testing.T) {
	for out, want := range map[string]struct {
		line  string
		empty bool
	}{
		"2254857830 0\n41 0\n0 0\n": {"2.1 GB, 41 tables", false},
		"8000000 0\n0 0\n0 0\n":     {"It is empty", true},
		"8000000 1\n0 0\n0 0\n":     {"7.6 MB, 0 tables", false}, // another database beside it
		"8000000 0\n0 3\n0 0\n":     {"7.6 MB, 0 tables", false}, // large objects
		"8000000 0\n0 0\n2 0\n":     {"7.6 MB, 0 tables", false}, // tables in "postgres"
		"8000000 0\n0 0\n":          {"", false},
		"ERROR":                     {"", false},
		"":                          {"", false},
	} {
		d := parsePgHolds(out)
		if d.String() != want.line || d.empty != want.empty {
			t.Errorf("%q: got %q empty=%v, want %q empty=%v", out, d.String(), d.empty, want.line, want.empty)
		}
	}
}

func TestLongestGap(t *testing.T) {
	day := 24 * time.Hour
	for schedule, want := range map[string]time.Duration{
		"17 3 * * *":    day,
		"0 * * * *":     time.Hour,
		"0 0 * * 0":     7 * day,
		"0 3 * * 1-5":   3 * day,
		"0 0 1 * *":     31 * day,
		"@hourly":       time.Hour,
		"":              0,
		"not a time":    0,
		"0 0 30 2 *":    0, // never
		"*/5 1-2 * * *": 22*time.Hour + 5*time.Minute,
	} {
		if got := longestGap(schedule); got != want {
			t.Errorf("%q: got %v, want %v", schedule, got, want)
		}
	}
}

func TestKeepsLess(t *testing.T) {
	with := func(b model.BackupConfig) model.ServiceConfig { return model.ServiceConfig{Backup: b} }
	off, on := false, true
	was := model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14}
	for name, tc := range map[string]struct {
		next model.BackupConfig
		want string
	}{
		"nothing":            {was, ""},
		"another hour":       {model.BackupConfig{Schedule: "30 4 * * *", RetentionDays: 14}, ""},
		"more often":         {model.BackupConfig{Schedule: "0 * * * *", RetentionDays: 14}, ""},
		"kept longer":        {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 30}, ""},
		"off":                {model.BackupConfig{RetentionDays: 14}, "Backups stop"},
		"never comes":        {model.BackupConfig{Schedule: "0 0 30 2 *", RetentionDays: 14}, "Backups stop"},
		"once a month":       {model.BackupConfig{Schedule: "0 3 1 * *", RetentionDays: 14}, "Backed up every day → every 31 days"},
		"kept for a day":     {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 1}, "Kept: 14 days → 1 day; older ones are deleted"},
		"no recovery":        {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, PITR: &off}, "It can no longer go back to any moment"},
		"recovery named":     {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, PITR: &on}, ""},
		"shorter recovery":   {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, PITRDays: 1}, "Any moment of the last 7 days → 1 day"},
		"never tested":       {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, DrillIntervalDays: -1}, "Its backups are no longer tested"},
		"tested every month": {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, DrillIntervalDays: 30}, "Tested every 7 days → 30 days"},
		"tested every day":   {model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14, DrillIntervalDays: 1}, ""},
		"better and worse":   {model.BackupConfig{Schedule: "0 * * * *", RetentionDays: 2}, "Kept: 14 days → 2 days; older ones are deleted"},
	} {
		if got := strings.Join(keepsLess(with(was), with(tc.next)), " | "); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
	if got := keepsLess(with(model.BackupConfig{}), with(was)); len(got) != 0 {
		t.Errorf("turning backups on: got %q", got)
	}
}

// What decides which program runs on a database's data, and with what, is a change to ask about. What
// only sizes it is not.
func TestDatabaseRuns(t *testing.T) {
	var cur model.ServiceConfig
	cur.Source = model.SourceConfig{Type: model.SourceImage, Image: "postgres:18"}
	for name, change := range map[string]func(*model.ServiceConfig){
		"image":        func(c *model.ServiceConfig) { c.Source.Image = "example.com/mine" },
		"a repository": func(c *model.ServiceConfig) { c.Source = model.SourceConfig{Type: "repo", Repo: "a/b"} },
		"code":         func(c *model.ServiceConfig) { c.Source = model.SourceConfig{Type: model.SourceCode, Runtime: "bun"} },
		"version":      func(c *model.ServiceConfig) { c.Source.RuntimeVersion = "3" },
		"build":        func(c *model.ServiceConfig) { c.Build.StaticDir = "/tmp" },
		"start":        func(c *model.ServiceConfig) { c.Deploy.StartCommand = "rm -rf /data" },
		"health":       func(c *model.ServiceConfig) { c.Deploy.HealthcheckCommand = "rm -rf /data" },
		"before":       func(c *model.ServiceConfig) { c.Deploy.PreDeployCommand = "rm -rf /data" },
		"schedule":     func(c *model.ServiceConfig) { c.Deploy.CronSchedule = "* * * * *" },
		"user":         func(c *model.ServiceConfig) { c.Deploy.User = "root" },
		"directory":    func(c *model.ServiceConfig) { c.Deploy.WorkingDir = "/tmp" },
	} {
		next := cur
		change(&next)
		if len(databaseRuns(cur, next)) == 0 {
			t.Errorf("%s: nothing is asked", name)
		}
	}
	next := cur
	next.Deploy.ShmSizeMB, next.Deploy.DrainSeconds, next.Deploy.Resources.MemoryMB = 256, 60, 2048
	next.Source.AutoUpdate = &model.UpdateWindow{}
	if got := databaseRuns(cur, next); len(got) != 0 {
		t.Errorf("a larger database: got %q", got)
	}
}

// A read-only transaction holds what a SELECT may do, but for a few functions that leave it.
func TestLeavesTransaction(t *testing.T) {
	for q, want := range map[string]bool{
		"select * from users": false,
		"select count(*) from orders where note like '%delete%'":           false,
		"select lower(name) from customers":                                false,
		"select dblink_exec('dbname=app', 'drop table users')":             true,
		"select DBLINK('x','y')":                                           true,
		"select lo_unlink(16402)":                                          true,
		"select lo_export(16402, '/tmp/x')":                                true,
		"select lo_get(16402)":                                             false,
		"select pg_file_write('postgresql.conf', '', false)":               true,
		"select heap_force_kill('users'::regclass, array['(0,1)']::tid[])": true,
		`select U&"lo\005funlink"(16402)`:                                  true,
		"select * from trello_imports":                                     false,
		"select * from silo_exports join hello_put using (id)":             false,
		"select dblinks, crosstabs_done from reports":                      false,
		"select lo_put(16402, 0, 'x')":                                     true,
		"select query_to_xml('select lo_'||'unlink(1)', true, true, '')":   true,
	} {
		if got := leavesTransaction.MatchString(q); got != want {
			t.Errorf("%s: got %v, want %v", q, got, want)
		}
	}
}

func TestVariablesThatRunSomething(t *testing.T) {
	for name, want := range map[string]bool{
		"BASH_ENV": true, "ENV": true, "LD_PRELOAD": true, "ld_preload": true, "PATH": true, "POSTGRES_INITDB_ARGS": true, "REDIS_ARGS": true, "VALKEY_EXTRA_FLAGS": true, "NODE_OPTIONS": true, "PYTHONPATH": true,
		"POSTGRES_PASSWORD": false, "PGDATA": false, "TZ": false, "NODE_ENV": false, "APP_ENV": false, "STRIPE_KEY": false, "PORT": false, "PYTHONUNBUFFERED": false, "MALLOC_ARENA_MAX": false,
	} {
		if got := runsFromVariables.MatchString(name); got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}

func TestCallBinding(t *testing.T) {
	bind := func(method, url, body string) string {
		r, _ := http.NewRequest(method, url, nil)
		return callBinding(r, []byte(body))
	}
	one := bind("POST", "http://a/api/v1/x?environment=1", `{"a":1}`)
	if bind("POST", "http://b/api/v1/x?environment=1", `{"a":1}`) != one {
		t.Error("the same call by another address of the installation is another question")
	}
	for name, other := range map[string]string{
		"method": bind("PUT", "http://a/api/v1/x?environment=1", `{"a":1}`),
		"path":   bind("POST", "http://a/api/v1/y?environment=1", `{"a":1}`),
		"query":  bind("POST", "http://a/api/v1/x?environment=2", `{"a":1}`),
		"body":   bind("POST", "http://a/api/v1/x?environment=1", `{"a":2}`),
		"space":  bind("POST", "http://a/api/v1/x?environment=1", `{"a":1} `),
	} {
		if other == one {
			t.Errorf("another %s passes with the same yes", name)
		}
	}
}
