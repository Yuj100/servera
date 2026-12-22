package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The list says of everything that holds data what is kept of it, and names nothing that holds none.
func TestBackupCoverage(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	service := func(name, kind, template string, standbyOf *uuid.UUID) Service {
		t.Helper()
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: kind, Template: template, StandbyOf: standbyOf})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	volume := func(sv Service, env uuid.UUID, name string, placed bool) Volume {
		t.Helper()
		v, err := f.store.CreateVolume(ctx, f.project.ID, env, sv.ID, name, "/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if placed {
			f.exec(t, `UPDATE volumes SET node_id=$2 WHERE id=$1`, v.ID, f.deployment.NodeID)
		}
		return v
	}
	var of *Volume // whose the next backup is
	backup := func(sv Service, env uuid.UUID, kind, status, detail, elsewhere string, hoursAgo int) time.Time {
		t.Helper()
		b, err := f.store.CreateBackup(ctx, sv.ID, env, kind, "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishBackup(ctx, b.ID, status, detail, "/backups/x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Duration(hoursAgo) * time.Hour).Truncate(time.Second)
		f.exec(t, `UPDATE backups SET created_at=$2, offsite_status=$3 WHERE id=$1`, b.ID, at, elsewhere)
		if of != nil {
			f.exec(t, `UPDATE backups SET volume_id=$2 WHERE id=$1`, b.ID, of.ID)
		}
		return at
	}

	// The database: a good one that is elsewhere, then one that failed, and a newer full copy, which is none.
	f.exec(t, `UPDATE service_instances SET config = config || '{"backup":{"schedule":"0 3 * * *"}}' WHERE service_id=$1`, f.service.ID)
	good := backup(f.service, f.env.ID, "logical", "succeeded", "", "uploaded", 30)
	backup(f.service, f.env.ID, "logical", "failed", "the disk is full", "none", 6)
	backup(f.service, f.env.ID, "base", "succeeded", "", "none", 1)
	standby := service("Standby", "database", "postgres", &f.service.ID)
	volume(standby, f.env.ID, "standby-data", true)

	// An app with two volumes, each with its own. It stands still.
	api := service("api", "app", "", nil)
	first, second := volume(api, f.env.ID, "api-volume", true), volume(api, f.env.ID, "api-volume-2", true)
	f.exec(t, `UPDATE volumes SET used_bytes=5 WHERE id=$1`, first.ID)
	f.exec(t, `UPDATE service_instances SET config = config || '{"backup":{"schedule":"17 3 * * *"}}' WHERE service_id=$1`, api.ID)
	of = &first
	apiAt := backup(api, f.env.ID, "volume", "succeeded", "", "none", 9)
	of = &second
	backup(api, f.env.ID, "volume", "failed", "a file could not be read", "none", 8)

	// Never deployed, deleted, and a preview's: none of them holds anything worth keeping.
	volume(service("new", "app", "", nil), f.env.ID, "new-volume", false)
	gone := volume(service("gone", "app", "", nil), f.env.ID, "gone-volume", true)
	f.exec(t, `UPDATE volumes SET deleted_at=now() WHERE id=$1`, gone.ID)
	preview, err := f.store.CreateEnvironment(ctx, f.project.ID, "pr-3", nil)
	if err != nil {
		t.Fatal(err)
	}
	volume(api, preview.ID, "api-volume", true)
	f.exec(t, `INSERT INTO previews (id, project_id, repo, number, head_ref, base_ref, state, environment_id) VALUES ($1,$2,'acme/shop',3,'x','main','active',$3)`, uuid.New(), f.project.ID, preview.ID)

	// A bucket, copied elsewhere until that failed.
	bucket := service("uploads", "bucket", "bucket", nil)
	copied := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	f.exec(t, `INSERT INTO bucket_instances (service_id, environment_id, bucket_name, garage_bucket_id, access_key_id, secret_enc, mirrored_at, mirror_error) VALUES ($1,$2,'uploads','b1','GK','x',$3,'no route to host')`, bucket.ID, f.env.ID, copied)

	rec := httptest.NewRecorder()
	f.s.getBackupCoverage(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/settings/backups/coverage", nil))
	var list []backedUp
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	at := func(b backedUp) backedUp {
		b.ProjectID, b.Project, b.EnvironmentID, b.Environment = f.project.ID, f.project.Name, f.env.ID, f.env.Name
		return b
	}
	want := []backedUp{
		at(backedUp{Kind: "database", ServiceID: f.service.ID, Name: f.service.Name, Schedule: "0 3 * * *", Running: true, LastAt: &good, Elsewhere: true, Error: "the disk is full"}),
		at(backedUp{Kind: "volume", ServiceID: api.ID, VolumeID: &first.ID, Name: "api-volume", Schedule: "17 3 * * *", LastAt: &apiAt}),
		at(backedUp{Kind: "volume", ServiceID: api.ID, VolumeID: &second.ID, Name: "api-volume-2", Schedule: "17 3 * * *", Error: "a file could not be read"}),
		at(backedUp{Kind: "bucket", ServiceID: bucket.ID, Name: "uploads", Running: true, LastAt: &copied, Elsewhere: true, Error: "no route to host"}),
	}
	key := func(b backedUp) string { return b.Kind + " " + b.Name }
	got := map[string]backedUp{}
	for _, b := range list {
		got[key(b)] = b
	}
	for _, w := range want {
		g, ok := got[key(w)]
		if !ok {
			t.Errorf("%s is missing", key(w))
			continue
		}
		delete(got, key(w))
		if g.LastAt == nil != (w.LastAt == nil) || g.LastAt != nil && !g.LastAt.Equal(*w.LastAt) {
			t.Errorf("%s: last %v, want %v", key(w), g.LastAt, w.LastAt)
		}
		g.LastAt, w.LastAt = nil, nil
		gj, _ := json.Marshal(g)
		wj, _ := json.Marshal(w)
		if string(gj) != string(wj) {
			t.Errorf("%s:\n got %s\nwant %s", key(w), gj, wj)
		}
	}
	for name := range got {
		t.Errorf("%s should not be listed", name)
	}
	if len(list) != len(want) {
		t.Errorf("%d lines, want %d", len(list), len(want))
	}
}
