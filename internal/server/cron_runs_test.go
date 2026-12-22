package server

import (
	"strings"
	"testing"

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
