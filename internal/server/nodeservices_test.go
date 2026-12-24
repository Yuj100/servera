package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

func TestGroupWorkloads(t *testing.T) {
	web := NodeService{ServiceID: uuid.New(), EnvironmentID: uuid.New(), ProjectName: "shop", ServiceName: "web"}
	db := NodeService{ServiceID: uuid.New(), EnvironmentID: uuid.New(), ProjectName: "shop", ServiceName: "db"}
	// Two deployments of web (an old one still draining) and one of db.
	deps := map[string]NodeService{"d-web-1": web, "d-web-2": web, "d-db": db}
	early := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ws := []protocol.WorkloadStatus{
		{Name: "web-1", DeploymentID: "d-web-1", State: protocol.StateHealthy, CPUPercent: 2, MemoryBytes: 100, Restarts: 1, StartedAt: early.Add(time.Hour)},
		{Name: "web-2", DeploymentID: "d-web-2", State: protocol.StateStarting, CPUPercent: 1, MemoryBytes: 50, StartedAt: early},
		{Name: "db-1", DeploymentID: "d-db", State: protocol.StateHealthy, CPUPercent: 3, MemoryBytes: 400},
		{Name: "servera-build-x", DeploymentID: "d-gone", State: protocol.StateHealthy, MemoryBytes: 900},
	}
	services, others := groupWorkloads(ws, deps, map[string]int64{"web-1": 10, "web-2": 20, "servera-build-x": 5})
	if len(services) != 2 {
		t.Fatalf("services = %d, want 2 (one per service and environment)", len(services))
	}
	if services[0].ServiceName != "db" {
		t.Errorf("first = %s, want the one using the most memory (db)", services[0].ServiceName)
	}
	w := services[1]
	if w.Containers != 2 || w.Healthy != 1 || w.MemoryBytes != 150 || w.CPUPercent != 3 || w.DiskBytes != 30 || w.Restarts != 1 {
		t.Errorf("web adds its containers up: %+v", w)
	}
	if w.State != protocol.StateStarting {
		t.Errorf("web state = %q, want starting (the one needing attention)", w.State)
	}
	if w.StartedAt == nil || !w.StartedAt.Equal(early) {
		t.Errorf("web started = %v, want the earliest container's start", w.StartedAt)
	}
	if len(others) != 1 || others[0].Name != "servera-build-x" || others[0].DiskBytes != 5 {
		t.Errorf("others = %+v, want the container of no known service", others)
	}
}

func TestWorseState(t *testing.T) {
	for _, c := range []struct{ a, b, want string }{
		{"", protocol.StateHealthy, protocol.StateHealthy},
		{protocol.StateHealthy, protocol.StateStarting, protocol.StateStarting},
		{protocol.StateFailed, protocol.StateHealthy, protocol.StateFailed},
		{protocol.StateExited, protocol.StateFailed, protocol.StateFailed},
	} {
		if got := worseState(c.a, c.b); got != c.want {
			t.Errorf("worseState(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}
