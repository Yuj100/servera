package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/home"
)

// A mover that starts again goes on with the new home only while the mark is there. Without it, after the
// line, somebody made the old one the home again: it is never moved or taken apart a second time.
func TestHowAMoverGoesOn(t *testing.T) {
	for _, c := range []struct {
		step string
		away bool
		want string
	}{
		{stepCheck, false, goesBefore}, {stepPrepare, false, goesBefore}, {stepHold, false, goesBack}, {stepSwitch, false, goesBack},
		{stepSwitch, true, goesAfter}, {stepStart, true, goesAfter}, {stepFollow, true, goesAfter},
		{stepStart, false, goesTaken}, {stepFollow, false, goesTaken},
	} {
		if got := goesOn(c.step, c.away); got != c.want {
			t.Errorf("at %s, marked %v: %s, want %s", c.step, c.away, got, c.want)
		}
	}
}

func TestTheMarkOfAMove(t *testing.T) {
	dir := t.TempDir()
	look := func(want bool) {
		t.Helper()
		if got, err := movedAway(dir, "one"); err != nil || got != want {
			t.Errorf("moved away: %v %v, want %v", got, err, want)
		}
	}
	look(false)
	if err := home.Write(dir, home.RetiredFile, home.Retired{Attempt: "one", Term: 1}); err != nil {
		t.Fatal(err)
	}
	look(true)
	if err := home.Write(dir, home.RetiredFile, home.Retired{Term: 2, Found: true}); err != nil {
		t.Fatal(err)
	}
	look(false)
	// One that cannot be read is not one that is gone.
	if err := os.Remove(filepath.Join(dir, home.RetiredFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, home.RetiredFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := movedAway(dir, "one"); err == nil {
		t.Error("a mark that cannot be read was taken for none")
	}
}

// untilDone tries everything again but one thing: that this server is the home again.
func TestAHomeThatWasTakenEndsTheMove(t *testing.T) {
	m := &mover{log: slog.New(slog.DiscardHandler)}
	tries := 0
	if err := m.untilDone(t.Context(), "x", func(context.Context) error { tries++; return errTaken }); err != errTaken || tries != 1 {
		t.Fatalf("%v after %d tries", err, tries)
	}
}

type answers func(*http.Request) (*http.Response, error)

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The new home may have ended the move by itself long ago, or have moved on since. The old server becomes
// an ordinary one all the same.
func TestALateServerGoesOn(t *testing.T) {
	for name, c := range map[string]struct {
		code int
		body string
		ok   bool
	}{
		"as always":        {200, `{"term":1}`, true},
		"ended without it": {200, `{"cancelled":true,"term":1}`, true},
		"moved on since":   {410, `{"error":"another move has begun since"}`, true},
		"not up yet":       {503, `{}`, false},
		"an error":         {500, `{}`, false},
	} {
		m := &mover{http: &http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "10.127.0.2:51880" {
				t.Errorf("asked %s", r.URL.Host)
			}
			return &http.Response{StatusCode: c.code, Status: http.StatusText(c.code), Body: io.NopCloser(strings.NewReader(c.body))}, nil
		})}}
		m.cfg.ToMesh = "10.127.0.2"
		if err := m.tellNew(stepFollow)(t.Context()); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A provider's firewall that drops what comes in is what stops a first move most: nothing comes back at all.
func TestAServerBehindAFirewall(t *testing.T) {
	quiet := &net.OpError{Op: "dial", Net: "tcp", Err: context.DeadlineExceeded}
	if got := noWay("big", fmt.Errorf("Post: %w", quiet)).Error(); got != "big cannot be reached from here: its firewall has to let in UDP 51820" {
		t.Error(got)
	}
	if got := noWay("big", errors.New("connection refused")).Error(); got != "big cannot be reached from here: connection refused" {
		t.Error(got)
	}
}
