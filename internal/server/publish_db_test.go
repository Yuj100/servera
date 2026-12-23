package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// publishFixture is a private installation with a web app at a generated address, one that names it,
// one that has nothing to do with addresses, and Cloudflare with the domain example.com.
type publishFixture struct {
	s               *Server
	store           *Store
	f               *fakeCloudflare
	cp              Node
	env             uuid.UUID
	web, api, quiet Service
}

func newPublishFixture(t *testing.T, records ...cfRecord) *publishFixture {
	t.Helper()
	store := newTestStore(t)
	ctx := t.Context()
	f, srv := newFakeCloudflare(records...)
	t.Cleanup(srv.Close)
	cp, err := store.CreateNode(ctx, "cp", hashToken("cp"), true)
	if err != nil {
		t.Fatal(err)
	}
	s := newDomainsServer(t, store, "k7f3q.servera.run", "k7f3q.servera.run")
	s.cfg.BootstrapNodeName, s.cfg.Door, s.cfg.StorageAdminToken = "cp", doorNone, "token"
	s.cfg.StorageGatewayUpstream, s.cfg.CloudflareAPI, s.cfg.TunnelImage = "servera-server:8081", srv.URL, "cloudflare/cloudflared:test"
	s.cfg.FreeName, s.cfg.FreeNameKey = "k7f3q.servera.run", "the-key"
	s.outbound = http.DefaultClient
	s.tunnel = &tunnelKeeper{kick: make(chan struct{}, 1)}
	s.deployer = newDeployer(s)
	s.through = func(context.Context, string) error { return nil }
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) || !s.private() {
		t.Fatal("not a private installation")
	}
	x := &publishFixture{s: s, store: store, f: f, cp: cp}
	_, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	x.env = env.ID
	for name, sv := range map[string]*Service{"web": &x.web, "api": &x.api, "quiet": &x.quiet} {
		if *sv, err = store.CreateService(ctx, NewService{ProjectID: p.ID, Name: name, Kind: "app"}); err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, Trigger: "manual", Config: model.ServiceConfig{}, Source: DeploymentSource{Image: "nginx"}}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='active', live_at=now() WHERE id=$1`, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.CreateDomain(ctx, x.web.ID, env.ID, "web-shop.k7f3q.servera.run", "generated", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateDomain(ctx, x.web.ID, env.ID, "www.example.com", "custom", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, p.ID, env.ID, &x.api.ID, map[string]string{"ORIGIN": "https://${{web.SERVERA_PUBLIC_DOMAIN}}"}, nil); err != nil {
		t.Fatal(err)
	}
	return x
}

func (x *publishFixture) connect(t *testing.T) {
	t.Helper()
	if err := x.s.saveSealed(t.Context(), settingCloudflare, cloudflareSettings{Token: "good-token"}); err != nil {
		t.Fatal(err)
	}
}

func (x *publishFixture) hosts(t *testing.T) string {
	t.Helper()
	ds, err := x.store.ListDomains(t.Context(), x.web.ID, x.env)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range ds {
		out = append(out, d.Hostname)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// again lists the services that wait to be deployed again.
func (x *publishFixture) again(t *testing.T) string {
	t.Helper()
	rows, err := x.store.db.Query(t.Context(), `SELECT sv.name FROM deployments d JOIN services sv ON sv.id=d.service_id WHERE d.status='queued' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

func notPublished(t *testing.T, err error, words string) {
	t.Helper()
	var p errPublish
	if !errors.As(err, &p) || !strings.Contains(p.msg, words) {
		t.Errorf("%v, want a refusal with %q", err, words)
	}
}

// Publishing opens the dashboard and every app under the person's own domain, through a tunnel in
// their account, and stopping puts everything back (ADR 0113).
func TestPublishAndStop(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	s, ctx := x.s, t.Context()
	target := domainPair{Panel: "servera.example.com", Base: "example.com"}

	notPublished(t, s.publishUnder(ctx, target), "not connected")
	notPublished(t, s.makePrivate(ctx), "not published from here")
	x.connect(t)
	st, err := s.publishStateOf(ctx)
	if err != nil || !st.CanPublish || st.CanStop || !st.Connected || len(st.Zones) == 0 || st.Zones[0].Problem != "" {
		t.Fatalf("before: %+v %v", st, err)
	}
	if len(st.Addresses) != 2 || !st.Addresses[0].Moves || st.Addresses[1].Moves {
		t.Errorf("what opens: %+v", st.Addresses)
	}

	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	if s.private() || !s.tunnelEnabled() || s.names().Panel != "servera.example.com" || s.names().Base != "example.com" {
		t.Fatalf("door %s names %+v", s.door(), s.names())
	}
	if h := x.hosts(t); h != "web-shop.example.com www.example.com" {
		t.Errorf("addresses %s", h)
	}
	if u := s.publicURL(); u != "https://servera.example.com" {
		t.Errorf("the dashboard is at %s", u)
	}
	if u := s.openURL("web-shop.example.com"); u != "https://web-shop.example.com" {
		t.Errorf("the app is at %s", u)
	}
	if e := s.storageEndpoint(); e != "https://s3.example.com" {
		t.Errorf("buckets are at %s", e)
	}
	if again := x.again(t); again != "" {
		t.Errorf("deployed again before the addresses are routed: %s", again)
	}

	if err := s.reconcileTunnel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"servera.example.com", "s3.example.com", "web-shop.example.com", "www.example.com"} {
		if rs := x.f.byName(h); len(rs) != 1 || rs[0].Type != "CNAME" || !rs[0].Proxied {
			t.Errorf("%s: %+v", h, rs)
		}
	}
	if again := x.again(t); again != "api web" {
		t.Errorf("deployed again: %q, want the app with the address and the one that names it", again)
	}
	if err := s.settleDoor(ctx); err != nil || x.again(t) != "api web" {
		t.Errorf("deployed again twice: %v %s", err, x.again(t))
	}

	// The edge serves plain HTTP to the connector, and asks for no certificate.
	ds, err := s.desiredState(ctx, x.cp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ds.Tunnel == nil || !ds.BehindTunnel {
		t.Errorf("no connector: %+v", ds.Tunnel)
	}
	if !slices.ContainsFunc(ds.Routes, func(r protocol.Route) bool { return r.Host == "servera.example.com" }) {
		t.Errorf("the dashboard has no route: %+v", ds.Routes)
	}
	for _, r := range ds.Routes {
		if r.TLS != "none" || strings.HasSuffix(r.Host, "servera.run") {
			t.Errorf("route %+v", r)
		}
	}
	// On the computer itself everything goes on: the page Publish was pressed in too.
	for _, h := range []string{"k7f3q.servera.run.localhost", "servera.localhost"} {
		if !slices.ContainsFunc(ds.Routes, func(r protocol.Route) bool { return r.Host == h }) {
			t.Errorf("%s has no route", h)
		}
	}
	if d, err := s.domainServed(ctx, "web-shop.localhost"); err != nil || d.Hostname != "web-shop.example.com" {
		t.Errorf("web-shop.localhost is served by %q, %v", d.Hostname, err)
	}
	for host, want := range map[string]string{"k7f3q.servera.run.localhost:4080": "http://k7f3q.servera.run.localhost:4080", "servera.example.com": "https://servera.example.com",
		"evil.example": "https://servera.example.com"} {
		if site := s.passkeySite(&http.Request{Host: host}); site.Origin != want {
			t.Errorf("passkeys at %s are for %q", host, site.Origin)
		}
	}
	// The name of before is kept, not given back: it is where stopping leads.
	if s.freeName() == "" {
		t.Error("the held name would be released")
	}
	if st, err = s.publishStateOf(ctx); err != nil || st.CanPublish || !st.CanStop || !st.Open || st.Problem != "" {
		t.Errorf("published: %+v %v", st, err)
	}
	notPublished(t, s.publishUnder(ctx, target), "already")

	// Kept over a restart.
	again := newDomainsServer(t, x.store, "k7f3q.servera.run", "k7f3q.servera.run")
	again.cfg.Door = doorNone
	if !again.loadDoor(ctx) || !again.loadDomains(ctx) || again.door() != doorCloudflare || again.names().Panel != "servera.example.com" || again.privateNames() == nil {
		t.Errorf("after a restart: %s %+v", again.door(), again.names())
	}

	// Stop: a custom domain made under the domain since stays what it is.
	if _, err := x.store.db.Exec(ctx, `UPDATE deployments SET status='removed' WHERE status='active'`); err != nil {
		t.Fatal(err)
	}
	if _, err := x.store.db.Exec(ctx, `UPDATE deployments SET status='active' WHERE status='queued'`); err != nil {
		t.Fatal(err)
	}
	x.f.busy = 1 // the connector is just leaving
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.private() || s.names().Panel != "k7f3q.servera.run" || x.hosts(t) != "web-shop.k7f3q.servera.run www.example.com" {
		t.Errorf("stopped: %s %+v %s", s.door(), s.names(), x.hosts(t))
	}
	if err := s.settleDoor(ctx); err == nil {
		t.Error("a tunnel that was not removed counts as removed")
	}
	if st, err := s.publishStateOf(ctx); err != nil || !st.Closing {
		t.Errorf("being closed, and does not say so: %+v %v", st, err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := s.publishStateOf(ctx); err != nil || st.Closing {
		t.Errorf("closed, and does not say so: %+v %v", st, err)
	}
	if len(x.f.tunnels) != 0 || len(x.f.byName("servera.example.com")) != 0 || len(x.f.byName("web-shop.example.com")) != 0 {
		t.Errorf("left at Cloudflare: %v %+v", x.f.tunnels, x.f.records)
	}
	if again := x.again(t); again != "api web" {
		t.Errorf("deployed again after stopping: %q", again)
	}

	// And open once more.
	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := s.reconcileTunnel(ctx); err != nil || len(x.f.tunnels) != 1 {
		t.Errorf("the second time: %v %v", err, x.f.tunnels)
	}
}

// Made private when Cloudflare is not connected any more, it says that all of it is still there, until it
// is published again.
func TestPrivateWithoutCloudflareSaysWhatIsLeft(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	x.connect(t)
	s, ctx := x.s, t.Context()
	target := domainPair{Panel: "servera.example.com", Base: "example.com"}
	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := s.reconcileTunnel(ctx); err != nil || len(x.f.tunnels) != 1 {
		t.Fatalf("published: %v %v", err, x.f.tunnels)
	}
	if _, err := x.store.db.Exec(ctx, `DELETE FROM settings WHERE key=$1`, settingCloudflare); err != nil {
		t.Fatal(err)
	}
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := s.publishStateOf(ctx); err != nil || st.Closing || st.ClosingProblem == "" || len(x.f.tunnels) != 1 {
		t.Errorf("left at Cloudflare without a word: %+v %v %v", st, err, x.f.tunnels)
	}
	x.connect(t)
	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := s.publishStateOf(ctx); err != nil || st.Closing || st.ClosingProblem != "" || len(x.f.tunnels) != 0 {
		t.Errorf("published again in the same account, and closed: %+v %v %v", st, err, x.f.tunnels)
	}
}

// What is in an account the token of now does not reach stays said, through publishing in another one.
func TestPublishInAnotherAccountRemembersWhatIsLeft(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	x.connect(t)
	s, ctx := x.s, t.Context()
	target := domainPair{Panel: "servera.example.com", Base: "example.com"}
	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	var st tunnelState
	if _, err := s.loadSealed(ctx, settingTunnel, &st); err != nil {
		t.Fatal(err)
	}
	st.AccountID = "elsewhere"
	if err := s.saveSealed(ctx, settingTunnel, st); err != nil {
		t.Fatal(err)
	}
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err == nil {
		t.Fatal("closed in an account that cannot be reached")
	}
	left := func(when string) {
		t.Helper()
		if st, err := s.publishStateOf(ctx); err != nil || st.Closing || st.ClosingProblem == "" {
			t.Errorf("%s: left at Cloudflare without a word: %+v %v", when, st, err)
		}
	}
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "servera.other.test", Base: "other.test"}), "one of your Cloudflare account")
	left("refused")
	if err := s.publishUnder(ctx, target); err != nil {
		t.Fatal(err)
	}
	if st, err := s.publishStateOf(ctx); err != nil || st.ClosingProblem != "" {
		t.Errorf("said while it is published: %+v %v", st, err)
	}
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	left("private again")
}

// What cannot work is refused before anything changes, here or at Cloudflare.
func TestPublishRefusesWithoutAChange(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t, cfRecord{Type: "A", Name: "web-shop.example.com", Content: "192.0.2.9"})
	x.connect(t)
	s, ctx := x.s, t.Context()
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "servera.example.com", Base: "example.com"}), "web-shop.example.com")
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "servera.other.test", Base: "other.test"}), "one of your Cloudflare account")
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "servera.home.example.com", Base: "home.example.com"}), "one of your Cloudflare account")
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "a.b.example.com", Base: "example.com"}), "one name under")
	x.f.noTunnels = true
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "servera.example.com", Base: "example.com"}), "Cloudflare Tunnel → Edit")
	st, err := s.publishStateOf(ctx)
	if err != nil || len(st.Zones) == 0 || st.Zones[0].Problem != needsTunnelPermission {
		t.Errorf("the choice of domains: %+v %v", st.Zones, err)
	}
	if !s.private() || s.names().Panel != "k7f3q.servera.run" || len(x.f.tunnels) != 0 || x.hosts(t) != "web-shop.k7f3q.servera.run www.example.com" {
		t.Errorf("something changed: %s %+v %v %s", s.door(), s.names(), x.f.tunnels, x.hosts(t))
	}
}

// fakeNames is the names service's side of publishing: where the free name leads.
type fakeNames struct {
	mu     sync.Mutex
	target string
	down   bool
	refuse string // its own no
}

func (n *fakeNames) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.down || r.Header.Get("X-Api-User") != "k7f3q" || r.Header.Get("X-Api-Key") != "the-key" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if n.refuse != "" && r.URL.Path == "/v1/publish" {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": n.refuse})
		return
	}
	var in map[string]string
	_ = json.NewDecoder(r.Body).Decode(&in)
	switch r.URL.Path {
	case "/v1/publish":
		n.target = in["target"]
	case "/v1/unpublish":
		n.target = ""
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	_, _ = w.Write([]byte("{}"))
}

func (x *publishFixture) names(t *testing.T) *fakeNames {
	t.Helper()
	n := &fakeNames{}
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	x.s.cfg.NamesURL = srv.URL
	x.s.lookupEdge = func(context.Context) (string, error) { return "172.20.0.5", nil }
	return n
}

// Without a domain, the installation opens at the free name it has: every address stays what it is, and
// everything that carries it stands in the owner's account (ADR 0113).
func TestPublishAtTheFreeName(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	n := x.names(t)
	s, f, ctx := x.s, x.f, t.Context()
	s.lookupDNS = fakeDNS{} // before anything is looked up beside the test
	f.zones = nil           // an account of somebody who has no domain
	quiet, err := x.store.GetService(ctx, x.quiet.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.store.UpsertVariables(ctx, quiet.ProjectID, x.env, &quiet.ID, map[string]string{"S3": "${{files.S3_ENDPOINT}}"}, nil); err != nil {
		t.Fatal(err)
	}
	// Where apps reach their buckets: at the edge inside, or at Cloudflare like everybody.
	buckets := func(when string, inside bool) {
		t.Helper()
		ds, err := s.desiredState(ctx, x.cp.ID)
		if err != nil {
			t.Fatal(err)
		}
		aliases, endpoint := []string(nil), "https://s3.k7f3q.servera.run"
		if inside {
			aliases, endpoint = []string{"s3.k7f3q.servera.run"}, "http://s3.k7f3q.servera.run"
		}
		if !slices.Equal(ds.EdgeAliases, aliases) || s.storageEndpoint() != endpoint {
			t.Errorf("%s: buckets at %s, aliases %v", when, s.storageEndpoint(), ds.EdgeAliases)
		}
	}
	buckets("private", true)
	const name, target = "k7f3q.servera.run", "servera-k7f3q.pages.dev"

	st, err := s.publishStateOf(ctx)
	if err != nil || st.Free == nil || st.Free.Name != name || st.Free.Problem != "" || len(st.Free.Accounts) != 0 {
		t.Fatalf("before Cloudflare is connected: %+v %v", st.Free, err)
	}
	notPublished(t, s.publishFree(ctx, ""), "not connected")
	x.connect(t)
	if st, err = s.publishStateOf(ctx); err != nil || st.Problem != "" || len(st.Free.Accounts) != 1 || st.Free.Accounts[0].Name != "Home" {
		t.Fatalf("connected: %+v %+v %v", st, st.Free, err)
	}
	if err := s.publishFree(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if s.private() || !s.tunnelEnabled() || !s.freeDoor() || s.names().Panel != name || x.hosts(t) != "web-shop."+name+" www.example.com" {
		t.Fatalf("door %s, names %+v, addresses %s", s.door(), s.names(), x.hosts(t))
	}
	if n.target != target {
		t.Errorf("the name leads to %q", n.target)
	}
	if u := s.openURL("web-shop." + name); u != "https://web-shop."+name {
		t.Errorf("the app is at %s", u)
	}
	var service, worker string
	for at, body := range f.things {
		switch {
		case strings.HasPrefix(at, "connectivity/"):
			service = body
		case strings.HasPrefix(at, "workers/"):
			worker = body
		}
	}
	if !strings.Contains(service, `"ipv4":"172.20.0.5"`) || !strings.Contains(service, `"tunnel_id":"tun`) {
		t.Errorf("the edge behind the tunnel: %s", service)
	}
	if !strings.Contains(worker, `"type":"vpc_service"`) || !strings.Contains(worker, "env.EDGE.fetch") {
		t.Errorf("the Worker: %s", worker)
	}
	if p := f.things["pages/projects/servera-k7f3q"]; !strings.Contains(p, `"DOOR"`) || strings.Count(p, `"fail_open":false`) != 2 || f.things["pages/projects/servera-k7f3q/deployments"] == "" {
		t.Errorf("the Pages project: %s", p)
	}

	turn := func() {
		t.Helper()
		if err := s.reconcileTunnel(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s.settleDoor(ctx); err != nil {
			t.Fatal(err)
		}
	}
	turn()
	for _, h := range []string{name, "s3." + name, "web-shop." + name, "www.example.com"} {
		if f.domains[h] != "initializing" {
			t.Errorf("%s: %q", h, f.domains[h])
		}
	}
	// The buckets' address is not open yet, so apps go on inside and none is deployed again.
	buckets("opening", true)
	if again := x.again(t); again != "" {
		t.Errorf("deployed again before the buckets open: %s", again)
	}
	// On its way is no problem, and says what it waits for.
	if st, err = s.publishStateOf(ctx); err != nil || st.Problem != "" || st.CanPublish || !st.CanStop || st.Free != nil {
		t.Errorf("opening: %+v %v", st, err)
	}
	if d := s.checkTunnelDomain(ctx, "web-shop."+name, s.through); d.State != DNSReady || !strings.Contains(d.Detail, "certificate") {
		t.Errorf("an address on its way: %+v", d)
	}
	if d := s.checkTunnelDomain(ctx, "www.example.com", s.through); d.State != DNSMissing {
		t.Errorf("a domain of their own: %+v", d)
	}
	for _, c := range []struct {
		dns   fakeDNS
		state string
	}{
		{fakeDNS{cname: map[string]string{"www.example.com": target + "."}}, DNSReady},
		{fakeDNS{ips: map[string][]string{"www.example.com": {"203.0.113.50"}}}, DNSElsewhere},
	} {
		s.lookupDNS = c.dns
		if d := s.checkTunnelDomain(ctx, "www.example.com", s.through); d.State != c.state {
			t.Errorf("a domain of their own with %+v: %+v", c.dns, d)
		}
	}
	if r := s.records(Domain{Hostname: "www.example.com", Kind: "custom"}, "", nil); len(r) != 1 || r[0] != (DNSRecord{Type: "CNAME", Name: "www", Value: target}) {
		t.Errorf("the record it needs: %+v", r)
	}
	for h := range f.domains {
		f.domains[h] = "active"
	}
	turn()
	if d := s.checkTunnelDomain(ctx, "web-shop."+name, s.through); d.State != DNSLive {
		t.Errorf("live: %+v", d)
	}
	// It is open once every address is: the dashboard's certificate may be there before an app's.
	s.through = func(_ context.Context, host string) error {
		if host == "web-shop."+name {
			return errors.New("handshake failure")
		}
		return nil
	}
	if st, err = s.publishStateOf(ctx); err != nil || st.Open {
		t.Errorf("open before the app answers: %+v %v", st, err)
	}
	s.through = func(context.Context, string) error { return nil }
	if st, err = s.publishStateOf(ctx); err != nil || !st.Open {
		t.Errorf("not open: %+v %v", st, err)
	}
	// No address changed, so only what uses a bucket is deployed again: that opens over https now.
	buckets("open", false)
	if again := x.again(t); again != "quiet" {
		t.Errorf("deployed again: %s", again)
	}
	if err := s.stageMove(ctx, domainPair{Panel: "servera.example.com", Base: "apps.example.com"}, "dashboard"); err == nil || !strings.Contains(err.Error(), "stop publishing") {
		t.Errorf("a move while published at the free name: %v", err)
	}
	// A token that could not keep it open does not take the place of the one that does.
	c, err := s.cloudflare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if why := s.publishedTrouble(ctx, c, nil); why != "" {
		t.Errorf("the token there is: %s", why)
	}
	f.lacks = "pages/"
	if why := s.publishedTrouble(ctx, c, nil); !strings.Contains(why, "Pages") {
		t.Errorf("a token without Pages: %q", why)
	}
	f.lacks = ""
	// A restart while the names service is away: the name leads there already, and visitors come.
	kept := s.tunnel
	s.tunnel, n.down = &tunnelKeeper{kick: make(chan struct{}, 1)}, true
	turn()
	if h, _ := s.tunnelHostStatus("web-shop." + name); !h.Routed {
		t.Errorf("after a restart without the names service: %+v", h)
	}
	s.tunnel, n.down = kept, false

	// Nothing is written while nothing changed; an edge at another address is told, and only that.
	f.log = nil
	turn()
	if len(f.log) != 0 {
		t.Errorf("a quiet turn: %v", f.log)
	}
	s.lookupEdge = func(context.Context) (string, error) { return "172.20.0.9", nil }
	turn()
	if len(f.log) != 1 || !strings.HasPrefix(f.log[0], "PUT connectivity/") {
		t.Errorf("the edge moved: %v", f.log)
	}
	// An address added since opens too, one removed goes, and what was deleted there is made again.
	if _, err := x.store.CreateDomain(ctx, x.api.ID, x.env, "api-shop."+name, "generated", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := x.store.db.Exec(ctx, `DELETE FROM domains WHERE hostname='www.example.com'`); err != nil {
		t.Fatal(err)
	}
	turn()
	if _, still := f.domains["www.example.com"]; still || f.domains["api-shop."+name] == "" {
		t.Errorf("the project's domains: %v", f.domains)
	}
	delete(f.things, "pages/projects/servera-k7f3q")
	if err := s.reconcileTunnel(ctx); err == nil {
		t.Error("a deleted project went unnoticed")
	}
	turn()
	if f.things["pages/projects/servera-k7f3q"] == "" {
		t.Error("the deleted project was not made again")
	}

	// Kept over a restart.
	other := newDomainsServer(t, x.store, name, name)
	other.cfg.Door = doorNone
	if !other.loadDoor(ctx) || !other.loadDomains(ctx) || !other.freeDoor() {
		t.Errorf("after a restart: %s", other.door())
	}

	// Stop: the name leads nowhere before anything else goes, and nothing is left.
	n.down = true
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err == nil || len(f.things) == 0 {
		t.Errorf("taken away while the name still leads there: %v %v", err, f.things)
	}
	notPublished(t, s.publishFree(ctx, ""), "taken away yet")
	n.down = false
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if n.target != "" || len(f.things) != 0 || len(f.domains) != 0 || len(f.tunnels) != 0 {
		t.Errorf("left: %q %v %v %v", n.target, f.things, f.domains, f.tunnels)
	}
	if !s.private() || x.hosts(t) != "web-shop."+name {
		t.Errorf("stopped: %s %s", s.door(), x.hosts(t))
	}
	buckets("stopped", true)
	f.forgets = 1 // the project of before is still being forgotten
	if err := s.publishFree(ctx, "acc1"); err != nil || n.target != target || f.things["pages/projects/servera-k7f3q/deployments"] == "" {
		t.Errorf("once more: %v %q", err, n.target)
	}
}

// What stops it is said, and nothing is left behind here or there.
func TestPublishAtTheFreeNameRefuses(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	n := x.names(t)
	x.connect(t)
	s, ctx := x.s, t.Context()
	x.f.lacks = "workers/"
	notPublished(t, s.publishFree(ctx, ""), "lacks a permission: Workers Scripts")
	if st, err := s.publishStateOf(ctx); err != nil || !strings.Contains(st.Free.Problem, "Workers Scripts") || st.Zones[0].Problem != "" {
		t.Errorf("the choice: %+v %v", st.Free, err)
	}
	x.f.lacks = ""
	notPublished(t, s.publishFree(ctx, "acc2"), "this account")
	n.down = true
	notPublished(t, s.publishFree(ctx, ""), "503")
	n.down = false
	// What was made before the names service failed could not be taken away then; the next try uses it.
	if !s.private() || s.names().Panel != "k7f3q.servera.run" {
		t.Errorf("something changed: %s", s.door())
	}
	if !s.doorNow.Load().Closing {
		t.Error("what is left is not taken away later")
	}
	// With a token of another account since, that stays there, and publishing goes on.
	other := newDomainsServer(t, x.store, "k7f3q.servera.run", "k7f3q.servera.run")
	other.cfg.Door = doorNone
	if _, err := x.store.db.Exec(ctx, `DELETE FROM settings WHERE key=$1`, settingDoor); err != nil {
		t.Fatal(err)
	}
	if !other.loadDoor(ctx) || !other.doorNow.Load().Closing {
		t.Error("a restart in the middle of publishing forgets what stands at Cloudflare")
	}
	if err := s.publishFree(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(x.f.tunnels) != 1 {
		t.Errorf("tunnels: %v", x.f.tunnels)
	}
}

// What happens to an installation while it is published at the free name: its tunnel deleted, the name
// refused, an app that was being built when the buckets opened; and a token that reads no records.
func TestPublishedAtTheFreeNameGoesOn(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	n := x.names(t)
	x.connect(t)
	s, f, ctx := x.s, x.f, t.Context()
	const target = "servera-k7f3q.pages.dev"
	project := x.quiet.ProjectID
	for _, sv := range []Service{x.quiet, x.api} {
		if err := x.store.UpsertVariables(ctx, project, x.env, &sv.ID, map[string]string{"S3": "${{files.S3_ENDPOINT}}"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	turn := func() {
		t.Helper()
		if err := s.keepTunnel(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s.settleDoor(ctx); err != nil {
			t.Fatal(err)
		}
	}
	status := func(sv Service, from, to string) {
		t.Helper()
		if _, err := x.store.db.Exec(ctx, `UPDATE deployments SET status=$4 WHERE service_id=$1 AND environment_id=$2 AND status=$3`, sv.ID, x.env, from, to); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.publishFree(ctx, ""); err != nil {
		t.Fatal(err)
	}
	turn()
	status(x.api, "active", "building") // it was told the address inside before it was built
	for h := range f.domains {
		f.domains[h] = "active"
	}
	turn()
	if again := x.again(t); again != "quiet" || !s.doorNow.Load().Redeploy || s.storageInside() {
		t.Errorf("the buckets are open: deployed again %q, door %+v", again, s.doorNow.Load())
	}
	turn()
	if again := x.again(t); again != "quiet" {
		t.Errorf("deployed again at every turn: %q", again)
	}
	status(x.api, "building", "active")
	turn()
	if again := x.again(t); again != "api quiet" || s.doorNow.Load().Redeploy {
		t.Errorf("once it runs: deployed again %q, door %+v", again, s.doorNow.Load())
	}

	// Its tunnel is deleted at Cloudflare: another carries the same project, and the name is known to lead there.
	clear(f.tunnels)
	turn()
	var st tunnelState
	if ok, err := s.loadSealed(ctx, settingTunnel, &st); err != nil || !ok || st.Free == nil || !st.Free.Asked || !st.Free.Pointed || len(f.tunnels) != 1 {
		t.Fatalf("after the tunnel was deleted: %+v %v", st.Free, err)
	}
	for at, body := range f.things {
		if strings.HasPrefix(at, "connectivity/") && !strings.Contains(body, st.TunnelID) {
			t.Errorf("the service still leads through the old tunnel: %s", body)
		}
	}

	// A name that is refused is said, not taken for a service that is away.
	n.refuse = "k7f3q.servera.run is suspended"
	s.tunnel.mu.Lock()
	s.tunnel.target = ""
	s.tunnel.mu.Unlock()
	if err := s.keepTunnel(ctx); err == nil || !strings.Contains(err.Error(), "suspended") {
		t.Errorf("a suspended name: %v", err)
	}
	n.refuse = ""

	f.lacks = "dns" // enough for the free name
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if n.target != "" || len(f.things) != 0 || len(f.tunnels) != 0 || s.doorNow.Load().Closing {
		t.Errorf("left: %q %v %v", n.target, f.things, f.tunnels)
	}
}

// Stopped at a domain and published at the free name before anything was deployed again: what holds the
// addresses under the domain still is.
func TestPublishAtTheFreeNameRightAfterADomain(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	x.names(t)
	x.connect(t)
	s, ctx := x.s, t.Context()
	if err := s.publishUnder(ctx, domainPair{Panel: "servera.example.com", Base: "example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.keepTunnel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := x.store.db.Exec(ctx, `UPDATE deployments SET status='removed' WHERE status='active' AND service_id<>$1`, x.quiet.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := x.store.db.Exec(ctx, `UPDATE deployments SET status='active' WHERE status='queued'`); err != nil {
		t.Fatal(err)
	}
	if err := s.makePrivate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.publishFree(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if again := x.again(t); again != "api web" {
		t.Errorf("deployed again: %q", again)
	}
}
