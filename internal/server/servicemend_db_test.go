package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
)

func (f *keptFixture) ask(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	token, hash := newToken(tokenPrefix)
	if _, err := f.store.CreateAPIToken(t.Context(), f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

// Putting an older deployment back takes back what came after it in the saved settings and the app's own
// variables too, so that nothing waits to undo it. Shared variables stay.
func TestPutBackLeavesNothingWaiting(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "nginx:1.27"}}
	deploy := func() Deployment {
		t.Helper()
		if err := f.store.UpdateInstanceConfig(ctx, sv.ID, f.env.ID, cfg); err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: cfg}
		if err := f.store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := f.s.recordVariables(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetDeploymentBuilt(ctx, d.ID, "nginx@sha256:"+strings.Repeat("a", 64), d.Source); err != nil {
			t.Fatal(err)
		}
		if err := f.store.ActivateDeployment(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	own := func(set map[string]string, remove, seal []string) {
		t.Helper()
		if err := f.store.UpsertVariablesSealing(ctx, f.project.ID, f.env.ID, &sv.ID, set, remove, seal); err != nil {
			t.Fatal(err)
		}
	}
	own(map[string]string{"GREETING": "hello", "SECRET": "s"}, nil, []string{"SECRET"})
	first := deploy()
	cfg.Deploy.Replicas = 3
	own(map[string]string{"GREETING": "bye", "NEW": "1"}, []string{"SECRET"}, nil)
	deploy()
	if err := f.store.UpsertVariablesSealing(ctx, f.project.ID, f.env.ID, nil, map[string]string{"SHARED": "later"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if rec := f.ask(t, http.MethodPost, "/deployments/"+first.ID.String()+"/redeploy?rollback=true", ``); rec.Code >= 300 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	inst, err := f.store.GetInstance(ctx, sv.ID, f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Config.Deploy.Replicas != first.Config.Deploy.Replicas {
		t.Errorf("the saved settings still have %d replicas", inst.Config.Deploy.Replicas)
	}
	vars, err := f.store.ListVariables(ctx, f.env.ID, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	snap := snapshotOf(vars, sv.ID)
	if len(snap.Own) != 2 || snap.Own["GREETING"] != "hello" || snap.Own["SECRET"] != "s" || len(snap.Sealed) != 1 || snap.Shared["SHARED"] != "later" {
		t.Errorf("variables afterwards: own %v, sealed %v, shared %v", snap.Own, snap.Sealed, snap.Shared)
	}
	latest, err := f.store.ListDeployments(ctx, sv.ID, f.env.ID, 1)
	if err != nil || len(latest) != 1 {
		t.Fatal(err)
	}
	if latest[0].Trigger != "rollback" || latest[0].Source.PutBack != first.ID.String() {
		t.Errorf("trigger %q, puts back %q", latest[0].Trigger, latest[0].Source.PutBack)
	}
	// Its image is pulled after that, and says where it came from.
	if err := f.store.SetDeploymentBuilt(ctx, latest[0].ID, "nginx:1.27", DeploymentSource{Image: "nginx:1.27"}); err != nil {
		t.Fatal(err)
	}
	if d, err := f.store.GetDeployment(ctx, latest[0].ID); err != nil || d.Source.PutBack != first.ID.String() || d.Source.Image != "nginx:1.27" {
		t.Errorf("once its image is there it comes from %+v, %v", d.Source, err)
	}
}

// A schedule waits for a deploy as every setting does: what runs is the live deployment's.
func TestCronRunsAsDeployed(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	save := func(schedule string) {
		if _, err := f.store.ChangeInstanceConfig(ctx, f.service.ID, f.env.ID, func(c *model.ServiceConfig) error {
			c.Deploy.CronSchedule = schedule
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	save("* * * * *")
	crons, err := f.store.ActiveCrons(ctx)
	if err != nil || len(crons) != 0 {
		t.Fatalf("a schedule that was only saved runs: %d, %v", len(crons), err)
	}
	is := func() string {
		t.Helper()
		states, err := f.s.instanceStates(ctx, &f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range states {
			if n.ServiceID == f.service.ID {
				return n.State.Is
			}
		}
		return ""
	}
	if got := is(); got != isOnline {
		t.Errorf("with a schedule that was only saved it is %q", got)
	}
	if rec := f.ask(t, http.MethodPost, "/services/"+f.service.ID.String()+"/cron/run?environment="+f.env.ID.String(), ""); rec.Code != http.StatusConflict {
		t.Errorf("Run Now with a schedule that was only saved: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE deployments SET config=jsonb_set(config,'{deploy}','{"cronSchedule":"0 3 * * *"}') WHERE id=$1`, f.deployment.ID)
	save("")
	if crons, err = f.store.ActiveCrons(ctx); err != nil || len(crons) != 1 || crons[0].Config.Deploy.CronSchedule != "0 3 * * *" {
		t.Fatalf("the deployed schedule stopped before a deploy: %+v, %v", crons, err)
	}
	if got := is(); got != isScheduled {
		t.Errorf("with a deployed schedule it is %q", got)
	}
}

// A sync writes everything or nothing.
func TestSyncIsOneWrite(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	broken := errors.New("broken")
	err := f.store.syncEnvironment(ctx, f.project.ID, f.env.ID, []syncWrite{
		{set: map[string]string{"HALF": "1"}},
		{serviceID: &f.service.ID, config: func(*model.ServiceConfig) error { return broken }},
	})
	if !errors.Is(err, broken) {
		t.Fatal(err)
	}
	var n int
	f.one(t, &n, `SELECT count(*) FROM variables WHERE key='HALF'`)
	if n != 0 {
		t.Error("half of the sync was saved")
	}
}

// A build whose hour is over while it waits for a place fails; it is not left building for ever.
func TestNoBuildPlaceFails(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo, Repo: "acme/shop"}}}
	if err := f.store.CreateDeployment(t.Context(), &d); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='building' WHERE id=$1`, d.ID)
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if !f.s.deployer.brokeOff(late, d, "build", "no build place became free within an hour") {
		t.Fatal("not over")
	}
	got, err := f.store.GetDeployment(t.Context(), d.ID)
	if err != nil || got.Status != StatusFailed || !strings.Contains(got.StatusDetail, "within an hour") {
		t.Errorf("%s: %s, %v", got.Status, got.StatusDetail, err)
	}
}

// Code written on what somebody else replaced meanwhile is refused; without a base it is written as ever.
func TestFunctionCodeKeepsTheirs(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	sv, err := f.store.CreateService(t.Context(), NewService{ProjectID: f.project.ID, Name: "fn", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(content, base string) (int, FunctionCode) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"runtime": "bun", "base": base, "files": []map[string]string{{"path": "index.ts", "content": content}}})
		rec := f.ask(t, http.MethodPut, "/services/"+sv.ID.String()+"/code?environment="+f.env.ID.String(), string(body))
		var out FunctionCode
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, out
	}
	code, first := put("export default 1", "")
	if code != http.StatusOK {
		t.Fatalf("the first code: %d", code)
	}
	code, second := put("export default 2", first.Bundle)
	if code != http.StatusOK || second.Bundle == first.Bundle {
		t.Fatalf("a write on the newest code: %d", code)
	}
	if code, _ := put("export default 3", first.Bundle); code != http.StatusPreconditionFailed {
		t.Errorf("a write on older code: %d", code)
	}
	if code, _ := put("export default 2", first.Bundle); code != http.StatusOK {
		t.Errorf("the same code again: %d", code)
	}
	if code, _ := put("export default 4", ""); code != http.StatusOK {
		t.Errorf("a write without a base: %d", code)
	}
}

// What a request sends is a setting: a redeploy sends the one of today, and settings that become a request
// or stop being one keep nothing of what was there before (ADR 0118).
func TestRedeployARequest(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "ping", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	save := func(body string) model.ServiceConfig {
		t.Helper()
		var cfg model.ServiceConfig
		rec := f.ask(t, http.MethodPut, "/services/"+sv.ID.String()+"/config?environment="+f.env.ID.String(), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		inst, err := f.store.GetInstance(ctx, sv.ID, f.env.ID)
		if err != nil || json.Unmarshal(rec.Body.Bytes(), &cfg) != nil {
			t.Fatal(err)
		}
		if a, b := cfg.Source, inst.Config.Source; a.Image != b.Image || (a.Request == nil) != (b.Request == nil) {
			t.Errorf("answered %+v, saved %+v", a, b)
		}
		return inst.Config
	}
	deployed := func(cfg model.ServiceConfig) Deployment {
		t.Helper()
		d := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: cfg}
		if err := f.store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := f.store.ActivateDeployment(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	again := func(old Deployment, query string) (d Deployment, code int, said string) {
		t.Helper()
		rec := f.ask(t, http.MethodPost, "/deployments/"+old.ID.String()+"/redeploy"+query, ``)
		if rec.Code < 300 {
			if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
		}
		return d, rec.Code, rec.Body.String()
	}
	const scheduled = `"deploy":{"cronSchedule":"0 6 * * *"}}`
	cfg := save(`{"source":{"type":"http","image":"nginx:1.27","repo":"acme/shop","branch":"main","autoDeploy":true,"request":{"url":"https://example.com/old"}},` + scheduled)
	if s := cfg.Source; s.Image != "" || s.Repo != "" || s.Branch != "" || s.AutoDeploy || s.Request == nil {
		t.Errorf("a request keeps what was there before: %+v", s)
	}
	old := deployed(cfg)
	save(`{"source":{"type":"http","request":{"url":"https://example.com/new"}},` + scheduled)
	if d, code, said := again(old, ""); code >= 300 || d.Config.Source.Request == nil || d.Config.Source.Request.URL != "https://example.com/new" {
		t.Errorf("redeployed: %d %s", code, said)
	}
	if err := f.s.redeployActive(ctx, sv.ID, f.env.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if ds, err := f.store.DeploymentsBefore(ctx, sv.ID, f.env.ID, nil, 1); err != nil || len(ds) != 1 || ds[0].Trigger != "test" || ds[0].Config.Source.Request.URL != "https://example.com/new" {
		t.Errorf("deployed again by Servera: %+v, %v", ds, err)
	}
	// Another source is other code, which a redeploy does not bring.
	cfg = save(`{"source":{"type":"image","image":"nginx:1.27","request":{"url":"https://example.com","headers":["Authorization: s3cret"]}},` + scheduled)
	if cfg.Source.Request != nil || cfg.Source.Image != "nginx:1.27" {
		t.Errorf("an image keeps the request: %+v", cfg.Source)
	}
	if d, code, said := again(old, ""); code >= 300 || d.Config.Source.Type != model.SourceHTTP || d.Config.Source.Request.URL != "https://example.com/old" {
		t.Errorf("with an image saved: %d %s", code, said)
	}
	save(`{"source":{"type":"image","image":"nginx:1.27"}}`)
	if _, code, said := again(old, ""); code != http.StatusConflict || !strings.Contains(said, "no schedule any more") {
		t.Errorf("without a schedule: %d %s", code, said)
	}
	if d, code, said := again(old, "?rollback=true"); code >= 300 || d.Config.Deploy.CronSchedule == "" || d.Config.Source.Request.URL != "https://example.com/old" {
		t.Errorf("put back: %d %s", code, said)
	}
}
