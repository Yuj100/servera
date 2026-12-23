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

// A function nobody called for a while has no container at all, which is how most of them are found by an
// agent that has just started. It answers too, before another service's image has been pulled.
func TestASleepingFunctionAnswersAfterTheAgentRestarted(t *testing.T) {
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
	var created atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
		w.Header().Set("Content-Type", "application/json")
		say := func(code int, body string) { w.WriteHeader(code); _, _ = io.WriteString(w, body) }
		running := `{"Id":"c","State":{"Running":true,"Status":"running"},"NetworkSettings":{"Networks":{"servera-env-1":{"IPAddress":"127.0.0.1"}}}}`
		switch {
		case path == "containers/json", path == "images/json", r.Method == http.MethodGet && path == "networks":
			say(200, `[]`)
		case path == "containers/"+self+"/json", path == "containers/srv-nap-1-0/json" && created.Load() > 0:
			say(200, running)
		case path == "containers/create" && r.URL.Query().Get("name") == "srv-nap-1-0":
			created.Add(1)
			say(201, `{"Id":"c"}`)
		case path == "images/create":
			pulling <- struct{}{}
			<-pulled
			say(500, `{"message":"the registry does not answer"}`)
		case path == "images/bun:1/json":
			say(200, `{"Id":"sha256:1"}`)
		case strings.HasSuffix(path, "/json"):
			say(404, `{"message":"no such thing"}`)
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
	fn := protocol.Function{Serverless: &protocol.Serverless{GatewayPort: gwPort, AppPort: app.Listener.Addr().(*net.TCPAddr).Port, MaxInstances: 1, Concurrency: 1, TimeoutSeconds: 2}}
	r.fn.setReady(functionVolume("bun:1", fn), true) // its files are here: it ran before
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Apply(t.Context(), protocol.DesiredState{Workloads: []protocol.Workload{
			{Name: "srv-web-2-0", DeploymentID: "d9", Image: "far.example/web:2", Network: "servera-env-1", ConfigHash: "h"},
			{Name: "srv-nap-1-0", ServiceID: "s", EnvironmentID: "e", DeploymentID: "d1", Image: "bun:1", Network: "servera-env-1", ConfigHash: "h",
				Function: &fn},
		}})
	}()
	<-pulling // the image of another service, for minutes
	defer func() { close(pulled); <-done }()

	hc := &http.Client{Timeout: 10 * time.Second}
	resp, err := hc.Get(fmt.Sprintf("http://127.0.0.1:%d/", gwPort))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || string(body) != "hello" {
		t.Fatalf("answered %d %q", resp.StatusCode, body)
	}
	if created.Load() != 1 {
		t.Errorf("created %d containers for it", created.Load())
	}
}
