package server

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/servera-build/servera/internal/ids"
)

// A run's output keeps its last lines, whole, within the limit.
func TestTailBuffer(t *testing.T) {
	b := newTailBuffer(20)
	for _, l := range []string{"one", "two", "three", "four", "five", "six"} {
		b.WriteLine(l)
	}
	got := b.String()
	if !strings.HasPrefix(got, "…\n") || !strings.HasSuffix(got, "five\nsix") || len(got) > 20+len("…\n") {
		t.Fatalf("got %q", got)
	}
	short := newTailBuffer(100)
	short.WriteLine("done")
	if short.String() != "done" {
		t.Fatalf("got %q", short.String())
	}
}

// An answer is often one long line: what comes after it does not push it out, and its end stays.
func TestTailBufferKeepsTheEndOfALongLine(t *testing.T) {
	const status = "HTTP 200 in 0.1 s"
	for name, line := range map[string]string{
		"longer than the limit": strings.Repeat("a", 69_997) + "end",
		"of two-byte letters":   strings.Repeat("é", 35_000) + "end",
		"of four-byte letters":  "a" + strings.Repeat("🙂", 17_500) + "end",
		"just within the limit": strings.Repeat("a", cronOutputMax-10) + "end",
	} {
		b := newTailBuffer(cronOutputMax)
		b.WriteLine("before")
		b.WriteLine(line)
		b.WriteLine("")
		b.WriteLine(status)
		got := b.String()
		kept := strings.TrimSuffix(strings.TrimPrefix(got, "…"), "\n\n"+status)
		if !strings.HasPrefix(got, "…") || !strings.HasSuffix(line, kept) || !utf8.ValidString(got) ||
			len(got) > cronOutputMax+len("…") || len(got) < cronOutputMax-10 {
			t.Errorf("%s: %d bytes, %.20q to %q", name, len(got), got, got[max(0, len(got)-40):])
		}
	}
	// Once enough comes after it, it goes like any other line.
	b := newTailBuffer(20)
	for _, l := range []string{strings.Repeat("a", 50), "123456789", "123456789"} {
		b.WriteLine(l)
	}
	if got := b.String(); got != "…\n123456789\n123456789" {
		t.Errorf("got %q", got)
	}
}

// A run that is under way tells what it printed so far; the ones before it keep what was recorded.
func TestRunningOutput(t *testing.T) {
	s := &Server{}
	sv, env := ids.New(), ids.New()
	out := newTailBuffer(100)
	out.WriteLine("1 of 3")
	s.cronRunning.Store(cronKey(sv, env), &cronJob{out: out})
	runs := []CronRun{
		{ServiceID: sv, EnvironmentID: env, Status: cronRunning},
		{ServiceID: sv, EnvironmentID: env, Status: cronSucceeded, Output: "3 of 3"},
		{ServiceID: sv, EnvironmentID: ids.New(), Status: cronRunning},
	}
	s.addRunningOutput(runs)
	if runs[0].Output != "1 of 3" || runs[1].Output != "3 of 3" || runs[2].Output != "" {
		t.Fatalf("got %q, %q, %q", runs[0].Output, runs[1].Output, runs[2].Output)
	}
}
