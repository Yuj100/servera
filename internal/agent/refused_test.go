package agent

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// A container Docker does not start leaves nothing behind, so its workload is reported as failed with
// Docker's reason, until it starts or is not wanted any more.
func TestRefusedWorkloadIsReported(t *testing.T) {
	docker := http.NewServeMux()
	tries := 0
	var during func() // while Docker starts it
	answer := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
	docker.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
		switch {
		case path == "containers/create":
			answer(201, `{"Id":"c1"}`)(w, r)
		case path == "containers/c1/start":
			tries++
			if during != nil {
				during()
			}
			answer(500, `{"message":"failed to create task for container: OCI runtime create failed: runc create failed: unable to start container process: error during container init: invalid environment variable \"A\": contains nul byte (\\x00)"}`)(w, r)
		case path == "images/json":
			answer(200, `[]`)(w, r)
		case strings.HasPrefix(path, "images/"):
			answer(200, `{"Id":"sha256:1"}`)(w, r)
		case r.Method == http.MethodGet && strings.HasSuffix(path, "/json") && !strings.HasPrefix(path, "containers/c1"):
			answer(200, `[]`)(w, r)
		case r.Method == http.MethodGet && (path == "networks" || path == "containers/json"):
			answer(200, `[]`)(w, r)
		default:
			answer(200, `{}`)(w, r)
		}
	})
	srv := httptest.NewServer(docker)
	defer srv.Close()
	c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRuntime(c, slog.New(slog.DiscardHandler), nil)
	w := protocol.Workload{Name: "srv-web-1-0", DeploymentID: "d1", Image: "nginx:1", Network: "servera-env-1", ConfigHash: "h"}
	if err := r.Apply(t.Context(), protocol.DesiredState{Workloads: []protocol.Workload{w}}); err == nil {
		t.Fatal("the reconcile says nothing")
	}
	ws, err := r.Status(t.Context())
	const why = `the container could not start: invalid environment variable "A": contains nul byte (\x00)`
	if err != nil || len(ws) != 1 || ws[0].State != protocol.StateFailed || ws[0].DeploymentID != "d1" || ws[0].Detail != why {
		t.Fatalf("reported %+v (%v), want failed: %s", ws, err, why)
	}
	if tries != 2 {
		t.Errorf("tried %d times, want 2", tries)
	}
	// The next reconcile tries again. Until it runs it stays failed: "starting" would be announced as a
	// recovery, and as another crash a moment later.
	during = func() {
		if ws, err := r.Status(t.Context()); err != nil || len(ws) != 1 || ws[0].State != protocol.StateFailed {
			t.Errorf("reported %+v (%v) while it is tried again, want failed", ws, err)
		}
	}
	_ = r.Apply(t.Context(), protocol.DesiredState{Workloads: []protocol.Workload{w}})
	if tries != 4 {
		t.Errorf("tried %d times in two rounds, want 4", tries)
	}
	if err := r.Apply(t.Context(), protocol.DesiredState{}); err != nil {
		t.Fatal(err)
	}
	if ws, _ := r.Status(t.Context()); len(ws) != 0 {
		t.Errorf("not wanted any more and still reported: %+v", ws)
	}
}

func TestDockerSaid(t *testing.T) {
	for in, want := range map[string]string{
		`Error response from daemon: OCI runtime create failed: runc create failed: unable to start container process: exec: "serve": executable file not found in $PATH: unknown`: `exec: "serve": executable file not found in $PATH`,
		"Error response from daemon: Conflict. The container name \"/x\" is already in use":                                                                                        "Conflict. The container name \"/x\" is already in use",
	} {
		if got := dockerSaid(errors.New(in)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
