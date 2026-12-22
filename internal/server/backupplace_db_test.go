package server

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/offsite"
)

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
		if err := f.store.SetBackupOffsite(ctx, b.ID, "", "k/"+b.ID.String(), status, ""); err != nil {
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
	if err := f.s.startPlace(ctx, at("three"), &second); err != nil {
		t.Fatal(err)
	}
	expect("a place nobody noted", map[uuid.UUID]string{old: "none"})
}

// A copy that is under way while the storage changes went to the old one: it does not count in the new
// one, and is made there.
func TestCopyUnderWayWhileStorageChanges(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	at := func(bucket string) offsite.Target {
		return offsite.Target{Type: "s3", S3: &offsite.S3Config{Endpoint: "s3.example.com", Bucket: bucket}}
	}
	set := func(to offsite.Target, before *offsite.Target) {
		t.Helper()
		if err := f.s.saveSealed(ctx, settingBackupTarget, to); err != nil {
			t.Fatal(err)
		}
		if err := f.s.startPlace(ctx, to, before); err != nil {
			t.Fatal(err)
		}
	}
	first, second := at("one"), at("two")
	set(first, nil)
	var made []uuid.UUID
	for range 3 {
		b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "x/"+b.ID.String(), "abc", 10); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET offsite_status='pending', node_id=$2 WHERE id=$1`, b.ID, f.deployment.NodeID)
		made = append(made, b.ID)
	}
	f.s.hub.agents = map[uuid.UUID]*agentConn{*f.deployment.NodeID: {}}
	own := []controlPlaneBackup{{Location: "control-plane/a.dump", Offsite: "none"}}
	if err := f.store.SetSetting(ctx, settingControlPlaneBackups, own); err != nil {
		t.Fatal(err)
	}
	f.s.copyOwnBackup(ctx, first.Place(), func(string, string) error {
		return f.s.startPlace(ctx, second, &first)
	})
	if err := f.store.GetSetting(ctx, settingControlPlaneBackups, &own); err != nil || own[0].Offsite != "none" {
		t.Errorf("Servera's own says %+v (%v)", own, err)
	}
	set(first, &second)

	went := map[string][]string{}
	round := func(change bool) {
		f.s.retryOffsite(ctx, func(_ uuid.UUID, location, _ string, to offsite.Target) error {
			went[location] = append(went[location], to.S3.Bucket)
			if change {
				change = false
				set(second, &first) // while the first of them is on its way
			}
			return nil
		})
	}
	round(true)
	status := func(id uuid.UUID) string {
		b, err := f.store.GetBackup(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return b.OffsiteStatus
	}
	if got := []string{status(made[0]), status(made[1]), status(made[2])}; !slices.Equal(got, []string{"pending", "uploaded", "uploaded"}) {
		t.Errorf("after the change: %v", got)
	}
	round(false)
	for i, want := range [][]string{{"one", "two"}, {"two"}, {"two"}} {
		if got := went["x/"+made[i].String()]; !slices.Equal(got, want) || status(made[i]) != "uploaded" {
			t.Errorf("backup %d went to %v, want %v", i, got, want)
		}
	}
}

// What was left in a storage counts again once that storage is set again, and what went meanwhile is
// deleted there.
func TestLeftCopies(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	at := func(bucket string) offsite.Target {
		return offsite.Target{Type: "s3", S3: &offsite.S3Config{Endpoint: "s3.example.com", Bucket: bucket}}
	}
	first, second := at("one"), at("two")
	if err := f.s.startPlace(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	backup := func(daysAgo int) Backup {
		t.Helper()
		b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "manual")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "", "abc", 10); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetBackupOffsite(ctx, b.ID, first.Place(), "k/"+b.ID.String(), "uploaded", ""); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET created_at=now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo)
		b, err = f.store.GetBackup(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	stays, goes, goesNow := backup(30), backup(30), backup(1)
	log := func(name string) string {
		t.Helper()
		key := binlogArchive(f.service.ID, f.env.ID) + "/" + name + ".age"
		f.exec(t, `INSERT INTO binlog_files (service_id, environment_id, name, location, size_bytes, sha256, offsite_key, offsite_status) VALUES ($1,$2,$3,'x',1,'',$4,'uploaded')`, f.service.ID, f.env.ID, name, key)
		return key
	}
	log("binlog.000001")
	logGoes := log("binlog.000002")
	own := []controlPlaneBackup{{Location: "control-plane/stays", Offsite: "uploaded", OffsiteKey: "control-plane/stays.age"}, {Location: "control-plane/goes", Offsite: "uploaded", OffsiteKey: "control-plane/goes.age"}}
	if err := f.store.SetSetting(ctx, settingControlPlaneBackups, own); err != nil {
		t.Fatal(err)
	}
	// Deleted while no storage is set: nothing can delete its copy now.
	if err := f.s.removeBackup(ctx, goesNow); err != nil {
		t.Fatal(err)
	}
	if err := f.s.startPlace(ctx, second, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.store.DeleteBackupRow(ctx, goes.ID); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DELETE FROM binlog_files WHERE name='binlog.000002'`)
	if err := f.store.SetSetting(ctx, settingControlPlaneBackups, own[:1]); err != nil {
		t.Fatal(err)
	}
	// It was on its way to the first when the storage changed.
	late := backup(1)
	if b, _ := f.store.GetBackup(ctx, late.ID); b.OffsiteStatus != "pending" {
		t.Errorf("on its way to the first, in the second storage it is %s", b.OffsiteStatus)
	}
	if b, _ := f.store.GetBackup(ctx, stays.ID); b.OffsiteStatus != "none" {
		t.Errorf("in the second storage it is %s", b.OffsiteStatus)
	}
	if err := f.s.startPlace(ctx, first, &second); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.store.GetBackup(ctx, stays.ID); b.OffsiteStatus != "uploaded" || b.OffsiteKey != stays.OffsiteKey || b.OffsiteAt == nil {
		t.Errorf("back at the first: %+v", b)
	}
	if b, _ := f.store.GetBackup(ctx, late.ID); b.OffsiteStatus != "uploaded" {
		t.Errorf("what reached the first late is %s there", b.OffsiteStatus)
	}
	own = nil
	if err := f.store.GetSetting(ctx, settingControlPlaneBackups, &own); err != nil || len(own) != 1 || own[0].Offsite != "uploaded" || own[0].OffsiteKey != "control-plane/stays.age" {
		t.Errorf("Servera's own: %+v (%v)", own, err)
	}
	left, err := f.s.leftCopies(ctx, first.Place())
	want := []string{goes.OffsiteKey, goesNow.OffsiteKey, logGoes, "control-plane/goes.age"}
	slices.Sort(want)
	if err != nil || !slices.Equal(left, want) {
		t.Errorf("to delete there: %v, want %v (%v)", left, want, err)
	}
}
