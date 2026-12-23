package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/protocol"
)

// An agent follows the dashboard to a new address only once that address answers as its own
// installation, remembers it across restarts unless the .env changed since, and falls back to the
// old address and the .env's when the new one stops answering (ADR 0095).
func TestAgentFollowsTheDashboard(t *testing.T) {
	dir := t.TempDir()
	const env = "wss://panel.old.test/api/agent/connect"
	// The new address answers with this node's id for its token.
	newSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/whoami" || r.Header.Get("Authorization") != "Bearer node-token" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"nodeId": "node-1"})
	}))
	defer newSrv.Close()
	newURL := "ws" + strings.TrimPrefix(newSrv.URL, "http") + "/api/agent/connect"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"nodeId": "node-9"})
	}))
	defer other.Close()
	otherURL := "ws" + strings.TrimPrefix(other.URL, "http") + "/api/agent/connect"

	urls := loadServerURLs(dir, env)
	a := &Agent{cfg: Config{DataDir: dir, Token: "node-token"}, log: slog.New(slog.DiscardHandler),
		urls: urls, builder: &Builder{ServerURL: urls.http}, cp: newControlPlane(nil, dir, "node-token", slog.New(slog.DiscardHandler))}
	a.urls.connected(env, "node-1")

	// Another installation's answer is not followed.
	reconnected := false
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: otherURL, Fallback: env}, 0, func() { reconnected = true })
	if reconnected || a.urls.current != env {
		t.Fatalf("followed another installation: %s", a.urls.current)
	}
	a.urls.checkedBad = time.Time{} // checked at most once a minute: let the next check run now
	// Its own is.
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Fallback: env}, 0, func() { reconnected = true })
	if !reconnected || a.urls.current != newURL || a.urls.fallback != env {
		t.Fatalf("did not follow: %+v", a.urls)
	}
	if !a.urls.takeRedial() || a.urls.takeRedial() {
		t.Error("the reconnect to follow is not dialled at once, or twice")
	}
	// The same desired state again before the session reconnected: no second reconnect.
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Fallback: env}, 0, func() { t.Error("reconnected twice for one move") })
	a.urls.connected(newURL, "node-1") // the session it reconnected
	if a.urls.http() != serverHTTP(newURL) || a.builder.serverBase() != serverHTTP(newURL) {
		t.Errorf("downloads go to %s, builds to %s", a.urls.http(), a.builder.serverBase())
	}
	// On the fallback (the new address did not take the WebSocket): builds download from where the
	// agent is connected, and the same new address is not followed again at once.
	a.urls.connected(env, "node-1")
	if a.builder.serverBase() != serverHTTP(env) {
		t.Errorf("builds download from %s while connected through %s", a.builder.serverBase(), env)
	}
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Fallback: env}, 0, func() { t.Error("cut a working fallback session to retry at once") })
	// An older desired state, read a moment before a newer one, changes nothing.
	a.urls.lastRev = 5
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: otherURL}, 4, func() { t.Error("acted on an older desired state") })
	a.urls.connected(newURL, "node-1")
	// Once the old names are retired the control plane names the new address alone: the fallback
	// and the .env's address are dropped from the record, and never dialled again.
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Only: true}, 6, func() { t.Error("reconnected for a record change") })
	if a.urls.fallback != "" || !a.urls.envOff {
		t.Errorf("retired names kept: %+v", a.urls)
	}
	if u := loadServerURLs(dir, env); u.fallback != "" || !u.envOff || u.current != newURL {
		t.Errorf("not remembered after retiring: %+v", u)
	}
	ret := loadServerURLs(dir, env)
	ret.failed()
	ret.failSince = time.Now().Add(-3 * time.Minute)
	for range 6 {
		if got := ret.dialTarget(); got != newURL {
			t.Fatalf("dialled %s after the old names were retired", got)
		}
	}
	// Back to the grace-time record for the rest.
	if err := writeJSONSynced(filepath.Join(dir, serverURLFile), followedURL{URL: newURL, Fallback: env, EnvAtWrite: env}); err != nil {
		t.Fatal(err)
	}
	// After a restart with the same .env, it dials the followed address.
	if u := loadServerURLs(dir, env); u.current != newURL || u.fallback != env {
		t.Errorf("not remembered: %+v", u)
	}
	// An installer re-run that changed the .env wins.
	if u := loadServerURLs(dir, "wss://panel.other.test/api/agent/connect"); u.current != "wss://panel.other.test/api/agent/connect" {
		t.Errorf("the .env changed and the file still won: %+v", u)
	}
	if fi, err := os.Stat(filepath.Join(dir, serverURLFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file %v %v", fi, err)
	}

	// Failing on the new address: the current one for two minutes, then the fallback and the .env's
	// in turn, never stranded.
	u := loadServerURLs(dir, "wss://panel.env.test/api/agent/connect")
	u.current, u.fallback = newURL, env
	u.failed()
	if got := u.dialTarget(); got != newURL {
		t.Errorf("gave up on the new address at once: %s", got)
	}
	u.failSince = time.Now().Add(-3 * time.Minute)
	seen := map[string]bool{}
	for range 6 {
		seen[u.dialTarget()] = true
	}
	for _, want := range []string{newURL, env, "wss://panel.env.test/api/agent/connect"} {
		if !seen[want] {
			t.Errorf("never tried %s: %v", want, seen)
		}
	}
	// The old address worked: it stays first, so a dropped session (an edge reloading its routes)
	// does not mean two more minutes on the dead one.
	u.connected(env, "node-1")
	if got := u.dialTarget(); got != env {
		t.Errorf("after connecting through the fallback, dial %s, want the fallback", got)
	}
	// Told again while on the old address, it follows once the new one answers.
	u.checkedBad = time.Time{}
	a2 := &Agent{cfg: Config{DataDir: t.TempDir(), Token: "node-token"}, log: slog.New(slog.DiscardHandler), urls: u, builder: &Builder{},
		cp: newControlPlane(nil, t.TempDir(), "node-token", slog.New(slog.DiscardHandler))}
	moved := false
	a2.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Fallback: env}, 0, func() { moved = true })
	if !moved || u.dialTarget() != newURL {
		t.Errorf("did not return to the new address once it answered: moved=%v dial=%s", moved, u.dialTarget())
	}
	// Connected through the current address, it keeps dialling it.
	u.connected(newURL, "node-1")
	if got := u.dialTarget(); got != newURL {
		t.Errorf("after a success it should dial the current address again, got %s", got)
	}
}

// An edge reloading its routes closes the agent's WebSocket with "going away": the agent comes
// back at once instead of growing its backoff.
func TestCleanCloseResetsBackoff(t *testing.T) {
	goingAway := fmt.Errorf("read: %w", websocket.CloseError{Code: websocket.StatusGoingAway})
	if !cleanClose(goingAway) {
		t.Error("going away is not a clean close")
	}
	if cleanClose(errors.New("dial tcp: connection refused")) || cleanClose(nil) {
		t.Error("a failure counts as a clean close")
	}
}
