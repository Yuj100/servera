package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The command line and agents find an environment by its name, so a project has each name once.
func TestEnvironmentNamesAreTheirOwn(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, prod, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.CreateProject(ctx, workspace.ID, "Blog", "")
	if err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	mux := (&Server{store: store}).routes()
	call := func(method, path, name string) (Environment, int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"name": name})
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/projects/"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var e Environment
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return e, rec.Code, rec.Body.String()
	}
	list := p.ID.String() + "/environments"

	staging, code, body := call(http.MethodPost, list, "staging")
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	for _, name := range []string{"production", " Staging "} {
		if _, code, body := call(http.MethodPost, list, name); code != http.StatusConflict || !strings.Contains(body, "already") {
			t.Errorf("%q made twice: %d %s", name, code, body)
		}
	}
	if _, code, body := call(http.MethodPatch, list+"/"+staging.ID.String(), "Production"); code != http.StatusConflict {
		t.Errorf("renamed to another's name: %d %s", code, body)
	}
	if e, code, body := call(http.MethodPatch, list+"/"+staging.ID.String(), "Staging"); code != http.StatusOK || e.Name != "Staging" {
		t.Errorf("its own name written differently: %d %s", code, body)
	}
	if _, code, body := call(http.MethodPost, other.ID.String()+"/environments", "staging"); code != http.StatusCreated {
		t.Errorf("a name of another project: %d %s", code, body)
	}
	if envs, err := store.ListEnvironments(ctx, p.ID); err != nil || len(envs) != 2 || envs[0].ID != prod.ID {
		t.Errorf("environments: %+v %v", envs, err)
	}
}
