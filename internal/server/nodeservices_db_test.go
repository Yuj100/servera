package server

import (
	"log/slog"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// A server that is away goes on having what it said last. What was started on another server since is
// not on it any more; what waits for it is.
func TestServerAwayKeepsOnlyWhatWaits(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	node, err := store.CreateNode(ctx, "a", hashToken("a"), true)
	if err != nil {
		t.Fatal(err)
	}
	var ws []protocol.WorkloadStatus
	for name, status := range map[string]DeploymentStatus{"web": StatusRemoved, "db": StatusActive} {
		sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: name, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual"}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := store.SetDeploymentStatus(ctx, d.ID, status, ""); err != nil {
			t.Fatal(err)
		}
		ws = append(ws, protocol.WorkloadStatus{Name: name, DeploymentID: d.ID.String(), State: protocol.StateHealthy})
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.hub = newHub(srv)

	services, others, err := srv.servicesOn(ctx, node.ID, ws)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 1 || services[0].ServiceName != "db" || len(others) != 0 {
		t.Errorf("away: services %+v, others %+v, want only db", services, others)
	}
	// While it answers, an old container that is still stopping counts.
	srv.hub.agents[node.ID] = &agentConn{}
	if services, _, _ = srv.servicesOn(ctx, node.ID, ws); len(services) != 2 {
		t.Errorf("online: %d services, want 2", len(services))
	}
}
