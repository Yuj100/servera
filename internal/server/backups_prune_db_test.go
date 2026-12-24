package server

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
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

// A retention that was saved before it had a bound neither ends the pruning of the others nor takes away
// what is not old.
func TestExpiredBackupsSurviveAnyRetention(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	other, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "other", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	backup := func(sv uuid.UUID, daysAgo int) uuid.UUID {
		t.Helper()
		b, err := f.store.CreateBackup(ctx, sv, f.env.ID, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "/backups/x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET created_at = now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo)
		return b.ID
	}
	old, week := backup(f.service.ID, 20), backup(f.service.ID, 7)
	backup(f.service.ID, 0)
	others := backup(other.ID, 20)
	backup(other.ID, 0)
	for days, want := range map[string][]uuid.UUID{
		"99999999": {others}, "2147483648": {others}, "1e30": {others}, "3650": {others},
		"-1": {old, others}, "-99999999999": {old, others}, "0": {old, others}, "14": {old, others}, "5": {old, week, others},
	} {
		f.exec(t, `UPDATE service_instances SET config = jsonb_build_object('backup', jsonb_build_object('retentionDays', $2::numeric)) WHERE service_id=$1`, f.service.ID, days)
		expired, err := f.store.ExpiredBackups(ctx)
		if err != nil {
			t.Errorf("kept for %s days: %v", days, err)
			continue
		}
		got := map[uuid.UUID]bool{}
		for _, b := range expired {
			got[b.ID] = true
		}
		if len(got) != len(want) || slices.ContainsFunc(want, func(id uuid.UUID) bool { return !got[id] }) {
			t.Errorf("kept for %s days: %d expired, want %d", days, len(got), len(want))
		}
	}
}

// Settings from before their bounds are brought inside them, so that the service's others can be saved.
func TestSavedSettingsAreBounded(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	raw, err := os.ReadFile("../db/migrations/00086_config_bounds.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	for _, c := range []struct{ saved, want string }{
		{`{"backup": {"schedule": "0 3 * * *", "retentionDays": 99999999}, "deploy": {"drainSeconds": 9999999999, "healthcheckTimeout": 99999999}}`,
			`{"backup": {"schedule": "0 3 * * *", "retentionDays": 3650}, "deploy": {"drainSeconds": 3600, "healthcheckTimeout": 86400}}`},
		{`{"backup": {"retentionDays": -1}, "deploy": {"healthcheckTimeout": -5, "scale": {"pauseAfterSeconds": 99999999, "stopAfterSeconds": 99999999}}}`,
			`{"backup": {}, "deploy": {"scale": {"pauseAfterSeconds": 86400, "stopAfterSeconds": 604800}}}`},
		{`{"backup": {"retentionDays": 90}, "deploy": {"scale": {"pauseAfterSeconds": -1}}}`,
			`{"backup": {"retentionDays": 90}, "deploy": {"scale": {"pauseAfterSeconds": -1}}}`},
	} {
		f.exec(t, `UPDATE service_instances SET config=$2 WHERE service_id=$1`, f.service.ID, c.saved)
		f.exec(t, `UPDATE deployments SET config=$2, settings_config=NULL WHERE id=$1`, f.deployment.ID, c.saved)
		if err := f.store.atomically(ctx, func(ctx context.Context) error {
			_, err := f.store.db.Exec(ctx, up)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var same bool
		f.one(t, &same, `SELECT i.config=$3::jsonb AND d.config=$3::jsonb AND d.settings_config IS NULL FROM service_instances i, deployments d WHERE i.service_id=$1 AND d.id=$2`,
			f.service.ID, f.deployment.ID, c.want)
		if !same {
			t.Errorf("%s did not become %s", c.saved, c.want)
		}
	}
}
