package server

import (
	"testing"

	"github.com/google/uuid"
)

// A service that a person stops is stopped, and starts again with what ran, also when a deployment
// failed before (ADR 0101: "no, on purpose | any | stopped").
func TestStoppedAfterFailedDeploy(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	add := func(status DeploymentStatus, ago string) uuid.UUID {
		id := uuid.New()
		f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, node_id, status, trigger, config, created_at, updated_at, finished_at)
			SELECT $1, service_id, environment_id, node_id, 'queued', 'manual', config, now() - $3::interval, now(), NULL FROM deployments WHERE id=$2`, id, f.deployment.ID, ago)
		if status != StatusQueued {
			if err := f.s.store.SetDeploymentStatus(ctx, id, status, ""); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	check := func(when string, want ServiceState, shown uuid.UUID) {
		t.Helper()
		states, err := f.s.instanceStates(ctx, &f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		latest, err := f.s.store.LatestDeployments(ctx, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(states) != 1 || len(latest) != 1 {
			t.Fatalf("%s: %d states, %d deployments", when, len(states), len(latest))
		}
		if states[0].State != want || latest[0].ID != shown {
			t.Errorf("%s: %+v with %s, want %+v with %s", when, states[0].State, latest[0].ID, want, shown)
		}
	}
	f.exec(t, `UPDATE deployments SET created_at = now() - interval '1 hour' WHERE id=$1`, f.deployment.ID)

	add(StatusFailed, "30 minutes")
	check("the newest failed", ServiceState{Is: isOnline, LastFailed: true}, f.deployment.ID)
	if err := f.s.store.SetDeploymentStatus(ctx, f.deployment.ID, StatusRemoved, "stopped by user"); err != nil {
		t.Fatal(err)
	}
	check("then it was stopped", ServiceState{Is: isStopped}, f.deployment.ID)
	next := add(StatusQueued, "1 minute")
	check("then it was started", ServiceState{Is: isStopped, Doing: "queued"}, next)
	if err := f.s.store.SetDeploymentStatus(ctx, next, StatusFailed, ""); err != nil {
		t.Fatal(err)
	}
	check("and that failed", ServiceState{Is: isDown}, next)
	// One that never ran says nothing about the service: what is shown is still the one that failed.
	add(StatusCancelled, "0 minutes")
	check("and the next was cancelled", ServiceState{Is: isDown}, next)
	add(StatusSkipped, "0 minutes")
	check("and the next was skipped", ServiceState{Is: isDown}, next)
}
