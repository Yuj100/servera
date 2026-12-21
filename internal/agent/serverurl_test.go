package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	a := &Agent{cfg: Config{DataDir: dir, Token: "node-token"}, log: slog.New(slog.DiscardHandler),
		urls: loadServerURLs(dir, env), builder: &Builder{ServerHTTP: serverHTTP(env)}}
	a.urls.connected(env, "node-1")

	// Another installation's answer is not followed.
	reconnected := false
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: otherURL, Fallback: env}, func() { reconnected = true })
	if reconnected || a.urls.current != env {
		t.Fatalf("followed another installation: %s", a.urls.current)
	}
	// Its own is.
	a.followControlPlane(context.Background(), &protocol.ControlPlaneURL{URL: newURL, Fallback: env}, func() { reconnected = true })
	if !reconnected || a.urls.current != newURL || a.urls.fallback != env {
		t.Fatalf("did not follow: %+v", a.urls)
	}
	if a.builder.serverBase() != serverHTTP(newURL) || a.urls.http() != serverHTTP(newURL) {
		t.Errorf("downloads still go to %s", a.builder.serverBase())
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
	u.connected(env, "node-1")
	if got := u.dialTarget(); got != newURL {
		t.Errorf("after a success it should dial the current address again, got %s", got)
	}
}
