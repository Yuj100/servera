package server

import (
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

func TestCheckLine(t *testing.T) {
	for want, cfg := range map[string]model.DeployConfig{
		"Checking /health":                 {HealthcheckPath: "/health"},
		"Checking with the health command": {HealthcheckCommand: "pg_isready"},
		"Checking that it is ready":        {},
	} {
		if got := checkLine(cfg); got != want {
			t.Errorf("checkLine(%+v) = %q, want %q", cfg, got, want)
		}
	}
}

// The check begins when the last container runs, whatever the node's clock says.
func TestRunningSince(t *testing.T) {
	begun := time.Now().Add(-time.Minute)
	first, last := begun.Add(2*time.Second), begun.Add(5*time.Second)
	starting := func(at time.Time) protocol.WorkloadStatus {
		return protocol.WorkloadStatus{State: protocol.StateStarting, StartedAt: at}
	}
	for name, c := range map[string]struct {
		statuses []protocol.WorkloadStatus
		at       time.Time
		all      bool
	}{
		"one of two":           {[]protocol.WorkloadStatus{starting(first), starting(time.Time{})}, first, false},
		"both":                 {[]protocol.WorkloadStatus{starting(last), starting(first)}, last, true},
		"one of them failed":   {[]protocol.WorkloadStatus{starting(first), {State: protocol.StateFailed, StartedAt: last}}, first, false},
		"the clock is behind":  {[]protocol.WorkloadStatus{starting(begun.Add(-time.Hour)), starting(begun.Add(-time.Hour))}, begun, true},
		"nothing reported yet": {nil, begun, false},
	} {
		if at, all := runningSince(c.statuses, 2, &begun); !at.Equal(c.at) || all != c.all {
			t.Errorf("%s: runningSince = %v, %v; want %v, %v", name, at, all, c.at, c.all)
		}
	}
	ahead := time.Now().Add(time.Hour)
	if at, all := runningSince([]protocol.WorkloadStatus{starting(ahead)}, 1, &begun); !all || at.After(time.Now()) {
		t.Errorf("a clock that is ahead: runningSince = %v, %v", at, all)
	}
}
