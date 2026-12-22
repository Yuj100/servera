package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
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
		if r.TLS != "none" || strings.Contains(r.Host, "servera.run") {
			t.Errorf("route %+v", r)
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
	if err := s.settleDoor(ctx); err != nil {
		t.Fatal(err)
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
