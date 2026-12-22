package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
