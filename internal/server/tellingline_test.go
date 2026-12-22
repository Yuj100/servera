package server

import (
	"errors"
	"strings"
	"testing"
)

// A failed deployment says why in the app's own words: the last line with an error word, else the
// last line, without colours.
func TestTellingLine(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{[]string{"connecting to the database...", "Error: connect ECONNREFUSED 127.0.0.1:5432", "    at TCPConnectWrap.afterConnect", ""}, "Error: connect ECONNREFUSED 127.0.0.1:5432"},
		{[]string{"\x1b[31mFATAL\x1b[0m: missing DATABASE_URL", "exiting"}, "FATAL: missing DATABASE_URL"},
		{[]string{"starting", "listening on :3000", "  "}, "listening on :3000"},
		{[]string{"Traceback (most recent call last):", "ModuleNotFoundError: No module named 'flask'"}, "ModuleNotFoundError: No module named 'flask'"},
		{[]string{`throw new Error("no bucket")`, "^", "", "Error: no bucket", "    at Object.<anonymous> (/app/index.js:3:7)", "", "Node.js v22.14.0"}, "Error: no bucket"},
		{[]string{"Traceback (most recent call last):", `  File "/app/report.py", line 33, in main`, `psycopg.errors.UndefinedTable: relation "orders" does not exist`, "LINE 1: select * from orders", "                      ^"}, `psycopg.errors.UndefinedTable: relation "orders" does not exist`},
		{[]string{"TypeError: fetch failed", "    at node:internal/deps/undici/undici:13502:13 {", "  [cause]: Error: connect ECONNREFUSED 10.0.0.4:5432", "    errno: -111", "  }", "}"}, "Error: connect ECONNREFUSED 10.0.0.4:5432"},
		{[]string{"thread 'main' panicked at src/main.rs:2:5:", "the list is empty", "note: run with `RUST_BACKTRACE=1` environment variable to display a backtrace"}, "thread 'main' panicked at src/main.rs:2:5: the list is empty"},
		// What Node prints of an error under it is not why.
		{[]string{"TypeError: Invalid URL", "    at new URL (node:internal/url:797:36)", "  code: 'ERR_INVALID_URL',", "  input: 'undefined'", "}", "", "Node.js v22.14.0"}, "TypeError: Invalid URL"},
		{[]string{"Error: connect ECONNREFUSED 10.0.0.4:5432", "  errno: -111,", "  code: 'ECONNREFUSED',", "  syscall: 'connect',", "  address: 'cannot',"}, "Error: connect ECONNREFUSED 10.0.0.4:5432"},
		{[]string{"starting", `error: "relation does not exist"`}, `error: "relation does not exist"`},
		{[]string{"[cause]: 'missing key'"}, "'missing key'"},
		// What npm adds is not why; what it says itself is.
		{[]string{"Error: no bucket", "npm error Lifecycle script `report` failed with error:", "npm error code 1", "npm error path /app"}, "Error: no bucket"},
		{[]string{`npm error Missing script: "start"`, "npm error", "npm error To see a list of scripts, run:", "npm error   npm run", "npm error A complete log of this run can be found in: /root/.npm/_logs/x.log"}, `Missing script: "start"`},
		{[]string{"ValueError: no rows", "make: *** [Makefile:3: report] Error 1"}, "ValueError: no rows"},
		{[]string{"[2026-12-21 03:00:00 +0000] [7] [ERROR] Worker failed to boot.", "bye"}, "[7] [ERROR] Worker failed to boot."},
		{[]string{`{"level":"info","msg":"start"}`, `{"level":"fatal","error":"dial tcp: lookup db: no such host","message":"connect"}`, `{"level":"info","msg":"bye"}`}, "connect: dial tcp: lookup db: no such host"},
		{[]string{`{"level":"error","msg":"listen tcp :8080: bind: address already in use"}`, `{"level":"info","msg":"bye"}`}, "listen tcp :8080: bind: address already in use"},
		{[]string{"one", "two", "---"}, "two"},
		{nil, ""},
	} {
		if got := tellingLine(c.lines); got != c.want {
			t.Errorf("tellingLine(%q) = %q, want %q", c.lines, got, c.want)
		}
	}
	if got := tellingLine([]string{"error: " + strings.Repeat("x", 500)}); len([]rune(got)) != 200 {
		t.Errorf("a long line is cut to 200 characters, got %d", len([]rune(got)))
	}
}

// A failed command says why when it printed it, and its exit code either way.
func TestCommandFailure(t *testing.T) {
	out := newTailBuffer(1000)
	if got := commandFailure(2, out); got != "exited with code 2" {
		t.Errorf("got %q", got)
	}
	out.WriteLine("Applying 0042_orders.sql")
	out.WriteLine(`ERROR: relation "orders" already exists`)
	if got, want := commandFailure(1, out), `exited with code 1; it last printed: ERROR: relation "orders" already exists`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A function whose files cannot be prepared says why; one that never got that far, what happened.
func TestPrepareFailure(t *testing.T) {
	out := newTailBuffer(1000)
	failed := errors.New("preparing the function failed (exit code 1)")
	if got := prepareFailure(failed, out).Error(); got != failed.Error() {
		t.Errorf("got %q", got)
	}
	out.WriteLine("index.ts: Failed to scan imports")
	if got, want := prepareFailure(failed, out).Error(), "preparing the function failed (exit code 1); it last printed: index.ts: Failed to scan imports"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := prepareFailure(errors.New("node hel1-b is not connected"), out).Error(); got != "node hel1-b is not connected" {
		t.Errorf("got %q", got)
	}
}

func TestStartFailure(t *testing.T) {
	got := startFailure("it exited with code 1 while starting: 1 | import './lib/db' | error: Cannot find module './lib/db' from '/fn/app/index.ts' | Bun v1.3.14 (Linux arm64)")
	if want := "it exited with code 1 while starting; it last printed: error: Cannot find module './lib/db' from '/fn/app/index.ts'"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := startFailure("it did not answer in time"); got != "it did not answer in time" {
		t.Errorf("got %q", got)
	}
}
