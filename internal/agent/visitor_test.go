package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

func TestVisitorPagesAreFilledIn(t *testing.T) {
	for title, page := range map[string]string{
		"Waking Up": wakingPage, "Not Answering": awayPage, "Too Many Requests": busyPage, "Nothing Is Here Yet": emptyPage,
	} {
		if !strings.Contains(page, "<title>"+title+"</title>") || !strings.Contains(page, "<h1>"+title+"</h1>") {
			t.Errorf("%s: the page does not say so", title)
		}
		for _, left := range []string{"TITLE", "BODY", "WAITS"} {
			if strings.Contains(page, left) {
				t.Errorf("%s: %s is not filled in", title, left)
			}
		}
		if strings.Contains(strings.ToLower(strings.ReplaceAll(page, pageHeader, "")), "servera") {
			t.Errorf("%s: a visitor's page names Servera", title)
		}
		// The edge fills in placeholders it knows in what it answers: the page must hold none.
		if strings.Contains(page, "{http.") {
			t.Errorf("%s: holds a placeholder of the edge", title)
		}
	}
}

// Browsers get a page where programs keep the plain answer: at an address nothing is deployed at,
// when the service's server is offline, and when the service does not answer the edge.
func TestEdgeAnswersBrowsersWithPages(t *testing.T) {
	e := NewEdge("http://servera-edge:2019", "", "")
	b, err := json.Marshal(e.render([]protocol.Route{
		{Host: "off.example.com", Unavailable: true},
		{Host: "app.example.com", TLS: "acme", Upstreams: []string{"app:3000"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []struct {
						Match  []map[string]any
						Handle []struct {
							Handler string
							Routes  []struct {
								Match  []map[string]any
								Handle []struct {
									Body       string
									Headers    map[string][]string
									StatusCode any `json:"status_code"`
								}
							}
						}
					}
					Errors struct {
						Routes []struct {
							Match []struct {
								Vars map[string][]string
							}
							Handle []struct {
								Body string
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	for name, srv := range cfg.Apps.HTTP.Servers {
		if len(srv.Errors.Routes) != 2 || srv.Errors.Routes[0].Handle[0].Body != awayPage ||
			strings.Join(srv.Errors.Routes[0].Match[0].Vars["{http.error.status_code}"], " ") != "502 503 504" {
			t.Errorf("%s: a service that does not answer has no page", name)
		}
		last := srv.Routes[len(srv.Routes)-1].Handle[0]
		if last.Handler != "subroute" || last.Routes[0].Handle[0].Body != emptyPage || last.Routes[1].Handle[0].Body != "No service is deployed at this address.\n" {
			t.Errorf("%s: an address with nothing at it answers %+v", name, last)
		}
	}
	off := cfg.Apps.HTTP.Servers["http"].Routes[1].Handle // the first answers domain checks
	if h := off[len(off)-1]; h.Handler != "subroute" || h.Routes[0].Handle[0].Body != awayPage || h.Routes[0].Handle[0].StatusCode != 503.0 || !strings.HasPrefix(h.Routes[1].Handle[0].Body, "The server running this service is offline") {
		t.Errorf("a service whose server is offline answers %+v", h)
	} else if page := h.Routes[0].Handle[0].Headers; page["Retry-After"][0] != "30" || page["Content-Type"][0] != "text/html; charset=utf-8" {
		t.Errorf("a crawler that asks for HTML is told %v", page)
	}
}

func TestWakingPageOnlyForBrowsers(t *testing.T) {
	a := &Agent{}
	ask := func(method, accept string) *http.Request {
		r := httptest.NewRequest(method, "http://app.example.com/", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Accept", accept)
		r.Header.Set(wakeHeader, "service/env")
		return r
	}
	w := httptest.NewRecorder()
	a.serveWake(w, ask(http.MethodGet, "text/html,application/xhtml+xml"))
	if w.Code != http.StatusServiceUnavailable || w.Body.String() != wakingPage || w.Header().Get(pageHeader) == "" {
		t.Fatalf("a browser that waited gets %d %q", w.Code, w.Header())
	}
	for _, r := range []*http.Request{ask(http.MethodGet, "*/*"), ask(http.MethodPost, "text/html")} {
		if wantsPage(r) {
			t.Errorf("%s with Accept %q is taken for a browser opening a page", r.Method, r.Header.Get("Accept"))
		}
	}
}
