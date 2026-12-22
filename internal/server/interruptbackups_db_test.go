package server

import "testing"

// A backup and a test restore that a restart of the control plane cut off have an end: the page
// would wait for them for ever, and neither could be tried again or deleted.
func TestInterruptBackups(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx, svc, env := t.Context(), f.service.ID, f.deployment.EnvironmentID
	good, err := store.CreateBackup(ctx, svc, env, "logical", "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishBackup(ctx, good.ID, "succeeded", "", "x", "abc", 10); err != nil {
		t.Fatal(err)
	}
	cut, err := store.CreateBackup(ctx, svc, env, "logical", "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetBackupRunning(ctx, cut.ID, *f.deployment.NodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `INSERT INTO restore_drills (id,service_id,environment_id,trigger,status) VALUES (gen_random_uuid(),$1,$2,'manual','running'), (gen_random_uuid(),$1,$2,'manual','succeeded')`, svc, env); err != nil {
		t.Fatal(err)
	}
	if err := store.InterruptBackups(ctx); err != nil {
		t.Fatal(err)
	}
	if b, err := store.GetBackup(ctx, cut.ID); err != nil || b.Status != "failed" || b.StatusDetail == "" || b.FinishedAt == nil {
		t.Errorf("the one cut off: %+v (%v)", b, err)
	}
	if b, err := store.GetBackup(ctx, good.ID); err != nil || b.Status != "succeeded" {
		t.Errorf("the finished one: %+v (%v)", b, err)
	}
	if tests, err := store.ListDrills(ctx, svc, env, 10); err != nil || len(tests) != 1 || tests[0].Status != "succeeded" {
		t.Errorf("the test restores: %+v (%v)", tests, err)
	}
}
