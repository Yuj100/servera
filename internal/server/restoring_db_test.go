package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A restore to a moment that fails leaves no database behind that could be taken for the restored
// one, and the database says why it failed.
func TestFailedRestoreLeavesNoDatabase(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx, svc, env := t.Context(), f.service.ID, f.deployment.EnvironmentID
	const on = `{"deploy":{"startCommand":"exec docker-entrypoint.sh postgres -c archive_mode=on"}}`
	for _, q := range []string{
		`UPDATE service_instances SET config='` + on + `'::jsonb WHERE service_id=$1`,
		`UPDATE deployments SET config='` + on + `'::jsonb, live_at=now() - interval '5 days' WHERE service_id=$1`,
	} {
		if _, err := store.db.Exec(ctx, q, svc); err != nil {
			t.Fatal(err)
		}
	}
	base, err := store.CreateBackup(ctx, svc, env, "base", "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishBackup(ctx, base.ID, "succeeded", "", "x", "abc", 10); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE backups SET created_at=now() - interval '2 days', finished_at=now() - interval '2 days', node_id=$2 WHERE id=$1`, base.ID, f.deployment.NodeID); err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	s.hub = newHub(s) // its server is offline, so the data cannot be brought
	restore := func(to time.Time, wait string) *httptest.ResponseRecorder {
		body := `{"targetTime":"` + to.UTC().Format(time.RFC3339) + `"}`
		req := httptest.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, "/api/v1/services/"+svc.String()+"/pitr?environment="+env.String()+wait, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		return rec
	}
	refused := func(to time.Time, why string) {
		t.Helper()
		if rec := restore(to, ""); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), why) {
			t.Errorf("not refused at once with %q: %d %s", why, rec.Code, rec.Body)
		}
	}
	refused(time.Now().Add(time.Hour), "in the future")
	refused(time.Now().Add(-3*24*time.Hour), "before the first moment")
	exec := func(q string) {
		t.Helper()
		if _, err := store.db.Exec(ctx, q, svc); err != nil {
			t.Fatal(err)
		}
	}
	hourAgo := time.Now().Add(-time.Hour)
	exec(`UPDATE service_instances SET config=jsonb_set(config, '{backup}', '{"pitr":false}') WHERE service_id=$1`)
	refused(hourAgo, "is off")
	exec(`UPDATE service_instances SET config=config - 'backup' WHERE service_id=$1`)
	exec(`UPDATE backups SET status='failed' WHERE service_id=$1`)
	refused(hourAgo, "no backup to start from")
	exec(`UPDATE services SET template='mysql' WHERE id=$1`)
	exec(`INSERT INTO binlog_shipping (service_id, environment_id, enabled) SELECT service_id, environment_id, true FROM service_instances WHERE service_id=$1`)
	refused(hourAgo, "no backup to start from")
	exec(`UPDATE services SET template='postgres' WHERE id=$1`)
	exec(`UPDATE backups SET status='succeeded' WHERE service_id=$1`)
	if st := s.restores.of(svc, env); st != nil {
		t.Errorf("a restore that was refused is told of: %+v", st)
	}
	rec := restore(hourAgo, "&wait=true")
	var e struct{ Error string }
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || rec.Code != http.StatusConflict {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	var made, left int
	if err := store.db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE deleted_at IS NULL) FROM services WHERE id<>$1`, svc).Scan(&made, &left); err != nil {
		t.Fatal(err)
	}
	if made != 1 || left != 0 {
		t.Fatalf("%d databases made, %d left; the restore said: %s", made, left, e.Error)
	}
	if st := s.restores.of(svc, env); st == nil || st.FinishedAt == nil || st.Error != e.Error {
		t.Fatalf("the database says %+v, the answer was %q", st, e.Error)
	}
}

// While its data is on its way a restored database is no place to point the apps to, and nothing starts
// it. A restart of Servera breaks the restore off: the database goes, and the original says so.
func TestRestoreCutOffByRestart(t *testing.T) {
	f := newKeptFixture(t)
	ctx, svc, env := t.Context(), f.service.ID, f.env.ID
	token, hash := newToken(tokenPrefix)
	if _, err := f.store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	post := func(path string) int {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/services/"+path+"?environment="+env.String(), strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec.Code
	}
	moment := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	restored := func(name string) Service {
		t.Helper()
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "database", Template: "mysql",
			VolumeMount: "/var/lib/mysql", RestoredFrom: &svc, RestoringTo: &moment, RestoringIn: &env})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	done, cut := restored("done"), restored("cut")
	for _, path := range []string{"/use-instead", "/deployments"} {
		if got := post(done.ID.String() + path); got != http.StatusConflict {
			t.Errorf("%s while its data is on its way: %d", path, got)
		}
	}
	if sv, err := f.store.Restored(ctx, done.ID); err != nil || sv.RestoringTo != nil || sv.RestoredFrom == nil {
		t.Fatalf("restored: %+v (%v)", sv, err)
	}
	if got := post(done.ID.String() + "/use-instead"); got != http.StatusOK {
		t.Errorf("use-instead once it is there: %d", got)
	}

	f.s.recoverMomentRestores(ctx)
	if _, err := f.store.GetService(ctx, done.ID); err != nil {
		t.Errorf("the finished one: %v", err)
	}
	if _, err := f.store.GetService(ctx, cut.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the one cut off is still there: %v", err)
	}
	if st := f.s.restores.of(svc, env); st == nil || st.FinishedAt == nil || st.Error != errRestoreCut.Error() || !st.To.Equal(moment) {
		t.Errorf("the original says %+v", st)
	}
}
