package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRunningAgent(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"TERM_PROGRAM": "vscode"}, ""}, // a person in an editor's terminal
		{map[string]string{"CLAUDECODE": "1"}, "Claude Code"},
		{map[string]string{"CODEX_SANDBOX": "seatbelt"}, "Codex"},
		{map[string]string{"GEMINI_CLI": "1"}, "Gemini CLI"},
	} {
		if got := runningAgent(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
}

// A server that does not know the agent yet refuses the whole request: the login goes on without it.
func TestStartLoginWithAnOlderServer(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, string(body))
		var who map[string]string
		_ = json.Unmarshal(body, &who)
		if who["agent"] != "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error":"invalid request body: json: unknown field \"agent\""}`)
			return
		}
		_, _ = io.WriteString(w, `{"deviceCode":"d","userCode":"ABCD-EFGH"}`)
	}))
	defer srv.Close()
	start, err := startLogin(context.Background(), &Client{URL: srv.URL, HTTP: srv.Client()}, "laptop", "Codex", "p1")
	if err != nil || start.UserCode != "ABCD-EFGH" {
		t.Fatalf("start %+v, %v", start, err)
	}
	if len(asked) != 2 || asked[1] != `{"client":"laptop"}` {
		t.Fatalf("asked %q", asked)
	}
}

// SERVERA_URL and SERVERA_TOKEN are for one run: what a command saves meanwhile leaves the saved sign-in
// as it was, or the file without one.
func TestTheEnvironmentsSignInIsNotSaved(t *testing.T) {
	was := signIn{URL: "https://a.example", Token: "token-a"}
	for name, saved := range map[string]signIn{"signed in elsewhere": was, "a CI runner": {}} {
		t.Run(name, func(t *testing.T) {
			installation(t, func(method, path string, body map[string]any) (int, string) {
				if method == http.MethodPost && path == "/projects" {
					return http.StatusCreated, `{"project":{"id":"p3","name":"new"},"environment":{"id":"e3","name":"production"}}`
				}
				return shop(method, path, body)
			})
			t.Chdir(t.TempDir())
			if err := (&Config{saved: saved}).Save(); err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				args  string
				links int
			}{
				{"link -p shop -e production", 1},
				{"environment link production", 1},
				{"service link api", 1},
				{"unlink", 0},
				{"init -n new", 1},
			} {
				if out, err := said(t, strings.Fields(c.args)...); err != nil {
					t.Fatalf("%s: %v\n%s", c.args, err, out)
				}
				raw, err := os.ReadFile(configPath())
				if err != nil {
					t.Fatal(err)
				}
				var file struct {
					URL, Token string
					Links      map[string]Link
				}
				if err := json.Unmarshal(raw, &file); err != nil || file.URL != saved.URL || file.Token != saved.Token || len(file.Links) != c.links {
					t.Errorf("%s: %v, the file holds %s", c.args, err, raw)
				}
			}
		})
	}
}

// An older CLI on the same machine leaves alone what a newer one wrote into the config file.
func TestSavingKeepsWhatItDoesNotKnow(t *testing.T) {
	installation(t, shop)
	wd, _ := os.Getwd()
	write := func() {
		t.Helper()
		link := `{"projectId":"p1","projectName":"shop","environmentId":"e1","environmentName":"production","serviceId":"s1","url":"https://a.example","color":{"a":[1,2]}}`
		raw := `{"version":2,"URL":"https://a.example","token":"mine","contexts":{"b":{"n":12345678901234567890}},"links":{` + strconv.Quote(wd) + `:` + link + `,"/elsewhere":` + link + `}}`
		if err := os.WriteFile(configPath(), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() (file struct {
		Version  int
		URL      string
		Token    string
		Contexts json.RawMessage
		Links    map[string]map[string]any
	}) {
		t.Helper()
		raw, err := os.ReadFile(configPath())
		if err == nil {
			err = json.Unmarshal(raw, &file)
		}
		if err != nil || strings.Contains(string(raw), `"URL"`) {
			t.Fatalf("%v: %s", err, raw)
		}
		return file
	}
	for args, want := range map[string]struct {
		links   int
		service any // of this folder's link
		known   any // what a newer CLI wrote into it
	}{
		"service link api":                {2, "s2", "https://a.example"},
		"environment link production":     {2, nil, "https://a.example"},
		"link -p old -e production":       {2, nil, nil}, // it was about the other project
		"unlink":                          {1, nil, nil},
		"login https://b.example --token": {2, "s1", "https://a.example"},
	} {
		write()
		if strings.HasPrefix(args, "login") {
			other, _ := answering(t, map[string]string{"GET /me": `{"user":{"email":"a@example.com"}}`})
			args = "login " + other.URL + " --token new"
		}
		if out, err := said(t, strings.Fields(args)...); err != nil {
			t.Fatalf("%s: %v\n%s", args, err, out)
		}
		file := read()
		if file.Version != 2 || !strings.Contains(string(file.Contexts), "12345678901234567890") || len(file.Links) != want.links || file.Links["/elsewhere"]["color"] == nil {
			t.Errorf("%s: lost something: %+v", args, file)
		}
		if link := file.Links[wd]; link["serviceId"] != want.service || link["url"] != want.known {
			t.Errorf("%s: this folder's link is %v", args, link)
		}
		if signedIn := strings.HasPrefix(args, "login"); signedIn != (file.Token == "new") || signedIn == (file.URL == "https://a.example") {
			t.Errorf("%s: signed in to %s with %q", args, file.URL, file.Token)
		}
	}
	// The last link takes the key with it.
	if err := (&Config{}).Save(); err != nil {
		t.Fatal(err)
	}
	if file := read(); file.Links != nil || file.Version != 2 {
		t.Errorf("without links: %+v", file)
	}
	if err := os.WriteFile(configPath(), []byte(`{"version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{}).Save(); err == nil {
		t.Error("a file that cannot be read was written over")
	}
}

// Signing in saves what it signed in to, and signing out ends that, whatever the shell has.
func TestSigningInAndOutIsSaved(t *testing.T) {
	saved, asked := answering(t, map[string]string{"GET /me": `{"user":{"email":"a@example.com"}}`, "GET /tokens/current": `{"id":"7"}`, "DELETE /tokens/7": ""})
	other, askedOther := answering(t, nil)
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SERVERA_URL", other.URL)
	t.Setenv("SERVERA_TOKEN", "from-the-shell")
	if _, err := said(t, "login", saved.URL, "--token", "mine"); err != nil {
		t.Fatal(err)
	}
	if cfg, err := LoadConfig(); err != nil || cfg.saved != (signIn{URL: saved.URL, Token: "mine"}) || cfg.Token != "from-the-shell" {
		t.Errorf("signed in: %+v, %v", cfg, err)
	}
	*asked = nil
	out, err := said(t, "logout")
	if err != nil || !strings.Contains(out, "the token revoked") || !strings.Contains(out, "SERVERA_TOKEN is set in this shell") {
		t.Errorf("logout: %v\n%s", err, out)
	}
	if got := strings.Join(*asked, ", "); got != "GET /tokens/current, DELETE /tokens/7" || len(*askedOther) != 0 {
		t.Errorf("asked %s, and the other installation %q", got, *askedOther)
	}
	if cfg, err := LoadConfig(); err != nil || cfg.saved.Token != "" {
		t.Errorf("signed out: %+v, %v", cfg, err)
	}
}
