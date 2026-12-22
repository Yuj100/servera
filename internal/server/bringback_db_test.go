package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
)

// runsItsImage gives the fixture's service the image it runs as its source, so that it can be deployed.
func runsItsImage(t *testing.T, f *keptFixture) {
	t.Helper()
	if _, err := f.store.ChangeInstanceConfig(t.Context(), f.service.ID, f.env.ID, func(cfg *model.ServiceConfig) error {
		cfg.Source = model.SourceConfig{Type: model.SourceImage, Image: "servera/" + f.service.ID.String() + ":" + f.deployment.ID.String()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A service that Servera stopped to move it starts on its server again however long that server is away:
// nothing else would start it then. One a person deploys gives up, and what ran before it still does.
func TestStoppedServiceWaitsForItsServer(t *testing.T) {
	old := placementWait
	placementWait = 0
	t.Cleanup(func() { placementWait = old })
	f := newKeptFixture(t)
	ctx := t.Context()
	runsItsImage(t, f)
	inst, err := f.store.GetInstance(ctx, f.service.ID, f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	target, err := f.store.CreateNode(ctx, "target", []byte("another-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	mesh := 7
	target.MeshIndex = &mesh
	src, err := f.store.GetNode(ctx, *f.deployment.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	move := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &target.ID, Trigger: "move", Status: StatusMoving}
	if err := f.store.CreateDeployment(ctx, &move); err != nil {
		t.Fatal(err)
	}
	sv := f.service
	sv.Kind, sv.Template = "app", ""                                  // no backup first
	f.s.runMove(sv, f.env.ID, inst, f.volume, src, target, move, nil) // its server went away before the copy
	if move, err = f.store.GetDeployment(ctx, move.ID); err != nil || move.Status != StatusFailed || !strings.HasSuffix(move.StatusDetail, "; it runs on test-node again once that server is back") {
		t.Errorf("the move: %s %q, %v", move.Status, move.StatusDetail, err)
	}

	back, err := f.store.ClaimQueuedDeployment(ctx, true)
	if err != nil || back.Trigger != "move-rollback" {
		t.Fatalf("what brings it back: %+v, %v", back, err)
	}
	waiting, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	f.s.deployer.ctx = waiting // Servera stops then, which fails nothing
	f.s.deployer.process(waiting, back, &buildSlot{d: f.s.deployer})
	if back, err = f.store.GetDeployment(ctx, back.ID); err != nil || back.Status != StatusBuilding || back.StatusDetail != waitingForServer {
		t.Errorf("what brings it back: %s %q, %v; want it to wait for its server", back.Status, back.StatusDetail, err)
	}

	again := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &target.ID, Trigger: "move", Status: StatusMoving}
	if err := f.store.CreateDeployment(ctx, &again); err != nil {
		t.Fatal(err)
	}
	f.s.recoverMoves(ctx)
	if again, err = f.store.GetDeployment(ctx, again.ID); err != nil || again.StatusDetail != "Servera restarted during the move; it starts on its server again" {
		t.Errorf("a move a restart broke off: %s %q, %v", again.Status, again.StatusDetail, err)
	}

	back.Trigger = "manual"
	if _, err := f.s.deployer.placeWaiting(ctx, back, &buildSlot{d: f.s.deployer}); !errors.Is(err, errNoNodeOnline) {
		t.Errorf("one a person deployed: %v", err)
	}
}
