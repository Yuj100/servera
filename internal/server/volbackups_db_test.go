package server

import (
	"testing"

	"github.com/google/uuid"
)

// Which volume of an app is backed up must not change by itself: a restore would put one volume's
// files into another. Writing a volume's size moves its row in the table, and with it the order rows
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
