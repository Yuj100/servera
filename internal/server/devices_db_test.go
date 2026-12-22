package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A phone pairs from a QR code the dashboard shows (ADR 0075): only a dashboard session makes
// one, a code works once and only in time, and the device token is listed, revoked and signed out
// with the account.
func TestDevicePairing(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		cfg: Config{Version: "v-test", PanelDomain: "servera.test"}}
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
		if auth != nil {
			auth(req)
		}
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
	newCode := func() string {
		t.Helper()
		rec := call(http.MethodPost, "/api/v1/account/devices/pairing", "", asSession)
		if rec.Code != http.StatusCreated {
			t.Fatalf("pairing: %d %s", rec.Code, rec.Body.String())
		}
		var out devicePairingResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.QR, "<svg") {
			t.Fatalf("no QR code: %.40s", out.QR)
		}
		link, err := url.Parse(out.Link)
		if err != nil || link.Scheme != "servera" || link.Host != "pair" {
			t.Fatalf("link %q: %v", out.Link, err)
		}
		q := link.Query()
		if q.Get("url") != s.publicURL() {
			t.Errorf("link names %q, want %q", q.Get("url"), s.publicURL())
		}
		if _, err := uuid.Parse(q.Get("id")); err != nil {
			t.Errorf("installation id %q: %v", q.Get("id"), err)
		}
		return q.Get("code")
	}
	pair := func(code string) (*httptest.ResponseRecorder, pairDeviceResponse) {
		t.Helper()
		rec := call(http.MethodPost, "/api/v1/devices/pair", `{"code":"`+code+`","name":"Owner's iPhone","model":"iPhone 17 Pro"}`, nil)
		var out pairDeviceResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// An API token cannot hand out a phone's token: only the dashboard can.
	if rec := call(http.MethodPost, "/api/v1/account/devices/pairing", "", bearer(apiToken)); rec.Code != http.StatusForbidden {
		t.Fatalf("pairing with an API token: %d", rec.Code)
	}

	code := newCode()
	rec, paired := pair(code)
	if rec.Code != http.StatusCreated || !strings.HasPrefix(paired.Token, tokenPrefix) || paired.Version != "v-test" {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body.String())
	}
	install, err := store.InstallationID(ctx)
	if err != nil || install != paired.InstallationID {
		t.Fatalf("installation id %v, paired with %v (%v)", install, paired.InstallationID, err)
	}
	// The code works once.
	if rec, _ := pair(code); rec.Code != http.StatusNotFound {
		t.Fatalf("second use of a code: %d", rec.Code)
	}

	// The phone's token works, and the phone is listed with the devices, not the API tokens.
	rec = call(http.MethodGet, "/api/v1/account/devices", "", bearer(paired.Token))
	var devices []Device
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &devices) != nil || len(devices) != 1 ||
		devices[0].Model != "iPhone 17 Pro" || devices[0].ID != paired.DeviceID {
		t.Fatalf("devices: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "/api/v1/tokens", "", asSession)
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || strings.Contains(string(body), paired.DeviceID.String()) || !strings.Contains(string(body), "script") {
		t.Fatalf("API tokens list the phone or lost the script's token: %s", body)
	}

	// A code out of time, or of an account deactivated since, gives nothing.
	late := pairingCode()
	if _, err := store.db.Exec(ctx, `INSERT INTO device_pairings (code_hash,user_id,expires_at) VALUES ($1,$2,now() - interval '1 second')`,
		hashToken(late), owner.ID); err != nil {
		t.Fatal(err)
	}
	if rec, _ := pair(late); rec.Code != http.StatusNotFound {
		t.Fatalf("expired code: %d", rec.Code)
	}
	code = newCode()
	if _, err := store.db.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	if rec, _ := pair(code); rec.Code != http.StatusNotFound {
		t.Fatalf("code of a deactivated account: %d", rec.Code)
	}
	if _, err := store.db.Exec(ctx, `UPDATE users SET disabled_at=NULL WHERE id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}

	// Unpairing stops the phone's token at once.
	if rec := call(http.MethodDelete, "/api/v1/account/devices/"+paired.DeviceID.String(), "", asSession); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodGet, "/api/v1/account/devices", "", bearer(paired.Token)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked phone still gets in: %d", rec.Code)
	}

	// Signing the account out everywhere (a password reset) takes its phones too.
	_, again := pair(newCode())
	if _, err := ResetPassword(ctx, store, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodGet, "/api/v1/account/devices", "", bearer(again.Token)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a phone outlived signing out everywhere: %d", rec.Code)
	}
}
