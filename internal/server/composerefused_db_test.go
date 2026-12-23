package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A Compose service with a setting Servera refuses is named in the answer, and the services before it
// are not left behind.
func TestComposeImportRefusedWhole(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	p, _, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler),
		registry: newRegistryClient(&http.Client{Transport: noNetwork{}})}
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	srv.hub = newHub(srv)

	id := "sha256:" + strings.Repeat("a", 64)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/projects/"+p.ID.String()+"/compose",
		strings.NewReader(`{"content":"services:\n  api:\n    image: nginx:1.29\n  worker:\n    image: `+id+`\n"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "worker: ") {
		t.Fatalf("an image ID in a Compose file: %d %s", rec.Code, rec.Body)
	}
	left, err := store.ListServices(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("%d services were left behind", len(left))
	}
}
