package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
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
	set("running", "Restoring from its backup")
	f.s.recoverBucketRestores(ctx)
	if b := ask().Backup; b.RestoreState != "failed" || b.RestoreDetail != "The restore stopped when Servera restarted" || b.Reason != "" {
		t.Errorf("after a restart: %+v", b)
	}
	set("failed", "The restore stopped after 3 objects: read a.pdf: sftp open a.pdf: connection lost")
	if b := ask().Backup; b.Reason != "the other storage cannot be reached" {
		t.Errorf("a storage that went away: %+v", b)
	}
}

// How a bucket is follows from the storage: down once that lost it, and nobody can say while it does not
// answer. Both are on the one list, and leave it by themselves.
func TestBucketFollowsItsStorage(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	f.s.platform = newPlatformMonitor()
	has, answers, refuses := `[{"id":"b1"},{"id":"b2"}]`, true, false
	garage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch {
		case refuses:
			w.WriteHeader(http.StatusForbidden)
		case !answers:
			w.WriteHeader(http.StatusBadGateway)
		}
		_, _ = io.WriteString(w, has)
	}))
	defer garage.Close()
	f.s.cfg.StorageAdminToken = "test"
	f.s.garage = &garageClient{url: garage.URL, token: "test", http: garage.Client(), layoutOK: true}
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Uploads", Kind: "bucket", Template: bucketTemplate})
	if err != nil {
		t.Fatal(err)
	}
	check := func(when, is, row, place string) {
		t.Helper()
		states, err := f.s.instanceStates(ctx, &f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(states, func(n instanceState) bool { return n.ServiceID == sv.ID })
		if i < 0 || states[i].State.Is != is {
			t.Errorf("%s: %+v, want %s", when, states, is)
		}
		snap, err := f.s.lookForNeeds(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range snap.rows {
			if n.Action.ServiceID != nil && *n.Action.ServiceID == sv.ID {
				got = append(got, n.Title+". "+n.Detail+" "+n.Action.Place)
			}
		}
		if want := strings.TrimSpace(row + " " + place); strings.Join(got, "; ") != want {
			t.Errorf("%s: %q on the list, want %q", when, got, want)
		}
	}
	check("before it is made", isNone, "", "")
	away := httptest.NewServer(http.NotFoundHandler())
	away.Close()
	there := f.s.garage
	f.s.garage = &garageClient{url: away.URL, token: "test", http: away.Client(), layoutOK: true}
	first := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &first); err != nil {
		t.Fatal(err)
	}
	f.s.deployer.deployBucket(ctx, first, sv)
	check("made while the storage is away", isDown, "Uploads is down. The storage here cannot be reached.", "service")
	f.s.garage = there
	f.exec(t, `DELETE FROM deployments WHERE id=$1`, first.ID)
	if err := f.store.CreateBucketInstance(ctx, BucketInstance{ServiceID: sv.ID, EnvironmentID: f.env.ID, BucketName: "uploads-a1", GarageBucketID: "b1", AccessKeyID: "GK", Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	check("made, before the storage is asked", isOnline, "", "")
	f.s.checkBuckets(ctx)
	check("in the storage", isOnline, "", "")

	answers = false
	f.s.checkBuckets(ctx)
	check("for a moment without an answer", isOnline, "", "")
	f.s.platform.storageAway = time.Now().Add(-lostAfter)
	f.s.checkBuckets(ctx)
	check("without an answer", isUnknown, "Uploads cannot be reached. The storage it is in does not answer.", "service")

	refuses = true
	f.s.checkBuckets(ctx)
	check("refused, which is an answer", isOnline, "", "")
	refuses = false

	answers, has = true, `[{"id":"b2"}]`
	f.s.checkBuckets(ctx)
	check("lost", isDown, "Uploads is down. The storage no longer has this bucket.", "service")
	has = `[{"id":"b1"}]`
	f.s.checkBuckets(ctx)
	check("there again", isOnline, "", "")
}

// memoryStore is an off-site storage in memory.
type memoryStore map[string][]byte

func (m memoryStore) Put(_ context.Context, key string, r io.Reader) (err error) {
	m[key], err = io.ReadAll(r)
	return err
}
func (m memoryStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m[key])), nil
}
func (m memoryStore) Delete(_ context.Context, key string) error { delete(m, key); return nil }
func (m memoryStore) List(context.Context, string) ([]string, error) {
	return slices.Collect(maps.Keys(m)), nil
}
func (m memoryStore) Close() error { return nil }

// What a restore did not bring back stays in the backup, until someone says that it need not.
func TestBackupOfHalfRestoredBucket(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	// The bucket has one of the three objects of its backup.
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/uploads-a1/" {
			_, _ = io.WriteString(w, `<ListBucketResult><Contents><Key>a.pdf</Key><ETag>"1"</ETag><Size>1</Size></Contents></ListBucketResult>`)
			return
		}
		_, _ = io.WriteString(w, `{"accessKeyId":"GKtemporary","secretAccessKey":"secret"}`)
	}))
	defer storage.Close()
	f.s.cfg.StorageAdminToken, f.s.cfg.StorageS3Addr = "test", strings.TrimPrefix(storage.URL, "http://")
	f.s.garage = &garageClient{url: storage.URL, token: "test", http: storage.Client(), layoutOK: true}
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Uploads", Kind: "bucket", Template: bucketTemplate})
	if err != nil {
		t.Fatal(err)
	}
	b := BucketInstance{ServiceID: sv.ID, EnvironmentID: f.env.ID, BucketName: "uploads-a1", GarageBucketID: "b1", AccessKeyID: "GK", Secret: "secret"}
	if err := f.store.CreateBucketInstance(ctx, b); err != nil {
		t.Fatal(err)
	}
	identity, recipient, err := f.s.backupIdentity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, prefix := memoryStore{}, bucketMirrorPrefix(sv.ID, f.env.ID)
	if err := saveManifest(ctx, elsewhere, recipient, prefix, &bucketManifest{Objects: map[string]mirroredObject{"a.pdf": {ETag: "1"}, "b.pdf": {ETag: "2"}, "c.pdf": {ETag: "3"}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		restore string
		asIs    bool
		err     error
		kept    int
	}{
		{"failed", false, errHalfRestored, 3},
		{"running", true, errHalfRestored, 3},
		{"failed", true, nil, 1},
	} {
		if _, err := f.store.db.Exec(ctx, `UPDATE bucket_instances SET restore_state=$2 WHERE service_id=$1`, sv.ID, c.restore); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.mirrorBucket(ctx, elsewhere, identity, recipient, b, c.asIs); !errors.Is(err, c.err) {
			t.Fatalf("%+v: %v", c, err)
		}
		m, err := loadManifest(ctx, elsewhere, identity, prefix)
		if err != nil {
			t.Fatal(err)
		}
		kept := 0
		for _, o := range m.Objects {
			if o.DeletedAt == nil {
				kept++
			}
		}
		if kept != c.kept {
			t.Errorf("%+v: the backup has %d objects", c, kept)
		}
	}
}
