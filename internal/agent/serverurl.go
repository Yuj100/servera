package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// The dashboard's address can move (ADR 0095). A server other than the control plane's dialled the
// address in its .env; once the installation has moved, the control plane names the new one in
// DesiredState.ControlPlane. The agent checks it answers as this installation (the node's own token
// gives back its own id), remembers it in its data directory and reconnects there. It never
// strands itself: when the new address fails for two minutes it tries the previous one, then its
// .env's, and comes back.

// serverURLFile keeps the address followed, and the .env address it was followed from: an installer
// re-run that changes the .env wins over it.
const serverURLFile = "server-url.json"

type followedURL struct {
	URL        string    `json:"url"`
	Fallback   string    `json:"fallback,omitempty"`
	EnvAtWrite string    `json:"envAtWrite"`
	At         time.Time `json:"at"`
}

// serverURLs is the address the agent dials, and those it falls back on.
type serverURLs struct {
	mu        sync.Mutex
	env       string // from SERVERA_SERVER_URL
	current   string
	fallback  string
	failSince time.Time // when dialling current started to fail; zero while connected
	attempts  int
	following bool // a check of a new address is running
	nodeID    string
}

func loadServerURLs(dataDir, env string) *serverURLs {
	u := &serverURLs{env: env, current: env}
	b, err := os.ReadFile(filepath.Join(dataDir, serverURLFile))
	if err != nil {
		return u
	}
	var f followedURL
	if json.Unmarshal(b, &f) != nil || f.URL == "" || f.EnvAtWrite != env {
		return u // none, unreadable, or the .env changed since: the .env's address
	}
	u.current, u.fallback = f.URL, f.Fallback
	return u
}

// dialTarget is the address to dial now: the current one, then after two minutes of failures also
// the fallback and the .env's, in turn.
func (u *serverURLs) dialTarget() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failSince.IsZero() || time.Since(u.failSince) < 2*time.Minute {
		return u.current
	}
	cands := []string{u.current}
	for _, c := range []string{u.fallback, u.env} {
		if c != "" && c != u.current {
			cands = append(cands, c)
		}
	}
	u.attempts++
	return cands[u.attempts%len(cands)]
}

func (u *serverURLs) failed() {
	u.mu.Lock()
	if u.failSince.IsZero() {
		u.failSince = time.Now()
	}
	u.mu.Unlock()
}

// connected records a session that reached the control plane through url.
func (u *serverURLs) connected(url, nodeID string) {
	u.mu.Lock()
	u.failSince, u.attempts, u.nodeID = time.Time{}, 0, nodeID
	u.mu.Unlock()
	_ = url
}

// http is the control plane's HTTP address for downloads (uploads, function bundles).
func (u *serverURLs) http() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return serverHTTP(u.current)
}

// followControlPlane checks a new dashboard address and moves to it; done tells the session to
// reconnect there. Runs once at a time.
func (a *Agent) followControlPlane(ctx context.Context, cp *protocol.ControlPlaneURL, done func()) {
	u := a.urls
	u.mu.Lock()
	if cp == nil || cp.URL == "" || cp.URL == u.current || u.following {
		u.mu.Unlock()
		return
	}
	u.following = true
	nodeID, from := u.nodeID, u.current
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.following = false
		u.mu.Unlock()
	}()
	if err := checkServerURL(ctx, cp.URL, a.cfg.Token, nodeID); err != nil {
		a.log.Warn("the dashboard moved, but its new address does not answer from here yet", "url", cp.URL, "err", err)
		return
	}
	fallback := cp.Fallback
	if fallback == "" {
		fallback = from
	}
	f := followedURL{URL: cp.URL, Fallback: fallback, EnvAtWrite: u.env, At: time.Now().UTC()}
	if err := writeJSONSynced(filepath.Join(a.cfg.DataDir, serverURLFile), f); err != nil {
		a.log.Warn("remember the dashboard's new address", "err", err)
		// It is followed anyway: after a restart the agent dials its .env and is told again.
	}
	u.mu.Lock()
	u.current, u.fallback = cp.URL, fallback
	u.mu.Unlock()
	a.builder.setServerHTTP(serverHTTP(cp.URL))
	a.log.Info("the dashboard moved: reconnecting at its new address", "url", cp.URL)
	done()
}

// checkServerURL asks the control plane at url who this node is: the answer proves the address
// reaches this installation over valid TLS, without opening a second session (which would replace
// the live one).
func checkServerURL(ctx context.Context, url, token, nodeID string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverHTTP(url)+"/api/agent/whoami", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		NodeID string `json:"nodeId"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if nodeID != "" && out.NodeID != nodeID {
		return fmt.Errorf("it answers as another node (%s)", out.NodeID)
	}
	return nil
}

// writeJSONSynced replaces path with v as JSON, readable by its owner only, synced before the
// rename so a power cut leaves the old file or the new one.
func writeJSONSynced(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
