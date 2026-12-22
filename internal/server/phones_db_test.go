package server

import (
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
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

// fakeRelay stands in for servera-build/push: it records what installations send and opens it
// with the phone's private key, as the app's notification service extension does.
type fakeRelay struct {
	t    *testing.T
	key  *ecdh.PrivateKey
	mu   sync.Mutex
	got  []phonePayload
	push []map[string]any
	gone bool
	down bool
	dels []string
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	grant := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/grants":
		f.dels = append(f.dels, grant)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/push":
		if f.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if f.gone {
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"error":"gone"}`))
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.push = append(f.push, in)
		sealed, _ := base64.StdEncoding.DecodeString(in["ciphertext"].(string))
		priv, _ := hpke.NewDHKEMPrivateKey(f.key)
		plain, err := hpke.Open(priv, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), pushInfo, sealed)
		if err != nil {
			f.t.Errorf("the phone's key does not open the notification: %v", err)
		}
		var p phonePayload
		_ = json.Unmarshal(plain, &p)
		f.got = append(f.got, p)
		w.WriteHeader(http.StatusAccepted)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeRelay) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeRelay) received() []phonePayload {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]phonePayload(nil), f.got...)
}

// A phone turns notifications on with a relay grant and its public key (ADR 0077); it then
// receives, sealed to that key, the events it chose of the projects its person can see, and the
// installation drops the grant when the phone is unpaired.
func TestPhoneNotifications(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		cfg:      Config{Version: "v-test", PanelDomain: "servera.test", AllowPrivateDestinations: true},
		outbound: netguard.Client(5*time.Second, true, false)}
	mux := s.routes()

	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	relay := &fakeRelay{t: t, key: key}
	rs := httptest.NewServer(relay)
	defer rs.Close()

	devTok, devHash := newToken(tokenPrefix)
	code := pairingCode()
	if err := store.createDevicePairing(ctx, owner.ID, hashToken(code), nil); err != nil {
		t.Fatal(err)
	}
	_, deviceID, err := store.pairDevice(ctx, hashToken(code), devHash, devTok[:8], "Phone", "iPhone")
	if err != nil {
		t.Fatal(err)
	}
	apiTok, apiHash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "script", apiHash, apiTok[:8]); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, tok string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		if body == nil {
			raw = nil
		}
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	const path = "/api/v1/devices/current/notifications"

	if rec := call(http.MethodGet, path, apiTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("an API token read a phone's notifications: %d", rec.Code)
	}
	rec := call(http.MethodGet, path, devTok, nil)
	var got phoneNotificationsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.Enabled || len(got.Events) == 0 || !got.Admin || len(got.Catalog) != len(phoneCatalog()) {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body)
	}
	for _, e := range got.Events {
		if info, _ := eventInfo(e); info.Severity == "info" {
			t.Fatalf("an info event is on by default: %s", e)
		}
	}

	pub := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	grant := strings.Repeat("g", 43)
	for name, in := range map[string]phoneNotificationsRequest{
		"bad key":   {RelayURL: rs.URL, Grant: grant, PublicKey: "AAAA"},
		"bad url":   {RelayURL: "ftp://relay", Grant: grant, PublicKey: pub},
		"bad grant": {RelayURL: rs.URL, Grant: "short", PublicKey: pub},
		"bad event": {RelayURL: rs.URL, Grant: grant, PublicKey: pub, Events: []string{"nope"}},
	} {
		if rec := call(http.MethodPut, path, devTok, in); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	in := phoneNotificationsRequest{RelayURL: rs.URL + "/", Grant: grant, PublicKey: pub,
		Events: []string{EventDeploymentCrashed, EventNodeOffline}}
	if rec := call(http.MethodPut, path, devTok, in); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}
	// The grant is sealed at rest.
	var raw []byte
	_ = store.db.QueryRow(ctx, `SELECT grant_enc FROM device_notifications WHERE device_id=$1`, deviceID).Scan(&raw)
	if strings.Contains(string(raw), grant) {
		t.Fatal("the grant is stored in the clear")
	}

	if rec := call(http.MethodPost, path+"/test", devTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	install, _ := store.InstallationID(ctx)
	if r := relay.received(); len(r) != 1 || r[0].Title != "Test" || r[0].Installation != install {
		t.Fatalf("test notification: %+v", r)
	}
	if relay.push[0]["installation"] != install.String() || relay.push[0]["thread"] != "platform" {
		t.Fatalf("push request: %v", relay.push[0])
	}

	// Events: one it chose, of a project its person sees; one it did not choose; one of a project
	// in a workspace its person is not a member of; a server event, its person being an admin.
	mine, env, err := store.CreateProject(ctx, ws.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	outsider := uuid.New()
	if _, err := store.db.Exec(ctx, `INSERT INTO users (id,email,name,password_hash) VALUES ($1,'other@example.com','Other','x')`, outsider); err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateWorkspace(ctx, outsider, "Theirs")
	if err != nil {
		t.Fatal(err)
	}
	theirs, _, err := store.CreateProject(ctx, other.ID, "Theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	svc := uuid.New()
	send := func(ev *Event) {
		s.dispatchPhones(ctx, ev)
	}
	send(&Event{ID: uuid.New(), Type: EventDeploymentCrashed, Timestamp: time.Now(), Message: "api crashed", projectID: mine.ID,
		Project: &eventRef{mine.ID, mine.Name}, Environment: &eventRef{env.ID, env.Name}, Service: &eventRef{svc, "api"}})
	send(&Event{ID: uuid.New(), Type: EventDeploymentSucceeded, Timestamp: time.Now(), Message: "api deployed", projectID: mine.ID,
		Project: &eventRef{mine.ID, mine.Name}})
	send(&Event{ID: uuid.New(), Type: EventDeploymentCrashed, Timestamp: time.Now(), Message: "theirs crashed", projectID: theirs.ID,
		Project: &eventRef{theirs.ID, theirs.Name}})
	send(&Event{ID: uuid.New(), Type: EventNodeOffline, Timestamp: time.Now(), Message: "node down", Node: map[string]any{"id": "n1", "name": "fra1"}})
	waitFor(t, func() bool { return len(relay.received()) == 3 })
	time.Sleep(100 * time.Millisecond) // nothing else arrives
	r := relay.received()
	if len(r) != 3 {
		t.Fatalf("received %d", len(r))
	}
	byBody := map[string]phonePayload{}
	for _, p := range r {
		byBody[p.Body] = p
	}
	crash, ok := byBody["api crashed"]
	if !ok || crash.Title != "Crashed · api" || crash.Severity != "critical" || *crash.Project != mine.ID || *crash.Service != svc || *crash.Environment != env.ID {
		t.Fatalf("crash: %+v", crash)
	}
	if node, ok := byBody["node down"]; !ok || node.Title != "Does not answer · fra1" || node.Node != "n1" {
		t.Fatalf("node: %+v", node)
	}

	// The relay says the phone is gone: the installation forgets it.
	relay.mu.Lock()
	relay.gone = true
	relay.mu.Unlock()
	if rec := call(http.MethodPost, path+"/test", devTok, nil); rec.Code != http.StatusBadGateway {
		t.Fatalf("test to a gone phone: %d", rec.Code)
	}
	if _, err := store.phoneSubscription(ctx, deviceID); err != ErrNotFound {
		t.Fatalf("a gone phone's subscription stayed: %v", err)
	}

	// On again, then unpaired: the grant is dropped at the relay and the subscription removed.
	relay.mu.Lock()
	relay.gone = false
	relay.mu.Unlock()
	if rec := call(http.MethodPut, path, devTok, in); rec.Code != http.StatusOK {
		t.Fatalf("on again: %d %s", rec.Code, rec.Body)
	}
	if _, err := store.RevokeDevice(ctx, owner.ID, deviceID); err != nil {
		t.Fatal(err)
	}
	s.forgetPhones(context.Background())
	if len(relay.dels) != 1 || relay.dels[0] != grant {
		t.Fatalf("relay deletes: %v", relay.dels)
	}
	if _, err := store.phoneSubscription(ctx, deviceID); err != ErrNotFound {
		t.Fatalf("an unpaired phone's subscription stayed: %v", err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out")
}
