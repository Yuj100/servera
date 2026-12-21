package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// Every route starts with the stream guard under its access key, its proxies hold their streams
// across reloads, and the app that ends the ones that lost their access is there (ADR 0096).
func TestEdgeStreamGuard(t *testing.T) {
	e := &Edge{AskURL: "http://servera-agent:9090/ask"}
	routes := []protocol.Route{
		{Host: "app.example.com", Upstreams: []string{"a:80"}, TLS: "none", ServiceID: "s1", EnvironmentID: "e1"},
		{Host: "safe.example.com", Upstreams: []string{"b:80"}, TLS: "none", ServiceID: "s2", EnvironmentID: "e1", AuthURL: "http://servera-server:8080/api/edge/check"},
		{Host: "panel.example.com", Upstreams: []string{"servera-server:8080"}, TLS: "none"},
	}
	raw, _ := json.Marshal(e.render(routes))
	var cfg struct {
		Apps struct {
			Streams *struct{} `json:"servera_streams"`
			HTTP    struct {
				Servers map[string]struct {
					Routes []struct {
						Match  []struct{ Host []string } `json:"match"`
						Handle []map[string]any          `json:"handle"`
					} `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Apps.Streams == nil {
		t.Fatal("no servera_streams app")
	}
	keys := map[string]string{}
	for _, r := range cfg.Apps.HTTP.Servers["http"].Routes {
		if len(r.Match) == 0 || len(r.Match[0].Host) == 0 {
			continue
		}
		host := r.Match[0].Host[0]
		if r.Handle[0]["handler"] != "servera_stream_guard" {
			t.Fatalf("%s: the guard is not first: %v", host, r.Handle)
		}
		keys[host] = r.Handle[0]["key"].(string)
		last := r.Handle[len(r.Handle)-1]
		if last["handler"] != "reverse_proxy" || last["stream_close_delay"] != streamCloseDelay {
			t.Errorf("%s: the service's proxy does not hold its streams: %v", host, last)
		}
	}
	if len(keys) != 3 || keys["app.example.com"] == keys["safe.example.com"] {
		t.Fatalf("keys %q", keys)
	}
	// The key changes with the access, and only with it.
	base := protocol.Route{Host: "app.example.com", ServiceID: "s1", EnvironmentID: "e1", Upstreams: []string{"a:80"}}
	same := base
	same.Upstreams, same.RateLimit, same.Asleep = []string{"c:80"}, &protocol.RateLimit{Requests: 1, WindowSeconds: 1}, true
	if accessKey(same) != accessKey(base) {
		t.Error("a deploy, a rate limit or sleep changed the access key")
	}
	for name, change := range map[string]func(*protocol.Route){
		"host":        func(r *protocol.Route) { r.Host = "other.example.com" },
		"service":     func(r *protocol.Route) { r.ServiceID = "s9" },
		"environment": func(r *protocol.Route) { r.EnvironmentID = "e9" },
		"sign-in":     func(r *protocol.Route) { r.AuthURL = "http://servera-server:8080/api/edge/check" },
	} {
		r := base
		change(&r)
		if accessKey(r) == accessKey(base) {
			t.Errorf("a change of %s kept the access key", name)
		}
	}
	// Without the guard, no stream outlives a reload: holding them would keep a removed host's.
	plain, _ := json.Marshal(e.renderWith(routes, renderOpts{limits: true}))
	for _, s := range []string{"servera_stream", "stream_close_delay"} {
		if strings.Contains(string(plain), s) {
			t.Errorf("without the guard the config has %s", s)
		}
	}
}

// An edge image from before the guard refuses a configuration that names it: the agent loads one
// without the guard and without held streams, and it is not reported as a fault.
func TestEdgeWithoutStreamGuardModule(t *testing.T) {
	var loaded []string
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(body), `"servera_stream_guard"`):
			http.Error(w, `{"error":"loading new config: loading module 'servera_stream_guard': unknown module: http.handlers.servera_stream_guard"}`, http.StatusBadRequest)
		case strings.Contains(string(body), `"rate_limit"`):
			http.Error(w, `{"error":"loading new config: http.handlers.rate_limit: unknown module"}`, http.StatusBadRequest)
		default:
			loaded = append(loaded, string(body))
		}
	}))
	defer admin.Close()
	e := NewEdge(admin.URL, "", "")
	plain := []protocol.Route{{Host: "app.example.com", Upstreams: []string{"a:80"}, TLS: "none"}}
	if err := e.Apply(context.Background(), plain); err != nil || len(loaded) != 1 || strings.Contains(loaded[0], "stream_close_delay") {
		t.Fatalf("err %v, loaded %d: %v", err, len(loaded), loaded)
	}
	// Stock Caddy: neither module. Both are left out; the missing limits are reported.
	limited := []protocol.Route{{Host: "app.example.com", Upstreams: []string{"a:80"}, TLS: "none", RateLimit: &protocol.RateLimit{Requests: 5, WindowSeconds: 1}}}
	if err := e.Apply(context.Background(), limited); err == nil || !strings.Contains(err.Error(), "no rate limit module") || len(loaded) != 2 {
		t.Fatalf("err %v, loaded %d", err, len(loaded))
	}
}
