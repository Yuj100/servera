package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

// A word that a command does not take is refused, never ignored: it may be the name of a service, while
// the command acts on the linked one.
func TestNoCommandIgnoresAWord(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Runnable() {
			switch _, takesWords, _ := strings.Cut(c.Use, " "); {
			case c.Args == nil:
				t.Errorf("%s does not say which words it takes", c.CommandPath())
			case takesWords == "" && c.Args(c, []string{"api"}) == nil:
				t.Errorf("%s ignores the word after it", c.CommandPath())
			}
		}
		for _, sc := range c.Commands() {
			walk(sc)
		}
	}
	walk(NewRoot())
}

func TestWholeID(t *testing.T) {
	ids := func() ([]string, error) {
		return []string{"01a2b3c4-0000-7000-8000-000000000001", "01a2b3c5-0000-7000-8000-000000000002"}, nil
	}
	for typed, want := range map[string]string{
		"01a2b3c5":                             "01a2b3c5-0000-7000-8000-000000000002",
		"01A2B3C40000":                         "01a2b3c4-0000-7000-8000-000000000001",
		"0ffffff0-0000-7000-8000-000000000009": "0ffffff0-0000-7000-8000-000000000009", // whole: not looked up
	} {
		if got, err := wholeID(typed, "deployment", "servera deployment list", ids); err != nil || got != want {
			t.Errorf("%s: %q, %v", typed, got, err)
		}
	}
	for typed, want := range map[string]string{
		"01a2": "is the beginning of 2 deployments",
		"9":    "no deployment 9: servera deployment list shows them",
	} {
		if _, err := wholeID(typed, "deployment", "servera deployment list", ids); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", typed, err)
		}
	}
}

// installation answers like one with a project "shop" that is linked, and records what was sent.
func installation(t *testing.T, answer func(method, path string, body map[string]any) (int, string)) *[]string {
	t.Helper()
	sent := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		if r.Method != http.MethodGet {
			*sent = append(*sent, r.Method+" "+path)
		}
		code, text := answer(r.Method, path, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SERVERA_URL", srv.URL)
	t.Setenv("SERVERA_TOKEN", "test")
	t.Setenv("SERVERA_NO_UPDATE_NOTICE", "1")
	wd, _ := os.Getwd()
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Links = map[string]Link{wd: {ProjectID: "p1", ProjectName: "shop", EnvironmentID: "e1", EnvironmentName: "production", ServiceID: "s1", ServiceName: "web"}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return sent
}

func runCLI(ctx context.Context, args ...string) error {
	c := NewRoot()
	c.SetArgs(args)
	return c.ExecuteContext(ctx)
}

func shop(method, path string, body map[string]any) (int, string) {
	switch {
	case path == "/projects":
		return 200, `[{"id":"p1","name":"shop","slug":"shop"},{"id":"p2","name":"old","slug":"old"}]`
	case strings.HasSuffix(path, "/canvas"):
		return 200, `{"services":[{"service":{"id":"s1","name":"web","slug":"web","kind":"app"},"deployment":{"id":"d1","status":"active"}},
			{"service":{"id":"s2","name":"api","slug":"api","kind":"app"},"deployment":{"id":"d2","status":"active"}}]}`
	case method == http.MethodGet && strings.HasPrefix(path, "/projects/"):
		return 200, `{"environments":[{"id":"e1","name":"production"}]}`
	case path == "/deleted":
		return 200, `{"items":[]}`
	case method == http.MethodDelete && body["skipFinalBackup"] != true:
		return 409, `{"error":"final backup failed, nothing was deleted: no space left","code":"final_backup_failed"}`
	}
	return 200, `{}`
}

func TestTheNamedServiceIsMeant(t *testing.T) {
	sent := installation(t, shop)
	for _, c := range []struct{ args, want string }{
		{"restart api -y", "POST /deployments/d2/restart"},
		{"restart -y", "POST /deployments/d1/restart"},
		{"down api -y", "POST /deployments/d2/cancel"},
		{"service delete api -y --skip-final-backup", "DELETE /services/s2"},
		{"project delete old -y --skip-final-backup", "DELETE /projects/p2"},
	} {
		*sent = nil
		if err := runCLI(t.Context(), strings.Fields(c.args)...); err != nil || len(*sent) != 1 || (*sent)[0] != c.want {
			t.Errorf("%s: sent %q, %v", c.args, *sent, err)
		}
	}
	for args, want := range map[string]string{
		"restart api -s web -y": "which one: web or api?",
		"restart nothing -y":    "nothing",
		"metrics api":           "servera metrics -s api",
		"service delete web -y": "add --skip-final-backup",
		"volume add -m data":    "--mount-path starts with a slash: /data",
	} {
		*sent = nil
		if err := runCLI(t.Context(), strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestStatusCountsWhatNeedsSomeone(t *testing.T) {
	now := time.Now()
	n := &Needs{State: "broken", Count: 3, Rows: []Need{
		{Rank: "broken", Title: "api is down", ProjectID: "p2", Since: now},
		{Rank: "waiting", Title: "The disk of nas is almost full", Since: now},
		{Rank: "waiting", Title: "A webhook does not take messages", ProjectID: "p2", Since: now},
		{Rank: "idea", Title: "db can be updated", ProjectID: "p2", Since: now},
	}}
	got := needsScreen(n, "p1", now)
	for _, want := range []string{"2 in other projects", "servera open 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in:\n%s", want, got)
		}
	}
	if all := needsScreen(n, "", now); strings.Contains(all, "other projects") || !strings.Contains(all, "servera open 1") {
		t.Errorf("the whole installation:\n%s", all)
	}
	if none := needsScreen(&Needs{State: "well", Rows: n.Rows[3:]}, "p1", now); strings.Contains(none, "servera open") {
		t.Errorf("no row, but a hint:\n%s", none)
	}
}

func TestRecoveryText(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
	}{
		{`{"pitr":true,"earliest":"2026-12-15T14:02:11Z","offsite":true,"walShipping":{"lastError":""}}`, "Point-in-time recovery: on, back to 15 Dec 14:02\nCopies elsewhere: yes\n"},
		{`{"pitr":true,"earliest":null,"offsite":false}`, "Point-in-time recovery: on, from its first full copy\nCopies elsewhere: no\n"},
		{`{"pitr":false,"offsite":false}`, "Point-in-time recovery: off\nCopies elsewhere: no\n"},
	} {
		var r map[string]any
		_ = json.Unmarshal([]byte(c.in), &r)
		if got := recoveryText(r, time.UTC); got != c.want {
			t.Errorf("%s:\n%s", c.in, got)
		}
	}
}
