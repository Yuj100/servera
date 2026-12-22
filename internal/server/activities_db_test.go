package server

import (
	"crypto/ecdh"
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

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/netguard"
)

// A phone follows a deploy it started as a Live Activity: the installation sends each new phase
// through the phone's relay, ends the activity once the deploy is live, and forgets it.
func TestLiveActivity(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []map[string]any
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/activity" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		got = append(got, in)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer relay.Close()
	sent := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), got...)
	}

	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		cfg:      Config{Version: "v-test", PanelDomain: "servera.test", AllowPrivateDestinations: true},
		outbound: netguard.Client(5*time.Second, true, false)}
	mux := s.routes()
	devTok, devHash := newToken(tokenPrefix)
	code := pairingCode()
	if err := store.createDevicePairing(ctx, owner.ID, hashToken(code), nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.pairDevice(ctx, hashToken(code), devHash, devTok[:8], "Phone", "iPhone"); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+devTok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	p, env, err := store.CreateProject(ctx, ws.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	dep := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual"}
	if err := store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("ab", 40)
	follow := liveActivityRequest{DeploymentID: dep.ID, Token: token}

	// Without notifications there is no relay to carry it.
	if rec := call(http.MethodPost, "/devices/current/activities", follow); rec.Code != http.StatusConflict {
		t.Fatalf("followed without notifications: %d %s", rec.Code, rec.Body)
	}
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	sub := phoneNotificationsRequest{RelayURL: relay.URL, Grant: strings.Repeat("g", 43),
		PublicKey: base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())}
	if rec := call(http.MethodPut, "/devices/current/notifications", sub); rec.Code != http.StatusOK {
		t.Fatalf("notifications: %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/devices/current/activities", liveActivityRequest{DeploymentID: dep.ID, Token: "nope"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad token: %d", rec.Code)
	}
	if rec := call(http.MethodPost, "/devices/current/activities", follow); rec.Code != http.StatusNoContent {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body)
	}

	// The first pass sends where it stands; a pass with nothing new sends nothing.
	s.updateLiveActivities(ctx)
	s.updateLiveActivities(ctx)
	if n := len(sent()); n != 1 {
		t.Fatalf("sent %d updates for one phase", n)
	}
	first := sent()[0]
	if first["token"] != token || first["event"] != "update" || first["state"].(map[string]any)["phase"] != string(dep.Status) {
		t.Fatalf("first update %v", first)
	}
	if err := store.SetDeploymentStatus(ctx, dep.ID, StatusBuilding, ""); err != nil {
		t.Fatal(err)
	}
	s.updateLiveActivities(ctx)
	if last := sent()[len(sent())-1]; last["state"].(map[string]any)["phase"] != "building" || last["event"] != "update" {
		t.Fatalf("building %v", last)
	}
	image := Deployment{Status: StatusBuilding, Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage}}}
	if got := deploymentActivityState(image).Phase; got != "deploying" {
		t.Errorf("an image that is fetched is said to be %s", got)
	}
	held := Deployment{Status: StatusFailed, Check: &DeploymentCheck{Result: "held"}}
	if got := deploymentActivityState(held).Phase; got != "held" {
		t.Errorf("a deployment that was held back is said to be %s", got)
	}
	if err := store.SetDeploymentStatus(ctx, dep.ID, StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	s.updateLiveActivities(ctx)
	last := sent()[len(sent())-1]
	if last["event"] != "end" || last["state"].(map[string]any)["phase"] != "active" || last["dismissAt"] == nil {
		t.Fatalf("end %v", last)
	}
	var left int
	if err := store.db.QueryRow(ctx, `SELECT count(*) FROM live_activities`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("an ended activity is still followed: %d %v", left, err)
	}
	n := len(sent())
	s.updateLiveActivities(ctx)
	if len(sent()) != n {
		t.Fatal("an ended activity was sent again")
	}
}
