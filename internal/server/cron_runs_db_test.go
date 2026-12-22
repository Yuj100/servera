package server

import (
	"testing"
)

// Runs are recorded, the newest kept, and one a stopped control plane left open is closed.
func TestCronRuns(t *testing.T) {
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
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "nightly", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cronRunsKept+5; i++ {
		run, err := store.StartCronRun(ctx, CronRun{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: cronBySchedule, Status: cronRunning})
		if err != nil {
			t.Fatal(err)
		}
		code := i % 2
		run.Status, run.ExitCode, run.Output = cronSucceeded, &code, "ok"
		if code != 0 {
			run.Status, run.Detail = cronFailed, "exited with code 1"
		}
		if err := store.FinishCronRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.StartCronRun(ctx, CronRun{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: cronByHand, Status: cronSkipped, Detail: "the previous run was still running"}); err != nil {
		t.Fatal(err)
	}
	open, err := store.StartCronRun(ctx, CronRun{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: cronBySchedule, Status: cronRunning})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.InterruptCronRuns(ctx); err != nil {
		t.Fatal(err)
	}
	if few, err := store.CronRuns(ctx, sv.ID, env.ID, 3); err != nil || len(few) != 3 || few[0].ID != open.ID {
		t.Errorf("the last 3: %d runs, %v", len(few), err)
	}
	runs, err := store.CronRuns(ctx, sv.ID, env.ID, cronRunsKept)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != cronRunsKept {
		t.Fatalf("%d runs kept, want %d", len(runs), cronRunsKept)
	}
	if runs[0].ID != open.ID || runs[0].Status != cronFailed || runs[0].FinishedAt == nil {
		t.Errorf("the interrupted run: %+v", runs[0])
	}
	if runs[1].Status != cronSkipped || runs[1].Trigger != cronByHand || runs[1].FinishedAt == nil {
		t.Errorf("the skipped run: %+v", runs[1])
	}
	if runs[2].ExitCode == nil || runs[2].Output != "ok" {
		t.Errorf("a finished run: %+v", runs[2])
	}
}
