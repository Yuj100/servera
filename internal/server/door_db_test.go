package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

func TestLocalHosts(t *testing.T) {
	n := domainNames{Panel: "k7f3q.servera.run", Base: "k7f3q.servera.run"}
	for host, want := range map[string]string{
		"shop.k7f3q.servera.run":     "shop.localhost",
		"s3.k7f3q.servera.run":       "s3.localhost",
		"k7f3q.servera.run":          "k7f3q.servera.run.localhost",
		"a.b.k7f3q.servera.run":      "a.b.k7f3q.servera.run.localhost",
		"*.k7f3q.servera.run":        "*.k7f3q.servera.run.localhost",
		"shop.example":               "shop.example.localhost",
		"*.shop.example":             "*.shop.example.localhost",
		"shop.localhost":             "shop.localhost",
		"shopk7f3q.servera.run":      "shopk7f3q.servera.run.localhost",
		"shop.example.k7f3q.example": "shop.example.k7f3q.example.localhost",
	} {
		got := n.localHost(host)
		if got != want {
			t.Errorf("localHost(%s) = %s, want %s", host, got, want)
		}
		if !strings.HasSuffix(host, ".localhost") && n.hostOfLocal(got) != host {
			t.Errorf("hostOfLocal(%s) = %s, want %s", got, n.hostOfLocal(got), host)
		}
	}
	// A route's twin is the same route: what guards it, and what it counts for, go with it.
	routes := withLocalRoutes([]protocol.Route{
		{Host: "shop.k7f3q.servera.run", ServiceID: "s", AuthURL: "http://ask", RateLimit: &protocol.RateLimit{Requests: 1}, Asleep: true},
		{Host: "dev.localhost", ServiceID: "d"},
	}, n)
	if len(routes) != 3 || routes[2].Host != "shop.localhost" || routes[2].AuthURL != "http://ask" || routes[2].RateLimit == nil || !routes[2].Asleep || routes[2].ServiceID != "s" {
		t.Errorf("routes %+v", routes)
	}
}

func TestRequestURLBelievesOnlyTheComputerItself(t *testing.T) {
	none := doorNone
	s := &Server{cfg: Config{PanelDomain: "k7f3q.servera.run"}}
	s.doorNow.Store(&doorSetting{Kind: none})
	for host, want := range map[string]string{
		"127.0.0.1:52001":                   "http://127.0.0.1:52001",
		"[::1]:52001":                       "http://[::1]:52001",
		"localhost:52001":                   "http://localhost:52001",
		"k7f3q.servera.run.localhost:52002": "http://k7f3q.servera.run.localhost:52002",
		"evil.example":                      "https://k7f3q.servera.run",
		"localhost.evil.example:80":         "https://k7f3q.servera.run",
	} {
		if got := s.requestURL(&http.Request{Host: host}); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	s.doorNow.Store(&doorSetting{})
	if got := s.requestURL(&http.Request{Host: "127.0.0.1:52001"}); got != "https://k7f3q.servera.run" {
		t.Errorf("a public installation believed the request's host: %s", got)
	}
}

// The installer's choice is stored on the first start, and the stored door wins after that. An
// installation from before there was a choice stays public.
func TestDoorIsStored(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	s := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	if !s.loadDoor(ctx) || s.private() {
		t.Fatalf("an installation without a choice: %s", s.door())
	}
	s.cfg.Door = doorNone
	if !s.loadDoor(ctx) || !s.private() {
		t.Fatalf("a private installation: %s", s.door())
	}
	s.cfg.Door = "" // .env edited later
	if !s.loadDoor(ctx) || !s.private() {
		t.Fatalf("the stored door: %s", s.door())
	}
	if err := store.SetSetting(ctx, settingDoor, doorSetting{Kind: doorAddress}); err != nil {
		t.Fatal(err)
	}
	s.cfg.Door = doorNone
	if !s.loadDoor(ctx) || s.private() {
		t.Fatalf("the environment closed a door that was opened: %s", s.door())
	}
	// Not readable: the caller waits, and nothing is guessed.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	s2 := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	if s2.loadDoor(cancelled) {
		t.Error("a door that could not be read counts as read")
	}
}

// A private installation asks for no certificate, answers every address under .localhost too, and
// keeps the free name without an address.
func TestPrivateInstallation(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	renewed := 0
	names := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		renewed++
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "k7f3q", "held": true})
	}))
	defer names.Close()
	cp, err := store.CreateNode(ctx, "cp", hashToken("cp"), true)
	if err != nil {
		t.Fatal(err)
	}
	s := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	s.cfg.BootstrapNodeName, s.cfg.Door, s.cfg.StorageAdminToken = "cp", doorNone, "token"
	s.cfg.StorageGatewayUpstream = "servera-server:8081"
	s.cfg.FreeName, s.cfg.FreeNameKey, s.cfg.NamesURL = "k7f3q.servera.run", "the-key", names.URL
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) {
		t.Fatal("settings not loaded")
	}
	s.hub.mu.Lock()
	s.hub.agents[cp.ID] = &agentConn{nodeID: cp.ID, features: []string{protocol.FeatureWildcardCert}}
	s.hub.mu.Unlock()
	ds, err := s.desiredState(ctx, cp.ID)
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, r := range ds.Routes {
		hosts = append(hosts, r.Host)
		if r.TLS != "none" {
			t.Errorf("%s is served with TLS %s: the edge would ask for a certificate", r.Host, r.TLS)
		}
	}
	if want := []string{"k7f3q.servera.run", "k7f3q.servera.run.localhost", "s3.k7f3q.servera.run", "s3.localhost"}; !slices.Equal(hosts, want) {
		t.Errorf("routes %v, want %v", hosts, want)
	}
	if ds.Wildcard != nil {
		t.Error("the free name's certificate is asked for while private")
	}
	if !slices.Equal(ds.EdgeAliases, []string{"s3.k7f3q.servera.run"}) || s.storageEndpoint() != "http://s3.k7f3q.servera.run" {
		t.Errorf("buckets: aliases %v, endpoint %s", ds.EdgeAliases, s.storageEndpoint())
	}
	if s.publicURL() != "https://k7f3q.servera.run" || s.reachableFromInternet() {
		t.Errorf("public URL %s, reachable %v", s.publicURL(), s.reachableFromInternet())
	}
	if !s.freeNameStep(ctx) || renewed == 0 || len(s.freeNames.state.Addresses) != 0 || s.freeNames.state.RenewedAt.IsZero() {
		t.Errorf("renewal of a held name: %+v", s.freeNames.state)
	}
	if err := s.stageMove(ctx, domainPair{Panel: "servera.example.com", Base: "apps.example.com"}, "dashboard"); err == nil {
		t.Error("a move that nothing outside can prove was staged")
	}

	// Published: the same state asks for everything again.
	address := doorAddress
	s.doorNow.Store(&doorSetting{Kind: address})
	if ds, err = s.desiredState(ctx, cp.ID); err != nil {
		t.Fatal(err)
	}
	if ds.Wildcard == nil || len(ds.EdgeAliases) != 0 || len(ds.Routes) != 2 || ds.Routes[0].TLS != "acme" {
		t.Errorf("public again: %+v", ds)
	}
	s.hub.mu.Lock()
	delete(s.hub.agents, cp.ID)
	s.hub.mu.Unlock()
}

// Sign-in in front of a domain works on the computer itself: from the app's local address to the
// dashboard's, on the port the edge has there, and back.
func TestProtectedDomainWhilePrivate(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	dom, err := store.CreateDomain(ctx, sv.ID, env.ID, "shop.k7f3q.servera.run", "generated", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetDomainProtected(ctx, dom.ID, true); err != nil {
		t.Fatal(err)
	}
	s := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	s.cfg.Door = doorNone
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) {
		t.Fatal("settings not loaded")
	}
	mux := s.routes()
	tok, hash := newToken("s_")
	if err := store.CreateSession(ctx, hash, owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	do := func(host, target string, header map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		req.Host = host
		for k, v := range header {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	ask := func(uri string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		return do("servera-server:8080", "/api/edge/check", map[string]string{"X-Servera-Host": "shop.localhost:52002",
			"X-Servera-Uri": uri, "X-Servera-Proto": "http", "X-Servera-Method": "GET"}, cookies...)
	}
	rec := ask("/cart")
	const dashboard = "http://k7f3q.servera.run.localhost:52002"
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, dashboard+"/api/edge/signin?") {
		t.Fatalf("not signed in: %d %s", rec.Code, loc)
	}
	rec = do("k7f3q.servera.run.localhost:52002", strings.TrimPrefix(loc, dashboard), nil, &http.Cookie{Name: sessionCookie, Value: tok})
	back, err := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || err != nil || back.Scheme != "http" || back.Host != "shop.localhost:52002" {
		t.Fatalf("signin: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec = ask(back.RequestURI())
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/cart" || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].Secure {
		t.Fatalf("grant: %d %v", rec.Code, rec.Header())
	}
	if rec := ask("/cart", rec.Result().Cookies()[0]); rec.Code != http.StatusNoContent {
		t.Errorf("with the cookie: %d", rec.Code)
	}
	if rec := do("servera-server:8080", "/api/edge/check", map[string]string{"X-Servera-Host": "nothing.localhost:52002"}); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown local host: %d", rec.Code)
	}
	// The API names the local address, and shows no records to create.
	ds := s.withRecords(ctx, []Domain{dom})
	if ds[0].LocalHostname != "shop.localhost" || ds[0].Records != nil {
		t.Errorf("domain %+v", ds[0])
	}
	if d, err := s.checkDomain(ctx, dom); err != nil || d.DNS.State != DNSLocal {
		t.Errorf("check: %+v %v", d.DNS, err)
	}
	// So does the canvas, which the cards and the app's panel are drawn from.
	cookie := &http.Cookie{Name: sessionCookie, Value: tok}
	rec = do("k7f3q.servera.run.localhost:52002", "/api/v1/projects/"+p.ID.String()+"/canvas?environment="+env.ID.String(), nil, cookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"localHostname":"shop.localhost"`) {
		t.Errorf("canvas: %d %s", rec.Code, rec.Body)
	}
	// The dashboard's own local name is not to be had: its visitors bring their session.
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/services/"+sv.ID.String()+"/domains?environment="+env.ID.String(),
		strings.NewReader(`{"hostname":"k7f3q.servera.run.localhost"}`))
	req.Host = "k7f3q.servera.run.localhost:52002"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", dashboard)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), ".localhost") {
		t.Errorf("a service took the dashboard's local name: %d %s", rec.Code, rec.Body)
	}
}
