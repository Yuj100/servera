package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const heldDetail = "Not switched: /checkout answers 500 on the new version. Visitors still have the version before."

var heldCheck = map[string]any{"result": "held", "at": "2026-12-22T05:00:00Z", "pages": []any{
	map[string]any{"path": "/", "before": 200, "after": 200, "ms": 4},
	map[string]any{"path": "/checkout", "before": 200, "after": 500, "ms": 9, "broken": true, "lines": []string{"TypeError: total is undefined", "    at checkout.js:12"}},
	map[string]any{"path": "/cart", "before": 200, "after": 0, "ms": 3000, "broken": true},
	map[string]any{"path": "/old", "before": 200, "after": 404, "ms": 2, "note": "Not found now."},
}, "leaks": []any{
	map[string]any{"name": "STRIPE_SECRET_KEY", "path": "/assets/app.js"},
	map[string]any{"name": "OLD_KEY", "path": "/", "before": true},
}}

// heldServer is a Servera with one service whose last deployment was held back. A redeploy ends the same
// way, unless it is unchecked.
func heldServer(t *testing.T) (*httptest.Server, *atomic.Value) {
	t.Helper()
	asked := &atomic.Value{}
	asked.Store("")
	service := map[string]any{"id": "s1", "name": "web", "slug": "web", "kind": "app"}
	deployment := func(id string) map[string]any {
		if id == "live" {
			return map[string]any{"id": id, "status": "active", "check": map[string]any{"result": "skipped", "why": "Deployed without the check.", "pages": []any{}}}
		}
		return map[string]any{"id": id, "status": "failed", "statusDetail": heldDetail, "check": heldCheck}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case path == "/projects":
			reply([]any{map[string]any{"id": "p1", "name": "shop"}})
		case path == "/projects/p1":
			reply(map[string]any{"project": map[string]any{"id": "p1", "name": "shop"}, "environments": []any{map[string]any{"id": "e1", "name": "production"}}})
		case path == "/projects/p1/canvas":
			reply(map[string]any{"services": []any{map[string]any{"service": service}}})
		case path == "/services/s1/deployments" && r.Method == http.MethodGet:
			reply([]any{deployment("held")})
		case r.Method == http.MethodPost:
			asked.Store(r.URL.RequestURI())
			w.WriteHeader(http.StatusCreated)
			if r.URL.Query().Get("unchecked") == "true" {
				reply(map[string]any{"id": "live", "status": "queued"})
			} else {
				reply(map[string]any{"id": "again", "status": "queued"})
			}
		case strings.HasSuffix(path, "/logs") && r.URL.Query().Get("format") == "json":
			reply(map[string]any{"lines": []any{}})
		case strings.HasSuffix(path, "/logs"):
			raw, _ := json.Marshal(deployment(strings.Split(path, "/")[2]))
			_, _ = io.WriteString(w, "event: deployment\ndata: "+string(raw)+"\n\nevent: end\ndata: {}\n\n")
		case strings.HasPrefix(path, "/deployments/"):
			reply(map[string]any{"deployment": deployment(strings.Split(path, "/")[2])})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SERVERA_URL", srv.URL)
	t.Setenv("SERVERA_TOKEN", "t")
	t.Setenv("SERVERA_CONFIG", t.TempDir()+"/config.json")
	t.Setenv("NO_COLOR", "1")
	return srv, asked
}

// runCaught runs a command with its output caught, and returns its exit code.
func runCaught(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	outR, outW, _ := os.Pipe()
	errR, errW, _ := os.Pipe()
	wasOut, wasErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = wasOut, wasErr }()
	read := func(r *os.File) chan string {
		c := make(chan string, 1)
		go func() { var b bytes.Buffer; _, _ = io.Copy(&b, r); c <- b.String() }()
		return c
	}
	o, e := read(outR), read(errR)
	cmd := NewRoot()
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	outW.Close()
	errW.Close()
	var exit *exitError
	switch {
	case errors.As(err, &exit):
		code = exit.code
	case err != nil:
		t.Fatalf("%v: %v", args, err)
	}
	return <-o, <-e, code
}

func TestRedeployThatIsHeldBack(t *testing.T) {
	_, asked := heldServer(t)
	target := []string{"--project", "shop", "--service", "web", "--yes"}

	_, stderr, code := runCaught(t, append([]string{"redeploy"}, target...)...)
	if code != 1 || !strings.Contains(stderr, "✖ "+heldDetail+"\nDeploy it all the same: servera redeploy --anyway\n") || asked.Load() != "/api/v1/deployments/held/redeploy" {
		t.Errorf("exit %d, asked %v:\n%s", code, asked.Load(), stderr)
	}
	if stdout, _, _ := runCaught(t, append([]string{"deployment", "list"}, target[:4]...)...); !strings.Contains(stdout, "held back") || strings.Contains(stdout, "failed") {
		t.Errorf("the list:\n%s", stdout)
	}
	stdout, stderr, code := runCaught(t, append([]string{"redeploy", "--json"}, target...)...)
	var d Deployment
	if err := json.Unmarshal([]byte(stdout), &d); err != nil || code != 1 || d.StatusDetail != heldDetail || d.Check == nil || len(d.Check.Pages) != 4 || stderr != "" {
		t.Errorf("exit %d, %v:\n%s%s", code, err, stdout, stderr)
	}
	if _, stderr, code = runCaught(t, append([]string{"redeploy", "--anyway"}, target...)...); code != 0 || asked.Load() != "/api/v1/deployments/held/redeploy?unchecked=true" || !strings.Contains(stderr, "✔ Deployed") {
		t.Errorf("anyway: exit %d, asked %v:\n%s", code, asked.Load(), stderr)
	}
	if stdout, _, code = runCaught(t, append([]string{"redeploy", "--detach"}, target...)...); code != 0 || !strings.Contains(stdout, "Redeploying web (again)") {
		t.Errorf("detached: exit %d:\n%s", code, stdout)
	}
}

func TestHeldLines(t *testing.T) {
	srv, _ := heldServer(t)
	cl := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
	d, over, err := awaitDeployment(t.Context(), cl, "held", time.Minute)
	if err != nil || !over || !heldBack(d) {
		t.Fatalf("%+v %v %v", d, over, err)
	}
	want := []string{"/checkout: 200 before, 500 now", "  TypeError: total is undefined", "      at checkout.js:12", "/cart: 200 before, no answer now",
		"STRIPE_SECRET_KEY: anyone can read it in /assets/app.js"}
	if got := heldLines(d.Check); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	// A tool's caller gets all of it as the error of its own call.
	_, err = waitDeployment(t.Context(), cl, "held", time.Minute)
	if err == nil || !strings.HasPrefix(err.Error(), heldDetail+"\n\n"+strings.Join(want, "\n")+"\n\n") || !strings.Contains(err.Error(), "anyway=true") {
		t.Errorf("tool: %v", err)
	}
	if out, err := waitDeployment(t.Context(), cl, "live", time.Minute); err != nil || out.(map[string]any)["deployment"].(Deployment).Status != "active" {
		t.Errorf("tool: %v %v", out, err)
	}
}

// Servera restarts while a deployment is followed: its end is still told.
func TestFollowThroughABrokenConnection(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			_, _ = io.WriteString(w, "event: deployment\ndata: {\"id\":\"d1\",\"status\":\"deploying\"}\n\n") // and it is gone
			return
		}
		if asked.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"deployment": map[string]any{"id": "d1", "status": "failed", "statusDetail": heldDetail, "check": heldCheck}})
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	d, err := followToEnd(ctx, &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}, "d1", nil, nil)
	if err != nil || d.Status != "failed" || !heldBack(*d) {
		t.Errorf("%+v %v", d, err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	defer gone.Close()
	if _, err := followToEnd(ctx, &Client{URL: gone.URL, Token: "t", HTTP: gone.Client()}, "d1", nil, nil); err == nil {
		t.Error("a deployment that does not exist has an end")
	}
}
