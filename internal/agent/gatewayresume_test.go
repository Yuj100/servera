package agent

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// An agent that has just started answers for the functions that ran before it at once, whatever else it
// has to do, and an instance that was paused meanwhile is woken by the request: it takes connections,
// and would never answer them.
func TestFunctionsAnswerAfterTheAgentRestarted(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "hello") }))
	defer app.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gwPort := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	self, _ := os.Hostname()
	pulling, pulled := make(chan struct{}, 9), make(chan struct{})
	var asleep atomic.Bool
	asleep.Store(true)
	var woken atomic.Int32
	inspect := func(paused bool) string {
		return fmt.Sprintf(`{"Id":"c","State":{"Running":true,"Paused":%t,"Status":"running"},"NetworkSettings":{"Networks":{"servera-env-1":{"IPAddress":"127.0.0.1"}}}}`, paused)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
		w.Header().Set("Content-Type", "application/json")
		say := func(code int, body string) { w.WriteHeader(code); _, _ = io.WriteString(w, body) }
		switch {
		case path == "containers/json":
			say(200, `[{"Id":"c0","Names":["/srv-hello-1-0"],"State":"paused","Labels":{"dev.servera.config-hash":"h"}},{"Id":"c1","Names":["/srv-hello-1-1"],"State":"running"}]`)
		case path == "containers/"+self+"/json", path == "containers/srv-hello-1-1/json", path == "containers/c0/json", path == "containers/c1/json":
			say(200, inspect(false))
		case path == "containers/srv-hello-1-0/json":
			say(200, inspect(asleep.Load()))
		case path == "containers/srv-hello-1-0/unpause":
			woken.Add(1)
			asleep.Store(false)
			say(204, "")
		case path == "images/json":
			say(200, `[]`)
		case path == "images/create":
			pulling <- struct{}{}
			<-pulled
			say(500, `{"message":"the registry does not answer"}`)
		case strings.HasPrefix(path, "images/"):
			say(404, `{"message":"no such image"}`)
		case strings.HasSuffix(path, "/json"):
			say(404, `{"message":"no such container"}`)
		case r.Method == http.MethodGet && path == "networks":
			say(200, `[]`)
		default:
			say(200, `{}`)
		}
	}))
	defer srv.Close()
	c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRuntime(c, slog.New(slog.DiscardHandler), nil)
	fn := func(deployment, name string) protocol.Workload {
		return protocol.Workload{Name: name, ServiceID: "s", EnvironmentID: "e", DeploymentID: deployment, Image: "bun:1", Network: "servera-env-1", ConfigHash: "h",
			Function: &protocol.Function{Serverless: &protocol.Serverless{GatewayPort: gwPort, AppPort: app.Listener.Addr().(*net.TCPAddr).Port, MaxInstances: 2, Concurrency: 1, TimeoutSeconds: 2}}}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Apply(t.Context(), protocol.DesiredState{Workloads: []protocol.Workload{
			{Name: "srv-web-2-0", DeploymentID: "d9", Image: "far.example/web:2", Network: "servera-env-1", ConfigHash: "h"},
			fn("d1", "srv-hello-1-0"),
			fn("d2", "srv-hello-2-0"), // a deployment under way: it has no container yet
		}})
	}()
	<-pulling // the image of another service, for minutes
	defer func() { close(pulled); <-done }()

	state := func(name, want string) {
		t.Helper()
		for range 100 {
			if r.gw.state(name) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s is %q, want %s", name, r.gw.state(name), want)
	}
	state("srv-hello-1-0", instancePaused)
	state("srv-hello-1-1", instanceRunning) // the one the gateway before had added
	ask := func() {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", gwPort))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || string(body) != "hello" {
			t.Fatalf("answered %d %q", resp.StatusCode, body)
		}
	}
	ask()
	if woken.Load() != 0 {
		t.Error("an instance was woken though another one was free")
	}
	r.gw.fns["s/e"].insts[1].inflight++ // busy: the paused one has to take the next
	ask()
	if woken.Load() != 1 {
		t.Errorf("the paused instance was woken %d times", woken.Load())
	}
}
