package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSyncDecision(t *testing.T) {
	now := time.Now()
	long, short := now.Add(-11*time.Second), now.Add(-3*time.Second)
	const app = "servera_standby"
	for _, c := range []struct {
		name          string
		want, current string
		streaming     bool
		lag           int64
		behind        time.Duration
		since         time.Time
		expect        string
	}{
		{"streaming long enough: wait for it", app, "", true, 0, 0, long, app},
		{"streaming briefly: not yet", app, "", true, 0, 0, short, ""},
		{"already synchronous and streaming: stays", app, app, true, 0, 0, short, app},
		{"standby gone: stop waiting at once", app, app, false, 0, 0, time.Time{}, ""},
		{"standby far behind: stop waiting", app, app, true, 64 << 20, 0, long, ""},
		{"standby streaming, but crawling: stop waiting", app, app, true, 4 << 10, 8 * time.Second, long, ""},
		{"a moment behind: keep waiting", app, app, true, 4 << 10, 3 * time.Second, time.Time{}, app},
		{"a moment behind: not yet again", app, "", true, 4 << 10, 3 * time.Second, time.Time{}, ""},
		{"no standby any more: stop waiting", "", app, true, 0, 0, long, ""},
		{"nothing to do", "", "", false, 0, 0, time.Time{}, ""},
	} {
		if got := syncDecision(c.want, c.current, c.streaming, c.lag, c.behind, c.since, now); got != c.expect {
			t.Errorf("%s: got %q, want %q", c.name, got, c.expect)
		}
	}
}

// The guard asks its own database, never the one its clients' name leads to: after a takeover that
// is another server's.
func TestPsqlLocalAsksItsOwnDatabase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "psql"), []byte("#!/bin/sh\necho \"host=${PGHOST-none} addr=${PGHOSTADDR-none} $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", psqlLocalScript, "sh", "-c", "SELECT 1")
	cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "PGHOST=db.servera.internal", "PGHOSTADDR=10.0.0.9", "POSTGRES_USER=u"}
	out, err := cmd.CombinedOutput()
	if want := "host=none addr=none -U u -d postgres -X -Atq -v ON_ERROR_STOP=1 -c SELECT 1\n"; err != nil || string(out) != want {
		t.Fatalf("%q (%v), want %q", out, err, want)
	}
}
