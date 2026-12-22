package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Two settings of one service that change at the same moment both stay: each change reads what the
// other saved. An extension leaves the pooler as it is, and one that fails saves nothing.
func TestChangeInstanceConfig(t *testing.T) {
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
	db, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "db", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store}

	if _, err := store.ChangeInstanceConfig(ctx, db.ID, env.ID, func(cfg *model.ServiceConfig) error {
		cfg.Database = &model.DatabaseConfig{Pooling: &model.PoolingConfig{Enabled: true, PoolSize: 7}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	names := []string{"citext", "hstore", "ltree", "pg_trgm", "postgis", "unaccent", "vector"}
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Go(func() {
			if _, err := s.declareExtension(ctx, db, env.ID, name, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	inst, err := store.GetInstance(ctx, db.ID, env.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := inst.Config.Database; !got.PoolOn() || got.PoolSize() != 7 || fmt.Sprint(got.Extensions) != fmt.Sprint(names) {
		t.Errorf("after %d extensions at once: %+v, pooler %+v", len(names), got, got.Pooling)
	}

	for _, name := range names {
		if _, err := s.declareExtension(ctx, db, env.ID, name, false); err != nil {
			t.Fatal(err)
		}
	}
	if inst, err = store.GetInstance(ctx, db.ID, env.ID); err != nil || !inst.Config.Database.PoolOn() {
		t.Errorf("the last extension took the pooler with it: %+v (%v)", inst.Config.Database, err)
	}

	refused := errors.New("refused")
	if _, err := store.ChangeInstanceConfig(ctx, db.ID, env.ID, func(cfg *model.ServiceConfig) error {
		cfg.Database = nil
		return refused
	}); !errors.Is(err, refused) {
		t.Errorf("a refused change answers %v", err)
	}
	if inst, err = store.GetInstance(ctx, db.ID, env.ID); err != nil || !inst.Config.Database.PoolOn() {
		t.Errorf("a refused change was saved: %+v (%v)", inst.Config.Database, err)
	}
	if _, err := store.ChangeInstanceConfig(ctx, p.ID, env.ID, func(*model.ServiceConfig) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("a service that is not there answers %v", err)
	}
}

// Who saves settings that were read before somebody else saved other ones is told to read again, and
// undoes nothing. A client that does not say what it read saves as before.
func TestPutConfigRefusesStaleSettings(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	call := f.signedIn(t)
	ctx := t.Context()
	path := "/services/" + f.service.ID.String() + "/config?environment=" + f.env.ID.String()
	read := call(ctx, "GET", path, "")
	state := read.Header().Get(settingsHeader)
	if read.Code != 200 || state == "" {
		t.Fatalf("read answers %d, state %q", read.Code, state)
	}
	put := func(state string, replicas int, start string) int {
		t.Helper()
		var cfg model.ServiceConfig
		if err := json.Unmarshal(read.Body.Bytes(), &cfg); err != nil {
			t.Fatal(err)
		}
		cfg.Deploy.Replicas, cfg.Deploy.StartCommand = replicas, start
		raw, _ := json.Marshal(cfg)
		return call(ctx, "PUT", path, string(raw), settingsHeader, state).Code
	}
	if got := put(state, 3, ""); got != 200 {
		t.Fatalf("the first save answers %d", got)
	}
	if got := put(state, 1, "./run"); got != 412 {
		t.Fatalf("a save of settings that are not current answers %d, want 412", got)
	}
	inst, err := f.store.GetInstance(ctx, f.service.ID, f.env.ID)
	if err != nil || inst.Config.Deploy.Replicas != 3 || inst.Config.Deploy.StartCommand != "" {
		t.Errorf("after the refused save: %+v (%v)", inst.Config.Deploy, err)
	}
	if got := put("", 2, "./run"); got != 200 {
		t.Errorf("a client that names no state answers %d", got)
	}
}

// The hours an image may update itself in go with the image: the next one does not take them over.
func TestAnImagesUpdateWindowGoesWithIt(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	call := f.signedIn(t)
	ctx := t.Context()
	put := func(source string) *model.UpdateWindow {
		t.Helper()
		if got := call(ctx, "PUT", "/services/"+f.service.ID.String()+"/config?environment="+f.env.ID.String(), `{"source":`+source+`}`); got.Code != 200 {
			t.Fatalf("%s answers %d: %s", source, got.Code, got.Body)
		}
		inst, err := f.store.GetInstance(ctx, f.service.ID, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		return inst.Config.Source.AutoUpdate
	}
	const window = `"autoUpdate":{"startHour":3,"endHour":5}`
	if w := put(`{"type":"image","image":"nginx:1",` + window + `}`); w == nil || w.StartHour != 3 {
		t.Fatalf("the image's window: %+v", w)
	}
	if w := put(`{"type":"","image":"",` + window + `}`); w != nil {
		t.Errorf("without the image the window stays: %+v", w)
	}
}
