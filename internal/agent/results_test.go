package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// A job that finishes while the line is already cut writes its result into a connection nobody
// reads, and the write succeeds. The next connection hears it again: a move had copied all its data
// and waited, with the service stopped, for a result that was gone.
func TestResultsAreToldAgainOnTheNextConnection(t *testing.T) {
	got := make(chan protocol.Envelope, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		if r.URL.Path == "/cut" { // takes the bytes, never reads them
			time.Sleep(300 * time.Millisecond)
			_ = ws.CloseNow()
			return
		}
		c := wire.New(ws)
		for {
			env, err := c.Recv(r.Context())
			if err != nil {
				return
			}
			got <- env
		}
	}))
	defer srv.Close()
	dial := func(path string) *wire.Conn {
		ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return wire.New(ws)
	}
	a := &Agent{log: slog.New(slog.DiscardHandler), finished: map[string]keptResult{}}
	a.setConn(dial("/cut"))
	a.sendResult("copy", protocol.Result{OK: true})
	a.finished["old"] = keptResult{at: time.Now().Add(-keepResults - time.Second)}
	if !a.finished["copy"].sent {
		t.Fatal("the write into the cut line failed; the test needs one that succeeds")
	}
	next := dial("/")
	a.setConn(next)
	a.reportFinished(context.Background(), next)
	select {
	case env := <-got:
		var res protocol.Result
		if env.ID != "copy" || json.Unmarshal(env.Data, &res) != nil || !res.OK {
			t.Fatalf("got %+v", env)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the result was not told again")
	}
	select {
	case env := <-got:
		t.Fatalf("a result past its time was sent: %s", env.ID)
	case <-time.After(200 * time.Millisecond):
	}
	big := protocol.Result{OK: true, Data: json.RawMessage(`"` + strings.Repeat("x", keptResultSize) + `"`)}
	a.sendResult("big", big)
	if kept := a.finished["big"].res; kept.Data != nil || kept.Error == "" {
		t.Error("a large result that was sent is kept in memory, or not said to be lost")
	}
}

// A new connection hears which jobs this process knows, from the moment a request is read until
// its result is no longer kept.
func TestKnownJobs(t *testing.T) {
	a := &Agent{log: slog.New(slog.DiscardHandler), requests: map[string]context.CancelFunc{}, finished: map[string]keptResult{}}
	_, cancel := a.begin(t.Context(), "runs")
	defer cancel()
	a.sendResult("done", protocol.Result{OK: true})
	got := a.knownJobs()
	slices.Sort(got)
	if !slices.Equal(got, []string{"done", "runs"}) {
		t.Fatalf("known jobs = %v", got)
	}
}

// What stopping the agent or the end of its connection broke off is told as that, so the control plane asks
// again; its own failure stays its own.
func TestAStoppedAgentSaysSo(t *testing.T) {
	got := make(chan protocol.Result, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		for c := wire.New(ws); ; {
			env, err := c.Recv(r.Context())
			if err != nil {
				return
			}
			var res protocol.Result
			_ = json.Unmarshal(env.Data, &res)
			got <- res
		}
	}))
	defer srv.Close()
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	conn := wire.New(ws)
	run, stop := context.WithCancel(t.Context())
	a := &Agent{log: slog.New(slog.DiscardHandler), runCtx: run, requests: map[string]context.CancelFunc{}, finished: map[string]keptResult{}}
	ask := func(parent context.Context) string {
		ctx, cancel := a.begin(parent, "r")
		a.handleRequest(ctx, cancel, conn, "r", protocol.Request{Kind: "nothing it knows"})
		select {
		case res := <-got:
			return res.Error
		case <-time.After(3 * time.Second):
			t.Fatal("no answer")
			return ""
		}
	}
	if e := ask(run); e == protocol.AgentRestarted || e == protocol.AgentGone || e == "" {
		t.Errorf("a failure of its own is told as %q", e)
	}
	session, end := context.WithCancel(run)
	end()
	if e := ask(session); e != protocol.AgentGone {
		t.Errorf("an agent whose connection is over says %q", e)
	}
	stop()
	if e := ask(run); e != protocol.AgentRestarted {
		t.Errorf("a stopped agent says %q", e)
	}
}
