package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Over the API: what a person leaves out is neither made nor part of the move, and importing the
// same project again says that its domains are here already.
func TestImportRailwayWithout(t *testing.T) {
	fakeRailway(t, `{"id":"p","name":"Shop","environments":{"edges":[{"node":{"id":"e","name":"production"}}]},
		"services":{"edges":[{"node":{"id":"web","name":"web"}},{"node":{"id":"old","name":"old"}},{"node":{"id":"db","name":"Postgres"}}]}}`,
		map[string]string{"e": `{"services":{
			"web":{"source":{"image":"acme/web:1"},"networking":{"customDomains":{"shop.example.test":{},"www.example.test":{}}}},
			"old":{"source":{"image":"acme/old:1"},"networking":{"customDomains":{"old.example.test":{}}}},
			"db":{"source":{"image":"postgres:16"}}}}`})
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	srv.hub = newHub(srv)
	mux := srv.routes()
	call := func(path, body string, into any) int {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Code
	}

	var refused map[string]any
	if code := call("/import/railway", `{"token":"t","projectId":"p","deploy":false,"withoutServices":["web","old","db"]}`, &refused); code != http.StatusUnprocessableEntity {
		t.Fatalf("an import of nothing: %d %v", code, refused)
	}
	var res ImportResult
	if code := call("/import/railway", `{"token":"t","projectId":"p","deploy":false,"withoutServices":["old"],"withoutDomains":["www.example.test"]}`, &res); code != http.StatusCreated {
		t.Fatalf("import: %d", code)
	}
	services, err := store.ListServices(ctx, res.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var made []string
	for _, sv := range services {
		made = append(made, sv.Name)
	}
	hosts, err := store.DomainHostnames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Sort(made); !slices.Equal(made, []string{"Postgres", "web"}) || !slices.Equal(hosts, []string{"shop.example.test"}) {
		t.Errorf("made %v with the domains %v", made, hosts)
	}
	m, err := store.ProjectMigration(ctx, res.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(m.Environments[0].Services); n != 2 {
		t.Errorf("the move has %d services", n)
	}

	var plan ImportPlan
	if code := call("/import/railway/plan", `{"token":"t","projectId":"p"}`, &plan); code != http.StatusOK {
		t.Fatalf("plan: %d", code)
	}
	var taken []string
	for _, d := range plan.Domains {
		if d.Taken {
			taken = append(taken, d.Hostname)
		}
	}
	if len(plan.Domains) != 3 || !slices.Equal(taken, []string{"shop.example.test"}) {
		t.Errorf("%d domains, taken %v", len(plan.Domains), taken)
	}
}
