package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// asking is an installation that holds every DELETE until states says otherwise: each look at the
// question takes the next state, and the last one stays.
type asking struct {
	mu     sync.Mutex
	states []string
	looks  int
	bodies []string // what arrived with each held or passed call
	agents []string
	gone   int // so many looks fail, as while the server restarts
}

func (a *asking) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	state := a.states[min(a.looks, len(a.states)-1)]
	switch {
	case r.URL.Path == "/api/v1/approvals/q1":
		if a.gone > 0 {
			a.gone--
			reply(http.StatusBadGateway, map[string]string{"error": "starting"})
			return
		}
		a.looks++
		reply(200, map[string]any{"id": "q1", "state": state, "url": "https://s.example.com/approve/q1", "expiresAt": time.Now().Add(9*time.Minute + 50*time.Second)})
	case r.Method == http.MethodDelete || strings.HasSuffix(r.URL.Path, "/exec"):
		raw, _ := io.ReadAll(r.Body)
		a.bodies, a.agents = append(a.bodies, r.URL.RequestURI()+" "+string(raw)), append(a.agents, r.Header.Get(agentHeader))
		if a.looks > 0 && a.states[a.looks-1] == "allowed" {
			reply(200, map[string]bool{"done": true})
			return
		}
		w.Header().Set(approvalHeader, "q1")
		reply(http.StatusConflict, map[string]any{"error": "this needs a person's yes", "code": "needs_approval"})
	case r.URL.Path == "/api/v1/projects":
		reply(200, []map[string]string{{"id": "p1", "name": "shop"}})
	case r.URL.Path == "/api/v1/projects/p1/environments":
		reply(200, []map[string]string{{"id": "e1", "name": "production"}})
	case r.URL.Path == "/api/v1/services/busy":
		reply(http.StatusConflict, map[string]string{"error": "it is being moved"})
	default:
		http.NotFound(w, r)
	}
}

func quick(t *testing.T) {
	again, forLong := askAgain, askFor
	askAgain, askFor = time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { askAgain, askFor = again, forLong })
}

func TestWaitsForTheYes(t *testing.T) {
	quick(t)
	for _, tc := range []struct {
		name   string
		states []string
		gone   int
		err    error
		calls  int
	}{
		{"allowed", []string{"waiting", "waiting", "allowed"}, 0, nil, 2},
		{"allowed while the server restarts", []string{"waiting", "allowed"}, 3, nil, 2},
		{"refused", []string{"waiting", "refused"}, 0, errRefused, 1},
		{"unanswered", []string{"waiting", "expired"}, 0, errUnanswered, 1},
		{"a server that never comes back", []string{"waiting"}, 1 << 30, errUnanswered, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &asking{states: tc.states, gone: tc.gone}
			srv := httptest.NewServer(a)
			defer srv.Close()
			var said []string
			ctx := withCaller(context.Background(), caller{agent: "claude-code", waiting: func(l string, _ time.Duration) { said = append(said, l) }})
			var out struct{ Done bool }
			err := (&Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}).Do(ctx, http.MethodDelete, "/services/s1?environment=e1", map[string]any{"b": 1, "a": []int{2}}, &out)
			if !errors.Is(err, tc.err) || out.Done != (tc.err == nil) {
				t.Fatalf("err = %v, done = %v, want %v", err, out.Done, tc.err)
			}
			if len(a.bodies) != tc.calls {
				t.Fatalf("%d calls arrived, want %d", len(a.bodies), tc.calls)
			}
			for _, b := range a.bodies {
				if b != `/api/v1/services/s1?environment=e1 {"a":[2],"b":1}` {
					t.Errorf("the call that was repeated is another one: %s", b)
				}
			}
			if tc.gone < 10 && !slices.Contains(said, "Waiting for your yes: https://s.example.com/approve/q1 (10 minutes)") {
				t.Errorf("said %q", said)
			}
			if a.agents[0] != "claude-code" {
				t.Errorf("agent = %q", a.agents[0])
			}
		})
	}
}

// A conflict of the route itself is not a question.
func TestAnotherConflictIsAnError(t *testing.T) {
	srv := httptest.NewServer(&asking{states: []string{"waiting"}})
	defer srv.Close()
	err := (&Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}).Do(context.Background(), http.MethodGet, "/services/busy", nil, nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusConflict || ae.Message != "it is being moved" {
		t.Fatalf("err = %v", err)
	}
}

func TestGivingUpStopsTheWait(t *testing.T) {
	srv := httptest.NewServer(&asking{states: []string{"waiting"}})
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	ctx = withCaller(ctx, caller{waiting: func(string, time.Duration) { time.Sleep(5 * time.Millisecond) }})
	err := (&Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}).Do(ctx, http.MethodDelete, "/services/s1", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

// A refused handshake of a terminal carries the question in its header; the terminal waits like a call.
func TestTerminalWaitsForTheYes(t *testing.T) {
	quick(t)
	for state, want := range map[string]error{"refused": errRefused, "expired": errUnanswered} {
		a := &asking{states: []string{"waiting", state}}
		srv := httptest.NewServer(a)
		tg := &target{client: &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}, env: Environment{ID: "e1"}, service: &CanvasService{Service: Service{ID: "s1"}}}
		ctx := withCaller(context.Background(), caller{agent: "claude-code", waiting: func(string, time.Duration) {}})
		_, _, _, err := execCapture(ctx, tg, time.Second, []string{"psql"})
		srv.Close()
		if !errors.Is(err, want) || a.agents[0] != "claude-code" {
			t.Errorf("%s: err = %v, agents = %q", state, err, a.agents)
		}
	}
}

func TestAgentName(t *testing.T) {
	for _, tc := range []struct{ servera, ai, claude, client, want string }{
		{"", "", "", "", ""},
		{"", "", "1", "", "Claude Code"},
		{"", "claude-code_2-1-341_agent", "1", "", "Claude Code"},
		{"", "night-shift_2_agent", "", "", "night-shift"},
		{"", "claude-code_2-1-341_agent", "1", "Cursor", "Cursor"},
		{"night shift", "claude-code_2", "1", "Cursor", "night shift"},
		{"a\r\nX-Evil: 1", "", "", "", "a  X-Evil: 1"},
		{strings.Repeat("x", 200), "", "", "", strings.Repeat("x", 80)},
	} {
		t.Setenv("SERVERA_AGENT", tc.servera)
		t.Setenv("AI_AGENT", tc.ai)
		t.Setenv("CLAUDECODE", tc.claude)
		ctx := context.Background()
		if tc.client != "" {
			ctx = withCaller(ctx, caller{agent: tc.client})
		}
		if got := agentName(ctx); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

// Through the MCP server: the client's own name reaches the installation, the wait is told as
// progress, and the refusal is the tool's answer, word for word.
func TestToolWaitsForTheYes(t *testing.T) {
	quick(t)
	for _, tc := range []struct{ state, want string }{
		{"allowed", "ok"},
		{"refused", "Refused by the owner. Do not try another way."},
	} {
		t.Run(tc.state, func(t *testing.T) {
			a := &asking{states: []string{"waiting", tc.state}}
			srv := httptest.NewServer(a)
			defer srv.Close()
			t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
			t.Setenv("SERVERA_URL", srv.URL)
			t.Setenv("SERVERA_TOKEN", "t")
			t.Setenv("SERVERA_AGENT", "")
			t.Setenv("AI_AGENT", "")
			t.Setenv("CLAUDECODE", "")

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ct, st := mcp.NewInMemoryTransports()
			ss, err := NewMCPServer().Connect(ctx, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			told := make(chan string, 10)
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "some-agent", Version: "1"}, &mcp.ClientOptions{
				ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) { told <- r.Params.Message },
			}).Connect(ctx, ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			params := &mcp.CallToolParams{Name: "delete-project", Arguments: map[string]any{"project": "shop", "confirmName": "shop"}}
			params.SetProgressToken("p")
			res, err := cs.CallTool(ctx, params)
			if err != nil {
				t.Fatal(err)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			if !strings.Contains(text, tc.want) || res.IsError != (tc.state == "refused") {
				t.Errorf("answer: %q (error %v)", text, res.IsError)
			}
			select {
			case m := <-told:
				if m != "Waiting for your yes: https://s.example.com/approve/q1 (10 minutes)" {
					t.Errorf("progress: %q", m)
				}
			case <-ctx.Done():
				t.Error("no progress was told")
			}
			if a.agents[0] != "some-agent" {
				t.Errorf("agent = %q", a.agents[0])
			}
		})
	}
}

// Settings are saved whole. When somebody changes another one between the read and the save, they are
// read again, and both changes stand; a server from before this takes the first save.
func TestChangeConfigKeepsWhatOthersChange(t *testing.T) {
	for _, old := range []bool{false, true} {
		state, cfg, saves := 1, map[string]any{"deploy": map[string]any{"replicas": 1.0}, "source": map[string]any{"type": "image", "image": "a"}}, 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !old {
				w.Header().Set(settingsHeader, strconv.Itoa(state))
			}
			if r.Method == http.MethodPut {
				saves++
				if saves == 1 && !old {
					state, cfg["backup"] = 2, map[string]any{"retentionDays": 90.0}
				}
				if h := r.Header.Get(settingsHeader); h != "" && h != strconv.Itoa(state) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				cfg = nil
				_ = json.NewDecoder(r.Body).Decode(&cfg)
			}
			_ = json.NewEncoder(w).Encode(cfg)
		}))
		c := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
		_, err := c.changeConfig(context.Background(), "s1", "?environment=e1", map[string]any{"deploy": map[string]any{"replicas": 3}, "source": replaced{"type": "repo"}})
		srv.Close()
		got, _ := json.Marshal(cfg)
		want := `{"backup":{"retentionDays":90},"deploy":{"replicas":3},"source":{"type":"repo"}}`
		if old {
			want = `{"deploy":{"replicas":3},"source":{"type":"repo"}}`
		}
		if err != nil || string(got) != want {
			t.Errorf("old server %v: %v, %s", old, err, got)
		}
	}
}
