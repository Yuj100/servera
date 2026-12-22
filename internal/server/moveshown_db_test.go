package server

import "testing"

// A move shows from its first step, while the service still runs where it was (ADR 0090): it is the
// deployment on its way beside the live one.
func TestMoveIsOnItsWay(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, workspace, _ := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	project, env, _ := store.CreateProject(ctx, workspace.ID, "Moves", "")
	svc, _ := store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "redis", Kind: "database", Template: "redis"})
	from, _ := store.CreateNode(ctx, "a", []byte("a-token-hash"), true)
	to, _ := store.CreateNode(ctx, "b", []byte("b-token-hash"), true)
	live := Deployment{ServiceID: svc.ID, EnvironmentID: env.ID, Trigger: "manual", NodeID: &from.ID}
	if err := store.CreateDeployment(ctx, &live); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeploymentStatus(ctx, live.ID, StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	move := Deployment{ServiceID: svc.ID, EnvironmentID: env.ID, Trigger: "move", NodeID: &to.ID, Status: StatusMoving}
	if err := store.CreateDeployment(ctx, &move); err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestDeployments(ctx, env.ID)
	if err != nil || len(latest) != 1 || latest[0].ID != live.ID {
		t.Fatalf("shown as running: %+v, %v; want the live deployment", latest, err)
	}
	inflight, err := store.InFlightDeployments(ctx, env.ID)
	if err != nil || inflight[svc.ID].ID != move.ID {
		t.Fatalf("on its way: %+v, %v; want the move", inflight, err)
	}
}
