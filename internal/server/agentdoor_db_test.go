package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// An agent that asks is shown the proof that this is its control plane, and is taken for its node once
// its token came sealed. One of the previous release connects as it did.
func TestAgentAndControlPlaneProveThemselves(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, node := t.Context(), *f.deployment.NodeID
	token, hash := newToken("srvn_")
	f.exec(t, `UPDATE nodes SET token_hash=$2 WHERE id=$1`, node, hash)
	hub := httptest.NewServer(http.HandlerFunc(f.s.hub.handleConnect))
	defer hub.Close()
	url := "ws" + strings.TrimPrefix(hub.URL, "http")
	hello := protocol.Hello{ProtocolVersion: protocol.Version, AgentVersion: "v-test"}

	shake := func(key []byte) (*wire.Conn, *http.Response, error) {
		h, err := wire.NewHandshake(key)
		if err != nil {
			t.Fatal(err)
		}
		ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{wire.HandshakeHeader: {h.Offer()}}})
		if err != nil {
			return nil, resp, err
		}
		keys, err := h.Accept(resp.Header.Get(wire.HandshakeHeader))
		if err != nil {
			t.Fatal(err)
		}
		return wire.NewSealed(ws, keys), resp, nil
	}
	welcomed := func(c *wire.Conn) bool {
		t.Helper()
		env, err := c.Recv(ctx)
		var w protocol.Welcome
		return err == nil && env.Type == protocol.TypeWelcome && json.Unmarshal(env.Data, &w) == nil && w.NodeID == node.String()
	}

	if _, resp, err := shake(wire.NodeKey("somebody's")); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized || resp.Header.Get(wire.HandshakeHeader) == "" {
		t.Errorf("a stranger: %v %v", resp, err)
	}
	// The hash alone, as the database keeps it, is not the token.
	c, _, err := shake(hash)
	if err != nil {
		t.Fatal(err)
	}
	hello.Token = "not it"
	if err := c.Send(ctx, protocol.TypeHello, "", hello); err != nil {
		t.Fatal(err)
	}
	if welcomed(c) || f.s.hub.Online(node) {
		t.Fatal("an agent without the token was taken for the node")
	}

	c, _, err = shake(wire.NodeKey(token))
	if err != nil {
		t.Fatal(err)
	}
	hello.Token = token
	if err := c.Send(ctx, protocol.TypeHello, "", hello); err != nil {
		t.Fatal(err)
	}
	if !welcomed(c) {
		t.Fatal("the node's agent was not welcomed")
	}
	_ = c.Close("bye")

	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	c = wire.New(ws)
	hello.Token = ""
	if err := c.Send(ctx, protocol.TypeHello, "", hello); err != nil {
		t.Fatal(err)
	}
	if !welcomed(c) {
		t.Error("the previous release's agent was not welcomed")
	}
	_ = c.Close("bye")
	for deadline := time.Now().Add(5 * time.Second); f.s.hub.Online(node) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}

	for bearer, want := range map[string]bool{token: true, wire.DownloadToken(hash): true, "": false, "other": false} {
		if n, err := f.store.NodeByDownload(ctx, bearer); (err == nil && n.ID == node) != want {
			t.Errorf("a download with %q: %v %v", bearer, n.ID, err)
		}
	}
	if _, err := f.store.NodeByToken(ctx, hashToken(wire.DownloadToken(hash))); err == nil {
		t.Error("the download token connects an agent")
	}
	f.exec(t, `UPDATE nodes SET status='disabled' WHERE id=$1`, node)
	if _, err := f.store.NodeByDownload(ctx, wire.DownloadToken(hash)); err == nil {
		t.Error("a disabled server downloads")
	}
	if _, _, err := shake(wire.NodeKey(token)); err == nil {
		t.Error("a disabled server's agent connects")
	}
}

// No way of naming a service gives it a name of Servera's own, and one that has it keeps working.
func TestServicesDoNotTakeServerasNames(t *testing.T) {
	t.Parallel()
	f := newAskFixture(t)
	ctx := t.Context()
	for _, want := range []string{"servera-server-app", "servera-server-app-2"} {
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "servera-server", Kind: "app"})
		if err != nil || sv.Slug != want {
			t.Errorf("slug %q, want %q (%v)", sv.Slug, want, err)
		}
	}
	config := func(as string, sv Service, change func(*model.ServiceConfig)) answer {
		t.Helper()
		inst, err := f.store.GetInstance(ctx, sv.ID, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		change(&inst.Config)
		body, _ := json.Marshal(inst.Config)
		return f.call(t, as, http.MethodPut, "/services/"+sv.ID.String()+"/config?environment="+f.env.ID.String(), string(body))
	}
	put := func(aliases ...string) answer {
		t.Helper()
		return config(f.free, f.web, func(c *model.ServiceConfig) { c.Networking.Aliases = aliases })
	}
	refused := func(what string, a answer) {
		t.Helper()
		if a.code != http.StatusUnprocessableEntity || !strings.Contains(a.body, `\"servera-server\" is a name Servera itself uses`) {
			t.Errorf("%s: %d %s", what, a.code, a.body)
		}
	}
	refused("its settings", put("servera-server"))
	// Before a person is asked about the rest of the change.
	refused("a change that asks first", config(f.asking, f.service, func(c *model.ServiceConfig) {
		c.Deploy.StartCommand, c.Networking.Aliases = "postgres -c fsync=off", []string{"servera-server"}
	}))
	if a := put("shop"); a.code != http.StatusOK {
		t.Fatalf("%d %s", a.code, a.body)
	}
	// As a release before this one saved it.
	saved := func(env Environment) {
		t.Helper()
		if _, err := f.store.ChangeInstanceConfig(ctx, f.web.ID, env.ID, func(c *model.ServiceConfig) error {
			c.Networking.Aliases = []string{"servera-server"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	saved(f.staging)
	refused("another environment's settings", f.call(t, f.free, http.MethodPost, "/projects/"+f.project.ID.String()+"/environments/sync",
		fmt.Sprintf(`{"from":%q,"to":%q,"services":[{"serviceId":%q,"paths":["networking.aliases"]}]}`, f.staging.ID, f.env.ID, f.web.ID)))
	saved(f.env)
	if a := put("servera-server", "shop"); a.code != http.StatusOK {
		t.Errorf("another setting of a service that has it: %d %s", a.code, a.body)
	}
	inst, err := f.store.GetInstance(ctx, f.web.ID, f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := serviceAliases(f.web.Slug, inst.Config.Networking.Aliases, false); slices.Contains(got, "servera-server") || !slices.Contains(got, "shop") {
		t.Errorf("the agents are told %v", got)
	}
}
