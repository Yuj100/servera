package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Two environments compared service by service, and the chosen differences copied into the target,
// never a sealed value (ADR 0057).
func TestEnvironmentSync(t *testing.T) {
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
	api, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.ServiceConfig{}
	cfg.Source.Type, cfg.Source.Image = model.SourceImage, "nginx:1"
	cfg.Deploy.Replicas = 2
	if err := store.UpdateInstanceConfig(ctx, api.ID, prod.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, p.ID, prod.ID, &api.ID, map[string]string{"KEY": "live", "OLD": "x"}, nil); err != nil {
		t.Fatal(err)
	}
	staging, err := store.CreateEnvironment(ctx, p.ID, "staging", &prod.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Staging moves ahead.
	scfg := cfg
	scfg.Deploy.Replicas = 1
	scfg.Deploy.StartCommand = "serve --fast"
	if err := store.UpdateInstanceConfig(ctx, api.ID, staging.ID, scfg); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariablesSealing(ctx, p.ID, staging.ID, &api.ID, map[string]string{"KEY": "test", "NEW": "1", "TOKEN": "t0p"}, []string{"OLD"}, []string{"TOKEN"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, p.ID, staging.ID, nil, map[string]string{"REGION": "eu"}, nil); err != nil {
		t.Fatal(err)
	}

	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store}
	mux := srv.routes()
	call := func(method, path string, body any, out any) (int, string) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if out != nil {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code, rec.Body.String()
	}
	base := "/projects/" + p.ID.String() + "/environments/"

	var cmp envComparison
	if code, body := call(http.MethodGet, base+"compare?from="+staging.ID.String()+"&to="+prod.ID.String(), nil, &cmp); code != http.StatusOK {
		t.Fatalf("compare: %d %s", code, body)
	}
	if len(cmp.Services) != 1 {
		t.Fatalf("services: %+v", cmp.Services)
	}
	settings := map[string]SettingDiff{}
	for _, d := range cmp.Services[0].Settings {
		settings[d.Path] = d
	}
	if d := settings["deploy.replicas"]; string(d.From) != "1" || string(d.To) != "2" || d.Suggested {
		t.Errorf("replicas: %+v", d)
	}
	if d := settings["deploy.startCommand"]; string(d.From) != `"serve --fast"` || string(d.To) != "null" || !d.Suggested {
		t.Errorf("start command: %+v", d)
	}
	vars := map[string]VariableDiff{}
	for _, v := range cmp.Services[0].Variables {
		vars[v.Key] = v
	}
	want := map[string]VariableDiff{
		"KEY":   {Key: "KEY", Change: "changed"},
		"NEW":   {Key: "NEW", Change: "added", Suggested: true},
		"OLD":   {Key: "OLD", Change: "removed"},
		"TOKEN": {Key: "TOKEN", Change: "added", Sealed: true},
	}
	if len(vars) != len(want) {
		t.Errorf("variables: %+v", cmp.Services[0].Variables)
	}
	for k, w := range want {
		if vars[k] != w {
			t.Errorf("%s: %+v, want %+v", k, vars[k], w)
		}
	}
	if len(cmp.Shared) != 1 || cmp.Shared[0].Key != "REGION" || cmp.Shared[0].Change != "added" {
		t.Errorf("shared: %+v", cmp.Shared)
	}

	sync := func(body map[string]any) (int, string) {
		body["from"], body["to"] = staging.ID, prod.ID
		return call(http.MethodPost, base+"sync", body, nil)
	}
	if code, _ := sync(map[string]any{"services": []map[string]any{{"serviceId": api.ID, "keys": []string{"TOKEN"}}}}); code != http.StatusUnprocessableEntity {
		t.Errorf("a sealed variable copied: %d", code)
	}
	if code, _ := sync(map[string]any{"services": []map[string]any{{"serviceId": api.ID, "paths": []string{"build.builder"}}}}); code != http.StatusConflict {
		t.Errorf("a setting that does not differ copied: %d", code)
	}
	if code, _ := sync(map[string]any{
		"services": []map[string]any{{"serviceId": api.ID, "paths": []string{"deploy.startCommand"}, "keys": []string{"NEW"}}},
		"shared":   []string{"GONE"},
	}); code != http.StatusConflict {
		t.Errorf("a shared variable that does not differ copied: %d", code)
	}
	if inst, err := store.GetInstance(ctx, api.ID, prod.ID); err != nil || inst.Config.Deploy.StartCommand != "" {
		t.Errorf("a refused sync changed production: %+v %v", inst.Config.Deploy, err)
	}
	if code, _ := call(http.MethodPost, base+"sync", map[string]any{"from": prod.ID, "to": prod.ID, "shared": []string{"REGION"}}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("an environment synced with itself: %d", code)
	}
	if code, body := sync(map[string]any{
		"services": []map[string]any{{"serviceId": api.ID, "paths": []string{"deploy.startCommand"}, "keys": []string{"NEW", "OLD"}}},
		"shared":   []string{"REGION"},
	}); code != http.StatusOK || body != `{"copied":4}`+"\n" {
		t.Fatalf("sync: %d %s", code, body)
	}
	inst, err := store.GetInstance(ctx, api.ID, prod.ID)
	if err != nil || inst.Config.Deploy.StartCommand != "serve --fast" || inst.Config.Deploy.Replicas != 2 {
		t.Errorf("production settings: %+v %v", inst.Config.Deploy, err)
	}
	got, err := store.ListVariables(ctx, prod.ID, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, v := range got {
		values[v.Key] = v.Value
	}
	if values["NEW"] != "1" || values["KEY"] != "live" || values["REGION"] != "eu" || values["OLD"] != "" || values["TOKEN"] != "" {
		t.Errorf("production variables: %v", values)
	}
}
