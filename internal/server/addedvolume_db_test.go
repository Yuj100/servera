package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// A volume added to a running service is mounted by its next deploy, so it waits like a setting: it is
// counted, listed with who added it, taken back alone, and stops waiting once a deploy is on its way.
// Nothing runs with it until then, so it can be deleted without stopping the service.
func TestAddedVolumeWaits(t *testing.T) {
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
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.ServiceConfig{}
	cfg.Source.Type, cfg.Source.Image = model.SourceImage, "nginx:1"
	cfg.Deploy.Replicas = 1
	if err := store.UpdateInstanceConfig(ctx, sv.ID, env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	node, err := store.CreateNode(ctx, "a", []byte("a-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store}
	srv.hub = newHub(srv)
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	mux := srv.routes()
	call := func(method, path string, body any, want int, out any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path+"?environment="+env.ID.String(), &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	service, project := "/services/"+sv.ID.String(), "/projects/"+p.ID.String()
	// What the canvas counts and the service's list say must be the same.
	waits := func(when string, count int) ServiceChanges {
		t.Helper()
		var c canvas
		call(http.MethodGet, project+"/canvas", nil, http.StatusOK, &c)
		if n := c.Services[0]; n.Changes != count || n.SettingsChanged != (count > 0) {
			t.Errorf("%s: the canvas counts %d (changed %v), want %d", when, n.Changes, n.SettingsChanged, count)
		}
		var list ServiceChanges
		call(http.MethodGet, service+"/changes", nil, http.StatusOK, &list)
		if list.count() != count {
			t.Errorf("%s: %+v waits, want %d", when, list.Fields, count)
		}
		return list
	}
	add := func() (v Volume) {
		t.Helper()
		call(http.MethodPost, service+"/volumes", map[string]any{"mountPath": "/data"}, http.StatusCreated, &v)
		return v
	}

	// Before the first deploy nothing runs, so nothing differs.
	add()
	waits("never deployed", 0)
	dep := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual", Config: cfg}
	if err := store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := srv.recordVariables(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeploymentStatus(ctx, dep.ID, StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	waits("deployed with its volume", 0)

	if _, err := store.db.Exec(ctx, `DELETE FROM volumes`); err != nil {
		t.Fatal(err)
	}
	add()
	if f := waits("added", 1).Fields[0]; f.Path != "volume" || string(f.From) != "null" || string(f.To) != `"/data"` {
		t.Errorf("listed as %+v", f)
	}
	var all environmentChanges
	call(http.MethodGet, project+"/changes", nil, http.StatusOK, &all)
	if len(all.Services) != 1 || all.Services[0].Changes.Fields[0].By != "Owner" {
		t.Errorf("who added it: %+v", all.Services)
	}

	// Beside another change it is one of two, and is taken back alone.
	edited := cfg
	edited.Deploy.Replicas = 2
	call(http.MethodPut, service+"/config", edited, http.StatusOK, nil)
	waits("beside a setting", 2)
	call(http.MethodPost, service+"/changes/discard", map[string]any{"paths": []string{"volume"}}, http.StatusOK, nil)
	if f := waits("taken back", 1).Fields[0]; f.Path != "deploy.replicas" {
		t.Errorf("%s waits, want the setting", f.Path)
	}
	call(http.MethodPost, service+"/changes/discard", map[string]any{"paths": []string{"volume"}}, http.StatusUnprocessableEntity, nil)

	// Deleted on its own page it stops waiting; put back, it waits again.
	added := add()
	call(http.MethodDelete, service+"/volumes/"+added.ID.String(), nil, http.StatusNoContent, nil)
	waits("deleted", 1)
	if _, err := store.Restore(ctx, added.ID); err != nil {
		t.Fatal(err)
	}
	waits("put back", 2)

	// Discarding everything takes it back too.
	call(http.MethodPost, service+"/changes/discard", nil, http.StatusOK, nil)
	waits("all taken back", 0)
	var left []Volume
	if call(http.MethodGet, service+"/volumes", nil, http.StatusOK, &left); len(left) != 0 {
		t.Errorf("volumes left: %+v", left)
	}

	// A deploy on its way brings it. If that fails before a server has it, it waits again; one that a
	// server has is never taken back.
	v := add()
	var res deployChangesResponse
	call(http.MethodPost, project+"/changes/deploy", map[string]any{}, http.StatusCreated, &res)
	if s := res.ChangeSet.Summary; len(s) != 1 || len(s[0].Settings) != 1 || s[0].Settings[0].Path != "volume" {
		t.Errorf("the deployed set says %+v", s)
	}
	waits("on its way", 0)
	call(http.MethodDelete, service+"/volumes/"+v.ID.String(), nil, http.StatusConflict, nil)
	if err := store.SetDeploymentStatus(ctx, res.Deployments[0].ID, StatusFailed, "test"); err != nil {
		t.Fatal(err)
	}
	waits("failed", 1)
	if err := store.SetVolumeNode(ctx, v.ID, node.ID); err != nil {
		t.Fatal(err)
	}
	waits("on a server", 0)
	call(http.MethodDelete, service+"/volumes/"+v.ID.String(), nil, http.StatusConflict, nil)
	call(http.MethodPost, service+"/changes/discard", nil, http.StatusOK, nil)
	if call(http.MethodGet, service+"/volumes", nil, http.StatusOK, &left); len(left) != 1 {
		t.Errorf("the volume is gone: %+v", left)
	}
}
