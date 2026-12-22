package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A CLI login is approved in the dashboard or on a paired phone, never with another API token;
// approved on a phone, its token lasts no longer than the phone's.
func TestCLILoginFromPhone(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		cfg: Config{Version: "v-test", PanelDomain: "servera.test"}, cli: &cliLogins{byCode: map[string]*cliLogin{}}}
	mux := s.routes()

	phoneExpires := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	devTok, devHash := newToken(tokenPrefix)
	code := pairingCode()
	if err := store.createDevicePairing(ctx, owner.ID, hashToken(code), &phoneExpires); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.pairDevice(ctx, hashToken(code), devHash, devTok[:8], "Phone", "iPhone"); err != nil {
		t.Fatal(err)
	}
	apiTok, apiHash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "script", apiHash, apiTok[:8]); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, tok string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	start := func() cliLoginStartResponse {
		t.Helper()
		rec := call(http.MethodPost, "/api/v1/cli/login", "", map[string]string{"client": "laptop.local", "agent": "Claude Code"})
		var out cliLoginStartResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusCreated || err != nil {
			t.Fatalf("start: %d %s", rec.Code, rec.Body)
		}
		return out
	}

	login := start()
	if rec := call(http.MethodGet, "/api/v1/cli/login-info?code="+login.UserCode, devTok, nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"client":"laptop"`) {
		t.Fatalf("the phone reads what it approves: %d %s", rec.Code, rec.Body)
	}
	approve := map[string]any{"userCode": login.UserCode, "approve": true}
	if rec := call(http.MethodPost, "/api/v1/cli/login/approve", apiTok, approve); rec.Code != http.StatusForbidden {
		t.Fatalf("an API token approved a CLI login: %d", rec.Code)
	}
	if rec := call(http.MethodPost, "/api/v1/cli/login/approve", devTok, approve); rec.Code != http.StatusNoContent {
		t.Fatalf("the phone approves: %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/v1/cli/login/approve", devTok, approve); rec.Code != http.StatusNotFound {
		t.Fatalf("approved twice: %d", rec.Code)
	}
	rec := call(http.MethodGet, "/api/v1/cli/login/"+login.DeviceCode, "", nil)
	var got cliLoginToken
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || got.Token == "" {
		t.Fatalf("the CLI gets its token: %d %s", rec.Code, rec.Body)
	}
	var name string
	var expires *time.Time
	if err := store.db.QueryRow(ctx, `SELECT name, expires_at FROM api_tokens WHERE token_hash=$1`, hashToken(got.Token)).Scan(&name, &expires); err != nil {
		t.Fatal(err)
	}
	if name != "Claude Code on laptop" {
		t.Errorf("the token is named %q, not after the agent that signed in", name)
	}
	if expires == nil || expires.After(phoneExpires.Add(time.Second)) {
		t.Fatalf("the CLI's token outlives the phone's: %v, phone %v", expires, phoneExpires)
	}

	denied := start()
	if rec := call(http.MethodPost, "/api/v1/cli/login/approve", devTok, map[string]any{"userCode": denied.UserCode}); rec.Code != http.StatusNoContent {
		t.Fatalf("the phone denies: %d", rec.Code)
	}
	if rec := call(http.MethodGet, "/api/v1/cli/login/"+denied.DeviceCode, "", nil); rec.Code == http.StatusOK {
		t.Fatalf("a denied login got a token: %s", rec.Body)
	}
}
