package streamguard

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/coder/websocket"

	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/standard"
)

// backend answers WebSockets by echoing, and /events with a stream that never ends.
func backend(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			for i := 0; ; i++ {
				if _, err := fmt.Fprintf(w, "data: %d\n\n", i); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			typ, msg, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if err := c.Write(r.Context(), typ, msg); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type route struct{ host, key, upstream string }

// load gives Caddy a configuration like the agent's: each route's guard first, then the proxy with
// a long stream_close_delay.
func load(t *testing.T, listen string, routes ...route) {
	t.Helper()
	var rs []map[string]any
	for _, r := range routes {
		rs = append(rs, map[string]any{
			"match": []map[string]any{{"host": []string{r.host}}},
			"handle": []map[string]any{
				{"handler": "servera_stream_guard", "key": r.key},
				{"handler": "reverse_proxy", "upstreams": []map[string]any{{"dial": r.upstream}}, "stream_close_delay": "24h", "flush_interval": -1},
			},
			"terminal": true,
		})
	}
	cfg := map[string]any{
		"admin": map[string]any{"disabled": true},
		"apps": map[string]any{
			"servera_streams": map[string]any{},
			"http": map[string]any{"servers": map[string]any{"edge": map[string]any{
				"listen": []string{listen}, "automatic_https": map[string]any{"disable": true}, "routes": rs,
			}}},
		},
	}
	b, _ := json.Marshal(cfg)
	if err := caddy.Load(b, true); err != nil {
		t.Fatal(err)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// dialWS opens a WebSocket to host through the edge and checks it echoes.
func dialWS(t *testing.T, edge, host string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+edge+"/", &websocket.DialOptions{Host: host})
	if err != nil {
		t.Fatalf("dial %s: %v", host, err)
	}
	if !echoes(c) {
		t.Fatalf("%s does not echo", host)
	}
	return c
}

func echoes(c *websocket.Conn) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		return false
	}
	_, msg, err := c.Read(ctx)
	return err == nil && string(msg) == "ping"
}

// events opens a server-sent event stream through the edge; next reads one event, ended says
// whether the stream ends within three seconds (what was buffered before read through).
func events(t *testing.T, edge, host string) (next func() bool, ended func() bool, closeIt func()) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://"+edge+"/events", nil)
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(resp.Body)
	return func() bool {
			done := make(chan bool, 1)
			go func() {
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						done <- false
						return
					}
					if strings.HasPrefix(line, "data:") {
						done <- true
						return
					}
				}
			}()
			select {
			case ok := <-done:
				return ok
			case <-time.After(2 * time.Second):
				return false
			}
		}, func() bool {
			done := make(chan struct{})
			go func() {
				_, _ = io.Copy(io.Discard, rd)
				close(done)
			}()
			select {
			case <-done:
				return true
			case <-time.After(3 * time.Second):
				return false
			}
		}, func() {
			resp.Body.Close()
		}
}

func gone(c *websocket.Conn) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !echoes(c) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestStreamsOutliveReloadsUnlessTheirAccessChanged(t *testing.T) {
	settle = 100 * time.Millisecond
	t.Cleanup(func() { _ = caddy.Stop() })
	up := strings.TrimPrefix(backend(t).URL, "http://")
	edge := freeAddr(t)

	load(t, edge,
		route{"a.test", "a.test|svc-a", up},
		route{"b.test", "b.test|svc-b", up},
		route{"c.test", "c.test|svc-c", up},
		route{"d.test", "d.test|svc-d", up})
	a := dialWS(t, edge, "a.test")
	b := dialWS(t, edge, "b.test")
	c := dialWS(t, edge, "c.test")
	nextD, endedD, closeD := events(t, edge, "d.test")
	defer closeD()
	if !nextD() {
		t.Fatal("no event from d.test")
	}

	// A deploy: the same access, the routes rebuilt. Nothing is cut.
	load(t, edge,
		route{"a.test", "a.test|svc-a", up},
		route{"b.test", "b.test|svc-b", up},
		route{"c.test", "c.test|svc-c", up},
		route{"d.test", "d.test|svc-d", up})
	time.Sleep(3 * settle)
	for name, ws := range map[string]*websocket.Conn{"a": a, "b": b, "c": c} {
		if !echoes(ws) {
			t.Fatalf("%s.test was cut by a reload that left its access alone", name)
		}
	}
	if !nextD() {
		t.Fatal("d.test's event stream was cut by a reload that left its access alone")
	}

	// b.test removed, c.test put behind sign-in (its key changes), d.test given to another service.
	load(t, edge,
		route{"a.test", "a.test|svc-a", up},
		route{"c.test", "c.test|svc-c|auth=https://panel/check", up},
		route{"d.test", "d.test|svc-other", up})
	if !gone(b) {
		t.Error("a removed host's WebSocket stayed open")
	}
	if !gone(c) {
		t.Error("a host put behind sign-in kept its WebSocket")
	}
	if !endedD() {
		t.Error("a host given to another service kept its event stream")
	}
	if !echoes(a) {
		t.Error("a host whose access did not change was cut")
	}
	// What was ended is not kept in memory.
	for _, k := range []string{"b.test|svc-b", "c.test|svc-c", "d.test|svc-d"} {
		if n := running.count(k); n != 0 {
			t.Errorf("%d requests still registered under %s", n, k)
		}
	}
	_ = a.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(2 * time.Second)
	for running.count("a.test|svc-a") != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := running.count("a.test|svc-a"); n != 0 {
		t.Errorf("a closed WebSocket is still registered (%d)", n)
	}
}

// A configuration that is stopped before it settles (one that failed to start, or was replaced at
// once) ends nothing.
func TestAStoppedConfigurationEndsNothing(t *testing.T) {
	ended := false
	e := running.add("kept", func() { ended = true })
	defer running.remove("kept", e)
	a := &App{keys: map[string]struct{}{}}
	ctx, cancel := caddy.NewContext(caddy.Context{Context: context.Background()})
	defer cancel()
	if err := a.Provision(ctx); err != nil {
		t.Fatal(err)
	}
	old := settle
	settle = 100 * time.Millisecond
	defer func() { settle = old }()
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	_ = a.Stop()
	time.Sleep(3 * settle)
	if ended {
		t.Error("a stopped configuration ended a request")
	}
}
