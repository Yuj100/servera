package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestParse(t *testing.T) {
	for _, c := range []struct{ line, msg string }{
		{`{"level":"warn","msg":"payment retry","attempt":2}`, "payment retry"},
		{`{"severity":"ERROR","message":"boom"}`, "boom"},
		{`2026-12-21 12:41:08.240 UTC [61] ERROR:  duplicate key`, "duplicate key"},
		{`1:M 21 Dec 2026 12:41:05.004 # Warning: no config file`, "Warning: no config file"},
		{`[warn] slow request`, "slow request"},
		{`Error: connect ECONNREFUSED 10.0.0.5:6379`, "Error: connect ECONNREFUSED 10.0.0.5:6379"},
	} {
		if msg, _ := Parse(c.line); msg != c.msg {
			t.Errorf("Parse(%q) = %q; want %q", c.line, msg, c.msg)
		}
	}
	_, fields := Parse(`{"msg":"order placed","total":"49.90","order":"A-1"}`)
	if len(fields) != 2 || fields[0].Key != "order" || fields[1].Value != "49.90" {
		t.Errorf("fields = %v", fields)
	}
}

// The level is the one the server read, which counts and searches the lines by it: a line that only
// looks like an error is none here either.
func TestLogLineSaysTheServersLevel(t *testing.T) {
	line := func(level, text string) string { return ansi.Strip(LogLine(Log{Level: level, Line: text}, 0, 0)) }
	if got := line("info", "0 failed, ERROR handler registered"); strings.Contains(got, "●") {
		t.Errorf("marked: %q", got)
	}
	if got := line("error", "the pool is empty"); !strings.Contains(got, "● error the pool") {
		t.Errorf("not marked: %q", got)
	}
}

// Messages start in one column whatever the level, and stack frames sit under them.
func TestLogLineColumns(t *testing.T) {
	ts := time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local)
	col := func(level, line string) int {
		p := ansi.Strip(LogLine(Log{TS: ts, Service: "web", Level: level, Line: line}, 6, 0))
		return ansi.StringWidth(p[:strings.Index(p, strings.TrimSpace(strings.TrimPrefix(line, "[warn] ")))])
	}
	plain, warn, frame := col("info", "listening"), col("warn", "[warn] slow"), col("info", "    at main (x.js:1)")
	if plain != warn || plain != frame {
		t.Errorf("message columns: plain %d, warn %d, frame %d", plain, warn, frame)
	}
}

// Colours never push a column out of line: widths count what shows.
func TestTableAlignsColouredCells(t *testing.T) {
	out := ansi.Strip(Table([]string{"SERVICE", "STATE", "CPU"}, [][]string{
		{Title.Render("Postgres"), Status("active"), "1.0%"},
		{"web", Status("crashed"), "0.0%"},
	}))
	lines := strings.Split(out, "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %q", lines)
	}
	at := strings.Index(lines[0], "CPU")
	for _, l := range []string{lines[2], lines[3]} {
		if ansi.StringWidth(l[:strings.Index(l, "%")])-3 != at {
			t.Errorf("CPU column moved: %q (header at %d)", l, at)
		}
	}
	if !strings.Contains(lines[2], "● Live") || !strings.Contains(lines[3], "● Crashed") {
		t.Errorf("states say no word: %q", out)
	}
}

func TestHTTPLine(t *testing.T) {
	ts := time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local)
	a := ansi.Strip(HTTPLine(HTTPLog{TS: ts, Status: 200, Method: "GET", Path: "/", Ms: 0.4, Bytes: 262}, 20))
	b := ansi.Strip(HTTPLine(HTTPLog{TS: ts, Status: 404, Method: "DELETE", Path: strings.Repeat("x", 40), Ms: 1200, Bytes: 12934}, 20))
	if len([]rune(a)) != len([]rune(b)) {
		t.Errorf("rows differ in width:\n%q\n%q", a, b)
	}
	if !strings.Contains(a, "<1 ms") || !strings.Contains(b, "…") {
		t.Errorf("a %q b %q", a, b)
	}
}

func TestTook(t *testing.T) {
	for d, want := range map[time.Duration]string{400 * time.Millisecond: "0.4s", 12 * time.Second: "12s", 125 * time.Second: "2m 05s"} {
		if got := Took(d); got != want {
			t.Errorf("Took(%v) = %q, want %q", d, got, want)
		}
	}
}
