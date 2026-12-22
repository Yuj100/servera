package server

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// What breaks off because someone cancelled the deployment, because a newer one took its place or
// because Servera stops is no failure: nobody is told of one.
func TestCancelledDeploymentDoesNotFail(t *testing.T) {
	t.Parallel()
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
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.deployer = newDeployer(srv)
	srv.hub = newHub(srv)
	building := func() Deployment {
		t.Helper()
		d := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual", Config: model.ServiceConfig{}}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := store.SetDeploymentStatus(ctx, d.ID, StatusBuilding, ""); err != nil {
			t.Fatal(err)
		}
		return d
	}
	status := func(d Deployment, want DeploymentStatus, detail string) {
		t.Helper()
		if cur, err := store.GetDeployment(ctx, d.ID); err != nil || cur.Status != want || cur.StatusDetail != detail {
			t.Errorf("got %s %q, %v; want %s %q", cur.Status, cur.StatusDetail, err, want, detail)
		}
	}

	first, second := building(), building()
	if ids, err := store.SupersedeQueued(ctx, second); err != nil || len(ids) != 1 {
		t.Fatalf("superseded %v, %v", ids, err)
	}
	srv.deployer.fail(first, context.Canceled)
	status(first, StatusCancelled, "superseded by a newer deployment")

	srv.deployer.fail(second, errors.New("no such image"))
	status(second, StatusFailed, "no such image")

	// A full disk is said in words, whichever part found it. An app's own words stay the app's.
	for said, want := range map[string]string{
		"load image into docker: write /var/lib/docker/tmp/1/data: no space left on device":                        errDiskFull.Error(),
		"pull image: pull nginx: failed to register layer: write /usr/lib/x: No space left on device":              errDiskFull.Error(),
		"deployment failed: container exited with code 1; it last printed: write /data/a: no space left on device": "deployment failed: container exited with code 1; it last printed: write /data/a: no space left on device",
	} {
		full := building()
		srv.deployer.fail(full, errors.New(said))
		status(full, StatusFailed, want)
	}

	third := building()
	stopped, stop := context.WithCancel(ctx)
	stop()
	srv.deployer.ctx = stopped
	srv.deployer.fail(third, context.Canceled)
	status(third, StatusBuilding, "") // taken up again after the start
}
