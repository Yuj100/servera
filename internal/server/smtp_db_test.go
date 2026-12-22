package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The email server goes with its password, but not from under a channel.
func TestDeleteSMTP(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, ask := t.Context(), f.signedIn(t)
	if err := f.s.saveSealed(ctx, settingSMTP, smtpSettings{Host: "smtp.example.com", Port: 587, From: "servera@example.com", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	c, err := f.store.SaveChannel(ctx, NotificationChannel{ID: uuid.New(), Name: "On call", Kind: "email", Events: []string{EventMonitorTriggered}})
	if err != nil {
		t.Fatal(err)
	}
	stored := func() bool {
		ok, err := f.s.loadSealed(ctx, settingSMTP, &smtpSettings{})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if w := ask(ctx, http.MethodDelete, "/settings/smtp", ""); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "On call") || !stored() {
		t.Errorf("under a channel: %d %s", w.Code, w.Body)
	}
	f.exec(t, `DELETE FROM notification_channels WHERE id=$1`, c.ID)
	if w := ask(ctx, http.MethodDelete, "/settings/smtp", ""); w.Code != http.StatusNoContent || stored() {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
