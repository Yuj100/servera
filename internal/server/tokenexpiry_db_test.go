package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// No token outlives what made it: a provider's session gives 30 days at most, and a token gives no
// more than it has left itself, over any number of steps.
func TestTokenNoLongerThanItsMaker(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.hub = newHub(srv)
	mux := srv.routes()
	create := func(days int, auth func(*http.Request)) createTokenResponse {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/tokens", strings.NewReader(fmt.Sprintf(`{"name":"x","expiresInDays":%d}`, days)))
		req.Header.Set("Content-Type", "application/json")
		auth(req)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out createTokenResponse
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		// What is stored counts, not only what is answered.
		stored, err := store.tokenExpiry(ctx, out.ID)
		if err != nil || (stored == nil) != (out.ExpiresAt == nil) || stored != nil && stored.Sub(*out.ExpiresAt).Abs() > time.Second {
			t.Fatalf("stored %v, answered %v, %v", stored, out.ExpiresAt, err)
		}
		// The log says the same end.
		var logged *time.Time
		if err := store.db.QueryRow(ctx, `SELECT (data->>'expiresAt')::timestamptz FROM audit_log WHERE action='token.create' AND target_id=$1`, out.ID).Scan(&logged); err != nil ||
			(logged == nil) != (stored == nil) || logged != nil && logged.Sub(*stored).Abs() > time.Second {
			t.Fatalf("logged %v, stored %v, %v", logged, stored, err)
		}
		return out
	}
	bearer := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	session := func(value string) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: value}) }
	}
	if err := store.CreateSSOSession(ctx, hashToken("provider"), owner.ID, "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, hashToken("password"), owner.ID, time.Now().Add(time.Hour), "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	first := create(0, session("provider"))
	if first.ExpiresAt == nil || time.Until(*first.ExpiresAt) > providerTokenTTL {
		t.Fatalf("a provider's session made a token until %v", first.ExpiresAt)
	}
	second := create(0, bearer(first.Token))
	third := create(3650, bearer(second.Token))
	for _, tok := range []createTokenResponse{second, third} {
		if tok.ExpiresAt == nil || tok.ExpiresAt.After(first.ExpiresAt.Add(time.Second)) {
			t.Errorf("a token until %v made one until %v", first.ExpiresAt, tok.ExpiresAt)
		}
	}
	if short := create(1, bearer(first.Token)); short.ExpiresAt == nil || time.Until(*short.ExpiresAt) > 24*time.Hour {
		t.Errorf("a shorter one was asked for, got %v", short.ExpiresAt)
	}

	// Without an end of its own, a password's session and its tokens set none.
	forever := create(0, session("password"))
	if forever.ExpiresAt != nil {
		t.Errorf("a password's session capped a token at %v", forever.ExpiresAt)
	}
	if next := create(0, bearer(forever.Token)); next.ExpiresAt != nil {
		t.Errorf("a token without an end capped another at %v", next.ExpiresAt)
	}
}
