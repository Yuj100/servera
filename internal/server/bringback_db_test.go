package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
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

// What waits for a server that may never come back holds nothing else up: no update of Servera, and it ends
// with its service.
func TestWaitingForServerHoldsNothingUp(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	dep := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "move-rollback"}
	if err := f.store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	dep, err := f.store.ClaimQueuedDeployment(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	busy := func(want int) {
		t.Helper()
		if n, err := f.store.DeploysInProgress(ctx); err != nil || n != want {
			t.Errorf("%d deployments in progress, %v; want %d", n, err, want)
		}
	}
	busy(1)
	ended := make(chan error, 1)
	go func() {
		_, err := f.s.deployer.placeWaiting(ctx, dep, &buildSlot{d: f.s.deployer})
		ended <- err
	}()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if d, err := f.store.GetDeployment(ctx, dep.ID); err == nil && d.StatusDetail == waitingForServer {
			break
		}
	}
	busy(0)
	if err := f.store.SoftDeleteService(ctx, f.service.ID, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, errOver) {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("its service is deleted, and it waits on")
	}
}

// A move that was starting on its target when Servera restarted goes back too when it does not start there.
func TestMoveGoesBackAfterRestart(t *testing.T) {
	f := newKeptFixture(t)
	runsItsImage(t, f)
	a := newCutAgent(t, f)
	a.connect()
	ctx := t.Context()
	target, err := f.store.CreateNode(ctx, "target", []byte("another-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.deployment.ID)
	f.exec(t, `UPDATE volumes SET node_id=$2, moved_from_node=$3, moved_at=now() WHERE id=$1`, f.volume.ID, target.ID, *f.deployment.NodeID)
	move := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &target.ID, Trigger: "move", Status: StatusDeploying}
	if err := f.store.CreateDeployment(ctx, &move); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET node_id=$2, status='deploying' WHERE id=$1`, move.ID, target.ID)
	f.s.recoverMoves(ctx)
	f.exec(t, `UPDATE deployments SET status='failed', status_detail='it did not start' WHERE id=$1`, move.ID)
	a.until("it starts on its server again", func() bool {
		found, err := f.store.InFlightDeployments(ctx, f.env.ID)
		vols, _ := f.store.ServiceVolumes(ctx, f.service.ID, f.env.ID)
		return err == nil && found[f.service.ID].Trigger == "move-rollback" && len(vols) == 1 && *vols[0].NodeID == *f.deployment.NodeID
	})
}

// A promotion whose answer is lost has made the standby a primary, which refuses to be promoted: pressed
// again, the database takes over from there.
func TestPromotionBrokenOffIsPressedAgain(t *testing.T) {
	f := newKeptFixture(t)
	a := newCutAgent(t, f)
	ctx := t.Context()
	lost, err := f.store.CreateNode(ctx, "lost", []byte("another-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET node_id=$2 WHERE id=$1`, f.deployment.ID, lost.ID)
	f.exec(t, `UPDATE volumes SET node_id=$2 WHERE id=$1`, f.volume.ID, lost.ID)
	sb, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "standby", Kind: "database", Template: "postgres", StandbyOf: &f.service.ID})
	if err != nil {
		t.Fatal(err)
	}
	vol, err := f.store.CreateVolume(ctx, f.project.ID, f.env.ID, sb.ID, "standby-data", "/data")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE volumes SET node_id=$2 WHERE id=$1`, vol.ID, *f.deployment.NodeID)
	sdep := Deployment{ServiceID: sb.ID, EnvironmentID: f.env.ID, NodeID: f.deployment.NodeID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &sdep); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET node_id=$2, status='active' WHERE id=$1`, sdep.ID, *f.deployment.NodeID)
	f.s.hub.started = time.Now().Add(-time.Hour)

	primary := false
	a.psql = func(stdin string) *protocol.ExecCaptureResult {
		switch {
		case strings.Contains(stdin, "pg_promote") && primary && !strings.Contains(stdin, "CASE WHEN pg_is_in_recovery()"):
			return &protocol.ExecCaptureResult{ExitCode: 1, Stderr: "ERROR:  recovery is not in progress"}
		case strings.Contains(stdin, "SELECT pg_is_in_recovery()"):
			return &protocol.ExecCaptureResult{Stdout: "f\n"}
		}
		return nil
	}
	a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
		if strings.Contains(string(req.Payload), "pg_promote") && !primary {
			primary = true
			return protocol.Result{Error: protocol.AgentRestarted}, true
		}
		return protocol.Result{OK: true}, true
	}
	a.connect()
	press := func() error {
		_, err := f.s.failoverToStandby(ctx, &dbTarget{sv: f.service, env: f.env, engine: "postgres"})
		return err
	}
	if err := press(); err == nil {
		t.Fatal("the answer was lost, and it says that it took over")
	}
	if err := press(); err != nil {
		t.Fatalf("pressed again: %v", err)
	}
	if found, err := f.store.InFlightDeployments(ctx, f.env.ID); err != nil || found[f.service.ID].Trigger != "failover" {
		t.Errorf("what starts it on the standby's server: %+v, %v", found[f.service.ID], err)
	}
}

type noStorage func(*http.Request)

func (f noStorage) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return nil, errors.New("no answer")
}

// Only waiting for a server has no end: what a bucket's deployment asks of the storage has one.
func TestBucketDeploymentHasAnEnd(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	asked, ends := false, false
	f.s.cfg.StorageAdminToken = "test"
	f.s.garage = &garageClient{url: "http://storage.test", token: "test", layoutOK: true, http: &http.Client{Transport: noStorage(func(r *http.Request) {
		asked = true
		_, ends = r.Context().Deadline()
	})}}
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Uploads", Kind: "bucket", Template: bucketTemplate})
	if err != nil {
		t.Fatal(err)
	}
	dep := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if dep, err = f.store.ClaimQueuedDeployment(ctx, true); err != nil {
		t.Fatal(err)
	}
	f.s.deployer.process(ctx, dep, &buildSlot{d: f.s.deployer})
	if !asked || !ends {
		t.Errorf("the storage was asked: %v, with an end: %v", asked, ends)
	}
}
