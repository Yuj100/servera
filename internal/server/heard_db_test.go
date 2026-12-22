package server

import (
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

// An alert is heard when a webhook of its project or a notification channel takes it: one that is
// on, for this event, and for this environment or project.
func TestHeard(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, ws.ID, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	ev := &Event{Type: EventMonitorTriggered, projectID: p.ID, Environment: &eventRef{ID: env.ID}}
	want := func(what string, want bool) {
		t.Helper()
		if got, err := s.heard(ctx, ev); err != nil || got != want {
			t.Errorf("%s: heard %v (%v), want %v", what, got, err, want)
		}
	}
	want("nobody listens", false)

	hook := func(w Webhook) Webhook {
		t.Helper()
		w, err := store.CreateWebhook(ctx, p.ID, w, "https://hooks.example.com/x", "secret")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	hook(Webhook{Name: "deploys", Events: []string{EventDeploymentFailed}})
	hook(Webhook{Name: "elsewhere", Events: []string{EventMonitorTriggered}, EnvironmentIDs: []uuid.UUID{uuid.New()}})
	want("webhooks for other events and environments", false)
	ops := hook(Webhook{Name: "ops", Events: []string{EventMonitorTriggered}, EnvironmentIDs: []uuid.UUID{env.ID}})
	want("a webhook for it", true)
	ops.Enabled = false
	if err := store.UpdateWebhook(ctx, ops, ""); err != nil {
		t.Fatal(err)
	}
	want("a paused webhook", false)

	channel := func(projects []uuid.UUID) {
		t.Helper()
		if _, err := store.SaveChannel(ctx, NotificationChannel{ID: uuid.New(), Name: "ops", Kind: "slack", Enabled: true, Events: []string{EventMonitorTriggered}, Projects: projects}); err != nil {
			t.Fatal(err)
		}
	}
	channel([]uuid.UUID{uuid.New()})
	want("a channel of another project", false)
	channel(nil)
	want("a channel for every project", true)
}
