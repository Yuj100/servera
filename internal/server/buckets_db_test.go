package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A bucket whose storage lost it, with its disk, says so. Deploying it creates it again under its
// name, with a new key. A restore into it that broke off says that, and why.
func TestLostBucket(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	lost := true
	garage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := `{"accessKeyId":"GKnew","secretAccessKey":"new-secret"}`
		switch r.URL.Path {
		case "/v2/GetBucketInfo":
			if answer = `{"id":"b2","objects":0,"bytes":0}`; lost {
				w.WriteHeader(http.StatusNotFound)
				answer = `{"code":"NoSuchBucket"}`
			}
		case "/v2/CreateBucket":
			lost, answer = false, `{"id":"b2"}`
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer garage.Close()
	f.s.cfg.StorageAdminToken = "test"
	f.s.garage = &garageClient{url: garage.URL, token: "test", http: garage.Client(), layoutOK: true}
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Uploads", Kind: "bucket", Template: bucketTemplate})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.CreateBucketInstance(ctx, BucketInstance{ServiceID: sv.ID, EnvironmentID: f.env.ID, BucketName: "uploads-a1", GarageBucketID: "b1", AccessKeyID: "GKold", Secret: "old"}); err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := f.store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	ask := func() (out bucketInfo) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/services/"+sv.ID.String()+"/bucket?environment="+f.env.ID.String(), nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out
	}
	if b := ask(); !b.Gone || b.Objects != nil {
		t.Fatalf("lost, and says %+v", b)
	}
	d := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &d); err != nil {
		t.Fatal(err)
	}
	f.s.deployer.deployBucket(ctx, d, sv)
	if b := ask(); b.Gone || b.Objects == nil || b.Bucket != "uploads-a1" || *b.AccessKeyID != "GKnew" {
		t.Fatalf("after deploying it again: %+v", b)
	}
	// A restore that a restart cuts short has ended, and can be started again.
	set := func(state, detail string) {
		if _, err := f.store.db.Exec(ctx, `UPDATE bucket_instances SET restore_state=$2, restore_detail=$3 WHERE service_id=$1`, sv.ID, state, detail); err != nil {
			t.Fatal(err)
		}
	}
	set("running", "Restoring from the off-site copy")
	f.s.recoverBucketRestores(ctx)
	if b := ask().Backup; b.RestoreState != "failed" || b.RestoreDetail != "The restore stopped when Servera restarted" || b.Reason != "" {
		t.Errorf("after a restart: %+v", b)
	}
	set("failed", "The restore stopped after 3 objects: read a.pdf: sftp open a.pdf: connection lost")
	if b := ask().Backup; b.Reason != "the other storage cannot be reached" {
		t.Errorf("a storage that went away: %+v", b)
	}
	// Until it is settled, the hourly backup would drop what is not back yet.
	if b, err := f.store.bucketsToMirror(ctx); err != nil || len(b) != 0 {
		t.Errorf("backed up half restored: %v %v", b, err)
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/services/"+sv.ID.String()+"/bucket/mirror?environment="+f.env.ID.String(), nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	if f.mux.ServeHTTP(w, r); w.Code != http.StatusConflict {
		t.Errorf("backed up by hand, unasked: %d %s", w.Code, w.Body)
	}
}
