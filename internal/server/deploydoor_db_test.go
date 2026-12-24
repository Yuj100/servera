package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

const (
	approvedCommit = "4f3c418511b7c3f2fa0569d105c9e28933115612"
	otherCommit    = "b7c3f2fa0569d105c9e289331156124f3c418511"
)

// deployed makes a service with a deployment that runs.
func (f *keptFixture) deployed(t *testing.T, ns NewService, cfg model.ServiceConfig, src DeploymentSource) (Service, Deployment) {
	t.Helper()
	ctx := t.Context()
	ns.ProjectID = f.project.ID
	sv, err := f.store.CreateService(ctx, ns)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpdateInstanceConfig(ctx, sv.ID, f.env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	d := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: cfg, Source: src, NodeID: f.deployment.NodeID}
	if err := f.store.CreateDeployment(ctx, &d); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='active', live_at=now() WHERE id=$1`, d.ID)
	return sv, d
}

func (f *keptFixture) newest(t *testing.T, sv Service) Deployment {
	t.Helper()
	ds, err := f.store.ListDeployments(t.Context(), sv.ID, f.env.ID, 1)
	if err != nil || len(ds) != 1 {
		t.Fatalf("deployments: %v %v", ds, err)
	}
	return ds[0]
}

// While a service's data is on its way, to another server or from a backup, nothing deploys it: whichever
// way it is asked, and nothing else changes for it either.
func TestNothingDeploysWhileDataIsOnItsWay(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.s.cfg.DataDir = t.TempDir()
	ctx := t.Context()
	repo := func(branch string) model.ServiceConfig {
		return model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo, Repo: "acme/shop", Branch: branch, AutoDeploy: true}}
	}
	from := DeploymentSource{Repo: "acme/shop", Branch: "main", Commit: approvedCommit}
	sv, old := f.deployed(t, NewService{Name: "web", Kind: "app"}, repo("main"), from)
	now := repo("main")
	now.Deploy.StartCommand = "npm start"
	if err := f.store.UpdateInstanceConfig(ctx, sv.ID, f.env.ID, now); err != nil {
		t.Fatal(err)
	}
	other, _ := f.deployed(t, NewService{Name: "worker", Kind: "app"}, repo("main"), from)
	at := "/services/" + sv.ID.String()
	in := "?environment=" + f.env.ID.String()
	upload := func() *httptest.ResponseRecorder {
		return f.ask(t, http.MethodPost, at+"/uploads"+in, gzipHeader+"code")
	}
	ask := func(path, body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return f.ask(t, http.MethodPost, path, body) }
	}
	ways := map[string]func() *httptest.ResponseRecorder{
		"deploy":        ask(at+"/deployments"+in, ``),
		"with a commit": ask(at+"/deployments"+in, `{"commit":"`+otherCommit+`"}`),
		"redeploy":      ask("/deployments/"+old.ID.String()+"/redeploy", ``),
		"rollback":      ask("/deployments/"+old.ID.String()+"/redeploy?rollback=true", ``),
		"unchecked":     ask("/deployments/"+old.ID.String()+"/redeploy?unchecked=true", ``),
		"servera up":    upload,
	}
	inside := map[string]func() error{
		"with new variables": func() error { return f.s.redeployActive(ctx, sv.ID, f.env.ID, "redeploy") },
		"a push": func() error {
			return f.s.createPushDeployment(ctx, &Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "push", Config: now, Source: from})
		},
		"a plan": func() error {
			m := &planMaker{planJob: &planJob{s: f.s, by: f.owner.ID}, env: f.env, res: &planResult{}}
			return m.deploy(ctx, sv, DeploymentSource{}, "create")
		},
	}
	for _, c := range []struct{ name, begin, end, why string }{
		{"moving", `INSERT INTO deployments (id,service_id,environment_id,status,trigger,config,source) VALUES ('00000000-0000-7000-8000-000000000001',$1,$2,'moving','move','{}','{}')`,
			`DELETE FROM deployments WHERE status='moving' AND service_id=$1 AND environment_id=$2`, "moving to another server"},
		{"restoring", `UPDATE services SET restoring_to=now(), restoring_in=$2 WHERE id=$1`,
			`UPDATE services SET restoring_to=NULL, restoring_in=NULL WHERE id=$1 AND $2::uuid IS NOT NULL`, "still being restored"},
	} {
		f.exec(t, c.begin, sv.ID, f.env.ID)
		var before, after int
		count := `SELECT count(*) FROM deployments WHERE service_id=$1`
		f.one(t, &before, count, sv.ID)
		for way, try := range ways {
			if rec := try(); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), c.why) {
				t.Errorf("%s, %s: %d %s", c.name, way, rec.Code, rec.Body)
			}
		}
		for way, try := range inside {
			if err := try(); err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("%s, %s: %v", c.name, way, err)
			}
		}
		if f.one(t, &after, count, sv.ID); after != before {
			t.Errorf("%s: %d deployments were made", c.name, after-before)
		}
		if inst, err := f.store.GetInstance(ctx, sv.ID, f.env.ID); err != nil || inst.Config.Deploy.StartCommand != "npm start" {
			t.Errorf("%s: a refused rollback changed the settings: %+v %v", c.name, inst.Config.Deploy, err)
		}
		f.exec(t, c.end, sv.ID, f.env.ID)
	}
	// A push goes on to the other services that follow the branch.
	f.exec(t, `UPDATE services SET restoring_to=now(), restoring_in=$2 WHERE id=$1`, sv.ID, f.env.ID)
	if n, err := f.s.deployOnPush(ctx, "acme/shop", "main", "main", otherCommit, "", nil); err != nil || n != 1 || f.newest(t, other).Source.Commit != otherCommit {
		t.Errorf("a push deployed %d services: %v", n, err)
	}
	f.exec(t, `UPDATE services SET restoring_to=NULL, restoring_in=NULL WHERE id=$1`, sv.ID)
	// Once the data is there, all of them work again.
	delete(ways, "unchecked") // held back by the others here, which are newer
	for way, try := range ways {
		if rec := try(); rec.Code != http.StatusCreated {
			t.Errorf("afterwards, %s: %d %s", way, rec.Code, rec.Body)
		}
	}
}

// A preview of a fork's pull request builds the approved commit and no other, whichever way it is deployed.
func TestForkPreviewDeploysOnlyTheApprovedCommit(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo, Repo: "acme/shop", Branch: "refs/pull/7/head"}}
	sv, old := f.deployed(t, NewService{Name: "web", Kind: "app"}, cfg, DeploymentSource{Repo: "acme/shop", Branch: "refs/pull/7/head", Commit: otherCommit})
	deploy := func(body string) (int, string) {
		t.Helper()
		rec := f.ask(t, http.MethodPost, "/services/"+sv.ID.String()+"/deployments?environment="+f.env.ID.String(), body)
		return rec.Code, rec.Body.String()
	}
	for _, branch := range []string{"refs/pull/7/head", "pull/7/head", "refs/merge-requests/7/head", "merge-requests/7/head"} {
		cfg.Source.Branch = branch
		if err := f.store.UpdateInstanceConfig(t.Context(), sv.ID, f.env.ID, cfg); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `DELETE FROM previews`)
		for _, body := range []string{``, `{"commit":"` + approvedCommit + `"}`} {
			if code, said := deploy(body); code != http.StatusUnprocessableEntity {
				t.Errorf("%s, nothing approved, %q: %d %s", branch, body, code, said)
			}
		}
		f.exec(t, `INSERT INTO previews (id,project_id,repo,number,head_ref,base_ref,state,environment_id,head_sha,approved_sha) VALUES ($1,$2,'acme/shop',7,'x','main','active',$3,$4,$5)`,
			uuid.New(), f.project.ID, f.env.ID, otherCommit, approvedCommit)
		if code, said := deploy(`{"commit":"` + otherCommit + `"}`); code != http.StatusConflict || !strings.Contains(said, approvedCommit[:7]) {
			t.Errorf("%s, another commit: %d %s", branch, code, said)
		}
		for _, body := range []string{``, `{"commit":"` + approvedCommit + `"}`, `{"commit":"` + strings.ToUpper(approvedCommit[:8]) + `"}`} {
			if code, said := deploy(body); code != http.StatusCreated || f.newest(t, sv).Source.Commit != approvedCommit {
				t.Errorf("%s, %q: %d %s", branch, body, code, said)
			}
		}
	}
	// One that ran, with a commit approved before, can be put back.
	if rec := f.ask(t, http.MethodPost, "/deployments/"+old.ID.String()+"/redeploy?rollback=true", ``); rec.Code != http.StatusCreated || f.newest(t, sv).Source.Commit != otherCommit {
		t.Errorf("put back: %d %s", rec.Code, rec.Body)
	}
	// The approval is the preview's, whatever branch its settings say.
	for _, branch := range []string{"main", "merge-requests/7/train", otherCommit} {
		cfg.Source.Branch = branch
		if err := f.store.UpdateInstanceConfig(t.Context(), sv.ID, f.env.ID, cfg); err != nil {
			t.Fatal(err)
		}
		if code, said := deploy(`{"commit":"` + otherCommit + `"}`); code != http.StatusConflict {
			t.Errorf("%s in the preview: %d %s", branch, code, said)
		}
	}
	// Elsewhere any commit of a repository's own branch, as before; the branch's name alone makes no change request.
	f.exec(t, `DELETE FROM previews`)
	for _, branch := range []string{"main", "pull/7/fix"} {
		cfg.Source.Branch = branch
		if err := f.store.UpdateInstanceConfig(t.Context(), sv.ID, f.env.ID, cfg); err != nil {
			t.Fatal(err)
		}
		if code, said := deploy(`{"commit":"` + otherCommit + `"}`); code != http.StatusCreated || f.newest(t, sv).Source.Commit != otherCommit {
			t.Errorf("%s: %d %s", branch, code, said)
		}
	}
	cfg.Source = model.SourceConfig{Type: model.SourceImage, Image: "nginx:1.27"}
	if err := f.store.UpdateInstanceConfig(t.Context(), sv.ID, f.env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if code, said := deploy(`{"commit":"` + otherCommit + `"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a commit of an image: %d %s", code, said)
	}
}

// What a fork's preview is built from is an admin's to change: from its first moment, whichever way the
// settings come. The rest of its settings is a member's, and so are the other environments.
func TestForkPreviewKeepsItsSource(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo, Repo: "acme/shop", Branch: "main", AutoDeploy: true}}
	from := DeploymentSource{Repo: "acme/shop", Branch: "main", Commit: otherCommit}
	web, _ := f.deployed(t, NewService{Name: "web", Kind: "app"}, cfg, from)
	docs := cfg
	docs.Source.Branch = "docs"
	site, _ := f.deployed(t, NewService{Name: "site", Kind: "app"}, docs, from)
	preview := uuid.New()
	f.exec(t, `INSERT INTO previews (id,project_id,repo,number,head_ref,base_ref,state,head_sha,approved_sha) VALUES ($1,$2,'acme/shop',7,'x','main','fork',$3,$3)`,
		preview, f.project.ID, approvedCommit)
	env, err := f.s.createPreview(ctx, f.project, f.env, "acme/shop", changeRequest{Number: 7, HeadRef: "x", BaseRef: "main", DefaultBranch: "main", Fork: true},
		&forkPin{preview: preview, ref: "refs/pull/7/head"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for sv, want := range map[*Service]DeploymentSource{&web: {Repo: "acme/shop", Branch: "refs/pull/7/head", Commit: approvedCommit}, &site: {}} {
		ds, err := f.store.ListDeployments(ctx, sv.ID, env, 5)
		if err != nil || len(ds) != 1 || ds[0].Source != want {
			t.Errorf("%s was made from %+v, %v", sv.Name, ds, err)
		}
	}

	token := func(role string) string {
		full, hash := newToken(tokenPrefix)
		if _, err := f.store.CreateAPIToken(ctx, f.owner.ID, role, hash, full[:8]); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE api_tokens SET role=$2 WHERE token_hash=$1`, hash, role)
		return full
	}
	member, admin := token("member"), token("admin")
	ask := func(token, method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec
	}
	settings := func(sv Service, env uuid.UUID) model.ServiceConfig {
		inst, err := f.store.GetInstance(ctx, sv.ID, env)
		if err != nil {
			t.Fatal(err)
		}
		return inst.Config
	}
	put := func(token string, sv Service, env uuid.UUID, cfg model.ServiceConfig) *httptest.ResponseRecorder {
		return ask(token, http.MethodPut, "/services/"+sv.ID.String()+"/config?environment="+env.String(), cfg)
	}
	for _, sv := range []Service{web, site} {
		for name, change := range map[string]func(*model.SourceConfig){
			"another branch":     func(c *model.SourceConfig) { c.Branch = "next" },
			"a commit as branch": func(c *model.SourceConfig) { c.Branch = otherCommit },
			"another repository": func(c *model.SourceConfig) { c.Repo = "someone/shop" },
			"a function of it":   func(c *model.SourceConfig) { c.Type, c.Runtime = model.SourceCode, "node" },
		} {
			next := settings(sv, env)
			change(&next.Source)
			if rec := put(member, sv, env, next); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "from a fork: only a project admin") {
				t.Errorf("%s, %s: %d %s", sv.Name, name, rec.Code, rec.Body)
			}
		}
	}
	sync := envSyncRequest{From: f.env.ID, To: env, Services: []serviceSyncItems{{ServiceID: web.ID, Paths: []string{"source.branch"}}}}
	if rec := ask(member, http.MethodPost, "/projects/"+f.project.ID.String()+"/environments/sync", sync); rec.Code != http.StatusForbidden {
		t.Errorf("copied from another environment: %d %s", rec.Code, rec.Body)
	}
	other := settings(web, env)
	other.Deploy.StartCommand, other.Source.RootDir = "npm start", "web"
	if rec := put(member, web, env, other); rec.Code != http.StatusOK {
		t.Errorf("other settings: %d %s", rec.Code, rec.Body)
	}
	other.Source.Branch = "next"
	if rec := put(member, web, f.env.ID, other); rec.Code != http.StatusOK {
		t.Errorf("another environment: %d %s", rec.Code, rec.Body)
	}
	if rec := put(admin, web, env, other); rec.Code != http.StatusOK {
		t.Errorf("an admin: %d %s", rec.Code, rec.Body)
	}
}

// A Postgres deployed again keeps the start libraries of its extensions, as one deployed plainly does.
func TestRedeployKeepsStartLibraries(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "ghcr.io/servera-build/servera-postgres:18"}, Database: &model.DatabaseConfig{Extensions: []string{"timescaledb"}}}
	cfg.Deploy.StartCommand = tplCmd
	sv, old := f.deployed(t, NewService{Name: "pg", Kind: "database", Template: "postgres"}, cfg, DeploymentSource{Image: cfg.Source.Image})
	check := func(way string) {
		t.Helper()
		if d := f.newest(t, sv); d.ID == old.ID || !strings.Contains(d.Config.Deploy.StartCommand, "timescaledb") || d.Settings.Deploy.StartCommand != tplCmd {
			t.Errorf("%s: %q, from the settings %q", way, d.Config.Deploy.StartCommand, d.Settings.Deploy.StartCommand)
		}
	}
	rec := f.ask(t, http.MethodPost, "/deployments/"+old.ID.String()+"/redeploy", ``)
	var said Deployment
	if err := json.Unmarshal(rec.Body.Bytes(), &said); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("redeploy: %d %s", rec.Code, rec.Body)
	}
	check("redeployed")
	if err := f.s.redeployActive(t.Context(), sv.ID, f.env.ID, "password-rotation"); err != nil {
		t.Fatal(err)
	}
	check("after a new password")
}

// A move does not begin while a deployment is under way or waits for its checks: that one would start
// the service on the old server while its data leaves.
func TestMoveWaitsForADeployment(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	target, err := f.store.CreateNode(ctx, "target", []byte("target-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	index := 9
	target.MeshIndex = &index
	f.s.hub.mu.Lock()
	f.s.hub.agents[*f.deployment.NodeID] = &agentConn{nodeID: *f.deployment.NodeID, pending: map[string]*pendingRequest{}}
	f.s.hub.mu.Unlock()
	d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "push"}
	if err := f.store.CreateDeployment(ctx, &d); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"waiting", "queued", "building", "deploying", "moving"} {
		why := "under way"
		if status == "moving" {
			why = "moving already"
		}
		f.exec(t, `UPDATE deployments SET status=$2 WHERE id=$1`, d.ID, status)
		if _, err := f.s.doMoveService(ctx, f.service, f.env.ID, target, nil); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", status, err)
		}
	}
	// And a password is not changed while a move is: the database is deployed again for it.
	f.exec(t, `UPDATE deployments SET live_at=now() WHERE id=$1`, f.deployment.ID)
	if rec := f.ask(t, http.MethodPost, "/services/"+f.service.ID.String()+"/database/reset-password?environment="+f.env.ID.String(), ``); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "moving to another server") {
		t.Errorf("a new password during a move: %d %s", rec.Code, rec.Body)
	}
}
