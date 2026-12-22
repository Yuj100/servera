package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Point-in-time recovery turned off waits for a deploy: the canvas counts it as a change, as the
// service does, and discarding the changes turns it on again.
func TestPITRChangeWaitsAndIsDiscarded(t *testing.T) {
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
	db, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "db", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.ServiceConfig{}
	cfg.Source.Type, cfg.Source.Image = model.SourceImage, "postgres:16"
	cfg.Backup.Schedule = "17 3 * * *"
	if err := store.UpdateInstanceConfig(ctx, db.ID, env.ID, cfg); err != nil {
		t.Fatal(err)
	}
	dep := Deployment{ServiceID: db.ID, EnvironmentID: env.ID, Trigger: "manual", Config: cfg}
	if err := store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeploymentStatus(ctx, dep.ID, StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, hub: newHub(nil)}
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	mux := srv.routes()
	body := ""
	call := func(method, path string, out any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path+"?environment="+env.ID.String(), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	waiting := func(what string, want int) {
		t.Helper()
		var canvas struct {
			Services []canvasService `json:"services"`
		}
		call(http.MethodGet, "/projects/"+p.ID.String()+"/canvas", &canvas)
		if len(canvas.Services) != 1 {
			t.Fatalf("%s: %d services", what, len(canvas.Services))
		}
		if n := canvas.Services[0]; n.SettingsChanged != (want > 0) || n.Changes != want {
			t.Errorf("%s: the canvas says changed %v, %d changes, want %d", what, n.SettingsChanged, n.Changes, want)
		}
		var c ServiceChanges
		call(http.MethodGet, "/services/"+db.ID.String()+"/changes", &c)
		if slices.Contains(c.Settings, changeBackup) != (want > 0) {
			t.Errorf("%s: the service says %v", what, c.Settings)
		}
	}
	set := func(edit func(*model.ServiceConfig)) {
		t.Helper()
		now := cfg
		edit(&now)
		if err := store.UpdateInstanceConfig(ctx, db.ID, env.ID, now); err != nil {
			t.Fatal(err)
		}
	}
	waiting("nothing changed", 0)
	set(func(c *model.ServiceConfig) { c.Backup.Schedule, c.Backup.PITRDays = "0 * * * *", 3 })
	waiting("what applies by itself", 0)
	off := false
	set(func(c *model.ServiceConfig) { c.Backup.Schedule, c.Backup.PITR = "0 * * * *", &off })
	waiting("point-in-time recovery off", 1)
	var left ServiceChanges
	call(http.MethodPost, "/services/"+db.ID.String()+"/changes/discard", &left)
	if len(left.Settings) != 0 {
		t.Errorf("after discarding: %v", left.Settings)
	}
	waiting("discarded", 0)
	if inst, err := store.GetInstance(ctx, db.ID, env.ID); err != nil || !inst.Config.Backup.PITROn() || inst.Config.Backup.Schedule != "0 * * * *" {
		t.Errorf("kept %+v, %v", inst.Config.Backup, err)
	}

	// Each of the two put back alone leaves the other waiting.
	set(func(c *model.ServiceConfig) {
		c.Backup.PITR = &off
		c.Database = &model.DatabaseConfig{Extensions: []string{"timescaledb"}}
	})
	for _, c := range []struct{ path, left string }{{"database", "backup"}, {"backup", ""}} {
		body = `{"paths":["` + c.path + `"]}`
		left = ServiceChanges{}
		call(http.MethodPost, "/services/"+db.ID.String()+"/changes/discard", &left)
		if got := left.count(); got != min(len(c.left), 1) || c.left != "" && string(left.Settings[0]) != c.left {
			t.Errorf("after putting %s back: %v", c.path, left.Settings)
		}
	}
}
