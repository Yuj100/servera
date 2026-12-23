package agent

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// ---- waking a service that sleeps (ADR 0066) ---------------------------------------------------
//
// The edge sends a sleeping service's requests here, with the service in wakeHeader. The agent
// asks the control plane to wake it, waits until the edge serves it again and its containers on
// this server are healthy, then sends the client back to the same address (307 keeps the method
// and the body), which now reaches the service. A browser that has waited pageAfter gets a page
// that says so, which asks again and is answered the same way.

// wakeHeader carries "<service id>/<environment id>" from the edge to the agent.
const wakeHeader = "X-Servera-Wake"

const (
	// wakeTimeout is how long a request waits for its service.
	wakeTimeout = 90 * time.Second
	// pageAfter is how long a browser waits before it shows that the service is waking up. A
	// service that is awake sooner opens without it.
	pageAfter = 2 * time.Second
)

// wakeLimiter asks the control plane at most every few seconds per service.
type wakeLimiter struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (l *wakeLimiter) allow(target string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]time.Time{}
	}
	if time.Since(l.last[target]) < 3*time.Second {
		return false
	}
	l.last[target] = time.Now()
	return true
}

func (a *Agent) serveWake(w http.ResponseWriter, r *http.Request) {
	// The agent joins every environment network: only the edge may ask, or a container could reach
	// a protected service around the edge's sign-in.
	if !a.fromEdge(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	target := r.Header.Get(wakeHeader)
	service, env, ok := strings.Cut(target, "/")
	if !ok || service == "" || env == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	host := strings.ToLower(r.Host)
	if h, _, found := strings.Cut(host, ":"); found {
		host = h
	}
	timeout := wakeTimeout
	if wantsPage(r) {
		timeout = pageAfter
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	for {
		if a.wakes.allow(target) {
			if conn := a.currentConn(); conn != nil {
				_ = conn.Send(ctx, protocol.TypeEvent, "", protocol.Event{Kind: protocol.EventWake, Name: target, At: time.Now()})
			}
		}
		if a.awake(ctx, host, service, env) {
			scheme := r.Header.Get("X-Forwarded-Proto")
			if scheme != "https" {
				scheme = "http"
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, scheme+"://"+r.Host+r.URL.RequestURI(), http.StatusTemporaryRedirect)
			return
		}
		select {
		case <-ctx.Done():
			w.Header().Set("Retry-After", "5")
			w.Header().Set("Cache-Control", "no-store")
			if !wantsPage(r) {
				http.Error(w, "The service is waking up.", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set(pageHeader, "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, wakingPage)
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// awake reports whether the edge serves host again and the service's containers on this server
// are healthy (those on other servers are in the route only once they run).
func (a *Agent) awake(ctx context.Context, host, service, env string) bool {
	routes := a.edgeRoutes.Load()
	if routes == nil {
		return false
	}
	served := false
	for _, rt := range *routes {
		if hostMatches(rt.Host, host) && rt.ServiceID == service {
			served = !rt.Asleep && len(rt.Upstreams) > 0
			break
		}
	}
	if !served {
		return false
	}
	a.desiredMu.Lock()
	ds := a.desired
	a.desiredMu.Unlock()
	if ds == nil {
		return false
	}
	deps := map[string]bool{}
	for _, wl := range ds.Workloads {
		if wl.ServiceID == service && wl.EnvironmentID == env {
			deps[wl.DeploymentID] = true
		}
	}
	if len(deps) == 0 {
		return true // it runs on another server
	}
	sts, err := a.runtime.Status(ctx)
	if err != nil {
		return false
	}
	for _, st := range sts {
		if deps[st.DeploymentID] && st.State == protocol.StateHealthy {
			return true
		}
	}
	return false
}
