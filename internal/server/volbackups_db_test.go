package server

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

// A service's volumes are listed in one order, wherever they are shown. Writing a volume's size moves its row in the table, and with it the order rows
// come in when none is asked for.
func TestServiceVolumesKeepTheirOrder(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "api", Kind: "app", VolumeMount: "/data", MoreVolumes: []string{"/cache", "/uploads"}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		vols, err := f.store.ServiceVolumes(ctx, sv.ID, f.env.ID)
		if err != nil || len(vols) != 3 {
			t.Fatalf("%+v %v", vols, err)
		}
		for i, mount := range []string{"/data", "/cache", "/uploads"} {
			if vols[i].MountPath != mount {
				t.Errorf("volume %d is %s, want %s", i+1, vols[i].MountPath, mount)
			}
		}
		many, err := f.store.EnvironmentsVolumes(ctx, []uuid.UUID{f.env.ID})
		if err != nil || len(many[[2]uuid.UUID{sv.ID, f.env.ID}]) != 3 || many[[2]uuid.UUID{sv.ID, f.env.ID}][0].ID != vols[0].ID {
			t.Errorf("the project's map has another first volume: %+v %v", many, err)
		}
		f.exec(t, `UPDATE volumes SET used_bytes=used_bytes+1 WHERE id=$1`, vols[0].ID)
	}
}

// Each volume of an app has its own backups: they are kept, listed and restored by volume.
func TestBackupsOfSeveralVolumes(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	volume := func(name, mount string) Volume {
		t.Helper()
		v, err := f.store.CreateVolume(ctx, f.project.ID, f.env.ID, sv.ID, name, mount)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE volumes SET node_id=$2 WHERE id=$1`, v.ID, f.deployment.NodeID)
		return v
	}
	uploads, cache := volume("uploads", "/uploads"), volume("cache", "/cache")
	backup := func(v Volume, daysAgo int) Backup {
		t.Helper()
		b, err := f.store.CreateVolumeBackup(ctx, v, sv.ID, f.env.ID, "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET created_at=now() - make_interval(days => $2) WHERE id=$1`, b.ID, daysAgo)
		return b
	}
	old := backup(uploads, 40)
	backup(cache, 41)
	backup(cache, 1)
	expired, err := f.store.ExpiredBackups(ctx)
	if err != nil || len(expired) != 1 || *expired[0].VolumeID != cache.ID {
		t.Errorf("expired: %+v (%v), want only the older one of the cache", expired, err)
	}

	of := func(b Backup) *uuid.UUID {
		t.Helper()
		list, err := f.store.ListBackups(ctx, sv.ID, f.env.ID)
		if err == nil {
			err = f.store.withVolumes(ctx, sv.ID, f.env.ID, list)
		}
		if err != nil {
			t.Fatal(err)
		}
		return list[slices.IndexFunc(list, func(x Backup) bool { return x.ID == b.ID })].VolumeID
	}
	if got := of(old); got == nil || *got != uploads.ID {
		t.Errorf("of %v", got)
	}
	// Gone, it is no backup of the volume that is left, but of one mounted where it was.
	f.exec(t, `UPDATE volumes SET deleted_at=now() WHERE id=$1`, uploads.ID)
	if got := of(old); got == nil || *got != uploads.ID {
		t.Errorf("once its volume is gone: of %v", got)
	}
	again := volume("uploads-2", "/uploads")
	if got := of(old); got == nil || *got != again.ID {
		t.Errorf("with another in its place: of %v, want %v", got, again.ID)
	}
	if vols, err := f.s.volumesToBackUp(ctx, sv.ID, f.env.ID, nil); err != nil || len(vols) != 2 {
		t.Errorf("to back up: %v (%v)", vols, err)
	}
	if vols, err := f.s.volumesToBackUp(ctx, sv.ID, f.env.ID, &again.ID); err != nil || len(vols) != 1 || vols[0].ID != again.ID {
		t.Errorf("only one: %v (%v)", vols, err)
	}
}
