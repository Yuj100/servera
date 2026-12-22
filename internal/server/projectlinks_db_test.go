package server

import (
	"log/slog"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// The projects page's lines follow the variables, and are read again only when something changed.
func TestProjectLinks(t *testing.T) {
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
	empty, _, err := store.CreateProject(ctx, workspace.ID, "Empty", "")
	if err != nil {
		t.Fatal(err)
	}
	service := func(name, kind string, x, y float64) Service {
		t.Helper()
		sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: name, Kind: kind, CanvasX: x, CanvasY: y, Placed: true})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	web, db := service("web", "app", 0, 0), service("postgres", "database", 40, 420)
	if err := store.UpdateInstanceConfig(ctx, web.ID, env.ID, model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "docker.io/library/nginx:1"}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	links := func() []ProjectLink {
		all := s.projectLinks(ctx, []Project{p, empty})
		if all[empty.ID] == nil || len(all[empty.ID]) != 0 {
			t.Fatalf("an empty project's links: %v, want an empty list", all[empty.ID])
		}
		return all[p.ID]
	}
	if got := links(); len(got) != 0 {
		t.Fatalf("links before any variable: %v", got)
	}
	set := func(kv map[string]string, remove ...string) {
		t.Helper()
		if err := store.UpsertVariables(ctx, p.ID, env.ID, &web.ID, kv, remove); err != nil {
			t.Fatal(err)
		}
	}
	set(map[string]string{"DATABASE_URL": "${{postgres.DATABASE_URL}}"})
	if got := links(); len(got) != 1 || got[0] != (ProjectLink{From: web.ID, To: db.ID}) {
		t.Fatalf("links after a reference: %v", got)
	}
	if s.links.byProject[p.ID].state == "" || len(links()) != 1 {
		t.Fatal("the links were not kept")
	}
	set(map[string]string{"DATABASE_URL": "elsewhere"})
	if got := links(); len(got) != 0 {
		t.Fatalf("links after the value changed: %v", got)
	}
	set(map[string]string{"HOST": "postgres.servera.internal"}, "DATABASE_URL")
	if got := links(); len(got) != 1 {
		t.Fatalf("links after a private name: %v", got)
	}
	got := store.ProjectPreviews(ctx)[p.ID]
	if len(got) != 2 || got[0].Image != "docker.io/library/nginx:1" || got[1].Image != "" {
		t.Fatalf("a preview without its image has another logo on the projects page: %+v", got)
	}
	if got[1].CanvasX != 40 || got[1].CanvasY != 420 || got[1].Volume {
		t.Fatalf("previews %+v", got)
	}
	volume, err := store.CreateVolume(ctx, p.ID, env.ID, db.ID, "pgdata", "/var/lib/postgresql")
	if err != nil {
		t.Fatal(err)
	}
	got = store.ProjectPreviews(ctx)[p.ID]
	want := VolumePreview{ID: volume.ID, Name: "pgdata", EnvironmentID: env.ID}
	if got[0].Volume || !got[1].Volume || len(got[1].Volumes) != 1 || got[1].Volumes[0] != want {
		t.Fatalf("previews with a volume %+v", got)
	}
}
