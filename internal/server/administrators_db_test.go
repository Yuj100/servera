package server

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/netguard"
)

// The administrators of an installation (ADR 0128): who may add and remove them, and that one who can sign
// in without an identity provider always remains.
func TestAdministrators(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	const password = "correct-horse-battery"
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword(password))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := store.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person := func(email, hash string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id,email,name,password_hash) VALUES ($1,$2,'',$3)`, id, email, hash)
		return id
	}
	carol, sso := person("carol@example.com", hashPassword(password)), person("sso@example.com", "")
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute), accountLimiter: newLimiter(100, time.Minute)}
	srv.cfg.PanelDomain = "panel.example.com"
	mux := srv.routes()
	session := func(uid uuid.UUID) func(*http.Request) {
		tok, hash := newToken("s_")
		if err := store.CreateSession(ctx, hash, uid, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: tok}) }
	}
	call := func(as func(*http.Request), method string, uid uuid.UUID, body string) (int, string) {
		t.Helper()
		path := "/api/v1/settings/administrators"
		if uid != uuid.Nil {
			path += "/" + uid.String()
		}
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		as(req)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	want := func(what string, as func(*http.Request), method string, uid uuid.UUID, body string, code int) string {
		t.Helper()
		got, out := call(as, method, uid, body)
		if got != code {
			t.Fatalf("%s: %d, want %d: %s", what, got, code, out)
		}
		return out
	}
	admin := func(uid uuid.UUID) bool {
		t.Helper()
		ok, err := store.IsAdmin(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	asOwner, asCarol, confirmed := session(owner.ID), session(carol), `{"password":"`+password+`"}`
	tok, th := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "cli", th, tok[:8]); err != nil {
		t.Fatal(err)
	}
	asToken := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }

	want("an API token adds", asToken, http.MethodPut, carol, confirmed, http.StatusForbidden)
	want("somebody else makes themselves one", asCarol, http.MethodPut, carol, confirmed, http.StatusForbidden)
	want("somebody else looks", asCarol, http.MethodGet, uuid.Nil, "", http.StatusForbidden)
	if code, _ := call(asOwner, http.MethodPut, carol, `{}`); code < 400 || admin(carol) {
		t.Fatalf("without the password: %d", code)
	}
	want("nobody", asOwner, http.MethodPut, uuid.New(), confirmed, http.StatusNotFound)
	want("the last one", asOwner, http.MethodDelete, owner.ID, "", http.StatusConflict)

	// Somebody who signs in only through a provider may be one, but does not count as the one who remains.
	want("add", asOwner, http.MethodPut, sso, confirmed, http.StatusNoContent)
	want("the last with a password", asOwner, http.MethodDelete, owner.ID, "", http.StatusConflict)
	var list administratorsResponse
	if err := json.Unmarshal([]byte(want("list", asOwner, http.MethodGet, uuid.Nil, "", http.StatusOK)), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Administrators) != 2 || len(list.People) != 1 || list.People[0].UserID != carol {
		t.Fatalf("list: %+v", list)
	}
	for _, p := range list.Administrators {
		if p.Needed != (p.UserID == owner.ID) {
			t.Errorf("%s needed: %v", p.Email, p.Needed)
		}
	}
	// A passkey counts, where the dashboard still is.
	exec(`INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags) VALUES ($1,$2,'\x01','\x01','old.example.com','key',5)`, uuid.New(), sso)
	want("a passkey of an old address", asOwner, http.MethodDelete, owner.ID, "", http.StatusConflict)
	exec(`UPDATE passkeys SET host='panel.example.com'`)
	want("a passkey", asOwner, http.MethodDelete, owner.ID, "", http.StatusNoContent)
	want("at once", asOwner, http.MethodGet, uuid.Nil, "", http.StatusForbidden)

	// The server's own command brings them back.
	if pw, err := MakeAdministrator(ctx, store, "owner@example.com"); err != nil || !pw || !admin(owner.ID) {
		t.Fatalf("make-admin: %v %v", pw, err)
	}
	if _, err := MakeAdministrator(ctx, store, "owner@example.com"); err == nil {
		t.Error("make-admin twice says nothing")
	}

	// A provider ends one while another remains, and what it activates again is an ordinary account.
	prov := SignInProvider{Name: "Acme ID"}
	if err := srv.scimSetActive(ctx, prov, sso, false); err != nil {
		t.Fatal(err)
	}
	want("a deactivated account", asOwner, http.MethodPut, sso, confirmed, http.StatusConflict)
	if err := srv.scimSetActive(ctx, prov, sso, true); err != nil || admin(sso) {
		t.Fatalf("activated again: %v, admin %v", err, admin(sso))
	}
	if err := srv.scimSetActive(ctx, prov, owner.ID, false); !errors.Is(err, errLastAdministrator) || !admin(owner.ID) {
		t.Fatalf("the last one deactivated: %v", err)
	}

	// Two who take the role from each other at the same moment leave one of them.
	want("add", asOwner, http.MethodPut, carol, confirmed, http.StatusNoContent)
	for range 10 {
		exec(`UPDATE users SET admin=true WHERE id = ANY($1)`, []uuid.UUID{owner.ID, carol})
		var wg sync.WaitGroup
		for _, uid := range []uuid.UUID{owner.ID, carol} {
			wg.Go(func() { _, _ = store.endAdministrator(ctx, uid, srv.passkeyHosts(), false) })
		}
		wg.Wait()
		if admin(owner.ID) == admin(carol) {
			t.Fatalf("after removing each other: %v %v", admin(owner.ID), admin(carol))
		}
	}
	var logged int
	if err := store.db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'signin.administrator.%'`).Scan(&logged); err != nil || logged != 5 {
		t.Errorf("activity: %d entries, %v", logged, err)
	}
}

// Adding and removing reach the installation's channels and the other administrators' phones, and no phone
// of somebody who is none.
func TestAdministratorsAreAnnounced(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute), accountLimiter: newLimiter(100, time.Minute),
		cfg:      Config{Version: "v-test", PanelDomain: "servera.test", AllowPrivateDestinations: true},
		outbound: netguard.Client(5*time.Second, true, false)}
	person := func(name string, admin bool) (uuid.UUID, *fakeRelay) {
		t.Helper()
		id := uuid.New()
		if _, err := store.db.Exec(ctx, `INSERT INTO users (id,email,name,password_hash,admin) VALUES ($1,$2,$3,'x',$4)`, id, name+"@example.com", name, admin); err != nil {
			t.Fatal(err)
		}
		key, _ := ecdh.X25519().GenerateKey(rand.Reader)
		relay := &fakeRelay{t: t, key: key}
		rs := httptest.NewServer(relay)
		t.Cleanup(rs.Close)
		tok, hash := newToken(tokenPrefix)
		code := pairingCode()
		if err := store.createDevicePairing(ctx, id, hashToken(code), nil); err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.pairDevice(ctx, hashToken(code), hash, tok[:8], "Phone", "iPhone"); err != nil {
			t.Fatal(err)
		}
		// What a phone hears of until its person chooses.
		body, _ := json.Marshal(phoneNotificationsRequest{RelayURL: rs.URL, Grant: strings.Repeat("g", 43),
			PublicKey: base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()), Events: defaultPhoneEvents()})
		req := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/v1/devices/current/notifications", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
		}
		return id, relay
	}
	_, other := person("Grace", true)
	_, nobody := person("Linus", false)
	carol, added := person("Carol", false)

	hooked := make(chan Event, 8)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var ev Event
		_ = json.NewDecoder(r.Body).Decode(&ev)
		hooked <- ev
	}))
	defer hook.Close()
	if _, err := store.SaveChannel(ctx, NotificationChannel{Name: "Ops", Kind: "webhook", Events: problemEvents(), Enabled: true, cfg: channelConfig{URL: hook.URL, Secret: "s"}}); err != nil {
		t.Fatal(err)
	}

	tok, hash := newToken("s_")
	if err := store.CreateSession(ctx, hash, owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	announced := func(want string) {
		t.Helper()
		select {
		case ev := <-hooked:
			if ev.Type != EventAdministrators || ev.Message != want || ev.URL != "https://servera.test/settings/administrators" {
				t.Fatalf("the channel got %+v", ev)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the channel got nothing")
		}
	}
	call := func(method, body string) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/settings/administrators/"+carol.String(), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: tok})
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body)
		}
	}
	call(http.MethodPut, `{"password":"correct-horse-battery"}`)
	announced("Owner made Carol an administrator of this installation.")
	waitFor(t, func() bool { return len(other.received()) == 1 && len(added.received()) == 1 })

	call(http.MethodDelete, "")
	announced("Owner took the administrator role from Carol.")
	waitFor(t, func() bool { return len(other.received()) == 2 })
	if p := other.received()[1]; p.Title != "Administrators changed" || p.Body != "Owner took the administrator role from Carol." {
		t.Errorf("the phone got %+v", p)
	}
	if n := len(nobody.received()); n != 0 {
		t.Errorf("somebody who is no administrator heard of %d", n)
	}
}
