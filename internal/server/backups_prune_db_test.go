package server

import (
	"testing"
)

// ExpiredBackups reads every column a backup has: a scan that fails leaves every backup in place.
func TestExpiredBackupsFindsOldScheduledBackups(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx := t.Context()
	b, err := store.CreateBackup(ctx, f.service.ID, f.deployment.EnvironmentID, "logical", "schedule")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	if err := store.FinishBackup(ctx, b.ID, "succeeded", "", "/backups/x", "abc", 10); err != nil {
		t.Fatalf("finish backup: %v", err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE backups SET created_at = now() - interval '30 days' WHERE id=$1`, b.ID); err != nil {
		t.Fatal(err)
	}
	// A newer one, so the old one is not the newest successful backup, which always stays.
	recent, err := store.CreateBackup(ctx, f.service.ID, f.deployment.EnvironmentID, "logical", "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishBackup(ctx, recent.ID, "succeeded", "", "/backups/y", "def", 10); err != nil {
		t.Fatal(err)
	}
	expired, err := store.ExpiredBackups(ctx)
	if err != nil {
		t.Fatalf("expired backups: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != b.ID {
		t.Fatalf("expired backups = %v, want the 30-day-old scheduled one", expired)
	}
}

// The newest successful backup stays however old it is: backups that have failed for longer than the
// retention must not leave a service with none.
func TestExpiredBackupsKeepTheNewestSuccessfulOne(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx := t.Context()
	backup := func(status string, daysAgo int) Backup {
		t.Helper()
		b, err := store.CreateBackup(ctx, f.service.ID, f.deployment.EnvironmentID, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.FinishBackup(ctx, b.ID, status, "", "/backups/x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(ctx, `UPDATE backups SET created_at = now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo); err != nil {
			t.Fatal(err)
		}
		return b
	}
	older := backup("succeeded", 40)
	newest := backup("succeeded", 30)
	failed := backup("failed", 20)
	expired, err := store.ExpiredBackups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, b := range expired {
		ids[b.ID.String()] = true
	}
	if !ids[older.ID.String()] || !ids[failed.ID.String()] || ids[newest.ID.String()] || len(ids) != 2 {
		t.Errorf("expired %v: want the 40-day-old success and the failure, not the newest success (30 days)", expired)
	}
}

// Point-in-time recovery of 30 days needs the base backup from before them, though backups are
// kept for 14.
func TestExpiredBackupsKeepWhatRecoveryStartsFrom(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx := t.Context()
	base := func(daysAgo int) Backup {
		t.Helper()
		b, err := store.CreateBackup(ctx, f.service.ID, f.deployment.EnvironmentID, "base", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.FinishBackup(ctx, b.ID, "succeeded", "", "/backups/x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(ctx, `UPDATE backups SET created_at = now() - make_interval(days => $2), finished_at = now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo); err != nil {
			t.Fatal(err)
		}
		return b
	}
	gone, start := base(40), base(33)
	base(20)
	base(1)
	expired := func(days int) []Backup {
		t.Helper()
		if _, err := store.db.Exec(ctx, `UPDATE service_instances SET config = jsonb_build_object('backup', jsonb_build_object('pitrDays', $3::int, 'retentionDays', 14)) WHERE service_id=$1 AND environment_id=$2`,
			f.service.ID, f.deployment.EnvironmentID, days); err != nil {
			t.Fatal(err)
		}
		list, err := store.ExpiredBackups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if got := expired(30); len(got) != 1 || got[0].ID != gone.ID {
		t.Fatalf("with 30 days: %d expired, want only the one before %v", len(got), start.ID)
	}
	// The one from 20 days ago stays: it is where a window of 7 days starts.
	if got := expired(7); len(got) != 2 {
		t.Fatalf("with 7 days: %d expired, want the two before the one it starts from", len(got))
	}
}
