package server

import (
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
