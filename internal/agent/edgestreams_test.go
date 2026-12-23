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
		if len(r.Match) == 0 || len(r.Match[0].Host) == 0 || r.Handle[0]["status_code"] == 204.0 { // domain checks carry no stream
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

// Caddy adds its redirects to HTTPS only when some host needs a certificate of its own. With the free
// name's one certificate none does, and http:// showed "nothing is here" for an app that runs.
func TestEdgeFreeNameGoesToHTTPS(t *testing.T) {
	e := &Edge{AskURL: "http://servera-agent:9090/ask", Wildcard: &protocol.WildcardCert{Domain: "k7f3q.servera.run"}}
	raw, _ := json.Marshal(e.render([]protocol.Route{
		{Host: "k7f3q.servera.run", Upstreams: []string{"servera-server:8080"}, TLS: "acme"},
		{Host: "web-shop.k7f3q.servera.run", Upstreams: []string{"a:80"}, TLS: "acme", ServiceID: "s1"},
		{Host: "plain.example.com", Upstreams: []string{"b:80"}, ServiceID: "s2"},
	}))
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []struct {
						Match []struct {
							Host []string `json:"host"`
						} `json:"match"`
						Handle []struct {
							Status  any             `json:"status_code"`
							Headers json.RawMessage `json:"headers"`
						} `json:"handle"`
					} `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers["http"].Routes
	if len(routes) < 2 {
		t.Fatalf("%d routes on port 80", len(routes))
	}
	// The one before the last, which is what an unknown address gets.
	r := routes[len(routes)-2]
	if len(r.Match) != 1 || strings.Join(r.Match[0].Host, ",") != "k7f3q.servera.run,web-shop.k7f3q.servera.run" ||
		r.Handle[0].Status != 308.0 || !strings.Contains(string(r.Handle[0].Headers), "https://{http.request.host}{http.request.uri}") {
		t.Errorf("no redirect for the free name: %+v", r)
	}
}

// The free name (ADR 0094): one certificate for the name and its apps, its challenge in DNS at the
// names service; those hosts get none on demand. A custom domain, or a name two levels down, still
// does.
func TestEdgeWildcardCert(t *testing.T) {
	e := &Edge{ACMEEmail: "ops@example.com", AskURL: "http://servera-agent:9090/ask", Wildcard: &protocol.WildcardCert{Domain: "k7f3q.servera.run",
		ACMEDNS: protocol.ACMEDNS{ServerURL: "https://names.servera.build", Username: "k7f3q", Password: "secret", Subdomain: "k7f3q"}}}
	routes := []protocol.Route{
		{Host: "k7f3q.servera.run", Upstreams: []string{"servera-server:8080"}, TLS: "acme"},
		{Host: "web-shop.k7f3q.servera.run", Upstreams: []string{"a:80"}, TLS: "acme", ServiceID: "s1"},
		{Host: "deep.web.k7f3q.servera.run", Upstreams: []string{"a:80"}, TLS: "acme", ServiceID: "s1"},
		{Host: "shop.example.com", Upstreams: []string{"a:80"}, TLS: "acme", ServiceID: "s1"},
	}
	raw, _ := json.Marshal(e.render(routes))
	var cfg struct {
		Apps struct {
			TLS struct {
				Certificates struct {
					Automate []string `json:"automate"`
				} `json:"certificates"`
				Automation struct {
					Policies []struct {
						Subjects []string         `json:"subjects"`
						Issuers  []map[string]any `json:"issuers"`
						OnDemand bool             `json:"on_demand"`
					} `json:"policies"`
				} `json:"automation"`
			} `json:"tls"`
			HTTP struct {
				Servers map[string]struct {
					AutoHTTPS struct {
						Skip []string `json:"skip_certificates"`
					} `json:"automatic_https"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	tls := cfg.Apps.TLS
	if strings.Join(tls.Certificates.Automate, ",") != "k7f3q.servera.run,*.k7f3q.servera.run" {
		t.Errorf("automate %v", tls.Certificates.Automate)
	}
	var wild, onDemand []string
	for _, p := range tls.Automation.Policies {
		if p.OnDemand {
			onDemand = p.Subjects
			continue
		}
		wild = p.Subjects
		ch := p.Issuers[0]["challenges"].(map[string]any)
		dns := ch["dns"].(map[string]any)["provider"].(map[string]any)
		if dns["name"] != "acmedns" || dns["server_url"] != "https://names.servera.build" || dns["username"] != "k7f3q" ||
			ch["http"].(map[string]any)["disabled"] != true || p.Issuers[0]["email"] != "ops@example.com" {
			t.Errorf("issuer %v", p.Issuers[0])
		}
	}
	if strings.Join(wild, ",") != "k7f3q.servera.run,*.k7f3q.servera.run" {
		t.Errorf("wildcard policy %v", wild)
	}
	if strings.Join(onDemand, ",") != "deep.web.k7f3q.servera.run,shop.example.com" {
		t.Errorf("on demand %v", onDemand)
	}
	if skip := cfg.Apps.HTTP.Servers["https"].AutoHTTPS.Skip; strings.Join(skip, ",") != "k7f3q.servera.run,web-shop.k7f3q.servera.run" {
		t.Errorf("skip %v", skip)
	}
	// An edge without the acme-dns module: the hosts go back to a certificate each, and it says so.
	plain, _ := json.Marshal(e.renderWith(routes, renderOpts{limits: true, guard: true}))
	if strings.Contains(string(plain), "acmedns") || !strings.Contains(string(plain), `"web-shop.k7f3q.servera.run"`) {
		t.Error("without the module the wildcard stays, or the hosts go")
	}
}
