package server

import "testing"

// A service's icon can be chosen, survives a rename and a move on the canvas, and can go back to the
// logo of what the service runs.
func TestServiceIcon(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := store.CreateProject(ctx, ws.ID, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	logo, automatic, x := "redis", "", 40.0
	for _, step := range []struct {
		what, name string
		icon       *string
		x          *float64
		want       string
	}{
		{"chosen", "", &logo, nil, "redis"},
		{"renamed", "backend", nil, nil, "redis"},
		{"moved", "", nil, &x, "redis"},
		{"automatic again", "", &automatic, nil, ""},
	} {
		if err := store.UpdateService(ctx, sv.ID, step.name, step.icon, step.x, step.x); err != nil {
			t.Fatal(err)
		}
		got, err := store.GetService(ctx, sv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Icon != step.want {
			t.Errorf("%s: icon %q, want %q", step.what, got.Icon, step.want)
		}
	}
}
