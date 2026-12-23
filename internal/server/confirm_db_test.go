package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A paired app reaches the settings that otherwise need the dashboard once it confirms the
// account's password, for ten minutes (ADR 0079). Other API tokens never do.
func TestDeviceConfirmation(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	const password = "correct-horse-battery"
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword(password))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		accountLimiter: newLimiter(100, time.Minute), cfg: Config{Version: "v-test", PanelDomain: "servera.test"}}
	mux := s.routes()

	sess := "session-" + uuid.NewString()
	if err := store.CreateSession(ctx, hashToken(sess), owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	apiToken, apiHash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "script", apiHash, apiToken[:8]); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, auth func(*http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		auth(req)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	asSession := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		r.Header.Set("Origin", "http://"+r.Host)
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	pairFrom := func(auth func(*http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		return call(http.MethodPost, "/api/v1/account/devices/pairing", "", auth)
	}
	pair := func(rec *httptest.ResponseRecorder) pairDeviceResponse {
		t.Helper()
		var p devicePairingResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		link, _ := url.Parse(p.Link)
		out := call(http.MethodPost, "/api/v1/devices/pair", `{"code":"`+link.Query().Get("code")+`","name":"Mac","model":"MacBook Pro"}`, func(*http.Request) {})
		var d pairDeviceResponse
		if out.Code != http.StatusCreated || json.Unmarshal(out.Body.Bytes(), &d) != nil {
			t.Fatalf("pair: %d %s", out.Code, out.Body.String())
		}
		return d
	}
	errCode := func(rec *httptest.ResponseRecorder) string {
		var e apiError
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return e.Code
	}

	rec := pairFrom(asSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("pairing from the dashboard: %d %s", rec.Code, rec.Body.String())
	}
	app := pair(rec)

	// Without a confirmation the app is told to confirm; a script's token is told no.
	if rec := pairFrom(bearer(app.Token)); rec.Code != http.StatusForbidden || errCode(rec) != codeConfirmIdentity {
		t.Fatalf("unconfirmed app: %d %s", rec.Code, rec.Body.String())
	}
	if rec := pairFrom(bearer(apiToken)); rec.Code != http.StatusForbidden || errCode(rec) == codeConfirmIdentity {
		t.Fatalf("API token: %d %s", rec.Code, rec.Body.String())
	}

	// What checks the password itself, or gives nothing away, needs no confirmation from the app.
	if rec := call(http.MethodGet, "/api/v1/me/security", "", bearer(app.Token)); rec.Code != http.StatusOK {
		t.Fatalf("security from the app: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodGet, "/api/v1/me/security", "", bearer(apiToken)); rec.Code != http.StatusForbidden {
		t.Fatalf("security from an API token: %d", rec.Code)
	}

	// Only an app confirms, and only with the right password.
	if rec := call(http.MethodPost, "/api/v1/me/confirm", `{"password":"`+password+`"}`, asSession); rec.Code != http.StatusForbidden {
		t.Fatalf("confirm from the dashboard: %d", rec.Code)
	}
	if rec := call(http.MethodPost, "/api/v1/me/confirm", `{"password":"`+password+`"}`, bearer(apiToken)); rec.Code != http.StatusForbidden {
		t.Fatalf("confirm from an API token: %d", rec.Code)
	}
	if rec := call(http.MethodPost, "/api/v1/me/confirm", `{"password":"wrong"}`, bearer(app.Token)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	rec = call(http.MethodPost, "/api/v1/me/confirm", `{"password":"`+password+`"}`, bearer(app.Token))
	var conf confirmResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &conf) != nil || time.Until(conf.Until) < 9*time.Minute {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}

	// Confirmed, the app pairs another; that one lasts no longer than the app's own token.
	appExpiry := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	if _, err := store.db.Exec(ctx, `UPDATE api_tokens SET expires_at=$2 WHERE id=$1`, app.DeviceID, appExpiry); err != nil {
		t.Fatal(err)
	}
	rec = pairFrom(bearer(app.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("confirmed app pairing: %d %s", rec.Code, rec.Body.String())
	}
	second := pair(rec)
	if got, err := store.tokenExpiry(ctx, second.DeviceID); err != nil || got == nil || got.After(appExpiry) {
		t.Fatalf("an app's pairing outlives it: %v, app until %v", got, appExpiry)
	}

	// The second app is not confirmed by the first one's confirmation.
	if rec := pairFrom(bearer(second.Token)); rec.Code != http.StatusForbidden {
		t.Fatalf("second app borrowed the confirmation: %d", rec.Code)
	}

	// The confirmation lapses.
	if _, err := store.db.Exec(ctx, `UPDATE api_tokens SET confirmed_at=now() - interval '11 minutes' WHERE id=$1`, app.DeviceID); err != nil {
		t.Fatal(err)
	}
	if rec := pairFrom(bearer(app.Token)); rec.Code != http.StatusForbidden || errCode(rec) != codeConfirmIdentity {
		t.Fatalf("lapsed confirmation: %d %s", rec.Code, rec.Body.String())
	}

	// Signing out every dashboard session from the app leaves the app signed in.
	if rec := call(http.MethodDelete, "/api/v1/me/sessions/others", "", bearer(app.Token)); rec.Code != http.StatusNoContent {
		t.Fatalf("sign out others from the app: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodGet, "/api/v1/me", "", asSession); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a dashboard session survived: %d", rec.Code)
	}
	if rec := call(http.MethodGet, "/api/v1/me", "", bearer(app.Token)); rec.Code != http.StatusOK {
		t.Fatalf("the app signed itself out: %d", rec.Code)
	}

	// An account with no password, through an identity provider, is sent to the dashboard.
	if _, err := store.db.Exec(ctx, `UPDATE users SET password_hash='' WHERE id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodPost, "/api/v1/me/confirm", `{"password":""}`, bearer(app.Token)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "open the dashboard") {
		t.Fatalf("confirm without a password: %d %s", rec.Code, rec.Body.String())
	}
}
