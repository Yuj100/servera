package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// jobDocker runs one-off containers that work until they are ended.
type jobDocker struct {
	mu      sync.Mutex
	made    int
	names   map[string]string
	ended   map[string]chan struct{} // closed when it ends
	runs    map[string]bool
	since   time.Time // when they started
	going   int       // how often a removal is still under way
	slow    string    // the name of one that takes long to make
	did     []string
	started chan string
}

func (f *jobDocker) end(id string) {
	if f.runs[id] {
		close(f.ended[id])
		delete(f.runs, id)
	}
}

func (f *jobDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
	w.Header().Set("Content-Type", "application/json")
	_, rest, _ := strings.Cut(path, "/")
	name, what, _ := strings.Cut(rest, "/")
	f.mu.Lock()
	id := name
	if n, ok := f.names[name]; ok {
		id = n
	}
	ended := f.ended[id]
	answer := func(code int, body string) { f.mu.Unlock(); w.WriteHeader(code); _, _ = io.WriteString(w, body) }
	switch {
	case path == "images/json":
		answer(200, `[]`)
	case strings.HasPrefix(path, "images/"):
		answer(200, `{"Id":"sha256:aa","RepoDigests":["x@sha256:aa"]}`)
	case path == "containers/create" && r.URL.Query().Get("name") == f.slow:
		f.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body) // unread, the end of the request would not be heard
		f.started <- "being made"
		<-r.Context().Done()
	case path == "containers/create":
		if f.names[r.URL.Query().Get("name")] != "" {
			answer(409, `{"message":"The container name is already in use"}`)
			return
		}
		f.made++
		id = fmt.Sprintf("c%d", f.made)
		f.names[r.URL.Query().Get("name")], f.ended[id] = id, make(chan struct{})
		answer(201, fmt.Sprintf(`{"Id":%q}`, id))
	case r.Method == http.MethodDelete && f.going > 0:
		f.going--
		answer(409, `{"message":"removal of container is already in progress"}`)
	case r.Method == http.MethodDelete:
		if f.runs[id] {
			f.did = append(f.did, id+" killed")
			f.end(id)
		}
		for n, i := range f.names {
			if i == id {
				delete(f.names, n)
			}
		}
		answer(204, "")
	case what == "start":
		f.runs[id] = true
		f.did = append(f.did, id+" started")
		f.mu.Unlock()
		w.WriteHeader(204)
		f.started <- id
	case what == "stop":
		f.did = append(f.did, id+" stopped with "+r.URL.Query().Get("t")+"s")
		f.end(id)
		answer(204, "")
	case what == "json":
		if _, ok := f.names[name]; !ok && !strings.HasPrefix(name, "c") {
			answer(404, `{"message":"No such container: `+name+`"}`)
			return
		}
		answer(200, fmt.Sprintf(`{"Id":%q,"State":{"Running":%t,"StartedAt":%q}}`, id, f.runs[id], f.since.Format(time.RFC3339Nano)))
	case what == "wait" || what == "logs":
		f.mu.Unlock()
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-ended:
		case <-r.Context().Done():
			return
		}
		if what == "wait" {
			_, _ = io.WriteString(w, `{"StatusCode":0}`)
		}
	default:
		answer(200, `{}`)
	}
}

// A cron run or a pre-deploy command that is asked for while one of the same name works never runs beside
// it and never kills it: it waits for its end, or is skipped.
func TestExecNeverStartsOverOneThatRuns(t *testing.T) {
	job := protocol.ExecRequest{Name: "job", Image: "job:1", Command: []string{"long"}, Timeout: 3600}
	skipping, ending := job, job
	skipping.SkipIfRunning, ending.EndRunning = true, true
	setup := func(t *testing.T) (*jobDocker, func(req protocol.ExecRequest) (<-chan string, context.CancelFunc)) {
		f := &jobDocker{names: map[string]string{}, ended: map[string]chan struct{}{}, runs: map[string]bool{}, since: time.Now(), started: make(chan string, 9)}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
		if err != nil {
			t.Fatal(err)
		}
		r := NewRuntime(c, slog.New(slog.DiscardHandler), nil)
		run := func(req protocol.ExecRequest) (<-chan string, context.CancelFunc) {
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			out := make(chan string, 1)
			go func() {
				code, err := r.Exec(ctx, req, func(protocol.LogLine) {})
				if errors.Is(err, errStillRunning) {
					out <- "still running"
					return
				}
				out <- fmt.Sprint(code, err)
			}()
			return out, cancel
		}
		return f, run
	}
	next := func(t *testing.T, c <-chan string) string {
		t.Helper()
		select {
		case s := <-c:
			return s
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came")
			return ""
		}
	}
	quiet := func(t *testing.T, f *jobDocker) {
		t.Helper()
		select {
		case id := <-f.started:
			t.Fatalf("%s started beside the first: %q", id, f.did)
		case <-time.After(300 * time.Millisecond):
		}
	}
	finish := func(f *jobDocker, id string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.end(id)
	}
	did := func(t *testing.T, f *jobDocker, want ...string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Equal(f.did, want) {
			t.Errorf("Docker did %q, want %q", f.did, want)
		}
	}
	t.Run("waits", func(t *testing.T) {
		f, run := setup(t)
		first, _ := run(job)
		next(t, f.started)
		second, _ := run(job)
		third, _ := run(job)
		quiet(t, f)
		finish(f, "c1")
		if got := next(t, first); got != "0 <nil>" {
			t.Errorf("the first ended with %s", got)
		}
		next(t, f.started)
		quiet(t, f) // the two that waited come one after the other
		finish(f, "c2")
		next(t, f.started)
		finish(f, "c3")
		if a, b := next(t, second), next(t, third); a != "0 <nil>" || b != "0 <nil>" {
			t.Errorf("the others ended with %s and %s", a, b)
		}
		did(t, f, "c1 started", "c2 started", "c3 started")
	})
	t.Run("skips", func(t *testing.T) {
		f, run := setup(t)
		first, _ := run(skipping)
		next(t, f.started)
		second, _ := run(skipping)
		if got := next(t, second); got != "still running" {
			t.Errorf("the second ended with %s", got)
		}
		finish(f, "c1")
		if got := next(t, first); got != "0 <nil>" {
			t.Errorf("the first ended with %s", got)
		}
		did(t, f, "c1 started")
	})
	t.Run("ends one whose time is up", func(t *testing.T) {
		f, run := setup(t)
		// Its agent is gone: nobody waits for it.
		f.names["job"], f.ended["c0"], f.runs["c0"], f.since = "c0", make(chan struct{}), true, time.Now().Add(-2*time.Hour)
		_, _ = run(skipping)
		next(t, f.started)
		did(t, f, "c0 stopped with 10s", "c1 started")
	})
	t.Run("ends one it takes the place of", func(t *testing.T) {
		f, run := setup(t)
		_, _ = run(job)
		next(t, f.started)
		_, _ = run(ending)
		next(t, f.started)
		did(t, f, "c1 started", "c1 stopped with 10s", "c2 started")
	})
	t.Run("another one's slow start is not waited for", func(t *testing.T) {
		f, run := setup(t)
		f.slow = "slow"
		slow := job
		slow.Name = f.slow
		_, _ = run(slow)
		next(t, f.started)
		_, _ = run(job)
		next(t, f.started)
		did(t, f, "c1 started")
	})
	t.Run("one that is being removed", func(t *testing.T) {
		f, run := setup(t)
		f.names["job"], f.going = "c0", 2
		_, _ = run(job)
		next(t, f.started)
		did(t, f, "c1 started")
	})
	t.Run("cancelled while it waits", func(t *testing.T) {
		f, run := setup(t)
		f.names["job"], f.ended["c0"], f.runs["c0"] = "c0", make(chan struct{}), true
		second, cancel := run(job)
		quiet(t, f)
		cancel()
		if got := next(t, second); got != "-1 the command was stopped" {
			t.Errorf("it ended with %s", got)
		}
		did(t, f, "c0 stopped with 10s")
	})
}
