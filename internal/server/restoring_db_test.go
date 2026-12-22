package server

import (
	"context"
	"encoding/json"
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
	body := `{"targetTime":"` + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + `"}`
	req := httptest.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, "/api/v1/services/"+svc.String()+"/pitr?environment="+env.String(), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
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
