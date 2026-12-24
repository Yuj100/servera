package server

import (
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// The apps on every server reach the buckets at one private name: at the home's edge the gateway answers,
// at another server's the home over the mesh, also when the home has never moved. A server whose agent is
// older is not told of it (ADR 0127).
func TestBucketsPrivateName(t *testing.T) {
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
		n, _ = st.GetNode(ctx, n.ID)
		nodes = append(nodes, n)
	}
	home, other, older := nodes[0], nodes[1], nodes[2]
	s := newDomainsServer(t, st, "panel.example.com", "apps.example.com")
	s.cfg.BootstrapNodeName, s.cfg.StorageAdminToken, s.cfg.StorageGatewayUpstream = "home", "token", "servera-server:8081"
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) || !s.loadHome(ctx) {
		t.Fatal("settings not loaded")
	}
	s.hub.mu.Lock()
	for _, id := range []uuid.UUID{home.ID, other.ID} {
		s.hub.agents[id] = &agentConn{nodeID: id, features: []string{protocol.FeatureStorageName}}
	}
	s.hub.mu.Unlock()
	t.Cleanup(func() {
		s.hub.mu.Lock()
		defer s.hub.mu.Unlock()
		clear(s.hub.agents)
	})
	const name = "s3.storage.servera.internal"
	check := func(when string, n Node, up string, aliases ...string) {
		t.Helper()
		ds, err := s.desiredState(ctx, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ds.EdgeAliases, aliases) {
			t.Errorf("%s, %s: the edge's names are %v, want %v", when, n.Name, ds.EdgeAliases, aliases)
		}
		got := ""
		for _, r := range ds.Routes {
			if r.Host != name {
				continue
			}
			if got = r.Upstreams[0]; !r.Inside || r.TLS != "none" {
				t.Errorf("%s, %s: served to others than the apps: %+v", when, n.Name, r)
			}
		}
		if got != up {
			t.Errorf("%s, %s: leads to %q, want %q", when, n.Name, got, up)
		}
	}
	door := fmt.Sprintf("10.127.0.%d:%d", *home.MeshIndex, protocol.HomeDoorPort)
	check("public", home, "servera-server:8081", name)
	check("public", other, door, name)
	check("public", older, "")
	s.doorNow.Store(&doorSetting{Kind: doorNone})
	check("private", home, "servera-server:8081", name, "s3.apps.example.com")
	s.cfg.StorageAdminToken = ""
	check("without buckets", home, "")
}

func TestBucketsPrivateNameIsTheStorages(t *testing.T) {
	s := newDomainsServer(t, nil, "panel.example.com", "apps.example.com")
	for host, want := range map[string]bool{"s3.storage.servera.internal": true, "S3.storage.servera.internal:80": true, "s3.apps.example.com": true, "s3.servera.internal": false, "panel.example.com": false} {
		if s.isStorageHost(host) != want {
			t.Errorf("%s: %v", host, !want)
		}
	}
}

// Publishing changes ENDPOINT and never PRIVATE_ENDPOINT: who uses only that one is not deployed again.
func TestPrivateEndpointStaysWhenPublished(t *testing.T) {
	for value, again := range map[string]bool{
		"${{Uploads.ENDPOINT}}":                               true,
		"${{ web.S3_ENDPOINT }}":                              true,
		"${{web.MY_PRIVATE_ENDPOINT}}":                        true, // a variable of its own, which may hold any address
		"${{Uploads.PRIVATE_ENDPOINT}}":                       false,
		"${{ \"my.files\".PRIVATE_ENDPOINT }}/x":              false,
		"${{Uploads.PRIVATE_ENDPOINT}},${{Uploads.ENDPOINT}}": true,
		"${{Uploads.BUCKET}}":                                 false,
	} {
		if got := refersToAddress(endpointRefRe, value); got != again {
			t.Errorf("%s: deployed again %v, want %v", value, got, again)
		}
	}
}
