package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// A member's token, as an agent gets, deploys and changes settings but cannot thin out what a
// database can be recovered from.
func TestMemberCannotWeakenBackups(t *testing.T) {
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
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "postgres:18"}, Backup: model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14}}
	db, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "postgres", Kind: "database", Template: "postgres", Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	token := func(role string) string {
		full, hash := newToken(tokenPrefix)
		if _, err := store.CreateAPIToken(ctx, owner.ID, role, hash, full[:8]); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(ctx, `UPDATE api_tokens SET role=$2 WHERE token_hash=$1`, hash, role); err != nil {
			t.Fatal(err)
		}
		return full
	}
	member, admin := token("member"), token("admin")
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v-test", PanelDomain: "servera.test"}}
	s.hub = newHub(s)
	mux := s.routes()
	put := func(tok string, b model.BackupConfig) *httptest.ResponseRecorder {
		t.Helper()
		next := cfg
		next.Backup = b
		raw, _ := json.Marshal(next)
		req := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/v1/services/"+db.ID.String()+"/config?environment="+env.ID.String(), strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	kept := func() model.BackupConfig {
		t.Helper()
		inst, err := store.GetInstance(ctx, db.ID, env.ID)
		if err != nil {
			t.Fatal(err)
		}
		return inst.Config.Backup
	}
	off := false
	for name, b := range map[string]model.BackupConfig{
		"no schedule":     {RetentionDays: 14},
		"kept for a day":  {Schedule: "0 3 * * *", RetentionDays: 1},
		"no recovery":     {Schedule: "0 3 * * *", RetentionDays: 14, PITR: &off},
		"a day to go to":  {Schedule: "0 3 * * *", RetentionDays: 14, PITRDays: 1},
		"never test them": {Schedule: "0 3 * * *", RetentionDays: 14, DrillIntervalDays: -1},
	} {
		if rec := put(member, b); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "project admin") {
			t.Errorf("%s by a member: %d %s", name, rec.Code, rec.Body.String())
		}
		if got := kept(); got.Schedule != "0 3 * * *" || got.RetentionDays != 14 || got.PITR != nil {
			t.Fatalf("%s by a member was kept: %+v", name, got)
		}
	}
	if rec := put(member, model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 30}); rec.Code != http.StatusOK {
		t.Fatalf("a member keeps backups longer: %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(admin, model.BackupConfig{Schedule: "0 3 * * *", RetentionDays: 7}); rec.Code != http.StatusOK {
		t.Fatalf("an admin keeps them shorter: %d %s", rec.Code, rec.Body.String())
	}
}
