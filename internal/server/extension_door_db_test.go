package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// Only the network of an extension knows the name it calls Servera by: there the edge leads to the control
// plane beside it, and from another server to the home over the mesh. The networks of other apps stay as they
// are, so that no edge leaves one for a moment, and an older agent is told of nothing (ADR 0129).
func TestExtensionsPrivateName(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := t.Context()
	var nodes []Node
	for i, name := range []string{"home", "other", "older"} {
		n, err := st.CreateNode(ctx, name, hashToken(name), true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.SetNodeMesh(ctx, n.ID, fmt.Sprintf("%043d=", i+1), fmt.Sprintf("192.0.2.%d:51820", i+1)); err != nil {
			t.Fatal(err)
		}
		if n, err = st.GetNode(ctx, n.ID); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, n)
	}
	first := nodes[0]
	s := newDomainsServer(t, st, "panel.example.com", "apps.example.com")
	s.cfg.BootstrapNodeName, s.cfg.ExtensionsUpstream = "home", "servera-server:8082"
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) || !s.loadHome(ctx) {
		t.Fatal("settings not loaded")
	}
	s.hub.mu.Lock()
	for _, n := range nodes[:2] {
		s.hub.agents[n.ID] = &agentConn{nodeID: n.ID, features: []string{protocol.FeatureExtensionName}}
	}
	s.hub.mu.Unlock()
	t.Cleanup(func() {
		s.hub.mu.Lock()
		defer s.hub.mu.Unlock()
		clear(s.hub.agents)
	})
	owner, ws, err := st.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	if err != nil {
		t.Fatal(err)
	}
	envs := map[string]uuid.UUID{}
	for _, name := range []string{"Clock", "Shop"} {
		p, env, err := st.CreateProject(ctx, ws.ID, name, "")
		if err != nil {
			t.Fatal(err)
		}
		envs[name] = env.ID
		sv, err := st.CreateService(ctx, NewService{ProjectID: p.ID, Name: "app", Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		dep := Deployment{ServiceID: sv.ID, EnvironmentID: env.ID, NodeID: &first.ID, Trigger: "manual"}
		if err := st.CreateDeployment(ctx, &dep); err != nil {
			t.Fatal(err)
		}
		if err := st.SetDeploymentEnv(ctx, dep.ID, map[string]string{}); err != nil {
			t.Fatal(err)
		}
		if name == "Shop" {
			continue
		}
		if _, err := st.createExtension(ctx, extensionVersion{Name: name, Contract: 1, Level: 1}, p.ID, env.ID, sv.ID, owner.ID); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, n Node, up string) {
		t.Helper()
		if _, err := st.db.Exec(ctx, `UPDATE deployments SET status='active', image='nginx:1', node_id=$1`, n.ID); err != nil {
			t.Fatal(err)
		}
		ds, err := s.desiredState(ctx, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(ds.EdgeAliases) != 0 || len(ds.Networks) != 2 {
			t.Errorf("%s, %s: names in every network %v, networks %+v", when, n.Name, ds.EdgeAliases, ds.Networks)
		}
		var of []string
		for _, net := range ds.Networks {
			if net.Name != networkName(envs["Clock"]) {
				if len(net.EdgeAliases) != 0 {
					t.Errorf("%s, %s: another app's network has %v", when, n.Name, net.EdgeAliases)
				}
				continue
			}
			if of = []string{net.Subnet}; up != "" && !slices.Equal(net.EdgeAliases, []string{protocol.ExtensionsPrivateHost}) || up == "" && net.EdgeAliases != nil {
				t.Errorf("%s, %s: the extension's network has %v", when, n.Name, net.EdgeAliases)
			}
		}
		got := ""
		for _, r := range ds.Routes {
			if r.Host != protocol.ExtensionsPrivateHost {
				continue
			}
			if got = r.Upstreams[0]; !r.Inside || r.TLS != "none" || !slices.Equal(r.InsideOf, of) || of[0] == "" {
				t.Errorf("%s, %s: served to others than the extension: %+v", when, n.Name, r)
			}
		}
		if got != up {
			t.Errorf("%s, %s: leads to %q, want %q", when, n.Name, got, up)
		}
	}
	check("installed", first, "servera-server:8082")
	check("installed", nodes[1], fmt.Sprintf("10.127.0.%d:%d", *first.MeshIndex, protocol.HomeDoorPort))
	check("installed", nodes[2], "")
	if _, err := st.db.Exec(ctx, `UPDATE extensions SET development=true`); err != nil {
		t.Fatal(err)
	}
	check("in development", first, "")
	if _, err := st.db.Exec(ctx, `DELETE FROM extensions`); err != nil {
		t.Fatal(err)
	}
	check("removed", first, "")
	check("removed", nodes[1], "")

	// An installation without extensions is told word for word what it was told before there were any: the
	// upgrade makes no container again and takes the edge out of no network.
	for _, n := range nodes[:2] {
		check("without any", n, "")
		said := func(features ...string) string {
			s.hub.mu.Lock()
			s.hub.agents[n.ID].features = features
			s.hub.mu.Unlock()
			ds, err := s.desiredState(ctx, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			ds.Revision = 0 // the time
			raw, _ := json.Marshal(ds)
			return string(raw)
		}
		before, after := said(), said(protocol.FeatureExtensionName)
		if before != after || strings.Contains(after, "extensions") || strings.Contains(after, "dgeAliases") || strings.Contains(after, "insideOf") {
			t.Errorf("%s is told something else:\n%s\n%s", n.Name, before, after)
		}
	}
}

// No app can be given the name, or a wildcard over it: it would be sent the tokens of extensions.
func TestNobodyTakesTheExtensionsName(t *testing.T) {
	s := newDomainsServer(t, nil, "panel.example.com", "apps.example.com")
	for host, want := range map[string]bool{"api.extensions.servera.internal": true, "*.extensions.servera.internal": true, "s3.storage.servera.internal": true, "extensions.example.com": false} {
		if s.names().reserved(host) != want {
			t.Errorf("%s: reserved %v", host, !want)
		}
	}
}

// Sending the name from outside gets nobody to the extensions' routes: the dashboard's listener does not know
// it, and the home's door on the mesh, which does, is reached by the installation's servers alone.
func TestTheExtensionsDoors(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.s.web = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the dashboard") })
	mux := f.s.routes()
	ask := func(c *http.Client, url, host string) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/v1/next", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		resp, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	// What the extensions' routes say to somebody without a token, and nothing else says.
	direct := httptest.NewRecorder()
	f.s.extensionInside().ServeHTTP(direct, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/next", nil))
	inside := direct.Body.String()
	if inside == "" {
		t.Fatal("the routes for extensions say nothing")
	}

	dir, err := os.MkdirTemp("", "door") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	free.Close()
	socket := filepath.Join(dir, home.DoorSocket)
	f.s.cfg.DataDir, f.s.cfg.ExtensionsListen = dir, free.Addr().String()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go f.s.serveHomeDoor(ctx, mux)
	go f.s.serveExtensions(ctx)
	for network, at := range map[string]string{"unix": socket, "tcp": f.s.cfg.ExtensionsListen} {
		soon(t, "the door opens", func() bool {
			c, err := net.Dial(network, at)
			if err == nil {
				c.Close()
			}
			return err == nil
		})
	}
	door := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	defer door.CloseIdleConnections()
	if code, body := ask(door, "http://door", protocol.ExtensionsPrivateHost); code != direct.Code || body != inside {
		t.Errorf("another server's edge at the home's door: %d %s", code, body)
	}
	if code, body := ask(door, "http://door", "servera.test"); body != "the dashboard" {
		t.Errorf("the dashboard at the home's door: %d %s", code, body)
	}
	if code, body := ask(http.DefaultClient, "http://"+f.s.cfg.ExtensionsListen, protocol.ExtensionsPrivateHost); code != direct.Code || body != inside {
		t.Errorf("the edge at home: %d %s", code, body)
	}
	panel := httptest.NewServer(mux)
	defer panel.Close()
	if code, body := ask(http.DefaultClient, panel.URL, protocol.ExtensionsPrivateHost); body != "the dashboard" {
		t.Errorf("a visitor at the dashboard who sends the name: %d %s", code, body)
	}
}
