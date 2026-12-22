package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// keptFixture is a project with a database that runs, has a volume with data on a server, a domain
// and a public port, behind the API.
type keptFixture struct {
	deletionFixture
	store  *Store
	s      *Server
	mux    http.Handler
	env    Environment
	volume Volume
	port   TCPProxy
}

const keptHost = "db.example.com"

func newKeptFixture(t *testing.T) *keptFixture {
	t.Helper()
	store := newTestStore(t)
	ctx := t.Context()
	f := &keptFixture{deletionFixture: newDeletionFixture(t, store, StatusActive), store: store}
	envs, err := store.ListEnvironments(ctx, f.project.ID)
	if err != nil || len(envs) == 0 {
		t.Fatalf("environments: %v", err)
	}
	f.env = envs[0]
	if f.volume, err = store.CreateVolume(ctx, f.project.ID, f.env.ID, f.service.ID, "data", "/data"); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE volumes SET node_id=$2, used_bytes=1234 WHERE id=$1`, f.volume.ID, f.deployment.NodeID)
	f.exec(t, `UPDATE deployments SET image='servera/' || service_id || ':' || id, live_at=now() - interval '3 days', created_at=now() - interval '3 days' WHERE id=$1`, f.deployment.ID)
	if _, err := store.CreateDomain(ctx, f.service.ID, f.env.ID, keptHost, "custom", nil); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE domains SET protected=true WHERE hostname=$1`, keptHost)
	if f.port, err = store.CreateTCPProxy(ctx, f.service.ID, f.env.ID, 5432, 31000, 31999); err != nil {
		t.Fatal(err)
	}
	f.s = &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v-test", PanelDomain: "servera.test", KeepDeleted: 7 * 24 * time.Hour, VolumeGCGrace: 24 * time.Hour}}
	f.s.hub, f.s.deployer = newHub(f.s), newDeployer(f.s)
	f.mux = f.s.routes()
	return f
}

func (f *keptFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.store.db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *keptFixture) one(t *testing.T, into any, sql string, args ...any) {
	t.Helper()
	if err := f.store.db.QueryRow(t.Context(), sql, args...).Scan(into); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *keptFixture) drop(kind deletedKind, id uuid.UUID, name string) *deletion {
	return &deletion{Kind: kind, Subject: id, Name: name, ProjectID: f.project.ID, By: &f.owner.ID, ActorKind: "session", Keep: 7 * 24 * time.Hour}
}

// due are the volumes the collector would remove now.
func (f *keptFixture) due(t *testing.T) int {
	t.Helper()
	var n int
	f.one(t, &n, `SELECT count(*) FROM (`+volumeGCSQL+`) x`, f.s.cfg.VolumeGCGrace.Seconds())
	return n
}

func (f *keptFixture) keepsImage(t *testing.T) bool {
	t.Helper()
	var kept bool
	f.one(t, &kept, `SELECT EXISTS (SELECT 1 FROM (`+imageGCKeepSQL+`) k WHERE k.image=$3)`, (24 * time.Hour).Seconds(), inUseStatuses(), "servera/"+f.service.ID.String()+":"+f.deployment.ID.String())
	return kept
}

// asRunning checks that everything is back as it was, and that the same image starts again.
func (f *keptFixture) asRunning(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	if _, err := f.store.GetProject(ctx, f.project.ID); err != nil {
		t.Errorf("project: %v", err)
	}
	if sv, err := f.store.GetService(ctx, f.service.ID); err != nil || sv.Slug != f.service.Slug {
		t.Errorf("service: %+v %v", sv, err)
	}
	if vols, err := f.store.ServiceVolumes(ctx, f.service.ID, f.env.ID); err != nil || len(vols) != 1 || vols[0].ID != f.volume.ID {
		t.Errorf("volumes: %+v %v", vols, err)
	}
	var protected bool
	f.one(t, &protected, `SELECT protected FROM domains WHERE hostname=$1 AND service_id=$2`, keptHost, f.service.ID)
	if !protected {
		t.Error("the domain lost its settings")
	}
	var port int
	f.one(t, &port, `SELECT public_port FROM tcp_proxies WHERE service_id=$1`, f.service.ID)
	if port != f.port.PublicPort {
		t.Errorf("public port %d, was %d", port, f.port.PublicPort)
	}
	var reuse string
	f.one(t, &reuse, `SELECT source->>'reuseOf' FROM deployments WHERE service_id=$1 AND trigger='undelete' AND status='queued'`, f.service.ID)
	if reuse != f.deployment.ID.String() {
		t.Errorf("the new deployment reuses %q, want the image of %s", reuse, f.deployment.ID)
	}
}

func TestDeletedComesBack(t *testing.T) {
	t.Parallel()
	for _, kind := range []deletedKind{deletedProject, deletedService, deletedEnvironment} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newKeptFixture(t)
			ctx := t.Context()
			subject := map[deletedKind]uuid.UUID{deletedProject: f.project.ID, deletedService: f.service.ID, deletedEnvironment: f.env.ID}[kind]
			var err error
			switch kind {
			case deletedProject:
				err = f.store.SoftDeleteProject(ctx, subject, f.drop(kind, subject, f.project.Name))
			case deletedService:
				err = f.store.SoftDeleteService(ctx, subject, f.drop(kind, subject, f.service.Name))
			case deletedEnvironment:
				err = f.store.RemoveEnvironment(ctx, subject, f.drop(kind, subject, f.env.Name))
			}
			if err != nil {
				t.Fatal(err)
			}
			list, err := f.store.Deleted(ctx, f.owner.ID)
			if err != nil || len(list) != 1 || list[0].ID != subject || list[0].Kind != kind || list[0].Services != 1 || list[0].Bytes != 1234 || list[0].DeletedBy != "Owner" {
				t.Fatalf("deleted: %+v %v", list, err)
			}
			if mark := list[0].Mark; (mark != nil) != (kind == deletedService) || mark != nil && mark.Kind != f.service.Kind {
				t.Errorf("a deleted %s has the mark %+v", kind, mark)
			}
			// Days later its data and its image are still there, and its names are free.
			f.exec(t, `UPDATE volumes SET deleted_at=now() - interval '6 days'`)
			f.exec(t, `UPDATE deployments SET finished_at=now() - interval '6 days'`)
			if n := f.due(t); n != 0 {
				t.Errorf("%d volumes would be removed while they can be put back", n)
			}
			if !f.keepsImage(t) {
				t.Error("its image would be removed while it can be put back")
			}
			var names int
			f.one(t, &names, `SELECT (SELECT count(*) FROM domains) + (SELECT count(*) FROM tcp_proxies)`)
			if names != 0 {
				t.Errorf("%d names still taken", names)
			}

			back, err := f.store.Restore(ctx, subject)
			if err != nil {
				t.Fatal(err)
			}
			if len(back.Notes) != 0 || !slices.Equal(back.Live, []uuid.UUID{f.deployment.ID}) {
				t.Errorf("restored: %+v", back)
			}
			if n := f.s.startAgain(ctx, back.id, back.Live, &f.owner.ID); n != 1 {
				t.Errorf("started %d", n)
			}
			f.asRunning(t)
			if list, _ := f.store.Deleted(ctx, f.owner.ID); len(list) != 0 {
				t.Errorf("still listed: %+v", list)
			}
			if _, err := f.store.Restore(ctx, subject); err != ErrNotFound {
				t.Errorf("restored twice: %v", err)
			}
			if n := f.due(t); n != 0 {
				t.Errorf("%d volumes of a restored thing would be removed", n)
			}
		})
	}
}

// Someone presses Put Back and closes the tab: it starts all the same, and the Activity Log knows.
func TestDeletedComesBackWithoutItsBrowser(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ask := f.signedIn(t)
	if err := f.store.SoftDeleteService(t.Context(), f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	// Starting again takes long enough here for the browser to be gone in the middle of it.
	f.exec(t, `CREATE FUNCTION slowly() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.5); RETURN NEW; END $$`)
	f.exec(t, `CREATE TRIGGER slowly BEFORE INSERT ON deployments FOR EACH ROW EXECUTE FUNCTION slowly()`)
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	go func() {
		for back := false; !back && t.Context().Err() == nil; time.Sleep(5 * time.Millisecond) {
			_ = f.store.db.QueryRow(context.Background(), `SELECT restored_at IS NOT NULL FROM deletions WHERE subject_id=$1`, f.service.ID).Scan(&back)
		}
		leave()
	}()
	ask(ctx, http.MethodPost, "/deleted/"+f.service.ID.String()+"/restore", "")
	if ctx.Err() == nil {
		t.Fatal("the browser was still there")
	}
	var started, told int
	f.one(t, &started, `SELECT count(*) FROM deployments WHERE service_id=$1 AND trigger='undelete'`, f.service.ID)
	f.one(t, &told, `SELECT count(*) FROM audit_log WHERE action='service.restore'`)
	if started != 1 || told != 1 {
		t.Errorf("started %d, in the Activity Log %d, want 1 and 1", started, told)
	}
}

// Its name, domain and port may have gone to another service meanwhile; its data still comes back.
func TestDeletedComesBackBesideAnother(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	other, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: f.service.Name, Kind: "database", Template: "postgres"})
	if err != nil || other.Slug != f.service.Slug {
		t.Fatalf("another service by its name: %+v %v", other, err)
	}
	if _, err := f.store.CreateDomain(ctx, other.ID, f.env.ID, keptHost, "custom", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.CreateTCPProxy(ctx, other.ID, f.env.ID, 5432, f.port.PublicPort, f.port.PublicPort); err != nil {
		t.Fatal(err)
	}
	back, err := f.store.Restore(ctx, f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Notes) != 3 || !strings.Contains(back.Notes[0], "came back as Test Database 2") || !strings.Contains(back.Notes[1], keptHost) {
		t.Errorf("notes: %q", back.Notes)
	}
	sv, err := f.store.GetService(ctx, f.service.ID)
	if err != nil || sv.Name != "Test Database 2" || sv.Slug != "test-database-2" {
		t.Errorf("service: %+v %v", sv, err)
	}
	if vols, err := f.store.ServiceVolumes(ctx, f.service.ID, f.env.ID); err != nil || len(vols) != 1 {
		t.Errorf("volumes: %+v %v", vols, err)
	}
	var holder uuid.UUID
	f.one(t, &holder, `SELECT service_id FROM domains WHERE hostname=$1`, keptHost)
	if holder != other.ID {
		t.Error("the domain was taken from the service that has it now")
	}
}

// A database whose server is gone has no data: starting it would give an empty one under its name.
func TestDeletedWithoutItsServerDoesNotStart(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	if err := f.store.SoftDeleteService(t.Context(), f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE volumes SET node_id=NULL`)
	back, err := f.store.Restore(t.Context(), f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Live) != 0 || len(back.Notes) != 1 || !strings.Contains(back.Notes[0], "Restore a backup") {
		t.Errorf("restored: %+v", back)
	}
}

// What only a server holds is named before it is removed, and its backups no longer count as good ones.
func TestRemovedServerNamesWhatGoesWithIt(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	node := *f.deployment.NodeID
	made := map[string]uuid.UUID{}
	for _, copied := range []string{"none", "failed", "uploaded"} {
		b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		made[copied] = b.ID
		f.exec(t, `UPDATE backups SET status='succeeded', location='x', node_id=$2, offsite_status=$3 WHERE id=$1`, b.ID, node, copied)
	}
	if deleted, backups, err := f.store.onlyOnNode(ctx, node); err != nil || len(deleted) != 0 || backups != 2 {
		t.Errorf("before: %v, %d backups, %v", deleted, backups, err)
	}
	if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	if deleted, backups, err := f.store.onlyOnNode(ctx, node); err != nil || !slices.Equal(deleted, []string{f.service.Name}) || backups != 2 {
		t.Errorf("deleted, not gone: %v, %d backups, %v", deleted, backups, err)
	}
	if err := f.store.DeleteNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	for copied, id := range made {
		b, err := f.store.GetBackup(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if gone := copied != "uploaded"; (b.Status == "failed") != gone || strings.Contains(b.StatusDetail, "was removed") != gone {
			t.Errorf("copied %s: %s, %q", copied, b.Status, b.StatusDetail)
		}
	}
}

// What is gone for good is not lost a second time.
func TestRemovedServerForgetsWhatIsGone(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "schedule")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE backups SET status='succeeded', node_id=$2 WHERE id=$1`, b.ID, f.deployment.NodeID)
	if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deletions SET gone_at=now()`)
	if deleted, backups, err := f.store.onlyOnNode(ctx, *f.deployment.NodeID); err != nil || len(deleted) != 0 || backups != 0 {
		t.Errorf("%v, %d backups, %v", deleted, backups, err)
	}
}

// A volume that no deployment has mounted yet never had a server: it comes back with its service.
func TestDeletedBeforeItsFirstMount(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.exec(t, `UPDATE volumes SET node_id=NULL, used_bytes=0`)
	if err := f.store.SoftDeleteService(t.Context(), f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	back, err := f.store.Restore(t.Context(), f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	vols, err := f.store.ServiceVolumes(t.Context(), f.service.ID, f.env.ID)
	if err != nil || len(vols) != 1 || len(back.Live) != 1 || len(back.Notes) != 0 {
		t.Errorf("volumes %+v, restored %+v, %v", vols, back, err)
	}
}

// A service deleted after its environment, or before it, comes back whole whichever is put back
// first, and nothing of it comes back while either is still deleted.
func TestDeletedTwice(t *testing.T) {
	t.Parallel()
	for _, envFirst := range []bool{true, false} {
		f := newKeptFixture(t)
		ctx := t.Context()
		del := map[bool]func() error{
			true: func() error {
				return f.store.RemoveEnvironment(ctx, f.env.ID, f.drop(deletedEnvironment, f.env.ID, f.env.Name))
			},
			false: func() error {
				return f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name))
			},
		}
		for _, first := range []bool{envFirst, !envFirst} {
			if err := del[first](); err != nil {
				t.Fatal(err)
			}
		}
		// The one deleted first holds the rows; it is put back first, so they pass to the other.
		subjects := []uuid.UUID{f.env.ID, f.service.ID}
		if !envFirst {
			slices.Reverse(subjects)
		}
		back, err := f.store.Restore(ctx, subjects[0])
		if err != nil {
			t.Fatal(err)
		}
		if n := f.s.startAgain(ctx, back.id, back.Live, &f.owner.ID); n != 0 {
			t.Errorf("env first %v: %d deployments started while half of it is deleted", envFirst, n)
		}
		var open int
		f.one(t, &open, `SELECT (SELECT count(*) FROM volumes WHERE deleted_at IS NULL) + (SELECT count(*) FROM domains)`)
		if open != 0 {
			t.Errorf("env first %v: %d rows came back early", envFirst, open)
		}
		if _, err := f.store.Restore(ctx, subjects[1]); err != nil {
			t.Fatal(err)
		}
		f.one(t, &open, `SELECT (SELECT count(*) FROM volumes WHERE deleted_at IS NULL) + (SELECT count(*) FROM domains) + (SELECT count(*) FROM tcp_proxies)`)
		if open != 3 {
			t.Errorf("env first %v: %d of 3 rows came back", envFirst, open)
		}
	}
}

func TestDeletedVolumeComesBack(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	if err := f.store.SoftDeleteVolume(ctx, f.volume.ID, f.service.ID, f.env.ID, f.drop(deletedVolume, f.volume.ID, "data")); err != nil {
		t.Fatal(err)
	}
	other, err := f.store.CreateVolume(ctx, f.project.ID, f.env.ID, f.service.ID, "data", "/data")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Restore(ctx, f.volume.ID); err == nil || !strings.Contains(err.Error(), "another volume at /data") {
		t.Errorf("restored over another volume: %v", err)
	}
	f.exec(t, `DELETE FROM volumes WHERE id=$1`, other.ID)
	if _, err := f.store.Restore(ctx, f.volume.ID); err != nil {
		t.Fatal(err)
	}
	var domains int
	f.one(t, &domains, `SELECT count(*) FROM domains`)
	if vols, err := f.store.ServiceVolumes(ctx, f.service.ID, f.env.ID); err != nil || len(vols) != 1 || domains != 1 {
		t.Errorf("volumes %+v, %d domains, %v", vols, domains, err)
	}
}

// Over the API: the role that deletes puts back, and only a person at the dashboard ends it early.
func TestDeletedAPI(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	f.exec(t, `UPDATE deployments SET status='removed'`) // stopped, as before deleting its data without a backup
	token := func(role string) string {
		full, hash := newToken(tokenPrefix)
		if _, err := f.store.CreateAPIToken(ctx, f.owner.ID, role, hash, full[:8]); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE api_tokens SET role=$2 WHERE token_hash=$1`, hash, role)
		return full
	}
	member, admin := token("member"), token("admin")
	sess := "session-" + uuid.NewString()
	if err := f.store.CreateSession(ctx, hashToken(sess), f.owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	call := func(tok, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tok == "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
			req.Header.Set("Origin", "http://"+req.Host)
		} else {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec
	}
	remove := func() {
		t.Helper()
		if rec := call(admin, http.MethodDelete, "/services/"+f.service.ID.String(), `{"confirmName":"Test Database"}`); rec.Code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
		}
	}
	remove()
	var list deletedList
	if rec := call(member, http.MethodGet, "/deleted?project="+f.project.ID.String(), ""); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || list.KeepHours != 168 || len(list.Items) != 1 || !list.Items[0].ByToken {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	at := "/deleted/" + f.service.ID.String()
	if rec := call(member, http.MethodPost, at+"/restore", ""); rec.Code != http.StatusForbidden {
		t.Errorf("a member put it back: %d", rec.Code)
	}
	for _, tok := range []string{member, admin} {
		if rec := call(tok, http.MethodDelete, at, ""); rec.Code != http.StatusForbidden {
			t.Errorf("a token removed it for good: %d", rec.Code)
		}
	}
	rec := call(admin, http.MethodPost, at+"/restore", "")
	var out restoreDeletedResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.ServiceID == nil || *out.ServiceID != f.service.ID || out.Starting != 0 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	remove()
	if n := f.due(t); n != 0 {
		t.Errorf("%d volumes due while kept", n)
	}
	if rec := call("", http.MethodDelete, at, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove for good from the dashboard: %d %s", rec.Code, rec.Body.String())
	}
	if n := f.due(t); n != 1 {
		t.Errorf("%d volumes due after removing for good, want 1", n)
	}
	if rec := call(admin, http.MethodPost, at+"/restore", ""); rec.Code != http.StatusNotFound {
		t.Errorf("restored what is gone: %d", rec.Code)
	}
	// Removed for good, a project takes along what was deleted in it before.
	other, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Older", Kind: "database", Template: "postgres", VolumeMount: "/data"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE volumes SET node_id=$2 WHERE service_id=$1`, other.ID, f.deployment.NodeID)
	if rec := call("", http.MethodDelete, "/services/"+other.ID.String(), `{"confirmName":"Older"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the other: %d %s", rec.Code, rec.Body.String())
	}
	before := f.due(t)
	// Who deleted a project is its workspace's to know afterwards.
	if rec := call("", http.MethodDelete, "/projects/"+f.project.ID.String(), `{"confirmName":"Test Project"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d %s", rec.Code, rec.Body.String())
	}
	var scoped bool
	f.one(t, &scoped, `SELECT workspace_id IS NOT NULL FROM audit_log WHERE action='project.delete'`)
	if !scoped {
		t.Error("the workspace's audit log does not say who deleted the project")
	}
	if rec := call("", http.MethodDelete, "/deleted/"+f.project.ID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove the project for good: %d %s", rec.Code, rec.Body.String())
	}
	if n := f.due(t); n != before+1 {
		t.Errorf("%d volumes due after removing the project for good, want %d", n, before+1)
	}
}

// A bucket's keys end when it is deleted; put back, it gets new ones, and is never emptied.
func TestDeletedBucketComesBack(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	var calls []string
	garage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		_, _ = w.Write([]byte(`{"accessKeyId":"GKnew","secretAccessKey":"new-secret"}`))
	}))
	defer garage.Close()
	f.s.cfg.StorageAdminToken = "test"
	f.s.garage = &garageClient{url: garage.URL, token: "test", http: garage.Client(), layoutOK: true}
	b, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Uploads", Kind: "bucket", Template: "bucket"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO bucket_instances (service_id, environment_id, bucket_name, garage_bucket_id, access_key_id, secret_enc) VALUES ($1,$2,'uploads','b1','GKold','x')`, b.ID, f.env.ID)
	if err := f.store.SoftDeleteService(ctx, b.ID, f.drop(deletedService, b.ID, "Uploads")); err != nil {
		t.Fatal(err)
	}
	f.s.reconcileBuckets(ctx)
	f.exec(t, `UPDATE bucket_instances SET revoked_at=now() - interval '6 days'`)
	calls = nil
	f.s.reconcileBuckets(ctx) // days later, still kept: nothing is emptied
	if len(calls) != 0 {
		t.Fatalf("a kept bucket was touched: %q", calls)
	}
	if _, err := f.store.Restore(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	f.s.reconcileBuckets(ctx)
	got, err := f.store.GetBucketInstance(ctx, b.ID, f.env.ID)
	if err != nil || got.AccessKeyID != "GKnew" || got.Secret != "new-secret" {
		t.Fatalf("bucket: %+v %v", got, err)
	}
	if len(calls) != 2 {
		t.Errorf("a restored bucket: %q", calls)
	}
}

// Servera stops between putting something back and starting it: the next start finishes it, once, and
// leaves alone what somebody deployed meanwhile.
func TestRestoreIsFinishedAfterARestart(t *testing.T) {
	t.Parallel()
	for _, deployed := range []bool{false, true} {
		f := newKeptFixture(t)
		ctx := t.Context()
		if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Restore(ctx, f.service.ID); err != nil {
			t.Fatal(err)
		}
		want := 1
		if deployed {
			d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
			if err := f.store.CreateDeployment(ctx, &d); err != nil {
				t.Fatal(err)
			}
			want = 0
		}
		if err := f.store.ForgetOver(ctx); err != nil { // the hourly round comes in between
			t.Fatal(err)
		}
		f.s.finishRestores(ctx)
		f.s.finishRestores(ctx)
		var n int
		f.one(t, &n, `SELECT count(*) FROM deployments WHERE service_id=$1 AND trigger='undelete'`, f.service.ID)
		if n != want {
			t.Errorf("deployed meanwhile %v: started %d times, want %d", deployed, n, want)
		}
		if err := f.store.ForgetOver(ctx); err != nil {
			t.Fatal(err)
		}
		if f.one(t, &n, `SELECT count(*) FROM deletions`); n != 0 {
			t.Errorf("%d records of what is back are left", n)
		}
	}
}

// What was deleted for good is remembered only until its data is gone from the server.
func TestDeletionsAreForgotten(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO need_snoozes (user_id, need_id, until) VALUES ($1, 'over', now() - interval '1 hour'), ($1, 'hidden', now() + interval '1 day')`, f.owner.ID)
	left := func(want, names, snoozes int) {
		t.Helper()
		if err := f.store.ForgetOver(ctx); err != nil {
			t.Fatal(err)
		}
		var a, b, c int
		f.one(t, &a, `SELECT count(*) FROM deletions`)
		f.one(t, &b, `SELECT coalesce(sum(jsonb_array_length(domains) + jsonb_array_length(tcp_proxies)), 0) FROM deletions`)
		f.one(t, &c, `SELECT count(*) FROM need_snoozes`)
		if a != want || b != names || c != snoozes {
			t.Errorf("%d deletions with %d names and %d snoozes, want %d, %d and %d", a, b, c, want, names, snoozes)
		}
	}
	left(1, 2, 1)
	f.exec(t, `UPDATE deletions SET gone_at=now()`)
	left(1, 0, 1) // its volume still has to be removed
	if n := f.due(t); n != 1 {
		t.Errorf("%d volumes to remove, want 1", n)
	}
	f.exec(t, `UPDATE volumes SET purged_at=now() WHERE deletion_id IS NOT NULL`)
	left(0, 0, 1)
}
