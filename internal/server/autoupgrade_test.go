package server

import (
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

func TestAsksFirst(t *testing.T) {
	for notes, want := range map[string]bool{
		"### Fixed\n\n- **One.** x\n": false,
		"### Fixed\n\n- One.\n\n### Upgrade notes\n\n- Nothing to do. Scripts that read the output\n  keep getting plain text.\n":     false,
		"### Upgrade notes\n\nNothing to do.\n\n### Fixed\n\n- One.\n":                                                                false,
		"### Upgrade notes\r\n\r\n- The edge goes to 2.11.9: upgrading restarts it once.\r\n":                                         true,
		"### Upgrade notes\n\n- Nothing to do.\n- **Old scheduled backups are removed after the upgrade.** Save the ones you want.\n": true,
		"## Upgrade Notes\n\n- **Tokens** expire within 30 days.\n":                                                                   true,
		"Upgrade notes are left out here.\n\n- Nothing.\n":                                                                            false,
		"### Upgrade notes\n\n### Fixed\n\n- One.\n":                                                                                  false,
	} {
		if got := asksFirst(notes); got != want {
			t.Errorf("asksFirst(%q) = %v", notes, got)
		}
	}
}

// Only the newest release of the series the installation runs, never the next series, and never
// one that the notes on the way leave to a person.
func TestNextOfSeries(t *testing.T) {
	at := func(current string, rels ...Release) *Server {
		s := &Server{cfg: Config{Version: current, UpdateCheck: true}}
		s.updates.releases = rels
		return s
	}
	rel := func(v, notes string) Release {
		return Release{Version: v, Notes: notes, ImagesURL: "https://example.com/images.txt"}
	}
	next := func(s *Server) string {
		r, asks := s.nextOfSeries()
		switch {
		case r == nil:
			return ""
		case asks:
			return r.Version + " asks"
		}
		return r.Version
	}
	first := "### Upgrade notes\n\n- Save your keys first.\n"
	for _, c := range []struct {
		s    *Server
		want string
	}{
		{at("v0.4.2", rel("v0.5.0", ""), rel("v0.4.4", ""), rel("v0.4.3", ""), rel("v0.4.2", "")), "v0.4.4"},
		{at("v0.4.2", rel("v0.5.0", "")), ""},
		{at("v0.4.2", rel("v0.4.1", ""), rel("v0.4.2", "")), ""},
		{at("v0.4.0-rc.1", rel("v0.4.0", ""), rel("v0.4.0-rc.2", "")), "v0.4.0"},
		{at("v0.4.2", rel("v0.4.4", ""), rel("v0.4.3", first)), "v0.4.4 asks"},
		{at("v0.4.2", rel("v0.5.0", first), rel("v0.4.3", "")), "v0.4.3"},
		{at("v0.4.2", Release{Version: "v0.4.3"}), ""}, // no image list: only the command can
		{at("dev", rel("v0.4.3", "")), ""},
	} {
		if got := next(c.s); got != c.want {
			t.Errorf("%s with %d releases: %q, want %q", c.s.cfg.Version, len(c.s.updates.releases), got, c.want)
		}
	}
	off := at("v0.4.2", rel("v0.4.3", ""))
	off.cfg.UpdateCheck = false
	if got := next(off); got != "" {
		t.Errorf("checks are off: %q", got)
	}
}

func TestWentQuiet(t *testing.T) {
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	for _, c := range []struct {
		st   protocol.UpgradeStatus
		want bool
	}{
		{protocol.UpgradeStatus{State: "running", Running: true, UpdatedAt: ago(time.Minute)}, false},
		{protocol.UpgradeStatus{State: "running", Running: true, UpdatedAt: ago(time.Hour)}, true},
		{protocol.UpgradeStatus{State: "running", UpdatedAt: ago(time.Second)}, true}, // its container is gone
		{protocol.UpgradeStatus{State: "failed", UpdatedAt: ago(time.Hour)}, false},
	} {
		if got := wentQuiet(c.st); got != c.want {
			t.Errorf("wentQuiet(%+v) = %v", c.st, got)
		}
	}
}
