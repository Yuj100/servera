package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// A list says of each deployment what it changed, whoever may read it, and goes back to the first one;
// a failure that was taken back needs nobody.
func TestDeploymentChanges(t *testing.T) {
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
	srv := &Server{store: store}
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	srv.hub = newHub(srv)

	cfg := model.ServiceConfig{}
	cfg.Source.Type, cfg.Source.Image = model.SourceImage, "traefik/whoami:v1.10"
	deploy := func(trigger string) Deployment {
		t.Helper()
		if err := store.UpdateInstanceConfig(ctx, sv.ID, env.ID, cfg); err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: trigger, Config: cfg}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := srv.recordVariables(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	live := func(d Deployment) {
		t.Helper()
		if err := store.ActivateDeployment(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	first := deploy("create")
	live(first)
	if err := store.UpsertVariablesSealing(ctx, p.ID, env.ID, &sv.ID, map[string]string{"GREETING": "hello"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	live(deploy("manual"))
	again := deploy("redeploy")
	live(again)
	cfg.Networking.Port = 9999
	failed := deploy("manual")
	if err := store.SetDeploymentStatus(ctx, failed.ID, StatusFailed, "deployment failed: not healthy before timeout: port 9999 is not accepting connections"); err != nil {
		t.Fatal(err)
	}

	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	mux := srv.routes()
	get := func(path string, out any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	said := func(d Deployment) string {
		c := d.Changes
		if c == nil {
			return "first"
		}
		out := ""
		if c.Code {
			out += "code "
		}
		for _, f := range c.Settings {
			out += f.Path + "=" + string(f.To) + " "
		}
		for _, v := range c.Variables {
			out += v.Key + " " + v.Change + " "
		}
		return out
	}
	list := "/services/" + sv.ID.String() + "/deployments?environment=" + env.ID.String()

	// Two pages, and what the last of the first page changed is known although its neighbour is on the next.
	var page []Deployment
	get(list+"&limit=3", &page)
	want := []string{"networking.port=9999 ", "", "GREETING added "}
	if len(page) != len(want) {
		t.Fatalf("%d deployments on the first page, want %d", len(page), len(want))
	}
	for i, w := range want {
		if got := said(page[i]); got != w {
			t.Errorf("deployment %d changed %q, want %q", i, got, w)
		}
	}
	var older []Deployment
	get(list+"&limit=3&before="+page[2].ID.String(), &older)
	if len(older) != 1 || older[0].ID != first.ID || said(older[0]) != "first" {
		t.Errorf("the second page has %d deployments, want the first one alone", len(older))
	}
	// More than a page can hold gives the most it can, not the usual thirty.
	if _, err := store.db.Exec(ctx, `INSERT INTO deployments (id, service_id, environment_id, status, trigger, config, created_at)
		SELECT gen_random_uuid(), $1, $2, 'removed', 'manual', '{}', now() - interval '1 day' FROM generate_series(1, 100)`, sv.ID, env.ID); err != nil {
		t.Fatal(err)
	}
	for ask, want := range map[string]int{"": 30, "&limit=100": 100, "&limit=200": 100} {
		var many []Deployment
		if get(list+ask, &many); len(many) != want {
			t.Errorf("%q gives %d deployments, want %d", ask, len(many), want)
		}
	}
	var one deploymentDetail
	get("/deployments/"+failed.ID.String(), &one)
	if got := said(one.Deployment); got != "networking.port=9999 " {
		t.Errorf("read alone it changed %q", got)
	}

	failing := func() bool {
		t.Helper()
		states, err := srv.instanceStates(ctx, &p.ID)
		if err != nil || len(states) != 1 {
			t.Fatalf("%d states: %v", len(states), err)
		}
		return states[0].State.LastFailed && states[0].Reason != ""
	}
	if !failing() {
		t.Error("its port is still the wrong one, and it does not say that the last deployment failed")
	}
	waits := func(when string, justFailed bool) {
		t.Helper()
		var c canvas
		get("/projects/"+p.ID.String()+"/canvas?environment="+env.ID.String(), &c)
		if n := c.Services[0]; n.Changes == 0 || n.JustFailed != justFailed {
			t.Errorf("%s: %d changes wait, those that just failed: %v, want %v", when, n.Changes, n.JustFailed, justFailed)
		}
	}
	waits("nothing was changed since", true)
	cfg.Networking.Port = 80
	if err := store.UpdateInstanceConfig(ctx, sv.ID, env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	waits("the port was changed again", false)
	cfg.Networking.Port = 9999
	if err := store.UpdateInstanceConfig(ctx, sv.ID, env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariablesSealing(ctx, p.ID, env.ID, &sv.ID, map[string]string{"GREETING": "good evening"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	waits("a variable was changed", false)
	if err := store.UpsertVariablesSealing(ctx, p.ID, env.ID, &sv.ID, map[string]string{"GREETING": "hello"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	cfg.Networking.Port = 0
	if err := store.UpdateInstanceConfig(ctx, sv.ID, env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if failing() {
		t.Error("the port was put back, and the failure still needs somebody")
	}
	// The same settings again, so nothing was taken back: it would fail once more.
	flaky := deploy("manual")
	if err := store.SetDeploymentStatus(ctx, flaky.ID, StatusFailed, "server offline: a"); err != nil {
		t.Fatal(err)
	}
	if !failing() {
		t.Error("a failure with the settings that run was taken for one that was put back")
	}
}

// What it waits for is said without starting its clock again, and only while it waits.
func TestProgressDetail(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	_, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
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
	d := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual"}
	if err := store.CreateDeployment(ctx, &d); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeploymentStatus(ctx, d.ID, StatusBuilding, ""); err != nil {
		t.Fatal(err)
	}
	read := func() Deployment {
		t.Helper()
		got, err := store.GetDeployment(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	began := read().BuildStartedAt
	if ok, err := store.SetProgressDetail(ctx, d.ID, StatusBuilding, waitingFor+"Postgres"); !ok || err != nil {
		t.Fatalf("not said: %v", err)
	}
	if got := read(); got.StatusDetail != "Waiting for Postgres" || !got.BuildStartedAt.Equal(*began) {
		t.Errorf("detail %q, began %v, want %v", got.StatusDetail, got.BuildStartedAt, began)
	}
	if ok, _ := store.SetProgressDetail(ctx, d.ID, StatusDeploying, "x"); ok || read().StatusDetail != "Waiting for Postgres" {
		t.Error("a detail of another state was taken")
	}
	if ok, _ := store.SetProgressDetail(ctx, uuid.New(), StatusBuilding, "x"); ok {
		t.Error("a deployment that is not there took a detail")
	}
}
