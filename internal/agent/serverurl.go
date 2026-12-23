package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// The dashboard's address can move (ADR 0095). A server other than the control plane's dialled the
// address in its .env. The control plane names the dashboard's address in DesiredState.ControlPlane
// for agents that connected through a dashboard name: after a move, the new one with the old as
// fallback; once the old names are retired, the new one alone. An agent checks a new address
// answers as this installation (the node's own token gives back its own id), remembers it in its
// data directory and reconnects there. It never strands itself while the old names are served: when
// the new address fails for two minutes it tries the fallback, then its .env's, and stays on
// whichever works until the new one answers again. Once retired, the old names are never dialled:
// a name given up can be someone else's. Only a control plane the agent is certain of moves it (ADR 0117).

// serverURLFile keeps the address followed, and the .env address it was followed from: an installer
// re-run that changes the .env wins over it.
const serverURLFile = "server-url.json"

type followedURL struct {
	URL        string `json:"url"`
	Fallback   string `json:"fallback,omitempty"`
	EnvAtWrite string `json:"envAtWrite"`
	// EnvOff: the .env's address is no longer the installation's (its name was retired).
	EnvOff bool      `json:"envOff,omitempty"`
	At     time.Time `json:"at"`
}

// serverURLs is the address the agent dials, and those it falls back on.
type serverURLs struct {
	mu       sync.Mutex
	env      string // from SERVERA_SERVER_URL
	envOff   bool
	current  string
	fallback string
	// live is the address of the session that last connected.
	live      string
	failSince time.Time // when dialling current started to fail; zero while connected
	// working is an address other than current that connected after current failed: dialled first
	// from then on, so a dropped session (an edge reloading its routes) does not mean two more
	// minutes on a dead address. Following the new address, once it answers, clears it.
	working   string
	attempts  int
	following bool // a check of a new address is running
	// checkedBad is when a new address last failed its check: it is checked at most once a minute.
	checkedBad time.Time
	nodeID     string
	// redial: the session was ended to follow a new address, and the next dial goes at once.
	redial bool
	// followedAt is when the agent last moved to a new address; lastRev the newest desired state
	// acted on, so an older one read a moment before cannot undo it.
	followedAt time.Time
	lastRev    int64
	fileMu     sync.Mutex // one write of the record at a time, always of the latest
}

// sameURL compares two dial addresses, the host without regard to case.
func sameURL(a, b string) bool { return strings.EqualFold(a, b) }

func (u *serverURLs) takeRedial() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.redial
	u.redial = false
	return r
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
	u.current, u.fallback, u.envOff = f.URL, f.Fallback, f.EnvOff
	return u
}

// better reports whether one of the addresses the agent dials says itself who answers.
func (u *serverURLs) better() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return vouched(u.current) || vouched(u.fallback) || !u.envOff && vouched(u.env)
}

// dialTarget is the address to dial now: the one that works, else the current one, then after two
// minutes of failures also the fallback and the .env's, in turn.
func (u *serverURLs) dialTarget() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.working != "" && u.failSince.IsZero() {
		return u.working
	}
	if u.failSince.IsZero() || time.Since(u.failSince) < 2*time.Minute {
		return u.current
	}
	cands := []string{u.current}
	others := []string{u.fallback}
	if !u.envOff {
		others = append(others, u.env)
	}
	for _, c := range others {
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
	u.working = "" // it failed too: back to the current address first, then the others in turn
	u.mu.Unlock()
}

// connected records a session that reached the control plane through url.
func (u *serverURLs) connected(url, nodeID string) {
	u.mu.Lock()
	u.failSince, u.attempts, u.nodeID, u.live = time.Time{}, 0, nodeID, url
	if url != u.current {
		u.working = url
	} else {
		u.working = ""
	}
	u.mu.Unlock()
}

// http is the control plane's HTTP address for downloads (uploads, function bundles): the one the
// agent is connected through.
func (u *serverURLs) http() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.live != "" {
		return serverHTTP(u.live)
	}
	return serverHTTP(u.current)
}

// followControlPlane acts on the address the control plane names: connected through it already, it
// only keeps the record in step (a retired fallback dropped); else it checks it and moves there,
// and reconnect starts a session at it. rev is the desired state's revision.
func (a *Agent) followControlPlane(ctx context.Context, cp *protocol.ControlPlaneURL, rev int64, reconnect func()) {
	if cp == nil || cp.URL == "" {
		return
	}
	u := a.urls
	u.mu.Lock()
	if rev < u.lastRev {
		u.mu.Unlock()
		return
	}
	u.lastRev = rev
	envOff := cp.Only && cp.Fallback == ""
	fallback := cp.Fallback
	if fallback == "" && !cp.Only {
		fallback = u.fallback
	}
	// Connected through it, or about to dial it (a reconnect to it is under way): only the record
	// may need to change. A desired state arriving meanwhile must not start a second reconnect.
	if sameURL(cp.URL, u.live) || (sameURL(cp.URL, u.current) && u.working == "") {
		if u.current == cp.URL && u.fallback == fallback && u.envOff == envOff && u.working == "" {
			u.mu.Unlock()
			return
		}
		if !sameURL(cp.URL, u.live) || u.live == "" {
			u.current = cp.URL
		} else {
			u.current = u.live // the address as this agent dials it
		}
		u.fallback, u.envOff, u.working = fallback, envOff, ""
		u.mu.Unlock()
		a.saveURLs()
		return
	}
	// On a fallback because the address followed did not connect, though it answered the check (a
	// proxy that passes HTTPS but not WebSockets): try it again now and then, not on every state.
	if u.following || time.Since(u.checkedBad) < time.Minute ||
		(sameURL(cp.URL, u.current) && time.Since(u.followedAt) < 10*time.Minute) {
		u.mu.Unlock()
		return
	}
	u.following = true
	nodeID, from := u.nodeID, u.live
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.following = false
		u.mu.Unlock()
	}()
	if err := a.cp.check(ctx, cp.URL, nodeID); err != nil {
		a.log.Warn("the dashboard moved, but its new address does not answer from here yet", "url", cp.URL, "err", err)
		u.mu.Lock()
		u.checkedBad = time.Now()
		u.mu.Unlock()
		return
	}
	if cp.Fallback == "" && !cp.Only {
		fallback = from
	}
	u.mu.Lock()
	if u.lastRev > rev {
		u.mu.Unlock()
		return // a newer desired state arrived during the check: it decides
	}
	u.current, u.fallback, u.envOff, u.working, u.redial, u.followedAt = cp.URL, fallback, envOff, "", true, time.Now()
	u.mu.Unlock()
	a.saveURLs()
	a.log.Info("the dashboard moved: reconnecting at its new address", "url", cp.URL)
	reconnect()
}

// saveURLs writes the record as it stands now. A failed write is logged: the agent follows anyway,
// and after a restart dials its .env and is told again.
func (a *Agent) saveURLs() {
	u := a.urls
	u.fileMu.Lock()
	defer u.fileMu.Unlock()
	u.mu.Lock()
	f := followedURL{URL: u.current, Fallback: u.fallback, EnvAtWrite: u.env, EnvOff: u.envOff, At: time.Now().UTC()}
	u.mu.Unlock()
	if err := writeJSONSynced(filepath.Join(a.cfg.DataDir, serverURLFile), f); err != nil {
		a.log.Warn("remember the dashboard's address", "err", err)
	}
}

// check asks the control plane at url to prove itself, or one of an earlier release who this node is:
// the answer proves the address reaches this installation, without opening a second session (which
// would replace the live one).
func (c *controlPlane) check(ctx context.Context, url, nodeID string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, err := c.dial(ctx, url)
	if err == nil {
		_ = conn.Close("only looking")
		return nil
	}
	if !errors.Is(err, errOldControlPlane) {
		return err
	}
	if err := c.trustOld(url); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverHTTP(url)+"/api/agent/whoami", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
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
		return fmt.Errorf("it answers as another server (%s)", out.NodeID)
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
