package server

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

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
	if err := s.setDomains(t.Context(), func(d *domainsSetting) error {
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
	// All of them led here; under another name none has yet, and that is nothing broken.
	if _, err := store.db.Exec(ctx, `UPDATE domains SET dns_state='live', dns_checked_at=now(), reached_at=now()`); err != nil {
		t.Fatal(err)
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
		if (d.ReachedAt != nil) != (d.PreviousHostname == "") {
			t.Errorf("%s, before %q: last led here %v", d.Hostname, d.PreviousHostname, d.ReachedAt)
		}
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
	if err := s.moveBack(ctx, ""); err != nil {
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
	// Once it reconnected through the new name, it is told the same: it keeps its fallback.
	_ = store.SetNodeConnectHost(ctx, worker.ID, "panel.new.test")
	if ds, _ := s.desiredState(ctx, worker.ID); ds.ControlPlane == nil || ds.ControlPlane.URL != "wss://panel.new.test/api/agent/connect" || ds.ControlPlane.Only {
		t.Errorf("a follower during grace: %+v", ds.ControlPlane)
	}
	s.hub.mu.Lock()
	delete(s.hub.agents, worker.ID)
	s.hub.mu.Unlock()
	if err := s.retireNames(ctx); err != nil {
		t.Fatal(err)
	}
	// Retired: the new address alone, never the old name nor the .env's.
	s.hub.mu.Lock()
	s.hub.agents[worker.ID] = &agentConn{nodeID: worker.ID, features: []string{protocol.FeatureServerURL}}
	s.hub.mu.Unlock()
	if ds, _ := s.desiredState(ctx, worker.ID); ds.ControlPlane == nil || !ds.ControlPlane.Only || ds.ControlPlane.Fallback != "" {
		t.Errorf("after retiring: %+v", ds.ControlPlane)
	}
	s.hub.mu.Lock()
	delete(s.hub.agents, worker.ID)
	s.hub.mu.Unlock()
	if hs := hosts("cp"); slices.Contains(hs, "panel.old.test") || slices.Contains(hs, "web-shop.old.test") {
		t.Errorf("retired names still served: %v", hs)
	}
}

// Moving the apps domain up a level (apps.example.com to example.com) leaves the custom domains that
// were already under example.com alone, then and on the way back; a rename onto one of them is
// refused before anything moves (findings of the ADR 0095 review).
func TestDomainMoveLeavesNamesThatWereThereAlone(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, _ := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	p, env, _ := store.CreateProject(ctx, ws.ID, "Shop", "")
	web, _ := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	for _, h := range []struct{ host, kind string }{
		{"web-shop.apps.example.com", "generated"}, {"www.example.com", "custom"}, {"shop.example.com", "custom"},
	} {
		if _, err := store.CreateDomain(ctx, web.ID, env.ID, h.host, h.kind, nil); err != nil {
			t.Fatal(err)
		}
	}
	s := newDomainsServer(t, store, "panel.apps.example.com", "apps.example.com")
	s.loadDomains(ctx)

	// A name that would be renamed onto an existing one is refused up front.
	if _, err := store.CreateDomain(ctx, web.ID, env.ID, "www.apps.example.com", "custom", nil); err != nil {
		t.Fatal(err)
	}
	if problems, _ := s.checkPair(ctx, domainPair{Panel: "servera.example.com", Base: "example.com"}); len(problems) == 0 {
		t.Fatal("a rename onto www.example.com was not refused")
	}
	if _, err := store.db.Exec(ctx, `DELETE FROM domains WHERE hostname='www.apps.example.com'`); err != nil {
		t.Fatal(err)
	}

	if err := s.stageMove(ctx, domainPair{Panel: "servera.example.com", Base: "example.com"}, "dashboard"); err != nil {
		t.Fatal(err)
	}
	if n := s.names(); n.CheckHost == "" || !strings.HasSuffix(n.CheckHost, ".example.com") {
		t.Errorf("the apps wildcard is not proven on its own: %+v", n)
	}
	proven(t, s)
	if err := s.commitMove(ctx, "", "dashboard"); err != nil {
		t.Fatal(err)
	}
	if err := s.moveBack(ctx, ""); err != nil {
		t.Fatal(err)
	}
	ds, _ := store.ListDomains(ctx, web.ID, env.ID)
	got := map[string]string{}
	for _, d := range ds {
		got[d.Hostname] = d.PreviousHostname
	}
	want := map[string]string{"web-shop.apps.example.com": "web-shop.example.com", "www.example.com": "", "shop.example.com": ""}
	if len(got) != len(want) {
		t.Fatalf("domains %v, want %v", got, want)
	}
	for h, prev := range want {
		if p, ok := got[h]; !ok || p != prev {
			t.Errorf("%s: previous %q (present %v), want %q; all %v", h, p, ok, prev, got)
		}
	}
	// Two moves back at once: the second finds nothing to do, and the rows stay with the setting.
	if err := s.moveBack(ctx, ""); err != nil {
		t.Fatal(err) // back again: a legitimate second switch
	}
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- s.retireNames(ctx) }()
	}
	e1, e2 := <-errs, <-errs
	if (e1 == nil) == (e2 == nil) {
		t.Errorf("two retires at once: %v, %v; want exactly one to run", e1, e2)
	}
	var stray int
	_ = store.db.QueryRow(ctx, `SELECT count(*) FROM domains WHERE previous_hostname IS NOT NULL`).Scan(&stray)
	if stray != 0 {
		t.Errorf("%d previous names left", stray)
	}
}

// A move the env asked for, once made, is what the env seeds: a later move back in the dashboard
// stays across restarts. A cancelled env move stays cancelled after a dashboard move.
func TestEnvMoveSeedsAndStays(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	s := newDomainsServer(t, store, "panel.old.test", "old.test")
	s.loadDomains(ctx)
	edited := newDomainsServer(t, store, "panel.new.test", "new.test")
	edited.loadDomains(ctx)
	proven(t, edited)
	if err := edited.commitMove(ctx, "", "env"); err != nil {
		t.Fatal(err)
	}
	if st, _ := edited.domainsSetting(ctx); st.Seed != (domainPair{Panel: "panel.new.test", Base: "new.test"}) {
		t.Fatalf("seed %+v", st.Seed)
	}
	if err := edited.moveBack(ctx, ""); err != nil {
		t.Fatal(err)
	}
	again := newDomainsServer(t, store, "panel.new.test", "new.test")
	again.loadDomains(ctx)
	if st, _ := again.domainsSetting(ctx); st.Move != nil || st.Panel != "panel.old.test" {
		t.Errorf("a restart undid the move back: %+v", st)
	}
	// The env changing again while its move is staged replaces nothing: the stale move ends.
	if err := again.retireNames(ctx); err != nil {
		t.Fatal(err)
	}
	third := newDomainsServer(t, store, "panel.third.test", "third.test")
	third.loadDomains(ctx)
	fourth := newDomainsServer(t, store, "panel.fourth.test", "fourth.test")
	fourth.loadDomains(ctx)
	if st, _ := fourth.domainsSetting(ctx); st.Move == nil || st.Move.Panel != "panel.fourth.test" {
		t.Errorf("the env's latest pair is not the one staged: %+v", st.Move)
	}
}

// A name generated from the names read just before a switch committed lands under the old apps
// domain: the sweep moves it on, and Move Back takes it back, without comparing clocks. Retire is
// refused while a server still dials the old dashboard name, and a Move Back sent twice moves back
// once. A switch that would hand a service the dashboard's name is refused.
func TestDomainSwitchStragglersAndGuards(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, _ := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	p, env, _ := store.CreateProject(ctx, ws.ID, "Shop", "")
	web, _ := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	if _, err := store.CreateDomain(ctx, web.ID, env.ID, "web-shop.old.test", "generated", nil); err != nil {
		t.Fatal(err)
	}
	s := newDomainsServer(t, store, "panel.old.test", "old.test")
	s.loadDomains(ctx)
	if err := s.stageMove(ctx, domainPair{Panel: "panel.new.test", Base: "new.test"}, "dashboard"); err != nil {
		t.Fatal(err)
	}
	proven(t, s)
	if err := s.commitMove(ctx, "", "dashboard"); err != nil {
		t.Fatal(err)
	}
	// Generated a moment before the switch, inserted after it.
	late, err := store.CreateDomain(ctx, web.ID, env.ID, "late-shop.old.test", "generated", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.sweepStragglers(ctx)
	if d, _ := store.GetDomain(ctx, late.ID); d.Hostname != "late-shop.new.test" || d.PreviousHostname != "late-shop.old.test" {
		t.Fatalf("straggler: %q (previous %q)", d.Hostname, d.PreviousHostname)
	}

	// A server still on the old dashboard name holds Retire back.
	node, _ := store.CreateNode(ctx, "edge-1", hashToken("edge-1"), true)
	_ = store.SetNodeConnectHost(ctx, node.ID, "panel.old.test")
	var behind *serversBehindError
	if err := s.retireNames(ctx); !errors.As(err, &behind) || !strings.Contains(err.Error(), "edge-1") {
		t.Fatalf("retire with a server behind: %v", err)
	}

	// Move Back, sent twice: the second finds the dashboard already back.
	if err := s.moveBack(ctx, "panel.old.test"); err != nil {
		t.Fatal(err)
	}
	if err := s.moveBack(ctx, "panel.old.test"); err == nil || s.names().Panel != "panel.old.test" {
		t.Fatalf("a repeated Move Back moved again: %v, panel %s", err, s.names().Panel)
	}
	for id, want := range map[uuid.UUID]string{late.ID: "late-shop.old.test"} {
		if d, _ := store.GetDomain(ctx, id); d.Hostname != want {
			t.Errorf("after moving back %s, want %s", d.Hostname, want)
		}
	}

	// Forward again, then a name made under the new apps domain that would become the dashboard's
	// on the way back: refused, nothing moves.
	if err := s.moveBack(ctx, "panel.new.test"); err != nil {
		t.Fatal(err)
	}
	// (Stored directly: the API refuses the dashboard's names, but not every writer goes through it.)
	clash, err := store.CreateDomain(ctx, web.ID, env.ID, "panel.new.test", "generated", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.moveBack(ctx, "panel.old.test"); err == nil || !strings.Contains(err.Error(), "Servera itself uses") {
		t.Errorf("a switch that hands a service the dashboard's name: %v", err)
	}
	_ = store.DeleteDomain(ctx, clash.ID)
	if s.names().Panel != "panel.new.test" {
		t.Errorf("a refused switch moved: %+v", s.names())
	}
}

// New addresses carry a renamed project's present name, never one that was given to somebody else,
// and asking for one again after a rename does not make a second.
func TestGeneratedHostAfterARename(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	s := newDomainsServer(t, store, "servera.example.com", "apps.example.com")
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	host := func(p Project, env Environment, name string) string {
		t.Helper()
		sv := Service{ID: uuid.New(), Slug: name}
		return strings.TrimSuffix(s.generatedHost(ctx, sv, p, env, true), ".apps.example.com")
	}
	make := func(name string) (Project, Environment) {
		t.Helper()
		p, env, err := store.CreateProject(ctx, ws.ID, name, "")
		if err != nil {
			t.Fatal(err)
		}
		return p, env
	}
	rename := func(p Project, name string) Project {
		t.Helper()
		if err := store.UpdateProject(ctx, p.ID, name, ""); err != nil {
			t.Fatal(err)
		}
		p.Name = name
		return p
	}
	first, env := make("Untitled")
	if got := host(first, env, "api"); got != "api-untitled" {
		t.Errorf("before: %s", got)
	}
	first = rename(first, "Store")
	if got := host(first, env, "api"); got != "api-store" {
		t.Errorf("renamed: %s", got)
	}
	// Another project was made with the name it wants: it stays with its own.
	other, _ := make("Shop")
	if got := host(rename(first, other.Name), env, "api"); got != "api-untitled" {
		t.Errorf("renamed to a name that is taken: %s", got)
	}
	// The renamed one was there first: the one made with the name gets a number.
	sv, err := store.CreateService(ctx, NewService{ProjectID: first.ID, Name: "api", Slug: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateDomain(ctx, sv.ID, env.ID, "api-store.apps.example.com", "generated", nil); err != nil {
		t.Fatal(err)
	}
	late, lateEnv := make("Store")
	if got := host(late, lateEnv, "api"); got != "api-store-2" {
		t.Errorf("its name was given away: %s", got)
	}
}
