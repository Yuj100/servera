package agent

import (
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

func TestFinishedJob(t *testing.T) {
	for _, c := range []struct {
		name string
		w    protocol.Workload
		code int
		ran  time.Duration
		want bool
	}{
		{"a job with no port", protocol.Workload{Restart: "never"}, 0, time.Second, true},
		// A template's one-shot admin setup runs the app's image and takes the port it exposes.
		{"a job with its image's port", protocol.Workload{Restart: "never", Port: 9000}, 0, time.Second, true},
		{"a job that failed", protocol.Workload{Restart: "never", Port: 9000}, 1, time.Second, false},
		{"a server that stopped", protocol.Workload{Restart: "never", Port: 8080, WaitForPort: true}, 0, time.Hour, false},
		{"one that ended at once", protocol.Workload{Restart: "on-failure"}, 0, time.Second, false},
		{"the default policy", protocol.Workload{}, 0, time.Second, false},
		// It had counted as healthy, and an agent that has just started must not call it crashed.
		{"a job that took a while", protocol.Workload{Restart: "on-failure"}, 0, time.Minute, true},
		{"an app with a health check", protocol.Workload{Restart: "on-failure", Healthcheck: &protocol.Healthcheck{Path: "/up"}}, 0, time.Minute, false},
	} {
		if got := finishedJob(c.w, c.code, c.ran); got != c.want {
			t.Errorf("%s: finishedJob = %v, want %v", c.name, got, c.want)
		}
	}
}
