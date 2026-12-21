package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// The free name (ADR 0094): renewed over IPv4 and IPv6 apart, its certificate given to the control
// plane's edge only, and released once the installation moved to its own domain and retired the
// old names.
func TestFreeName(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	var mu sync.Mutex
	var calls []string
	names := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-User") != "k7f3q" || r.Header.Get("X-Api-Key") != "the-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		mu.Lock()
		calls = append(calls, r.URL.Path+" "+host)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"name": "k7f3q", "address": host})
	}))
	// Both families, as a dual-stack server has them.
	l4, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	names.Listener = l4
	names.Start()
	defer names.Close()
	port := l4.Addr().(*net.TCPAddr).Port
	l6, err6 := net.Listen("tcp6", "[::1]:"+itoa(port))
	if err6 == nil {
		go func() { _ = http.Serve(l6, names.Config.Handler) }()
		defer l6.Close()
	}

	cp, _ := store.CreateNode(ctx, "cp", hashToken("cp"), true)
	worker, _ := store.CreateNode(ctx, "worker", hashToken("worker"), true)
	s := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	s.cfg.BootstrapNodeName = "cp"
	s.cfg.FreeName, s.cfg.FreeNameKey, s.cfg.NamesURL = "k7f3q.servera.run", "the-key", "http://localhost:"+itoa(port)
	s.freeNames.kick = make(chan struct{}, 1)
	s.loadDomains(ctx)
	// The agents' features, for the moment of a check: a push to them would need a connection.
	wildcard := func(id any) *protocol.WildcardCert {
		s.hub.mu.Lock()
		s.hub.agents[cp.ID] = &agentConn{nodeID: cp.ID, features: []string{protocol.FeatureWildcardCert}}
		s.hub.agents[worker.ID] = &agentConn{nodeID: worker.ID, features: []string{protocol.FeatureWildcardCert}}
		s.hub.mu.Unlock()
		defer func() {
			s.hub.mu.Lock()
			delete(s.hub.agents, cp.ID)
			delete(s.hub.agents, worker.ID)
			s.hub.mu.Unlock()
		}()
		if id == "worker" {
			return s.wildcardDesired(ctx, worker.ID)
		}
		return s.wildcardDesired(ctx, cp.ID)
	}

	if !s.freeNameStep(ctx) {
		t.Fatalf("renewal failed: %+v", s.freeNames.state)
	}
	mu.Lock()
	got := strings.Join(calls, ", ")
	mu.Unlock()
	if !strings.Contains(got, "/v1/renew 127.0.0.1") || (err6 == nil && !strings.Contains(got, "/v1/renew ::1")) {
		t.Errorf("renewals %s: want one over each family", got)
	}
	w := wildcard("cp")
	if w == nil || w.Domain != "k7f3q.servera.run" || w.ACMEDNS.Username != "k7f3q" || w.ACMEDNS.Password != "the-key" || w.ACMEDNS.ServerURL != s.cfg.NamesURL {
		t.Fatalf("control plane's wildcard %+v", w)
	}
	if wildcard("worker") != nil {
		t.Error("a worker's edge got the free name's certificate")
	}

	// Moved to its own domain: the name stays while the old names are served, then goes back.
	if err := s.stageMove(ctx, domainPair{Panel: "servera.example.com", Base: "apps.example.com"}, "dashboard"); err != nil {
		t.Fatal(err)
	}
	proven(t, s)
	if err := s.commitMove(ctx, "", "dashboard"); err != nil {
		t.Fatal(err)
	}
	if wildcard("cp") == nil {
		t.Error("the free name's certificate went while its names are still served")
	}
	if err := s.retireNames(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.freeNameStep(ctx) || !s.freeNames.state.Released {
		t.Fatalf("not released: %+v", s.freeNames.state)
	}
	mu.Lock()
	last := calls[len(calls)-1]
	mu.Unlock()
	if !strings.HasPrefix(last, "/v1/release") {
		t.Errorf("last call %s", last)
	}
	if wildcard("cp") != nil {
		t.Error("a released name's certificate is still asked for")
	}
	var saved freeNameState
	if err := store.GetSetting(ctx, freeNameSetting, &saved); err != nil || !saved.Released {
		t.Errorf("release not kept: %+v %v", saved, err)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
