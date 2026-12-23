package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// movedAway makes the fixture's installation one whose home moved from "cp" to a server on the internet.
func (x *publishFixture) movedAway(t *testing.T) Node {
	t.Helper()
	ctx := t.Context()
	big, err := x.store.CreateNode(ctx, "big", hashToken("big"), true)
	if err != nil {
		t.Fatal(err)
	}
	for id, m := range map[*Node][2]string{&x.cp: {strings.Repeat("A", 43) + "=", ""}, &big: {strings.Repeat("B", 43) + "=", "203.0.113.9:51820"}} {
		if _, err := x.store.SetNodeMesh(ctx, id.ID, m[0], m[1]); err != nil {
			t.Fatal(err)
		}
	}
	x.s.cfg.BootstrapNodeName = "big"
	if err := x.store.SetSetting(ctx, settingHome, homeSetting{Term: 1, From: &x.cp.ID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if !x.s.loadHome(ctx) {
		t.Fatal("home not loaded")
	}
	if err := x.s.settleHome(ctx); err != nil {
		t.Fatal(err)
	}
	if big, err = x.store.GetNode(ctx, big.ID); err != nil {
		t.Fatal(err)
	}
	return big
}

func (x *publishFixture) route(t *testing.T, n Node, host string, inside bool) *protocol.Route {
	t.Helper()
	ds, err := x.s.desiredState(t.Context(), n.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ds.Routes {
		if r.Host == host && r.Inside == inside {
			return &r
		}
	}
	return nil
}

func (x *publishFixture) doorAged(t *testing.T, by time.Duration) {
	t.Helper()
	d := *x.s.doorNow.Load()
	for _, at := range []**time.Time{&d.PointedAt, &d.Both} {
		if *at != nil {
			old := (*at).Add(-by)
			*at = &old
		}
	}
	x.s.doorNow.Store(&d)
}

// removes asks to remove a server.
func (x *publishFixture) removes(t *testing.T, n Node, want int) {
	t.Helper()
	var owner uuid.UUID
	if err := x.store.db.QueryRow(t.Context(), `SELECT id FROM users`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	rc := chi.NewRouteContext()
	rc.URLParams.Add("nodeID", n.ID.String())
	w := httptest.NewRecorder()
	x.s.deleteNode(w, httptest.NewRequest(http.MethodDelete, "/", nil).WithContext(context.WithValue(context.WithValue(t.Context(), userKey, &Principal{UserID: owner, Kind: "session"}), chi.RouteCtxKey, rc)))
	if w.Code != want {
		t.Fatalf("remove %s: %d %s, want %d", n.Name, w.Code, w.Body, want)
	}
}

// Between two servers on the internet the free name follows too. It leads to the old one, which passes
// visitors on, until the new one answers for it and no database behind it is left there (ADR 0115).
func TestTheFreeNameWaitsForTheNewHome(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	s, ctx := x.s, t.Context()
	asked := []string{}
	names := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]string{"address": "203.0.113.9"})
	}))
	t.Cleanup(names.Close)
	s.cfg.NamesURL = names.URL
	if err := x.store.SetSetting(ctx, settingDoor, doorSetting{Kind: doorAddress}); err != nil {
		t.Fatal(err)
	}
	if !s.loadDoor(ctx) || s.door() != doorAddress {
		t.Fatalf("door %s", s.door())
	}
	stays := func(want string) {
		t.Helper()
		if err := s.freeNameStays(ctx); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("stays: %v, want %q", err, want)
		}
	}
	answers := errors.New("no certificate yet")
	s.lookEdge = func(_ context.Context, r protocol.CheckEdgeRequest) error {
		if r.Address != "203.0.113.9:443" || r.Host != "k7f3q.servera.run" {
			t.Errorf("looked at %+v", r)
		}
		return answers
	}
	stays("") // nothing has moved
	x.movedAway(t)
	if s.addressMoves() {
		t.Fatal("the address moves by the way in")
	}
	stays("no certificate")
	s.freeNameWaits(answers, 1)
	if a := s.homeAddress(ctx); a == nil || a.Through != "cp" || a.ThroughID != x.cp.ID || a.Step != "certificate" || a.Problem != "" {
		t.Fatalf("%+v", a)
	}
	x.removes(t, x.cp, http.StatusConflict)

	if _, err := x.store.db.Exec(ctx, `INSERT INTO service_instances (id, service_id, environment_id, node_id) VALUES (gen_random_uuid(), $1, $2, $3)
		ON CONFLICT (service_id, environment_id) DO UPDATE SET node_id=excluded.node_id`, x.api.ID, x.env, x.cp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := x.store.db.Exec(ctx, `INSERT INTO tcp_proxies (id, service_id, environment_id, application_port, public_port) VALUES ($1, $2, $3, 5432, 20001)`, uuid.New(), x.api.ID, x.env); err != nil {
		t.Fatal(err)
	}
	answers = nil
	stays("api is still on cp")
	s.freeNameWaits(s.freeNameStays(ctx), 1)
	if a := s.homeAddress(ctx); a == nil || !strings.Contains(a.Problem, "Move it first") {
		t.Fatalf("%+v", a)
	}
	if _, err := x.store.db.Exec(ctx, `DELETE FROM tcp_proxies`); err != nil {
		t.Fatal(err)
	}
	stays("")
	if slices.Contains(asked, "/v1/renew") || !slices.Contains(asked, "/v1/prepare") {
		t.Fatalf("asked %v", asked)
	}
	if !s.freeNameStep(ctx) || s.homeAddress(ctx) != nil {
		t.Fatalf("%+v", s.homeAddress(ctx))
	}
	answers = errors.New("away for a moment")
	stays("") // it leads here already

	// An old home that is gone takes nobody in: there is nothing to wait for.
	h := s.home()
	long := time.Now().Add(-time.Hour)
	h.Term, h.MovedAt = 2, &long
	s.homeNow.Store(&h)
	at := func(n uuid.UUID) { s.saveFreeName(ctx, freeNameState{At: &n}) }
	heard := func(ago time.Duration) {
		t.Helper()
		if _, err := x.store.db.Exec(ctx, `UPDATE nodes SET last_seen_at=$2 WHERE id=$1`, x.cp.ID, time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	at(x.cp.ID)
	heard(time.Hour)
	s.startedAt = time.Now()
	stays("away for a moment") // this control plane has just started: nobody can be connected yet
	s.startedAt = long
	stays("")
	heard(time.Minute) // it restarts, or its connection was cut
	stays("away for a moment")

	// After a second move the name still leads to the first server, not to the one between.
	other, err := x.store.CreateNode(ctx, "between", hashToken("between"), true)
	if err != nil {
		t.Fatal(err)
	}
	h.From = &other.ID
	s.homeNow.Store(&h)
	if from, err := s.freeNameAt(ctx); err != nil || from == nil || from.ID != x.cp.ID {
		t.Fatalf("leads to %+v %v", from, err)
	}
}

// A private installation whose home moved from a computer to a server keeps its address: visitors come
// in through the computer until the new home answers for the name itself (ADR 0115).
func TestTheFreeNameFollowsTheHome(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	s, ctx := x.s, t.Context()
	const name = "k7f3q.servera.run"
	asked, broken := []string{}, ""
	names := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path == broken {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"address": "203.0.113.9"})
	}))
	t.Cleanup(names.Close)
	s.cfg.NamesURL = names.URL
	big := x.movedAway(t)
	if !s.addressMoves() || !s.private() {
		t.Fatalf("door %+v", s.doorNow.Load())
	}
	notPublished(t, s.publishFree(ctx, ""), "is moving")
	notPublished(t, s.publishUnder(ctx, domainPair{Panel: "panel.example.com", Base: "example.com"}), "is moving")
	if r := x.route(t, x.cp, name, false); r == nil {
		t.Error("nobody answers on the computer")
	}

	var looked []protocol.CheckEdgeRequest
	answers := errors.New("no certificate yet")
	s.lookEdge = func(_ context.Context, r protocol.CheckEdgeRequest) error { looked = append(looked, r); return answers }
	step := func(want string) {
		t.Helper()
		err := s.moveAddress(ctx)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("moveAddress: %v, want %q", err, want)
		}
	}
	// The names service is away: nothing changes.
	broken = "/v1/prepare"
	if err := s.moveAddress(ctx); err == nil || s.doorNow.Load().Opening {
		t.Fatalf("without the names service: %v %+v", err, s.doorNow.Load())
	}
	broken = ""
	step("")
	if d := s.doorNow.Load(); !d.Opening || d.Node == nil {
		t.Fatalf("%+v", d)
	}
	for _, n := range []Node{big, x.cp} {
		if x.route(t, n, name, false) == nil {
			t.Errorf("%s does not answer while the address opens", n.Name)
		}
	}
	step("no certificate")
	x.removes(t, x.cp, http.StatusConflict)
	if a := s.homeAddress(ctx); a == nil || a.Through != "cp" || a.Step != "certificate" {
		t.Errorf("%+v", a)
	}
	if slices.Contains(asked, "/v1/point") {
		t.Fatal("the name was pointed at a server that does not answer")
	}
	answers = nil
	step("")
	if r := looked[len(looked)-1]; r.Address != "203.0.113.9:443" || r.Host != name || r.Insecure {
		t.Errorf("looked at %+v", r)
	}
	if d := s.doorNow.Load(); d.PointedAt == nil || asked[len(asked)-1] != "/v1/point" {
		t.Fatalf("%+v after %v", d, asked)
	}
	// Those with the old answer still come in through the computer.
	step("")
	if !s.addressMoves() || x.route(t, x.cp, name, false) == nil {
		t.Fatal("the old way in closed at once")
	}
	x.doorAged(t, time.Hour)
	step("")
	if d := s.doorNow.Load(); s.addressMoves() || s.door() != doorAddress || d.Closing || !d.Redeploy || !d.Inside {
		t.Fatalf("%+v", d)
	}
	if s.homeAddress(ctx) != nil || s.joinsByCode() || s.publicURL() != "https://"+name {
		t.Errorf("the address: %+v, %s", s.homeAddress(ctx), s.publicURL())
	}
	if x.hosts(t) != "web-shop.k7f3q.servera.run www.example.com" {
		t.Errorf("addresses changed: %s", x.hosts(t))
	}
	// Apps hold the buckets' inner address until they are deployed again; no visitor gets that one.
	outer, inner := x.route(t, big, "s3."+name, false), x.route(t, big, "s3."+name, true)
	if outer == nil || outer.TLS != "acme" || inner == nil || inner.TLS != "none" {
		t.Errorf("buckets: %+v and inside %+v", outer, inner)
	}
	// Kept over a restart.
	other := newDomainsServer(t, x.store, name, name)
	other.cfg.Door = doorNone
	if !other.loadDoor(ctx) || other.door() != doorAddress {
		t.Errorf("after a restart: %s", other.door())
	}
}

// Published at a domain of the owner's: the tunnel stays, and gets its connector at the new home before
// the old one goes.
func TestTheTunnelFollowsTheHome(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	s, ctx := x.s, t.Context()
	x.connect(t)
	if err := s.publishUnder(ctx, domainPair{Panel: "panel.example.com", Base: "example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.reconcileTunnel(ctx); err != nil {
		t.Fatal(err)
	}
	big := x.movedAway(t)
	connector := func(n Node) bool {
		t.Helper()
		ds, err := s.desiredState(ctx, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		return ds.Tunnel != nil
	}
	if !connector(x.cp) || connector(big) {
		t.Fatal("the connector is not where the home was")
	}
	if !s.tunnelEndsAt(x.cp.ID, false) || s.tunnelEndsAt(big.ID, true) {
		t.Fatal("the servers page says the tunnel ends at the new home already")
	}
	started := time.Now().Add(-time.Hour)
	x.f.connectors = []cfConnector{{ID: "old", RunAt: started, Conns: []json.RawMessage{[]byte("{}")}}}
	for range 2 { // the second finds only the old connector
		if err := s.moveAddress(ctx); err != nil {
			t.Fatal(err)
		}
		if !connector(x.cp) || !connector(big) || !s.addressMoves() {
			t.Fatalf("not at both: %+v", s.doorNow.Load())
		}
	}
	x.f.connectors = append(x.f.connectors, cfConnector{ID: "starting", RunAt: time.Now().Add(time.Second)})
	if err := s.moveAddress(ctx); err != nil || !connector(x.cp) {
		t.Fatalf("a connector without a connection was enough: %v", err)
	}
	x.doorAged(t, 4*time.Minute)
	x.f.connectors = x.f.connectors[:1]
	if err := s.moveAddress(ctx); err == nil || !strings.Contains(err.Error(), "7844") {
		t.Fatalf("a connector that never came: %v", err)
	}
	x.f.connectors = append(x.f.connectors, cfConnector{ID: "new", RunAt: time.Now().Add(time.Second), Conns: []json.RawMessage{[]byte("{}")}})
	if err := s.moveAddress(ctx); err != nil {
		t.Fatal(err)
	}
	if connector(x.cp) || !connector(big) || s.addressMoves() || !s.tunnelEnabled() || s.names().Panel != "panel.example.com" {
		t.Fatalf("%+v %+v", s.doorNow.Load(), s.names())
	}
	if s.tunnelEndsAt(x.cp.ID, false) || !s.tunnelEndsAt(big.ID, true) {
		t.Fatal("the servers page says the tunnel still ends at the old home")
	}
}

// Servers join an installation on a computer: it dials them, so it is told their address.
func TestAddAServerToAPrivateInstallation(t *testing.T) {
	t.Parallel()
	x := newPublishFixture(t)
	s, ctx := x.s, t.Context()
	var owner uuid.UUID
	if err := x.store.db.QueryRow(ctx, `SELECT id FROM users`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	person := context.WithValue(ctx, userKey, &Principal{UserID: owner, Kind: "session"})
	add := func(body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.createNode(w, httptest.NewRequest(http.MethodPost, "/api/v1/nodes", strings.NewReader(body)).WithContext(person))
		return w.Code, w.Body.String()
	}
	count := func() int {
		t.Helper()
		ns, err := x.store.ListNodes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(ns)
	}
	if c, b := add(`{"name":"big","address":"203.0.113.9"}`); c < 400 || !strings.Contains(b, "not up yet") || count() != 1 {
		t.Errorf("before the mesh is up: %d %s, %d servers", c, b, count())
	}
	if _, err := x.store.SetNodeMesh(ctx, x.cp.ID, strings.Repeat("A", 43)+"=", ""); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"name":"big"}`, `{"name":"big","address":"192.168.1.5"}`} {
		if c, b := add(body); c < 400 || !strings.Contains(b, "public IPv4") {
			t.Errorf("%s: %d %s", body, c, b)
		}
	}
	if c, b := add(`{"name":"big","noPublicAddress":true}`); c < 400 || !strings.Contains(b, "public address") || count() != 1 {
		t.Errorf("two that cannot be reached: %d %s", c, b)
	}
	c, b := add(`{"name":"big","address":"203.0.113.9"}`)
	var join nodeJoin
	if err := json.Unmarshal([]byte(b), &join); err != nil || c != http.StatusCreated || !strings.Contains(join.JoinCommand, "https://get.servera.build | sudo bash -s -- --join-code ") {
		t.Fatalf("%d %s %v", c, b, err)
	}
	ds, err := s.desiredState(ctx, x.cp.ID)
	if err != nil || ds.Mesh == nil || len(ds.Mesh.Peers) != 1 || ds.Mesh.Peers[0].Endpoint != "203.0.113.9:51820" {
		t.Errorf("the computer does not dial it: %+v %v", ds.Mesh, err)
	}
}
