package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// The API says what each database can do, and refuses the rest: a standby's data is its database's.
func TestServiceDatabaseSupport(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	mux := (&Server{store: store}).routes()
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	db, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "db", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []NewService{
		{ProjectID: p.ID, Name: "standby", Kind: "database", Template: "postgres", StandbyOf: &db.ID},
		{ProjectID: p.ID, Name: "cache", Kind: "database", Template: "valkey"},
		{ProjectID: p.ID, Name: "web", Kind: "app"},
	} {
		sv, err := store.CreateService(ctx, ns)
		if err != nil {
			t.Fatal(err)
		}
		if read, err := store.GetService(ctx, sv.ID); err != nil || !reflect.DeepEqual(read.Database, sv.Database) {
			t.Errorf("%s: created with %+v, read back as %+v (%v)", ns.Name, sv.Database, read.Database, err)
		}
	}

	code, body := call(http.MethodGet, "/projects/"+p.ID.String()+"/canvas?environment="+env.ID.String(), "")
	var c canvas
	if err := json.Unmarshal([]byte(body), &c); err != nil || code != http.StatusOK {
		t.Fatalf("canvas: %d %s", code, body)
	}
	want := map[string]*DatabaseSupport{
		"db":      {Engine: "postgres", ImportFromURL: true, PointInTimeRecovery: true, Restore: true},
		"standby": {Engine: "postgres"},
		"cache":   {Engine: "redis", ImportFromURL: true},
		"web":     nil,
	}
	if len(c.Services) != len(want) {
		t.Fatalf("%d services on the canvas, want %d", len(c.Services), len(want))
	}
	for _, n := range c.Services {
		sv := n.Service
		if !reflect.DeepEqual(sv.Database, want[sv.Name]) {
			t.Errorf("%s: %+v, want %+v", sv.Name, sv.Database, want[sv.Name])
		}
		// What the field denies is refused, before any backup or change.
		q := "?environment=" + env.ID.String()
		if d := sv.Database; d == nil || !d.ImportFromURL {
			if code, body := call(http.MethodPost, "/services/"+sv.ID.String()+"/import-data"+q, `{"sourceUrl":"postgresql://u:p@db.example.com/app"}`); code != http.StatusUnprocessableEntity {
				t.Errorf("%s: import answered %d %s", sv.Name, code, body)
			}
		}
		if d := sv.Database; d == nil || !d.PointInTimeRecovery {
			if code, body := call(http.MethodPost, "/services/"+sv.ID.String()+"/pitr"+q, `{"targetTime":"2026-12-01T00:00:00Z"}`); code != http.StatusUnprocessableEntity {
				t.Errorf("%s: recovery answered %d %s", sv.Name, code, body)
			}
		}
	}
}
