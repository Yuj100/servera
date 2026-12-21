package server

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

func newDomainsServer(t *testing.T, store *Store, panel, base string) *Server {
	t.Helper()
	s := &Server{store: store, log: slog.New(slog.DiscardHandler),
		cfg: Config{PanelDomain: panel, BaseDomain: base, PanelUpstream: "servera-server:8080"}}
	s.hub = newHub(s)
	s.domainMoveKick = make(chan struct{}, 1)
	return s
}

// proven marks the staged move as answering, as a probe would.
func proven(t *testing.T, s *Server) {
	t.Helper()
	if err := s.setDomains(t.Context(), nil, func(d *domainsSetting) error {
		now := time.Now().UTC()
		d.Move.ProvenAt = &now
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A move renames every app name under the apps domain in one step and keeps the old one, which goes
// on being served, found and reserved until it is retired; moving back swaps them, names made
// meanwhile included (ADR 0095).
func TestDomainMoveRenamesKeepsAndRetires(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, ws.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	web, _ := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	api, _ := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "api", Kind: "app"})
	for _, d := range []struct{ svc, host, kind string }{
		{web.ID.String(), "web-shop.old.test", "generated"},
		{web.ID.String(), "shop.example.com", "custom"},
		{web.ID.String(), "promo.old.test", "custom"}, // an administrator's name under the apps domain
	} {
		sv := web
		if d.svc == api.ID.String() {
			sv = api
		}
		if _, err := store.CreateDomain(ctx, sv.ID, env.ID, d.host, d.kind, nil); err != nil {
			t.Fatal(err)
		}
	}

	s := newDomainsServer(t, store, "panel.old.test", "old.test")
	s.loadDomains(ctx)
	if n := s.names(); n.Panel != "panel.old.test" || n.Base != "old.test" {
		t.Fatalf("seeded %+v", n)
	}
	if err := s.stageMove(ctx, domainPair{Panel: "panel.new.test", Base: "new.test"}, "dashboard"); err != nil {
		t.Fatal(err)
	}
	if n := s.names(); n.StagedPanel != "panel.new.test" || n.Panel != "panel.old.test" {
		t.Fatalf("staged %+v", n)
	}
	if err := s.stageMove(ctx, domainPair{Panel: "x.other.test", Base: "other.test"}, "dashboard"); err == nil {
		t.Fatal("a second move was staged")
	}
	if err := s.commitMove(ctx, "", "dashboard"); err == nil {
		t.Fatal("an unproven move was committed")
	}
	proven(t, s)
	if err := s.commitMove(ctx, "", "dashboard"); err != nil {
		t.Fatal(err)
	}
	n := s.names()
	if n.Panel != "panel.new.test" || n.Base != "new.test" || n.PrevPanel != "panel.old.test" || n.PrevBase != "old.test" || n.StagedPanel != "" {
		t.Fatalf("moved %+v", n)
	}
	if got := s.publicURL(); got != "https://panel.new.test" {
		t.Errorf("publicURL %s", got)
	}
	ds, _ := store.ListDomains(ctx, web.ID, env.ID)
	got := map[string]string{}
	for _, d := range ds {
		got[d.Hostname] = d.PreviousHostname
	}
	want := map[string]string{"web-shop.new.test": "web-shop.old.test", "promo.new.test": "promo.old.test", "shop.example.com": ""}
	for h, prev := range want {
		if p, ok := got[h]; !ok || p != prev {
			t.Errorf("%s: previous %q (present %v), want %q; all %v", h, p, ok, prev, got)
		}
	}
	// The old name is still the service's: edges ask about it, nobody else can take it.
	if d, err := store.DomainByHost(ctx, "web-shop.old.test"); err != nil || d.ServiceID != web.ID {
		t.Errorf("old name not found: %v %v", d, err)
	}
	if !store.HostnameTakenByOther(ctx, "web-shop.old.test", api.ID) {
		t.Error("the old name looks free")
	}
	if _, err := store.CreateDomain(ctx, api.ID, env.ID, "web-shop.old.test", "custom", nil); err == nil {
		t.Error("another service took a name still served for its owner")
	}
	if _, err := s.store.db.Exec(ctx, `UPDATE domains SET hostname='promo.old.test' WHERE hostname='web-shop.new.test'`); err == nil {
		t.Error("a name became current while it is another domain's previous name")
	}
	// A move while the old names are served is refused.
	if err := s.stageMove(ctx, domainPair{Panel: "x.other.test", Base: "other.test"}, "dashboard"); err == nil {
		t.Error("staged a move during grace")
	}

	// A name made during grace, under the new apps domain, follows a move back.
	if _, err := store.CreateDomain(ctx, api.ID, env.ID, "api-shop.new.test", "generated", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.moveBack(ctx); err != nil {
		t.Fatal(err)
	}
	n = s.names()
	if n.Panel != "panel.old.test" || n.Base != "old.test" || n.PrevPanel != "panel.new.test" || n.PrevBase != "new.test" {
		t.Fatalf("back %+v", n)
	}
	all := map[string]string{}
	for _, sv := range []*Service{&web, &api} {
		ds, _ := store.ListDomains(ctx, sv.ID, env.ID)
		for _, d := range ds {
			all[d.Hostname] = d.PreviousHostname
		}
	}
	for h, prev := range map[string]string{"web-shop.old.test": "web-shop.new.test", "promo.old.test": "promo.new.test", "api-shop.old.test": "api-shop.new.test"} {
		if all[h] != prev {
			t.Errorf("after moving back %s: previous %q, want %q (all %v)", h, all[h], prev, all)
		}
	}

	if err := s.retireNames(ctx); err != nil {
		t.Fatal(err)
	}
	if n := s.names(); n.PrevPanel != "" || n.PrevBase != "" {
		t.Errorf("retired %+v", n)
	}
	var left int
	_ = store.db.QueryRow(ctx, `SELECT count(*) FROM domains WHERE previous_hostname IS NOT NULL`).Scan(&left)
	if left != 0 {
		t.Errorf("%d previous names left after retiring", left)
	}
	if _, err := store.CreateDomain(ctx, api.ID, env.ID, "web-shop.new.test", "custom", nil); err != nil {
		t.Errorf("a retired name is still reserved: %v", err)
	}
}

// The env seeds the pair once; after that the stored pair wins while the env is what it seeded. A
// changed env stages a move, never applied unproven, and a cancelled one is not staged again.
func TestDomainsFollowTheEnvOnlyThroughAMove(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	s := newDomainsServer(t, store, "panel.old.test", "old.test")
	s.loadDomains(ctx)
	s2 := newDomainsServer(t, store, "panel.old.test", "old.test")
	s2.loadDomains(ctx)
	if st, _ := s2.domainsSetting(ctx); st.Move != nil || st.Panel != "panel.old.test" {
		t.Fatalf("same env: %+v", st)
	}
	edited := newDomainsServer(t, store, "panel.new.test", "new.test")
	edited.loadDomains(ctx)
	st, _ := edited.domainsSetting(ctx)
	if st.Move == nil || st.Move.Origin != "env" || st.Move.Panel != "panel.new.test" {
		t.Fatalf("env move not staged: %+v", st)
	}
	if n := edited.names(); n.Panel != "panel.old.test" || n.StagedPanel != "panel.new.test" {
		t.Errorf("an unproven env pair is served: %+v", n)
	}
	if err := edited.cancelMove(ctx); err != nil {
		t.Fatal(err)
	}
	again := newDomainsServer(t, store, "panel.new.test", "new.test")
	again.loadDomains(ctx)
	if st, _ := again.domainsSetting(ctx); st.Move != nil {
		t.Errorf("a cancelled env move came back: %+v", st.Move)
	}
}

// After a move the edges serve the new names and, until retired, the old ones: the dashboard on the
// control plane's server, every app name on every server. A server that connected through the old
// dashboard name is told the new address.
func TestDomainMoveRoutesBothNames(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, _ := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	p, env, _ := store.CreateProject(ctx, ws.ID, "Shop", "")
	web, _ := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	cp, _ := store.CreateNode(ctx, "cp", hashToken("cp"), true)
	worker, _ := store.CreateNode(ctx, "worker", hashToken("worker"), true)
	if _, err := store.CreateDomain(ctx, web.ID, env.ID, "web-shop.old.test", "generated", nil); err != nil {
		t.Fatal(err)
	}
	cfg := model.ServiceConfig{}
	cfg.Networking.Port = 80
	d := Deployment{ServiceID: web.ID, EnvironmentID: env.ID, Trigger: "manual", Config: cfg}
	if err := store.CreateDeployment(ctx, &d); err != nil {
		t.Fatal(err)
	}
	_ = store.SetDeploymentNode(ctx, d.ID, cp.ID)
	if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='active', image='web:1', finished_at=now() WHERE id=$1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetNodeConnectHost(ctx, worker.ID, "panel.old.test"); err != nil {
		t.Fatal(err)
	}

	s := newDomainsServer(t, store, "panel.old.test", "old.test")
	s.cfg.BootstrapNodeName = "cp"
	s.hub.status[cp.ID] = protocol.NodeStatus{Workloads: []protocol.WorkloadStatus{
		{Name: "web-1", DeploymentID: d.ID.String(), State: protocol.StateHealthy, IP: "10.200.0.5"}}}
	s.loadDomains(ctx)
	if err := s.stageMove(ctx, domainPair{Panel: "panel.new.test", Base: "new.test"}, "dashboard"); err != nil {
		t.Fatal(err)
	}
	proven(t, s)
	if err := s.commitMove(ctx, "", "dashboard"); err != nil {
		t.Fatal(err)
	}
	// The worker's agent knows how to follow (registered after the push: it has no connection here).
	s.hub.mu.Lock()
	s.hub.agents[worker.ID] = &agentConn{nodeID: worker.ID, features: []string{protocol.FeatureServerURL}}
	s.hub.mu.Unlock()
	hosts := func(nodeID string) []string {
		t.Helper()
		var id = cp.ID
		if nodeID == "worker" {
			id = worker.ID
		}
		ds, err := s.desiredState(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range ds.Routes {
			out = append(out, r.Host)
		}
		return out
	}
	cpHosts := hosts("cp")
	for _, h := range []string{"panel.new.test", "panel.old.test", "web-shop.new.test", "web-shop.old.test"} {
		if !slices.Contains(cpHosts, h) {
			t.Errorf("the control plane's edge lacks %s: %v", h, cpHosts)
		}
	}
	ds, err := s.desiredState(ctx, worker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ds.ControlPlane == nil || ds.ControlPlane.URL != "wss://panel.new.test/api/agent/connect" || ds.ControlPlane.Fallback != "wss://panel.old.test/api/agent/connect" {
		t.Errorf("the worker is not told the new address: %+v", ds.ControlPlane)
	}
	for _, r := range ds.Routes {
		if r.Host == "panel.new.test" || r.Host == "panel.old.test" {
			t.Errorf("the worker serves the dashboard: %v", r.Host)
		}
	}
	// Once it reconnected through the new name, it is told nothing more.
	_ = store.SetNodeConnectHost(ctx, worker.ID, "panel.new.test")
	if ds, _ := s.desiredState(ctx, worker.ID); ds.ControlPlane != nil {
		t.Errorf("a follower is told again: %+v", ds.ControlPlane)
	}
	s.hub.mu.Lock()
	delete(s.hub.agents, worker.ID)
	s.hub.mu.Unlock()
	if err := s.retireNames(ctx); err != nil {
		t.Fatal(err)
	}
	if hs := hosts("cp"); slices.Contains(hs, "panel.old.test") || slices.Contains(hs, "web-shop.old.test") {
		t.Errorf("retired names still served: %v", hs)
	}
}
