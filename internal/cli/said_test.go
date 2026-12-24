package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// answering is a server that answers with what is given for "METHOD /path", and 404 for the rest.
func answering(t *testing.T, answers map[string]string) (*Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		what := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1")
		asked = append(asked, what)
		body, ok := answers[what]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		case body == "broken":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"internal error"}`)
		default:
			_, _ = io.WriteString(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}, &asked
}

// said runs a command and returns what it printed.
func said(t *testing.T, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = w
	root := NewRoot()
	root.SetArgs(args)
	err = root.Execute()
	os.Stdout = was
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out), err
}

// Every command asks for what is missing in words, never in cobra's "accepts 1 arg(s), received 0".
func TestArgumentsAreAskedForInWords(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Args != nil && c.HasParent() && c.Name() != "help" && c.Name() != "completion" && c.Parent().Name() != "completion" {
			for _, args := range [][]string{nil, {"a", "b", "c", "d"}} {
				if err := c.Args(c, args); err != nil && (strings.Contains(err.Error(), "arg(s)") || !strings.Contains(err.Error(), "servera")) {
					t.Errorf("%s with %v: %v", c.CommandPath(), args, err)
				}
			}
		}
		for _, sc := range c.Commands() {
			walk(sc)
		}
	}
	walk(NewRoot())
	if _, err := said(t, "put-back"); err == nil || err.Error() != "which one? servera put-back NAME|ID; servera deleted lists them" {
		t.Errorf("put-back: %v", err)
	}
	if _, err := said(t, "environment", "new", "my", "tests"); err == nil || !strings.Contains(err.Error(), "goes in quotes") {
		t.Errorf("a name with a space: %v", err)
	}
}

// Help says everything once; what it leaves out still works.
func TestHelpSaysEverythingOnce(t *testing.T) {
	help, err := said(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Start:\n  login ", "\n  server ", "\n  put-back "} {
		if !strings.Contains(help, want) {
			t.Errorf("no %q in\n%s", want, help)
		}
	}
	for _, not := range []string{"Additional Commands", "\n  restore ", "\n  node ", "\n  delete ", "\n  deploy "} {
		if strings.Contains(help, not) {
			t.Errorf("%q in\n%s", not, help)
		}
	}
	root := NewRoot()
	for _, old := range []string{"restore", "node list", "nodes list", "delete", "deploy", "project list", "service logs", "service redeploy", "deployment up"} {
		words := strings.Fields(old)
		if c, _, err := root.Find(words); err != nil || c == root || !c.Runnable() {
			t.Errorf("servera %s is gone: %v", old, err)
		}
	}
}

// The hint is given for what is kept, and only for that.
func TestPutBackHint(t *testing.T) {
	cl, _ := answering(t, map[string]string{"GET /deleted": `{"items":[{"id":"1","kind":"service","name":"my db","keptUntil":"2026-12-29T09:00:00Z"}]}`})
	if got := putBackHint(t.Context(), cl, "1", "my db"); !strings.Contains(got, "servera put-back 'my db'") || !strings.Contains(got, "Dec") {
		t.Errorf("kept: %q", got)
	}
	if got := putBackHint(t.Context(), cl, "2", "pr-7"); got != "" {
		t.Errorf("not kept: %q", got)
	}
}

// Not being able to look is no "nothing needs you".
func TestNeedsSaysWhyItCannotBeRead(t *testing.T) {
	broken, _ := answering(t, map[string]string{"GET /needs": "broken"})
	if n, err := broken.Needs(t.Context()); n != nil || err == nil || !strings.Contains(err.Error(), "could not read what needs you: internal error") {
		t.Errorf("a broken server: %v, %v", n, err)
	}
	older, _ := answering(t, nil)
	if _, err := older.Needs(t.Context()); !errors.Is(err, errNoList) {
		t.Errorf("an older server: %v", err)
	}
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SERVERA_TOKEN", "t")
	for state, want := range map[string]string{
		"broken": "could not read what needs you", `{"state":"fine","rows":[]}`: "nothing needs you", `{"state":"unknown","rows":[]}`: "cannot be checked",
	} {
		cl, _ := answering(t, map[string]string{"GET /needs": state})
		t.Setenv("SERVERA_URL", cl.URL)
		if _, err := pageToOpen(context.Background(), targetFlags{}, []string{"1"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("open 1 with %s: %v, want %q", state, err, want)
		}
	}
}

func TestLogout(t *testing.T) {
	for name, c := range map[string]struct {
		url, token string
		args       []string
		answers    map[string]string
		want       string
		asked      int
	}{
		"nobody":      {want: "You are not signed in.\n"},
		"revoked":     {token: "t", answers: map[string]string{"GET /tokens/current": `{"id":"7"}`, "DELETE /tokens/7": ""}, want: "Signed out, and the token revoked.\n", asked: 2},
		"kept":        {token: "t", args: []string{"--keep-token"}, want: "as you asked"},
		"no answer":   {token: "t", answers: map[string]string{"GET /tokens/current": "broken"}, want: "could not be revoked (internal error)", asked: 1},
		"unreachable": {url: "http://127.0.0.1:1", token: "t", want: "connection refused"},
	} {
		t.Run(name, func(t *testing.T) {
			cl, asked := answering(t, c.answers)
			t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
			url := cl.URL
			if c.url != "" {
				url = c.url
			}
			if err := (&Config{saved: signIn{URL: url, Token: c.token}}).Save(); err != nil {
				t.Fatal(err)
			}
			out, err := said(t, append([]string{"logout"}, c.args...)...)
			if err != nil || !strings.Contains(out, c.want) || len(*asked) != c.asked {
				t.Errorf("%v, asked %v, said %q", err, *asked, out)
			}
			if cfg, err := LoadConfig(); err != nil || cfg.Token != "" {
				t.Errorf("the token is still here: %+v %v", cfg, err)
			}
		})
	}
}
