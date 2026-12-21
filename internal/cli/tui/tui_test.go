package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestParseLevels(t *testing.T) {
	for _, c := range []struct{ line, level, msg string }{
		{`{"level":"warn","msg":"payment retry","attempt":2}`, "warn", "payment retry"},
		{`{"severity":"ERROR","message":"boom"}`, "error", "boom"},
		{`{"level":30,"msg":"ok"}`, "", "ok"},
		{`2026-12-21 12:41:08.240 UTC [61] ERROR:  duplicate key`, "error", "duplicate key"},
		{`2026-12-21 12:41:02.118 UTC [57] LOG:  checkpoint starting: time`, "", "checkpoint starting: time"},
		{`1:M 21 Dec 2026 12:41:05.004 * Background saving started`, "", "Background saving started"},
		{`1:M 21 Dec 2026 12:41:05.004 # Warning: no config file`, "warn", "Warning: no config file"},
		{`[warn] slow request`, "warn", "slow request"},
		{`Error: connect ECONNREFUSED 10.0.0.5:6379`, "error", "Error: connect ECONNREFUSED 10.0.0.5:6379"},
		{`redis: connect ECONNREFUSED 10.0.0.5:6379`, "error", "redis: connect ECONNREFUSED 10.0.0.5:6379"},
		{`listening on :3000`, "", "listening on :3000"},
		{`no errors found`, "", "no errors found"},
	} {
		level, msg, _ := Parse(c.line)
		if level != c.level || msg != c.msg {
			t.Errorf("Parse(%q) = %q, %q; want %q, %q", c.line, level, msg, c.level, c.msg)
		}
	}
	_, _, fields := Parse(`{"msg":"order placed","total":"49.90","order":"A-1"}`)
	if len(fields) != 2 || fields[0].Key != "order" || fields[1].Value != "49.90" {
		t.Errorf("fields = %v", fields)
	}
}

// Messages start in one column whatever the level, and stack frames sit under them.
func TestLogLineColumns(t *testing.T) {
	ts := time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local)
	col := func(line string) int {
		p := ansi.Strip(LogLine(Log{TS: ts, Service: "web", Line: line}, 6, 0))
		return ansi.StringWidth(p[:strings.Index(p, strings.TrimSpace(strings.TrimPrefix(line, "[warn] ")))])
	}
	plain, warn, frame := col("listening"), col("[warn] slow"), col("    at main (x.js:1)")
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
	if !strings.Contains(lines[2], "● Running") || !strings.Contains(lines[3], "● Crashed") {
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
