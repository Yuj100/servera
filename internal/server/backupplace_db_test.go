package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/offsite"
)

func TestPlaceOf(t *testing.T) {
	box := offsite.Target{Type: "sftp", Prefix: "servera", SFTP: &offsite.SFTPConfig{Host: "U1.your-storagebox.de", Port: 23, User: "u1", Password: "a"}}
	again := offsite.Target{Type: "sftp", Prefix: "/servera/", SFTP: &offsite.SFTPConfig{Host: "u1.your-storagebox.de", Port: 22, User: "u1", PrivateKey: "b"}}
	if placeOf(box) != placeOf(again) {
		t.Errorf("another way in is another place: %s and %s", placeOf(box), placeOf(again))
	}
	s3 := offsite.Target{Type: "s3", S3: &offsite.S3Config{Endpoint: "s3.eu-central-1.amazonaws.com", Bucket: "one", AccessKey: "k"}}
	folder, bucket := s3, s3
	folder.Prefix = "servera"
	bucket.S3 = &offsite.S3Config{Endpoint: "s3.eu-central-1.amazonaws.com", Bucket: "two", AccessKey: "k"}
	seen := map[string]bool{}
	for _, x := range []offsite.Target{box, s3, folder, bucket} {
		if seen[placeOf(x)] {
			t.Errorf("%s names two places", placeOf(x))
		}
		seen[placeOf(x)] = true
	}
}

// After a change to another storage, nothing says that it holds what only the old one does.
func TestCopiesStayWhereTheyWereMade(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	at := func(bucket string) offsite.Target {
		return offsite.Target{Type: "s3", S3: &offsite.S3Config{Endpoint: "s3.example.com", Bucket: bucket}}
	}
	backup := func(daysAgo int, status string) uuid.UUID {
		t.Helper()
		b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "/backups/x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetBackupOffsite(ctx, b.ID, "k/"+b.ID.String(), status, ""); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET created_at=now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo)
		return b.ID
	}
	old, recent, failed := backup(20, "uploaded"), backup(2, "uploaded"), backup(1, "failed")
	own := []controlPlaneBackup{{CreatedAt: time.Now(), Offsite: "failed", Error: "no route to host", SizeBytes: 5}, {CreatedAt: time.Now().Add(-24 * time.Hour), Offsite: "uploaded", OffsiteKey: "k", SizeBytes: 5}}
	if err := f.store.SetSetting(ctx, settingControlPlaneBackups, own); err != nil {
		t.Fatal(err)
	}
	expect := func(when string, want map[uuid.UUID]string) {
		t.Helper()
		for id, w := range want {
			if b, err := f.store.GetBackup(ctx, id); err != nil || b.OffsiteStatus != w {
				t.Errorf("%s: %s, want %s (%v)", when, b.OffsiteStatus, w, err)
			}
		}
	}

	first, second := at("one"), at("two")
	if err := f.s.startPlace(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.s.startPlace(ctx, first, &first); err != nil {
		t.Fatal(err)
	}
	expect("the same place", map[uuid.UUID]string{old: "uploaded", recent: "uploaded", failed: "failed"})
	// Removed, and the same one set again.
	if err := f.s.startPlace(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	expect("the same place again", map[uuid.UUID]string{old: "uploaded", recent: "uploaded", failed: "failed"})
	if err := f.s.startPlace(ctx, second, &first); err != nil {
		t.Fatal(err)
	}
	expect("another place", map[uuid.UUID]string{old: "none", recent: "pending", failed: "pending"})
	if b, _ := f.store.GetBackup(ctx, recent); b.OffsiteAt != nil || b.OffsiteKey != "" {
		t.Errorf("it still says when it was copied: %+v", b)
	}
	own = nil
	if err := f.store.GetSetting(ctx, settingControlPlaneBackups, &own); err != nil {
		t.Fatal(err)
	}
	for _, b := range own {
		if b.Offsite != "none" || b.OffsiteKey != "" || b.Error != "" {
			t.Errorf("Servera's own: %+v", b)
		}
	}
	// A target saved by a version that did not remember its place.
	f.exec(t, `DELETE FROM settings WHERE key=$1`, settingBackupPlace)
	f.exec(t, `UPDATE backups SET offsite_status='uploaded' WHERE id=$1`, old)
	if err := f.s.startPlace(ctx, first, &second); err != nil {
		t.Fatal(err)
	}
	expect("a place nobody noted", map[uuid.UUID]string{old: "none"})
}
