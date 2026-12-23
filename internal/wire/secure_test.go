package wire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func shake(t *testing.T, agentKey, serverKey []byte) (agent, server *Keys, err error) {
	t.Helper()
	h, err := NewHandshake(agentKey)
	if err != nil {
		t.Fatal(err)
	}
	offer, ok := ParseOffer(h.Offer())
	if !ok {
		t.Fatal("the offer does not parse")
	}
	answer, server, err := offer.Answer(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	agent, err = h.Accept(answer)
	return agent, server, err
}

// Both sides must know the node: a control plane that does not is not believed, an offer names only
// the node that made it, and one agent's answer is no answer to another's offer.
func TestHandshakeProvesBothSides(t *testing.T) {
	key, other := NodeKey("a token"), NodeKey("another")
	if _, _, err := shake(t, key, key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := shake(t, key, other); !errors.Is(err, ErrUnproven) {
		t.Errorf("a control plane without the node's key: %v", err)
	}
	h, _ := NewHandshake(key)
	offer, _ := ParseOffer(h.Offer())
	if !offer.From(key) || offer.From(other) {
		t.Error("the offer does not name its node, or names another")
	}
	answer, _, _ := offer.Answer(key)
	again, _ := NewHandshake(key)
	if _, err := again.Accept(answer); !errors.Is(err, ErrUnproven) {
		t.Errorf("an answer given before is believed again: %v", err)
	}
	for _, bad := range []string{"", HandshakeVersion, "v1..", "v1.AA.AA", "v2" + h.Offer()[2:], h.Offer()} {
		if _, err := h.Accept(bad); !errors.Is(err, ErrUnproven) {
			t.Errorf("answer %q: %v", bad, err)
		}
	}
	if DownloadToken(key) == DownloadToken(other) || SameToken(key, "") || !SameToken(key, "a token") {
		t.Error("the tokens of two nodes are mixed up")
	}
}

// A message that is changed, repeated, left out or sent back to who wrote it does not open.
func TestSealedMessagesKeepTheirPlace(t *testing.T) {
	key := NodeKey("a token")
	agent, server, err := shake(t, key, key)
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() (out, in *direction) { return &direction{aead: agent.send}, &direction{aead: server.recv} }
	out, in := fresh()
	first, second := out.seal([]byte("one")), out.seal([]byte("two"))
	if strings.Contains(string(first), "one") {
		t.Fatal("a sealed message can be read")
	}
	clone := func(b []byte) []byte { return append([]byte(nil), b...) }
	if b, err := in.open(clone(first)); err != nil || string(b) != "one" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := in.open(clone(first)); err == nil {
		t.Error("a repeated message opened")
	}
	_, in = fresh()
	if _, err := in.open(clone(second)); err == nil {
		t.Error("a message opened with one before it missing")
	}
	_, in = fresh()
	changed := clone(first)
	changed[0] ^= 1
	if _, err := in.open(changed); err == nil {
		t.Error("a changed message opened")
	}
	if _, err := (&direction{aead: agent.recv}).open(clone(first)); err == nil {
		t.Error("a message opened for who sent it")
	}
}

// Many senders at once still arrive in order of their numbers, and an unsealed message ends a sealed
// connection.
func TestSealedConnection(t *testing.T) {
	key := NodeKey("a token")
	const n = 200
	got := make(chan int, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offer, _ := ParseOffer(r.Header.Get(HandshakeHeader))
		answer, keys, err := offer.Answer(key)
		if err != nil {
			return
		}
		w.Header().Set(HandshakeHeader, answer)
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c := NewSealed(ws, keys)
		count := 0
		for {
			if _, err := c.Recv(context.Background()); err != nil {
				got <- count
				return
			}
			count++
		}
	}))
	defer srv.Close()
	h, _ := NewHandshake(key)
	ws, resp, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{HTTPHeader: http.Header{HandshakeHeader: {h.Offer()}}})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := h.Accept(resp.Header.Get(HandshakeHeader))
	if err != nil {
		t.Fatal(err)
	}
	c := NewSealed(ws, keys)
	sent := make(chan error, n)
	for range n {
		go func() { sent <- c.Send(t.Context(), "x", "", strings.Repeat("y", 1000)) }()
	}
	for range n {
		if err := <-sent; err != nil {
			t.Fatal(err)
		}
	}
	if err := ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"x"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case count := <-got:
		if count != n {
			t.Errorf("%d messages arrived, want %d", count, n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("an unsealed message did not end the connection")
	}
}
