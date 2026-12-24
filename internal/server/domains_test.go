package server

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every read of the two domains goes through s.names(): a read of the configured pair elsewhere
// would keep serving the old names after a move (ADR 0095).
func TestDomainReadsGoThroughNames(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "domains.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "PanelDomain" && sel.Sel.Name != "BaseDomain") {
				return true
			}
			if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "cfg" {
				t.Errorf("%s: reads cfg.%s; use s.names()", fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

// The dashboard's old name keeps answering for programs (the API, the agents, webhooks) and sends a
// person's pages to the new name.
func TestMovedHostSendsPagesOnAndServesTheAPI(t *testing.T) {
	s := &Server{cfg: Config{PanelDomain: "panel.new.test"}}
	s.domainSnap.Store(&domainNames{Panel: "panel.new.test", Base: "new.test", PrevPanel: "panel.old.test"})
	served := false
	h := s.movedHost(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { served = true }))
	for _, c := range []struct {
		method, host, path string
		redirect           string
	}{
		{"GET", "panel.old.test", "/projects/1?env=2", "https://panel.new.test/projects/1?env=2"},
		{"GET", "panel.old.test:443", "/", "https://panel.new.test/"},
		{"GET", "panel.old.test", "/api/v1/me", ""},
		{"GET", "panel.old.test", "/api/agent/connect", ""},
		{"POST", "panel.old.test", "/api/github/webhook", ""},
		{"GET", "panel.old.test", "/cli/install.sh", ""},
		{"POST", "panel.old.test", "/settings", ""},
		{"GET", "panel.new.test", "/projects", ""},
	} {
		served = false
		req := httptest.NewRequestWithContext(context.Background(), c.method, "http://"+c.host+c.path, nil)
		req.Host = c.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if c.redirect != "" {
			if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Location") != c.redirect || served {
				t.Errorf("%s %s%s: %d %q served=%v", c.method, c.host, c.path, rec.Code, rec.Header().Get("Location"), served)
			}
		} else if !served {
			t.Errorf("%s %s%s was not served (%d)", c.method, c.host, c.path, rec.Code)
		}
		if strings.HasPrefix(c.host, "panel.old.test") && rec.Header().Get("Servera-Panel-URL") != "https://panel.new.test" {
			t.Errorf("%s %s%s: no Servera-Panel-URL", c.method, c.host, c.path)
		}
	}
}

func TestProbeAnswerIsKeyed(t *testing.T) {
	if probeAnswer("a", "challenge-1234567") == probeAnswer("b", "challenge-1234567") {
		t.Error("two keys answer alike")
	}
	if probeAnswer("a", "challenge-1234567") == probeAnswer("a", "challenge-7654321") {
		t.Error("two challenges answer alike")
	}
}

func TestCleanPair(t *testing.T) {
	got := cleanPair(domainPairRequest{Panel: " HTTPS://Panel.Example.com/ ", Base: "*.Apps.Example.com."})
	if got.Panel != "panel.example.com" {
		t.Errorf("panel %q", got.Panel)
	}
	if got.Base != "apps.example.com" {
		t.Errorf("base %q", got.Base)
	}
}

// A deployment knows the apps domain that was in use when it went live.
func TestBaseAt(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	st := domainsSetting{Base: "old.test", Moved: []domainMoved{
		{From: domainPair{Base: "old.test"}, To: domainPair{Base: "new.test"}, At: t0, How: "dashboard"},
		{From: domainPair{Base: "new.test"}, To: domainPair{Base: "old.test"}, At: t0.Add(2 * time.Hour), How: "back"},
		{From: domainPair{Base: "new.test"}, To: domainPair{Base: "old.test"}, At: t0.Add(3 * time.Hour), How: "retire"},
	}}
	for at, want := range map[time.Time]string{
		t0.Add(-time.Hour): "old.test", t0.Add(time.Hour): "new.test", t0.Add(4 * time.Hour): "old.test",
	} {
		if got := baseAt(st, at); got != want {
			t.Errorf("baseAt(%v) = %s, want %s", at, got, want)
		}
	}
	if got := baseAt(domainsSetting{Base: "a.test"}, t0); got != "a.test" {
		t.Errorf("no moves: %s", got)
	}
}

// A snapshot never replaces a newer one, and Servera's own names under every apps domain in play are
// reserved.
func TestNamesSnapshotAndReservedNames(t *testing.T) {
	s := &Server{}
	s.storeNames(&domainNames{Panel: "b.test", Version: 5})
	s.storeNames(&domainNames{Panel: "a.test", Version: 4})
	if s.names().Panel != "b.test" {
		t.Errorf("an older snapshot won: %+v", s.names())
	}
	n := domainNames{Base: "new.test", PrevBase: "old.test", StagedBase: ""}
	for host, want := range map[string]bool{"s3.old.test": true, "tcp.old.test": false, "s3.new.test": true, "web.old.test": false, "s3.other.test": false,
		"s3.storage.servera.internal": true, "*.storage.servera.internal": true, "files.storage.servera.internal": false} {
		if n.reserved(host) != want {
			t.Errorf("reserved(%s) = %v", host, !want)
		}
	}
}
