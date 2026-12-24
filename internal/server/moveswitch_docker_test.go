//go:build linux

package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestDokploySwitchDocker runs the real command of a switch on a Docker that is a Swarm, with an
// application, a Compose stack and a Swarm stack as Dokploy runs them, and a stand-in for Dokploy that stops
// and starts them as Dokploy does. SERVERA_TEST_SWITCH_DOCKER=1 runs it; it needs root, and a Docker whose
// containers may come and go.
func TestDokploySwitchDocker(t *testing.T) {
	if os.Getenv("SERVERA_TEST_SWITCH_DOCKER") == "" {
		t.Skip("set SERVERA_TEST_SWITCH_DOCKER")
	}
	sh := func(script string) string {
		t.Helper()
		out, err := exec.Command("sh", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", script, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	f := newSwitchFixture(t)
	dir := t.TempDir()
	const stack = `services:
  db:
    image: postgres:18-alpine
    environment: {POSTGRES_USER: shop, POSTGRES_PASSWORD: x, POSTGRES_DB: shop}
  worker:
    image: postgres:18-alpine
    restart: always
    command: sleep 100000
`
	if err := os.WriteFile(dir+"/stack.yml", []byte(stack), 0o600); err != nil {
		t.Fatal(err)
	}
	compose := "docker compose -p sw-stack -f " + dir + "/stack.yml up -d"
	swarm := "docker stack deploy --detach=true -c " + dir + "/stack.yml sw-swarm"
	clean := func() {
		_ = exec.Command("sh", "-c", "docker compose -p sw-stack -f "+dir+"/stack.yml down -v; docker stack rm sw-swarm; docker service rm sw-web; docker volume rm sw-files").Run()
	}
	clean()
	t.Cleanup(clean)
	sh(compose)
	sh(swarm)
	sh(`docker service create -q --name sw-web --replicas 2 --mount type=volume,source=sw-files,target=/files postgres:18-alpine sh -c 'echo kept >/files/x; exec sleep 100000'`)

	// As in Dokploy's source: its start gives an application one replica, and does nothing for a stack.
	do := map[string]string{
		"application.stop web": "docker service scale sw-web=0", "application.start web": "docker service scale sw-web=1",
		"application.reload web": "docker service scale sw-web=2", "compose.start stack": compose, "compose.start swarm": "true",
		"compose.redeploy swarm": swarm,
	}
	there := map[string]string{
		"web": `{"applicationStatus":"done","replicas":2,"appName":"sw-web"}`, "stack": `{"composeStatus":"done","composeType":"docker-compose"}`,
	}
	var deploys atomic.Int32
	dokploy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			id := in["applicationId"] + in["composeId"]
			line := do[strings.TrimPrefix(r.URL.Path, "/api/")+" "+id]
			if out, err := exec.Command("sh", "-c", line).CombinedOutput(); line == "" || err != nil {
				t.Errorf("%s %s: %v %s", r.URL.Path, id, err, out)
			}
			if strings.HasSuffix(r.URL.Path, "compose.redeploy") {
				deploys.Add(1)
			}
		}
		id := r.URL.Query().Get("applicationId") + r.URL.Query().Get("composeId")
		if id == "swarm" {
			_, _ = fmt.Fprintf(w, `{"composeStatus":"done","composeType":"stack","deployments":[{"deploymentId":"%d","status":"done"}]}`, deploys.Load())
			return
		}
		_, _ = w.Write([]byte(cmp.Or(there[id], "{}")))
	}))
	defer dokploy.Close()
	f.exec(t, `UPDATE migrations SET source_url=$2 WHERE project_id=$1`, f.project.ID, dokploy.URL)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		m.Environments[0].Services = []MigrationService{
			{SourceID: "stack/db", ServiceID: f.service.ID, Name: "db", Kind: "database", Engine: "postgres", Container: "sw-stack/db"},
			{SourceID: "web", ServiceID: f.service.ID, Name: "web", Kind: "app", Container: "sw-web", Volumes: []string{"/files"}},
			{SourceID: "stack/worker", ServiceID: uuid.New(), Name: "worker", Kind: "app", Container: "sw-stack/worker"},
			{SourceID: "swarm/worker", ServiceID: uuid.New(), Name: "consumer", Kind: "app", Container: "sw-swarm/worker"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE volumes SET mount_path='/files' WHERE id=$1`, f.volume.ID)
	var lost atomic.Bool // Servera does not know the command any more, as after a crash
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lost.Load() {
			http.Error(w, "not known here", http.StatusGone)
			return
		}
		f.mux.ServeHTTP(w, r)
	}))
	defer ts.Close()
	f.s.cfg.PublicURL = ts.URL

	const running = `for l in com.docker.swarm.service.name=sw-web com.docker.compose.project=sw-stack com.docker.swarm.service.name=sw-swarm_worker com.docker.swarm.service.name=sw-swarm_db; do docker ps -q --filter label=$l | wc -l; done | xargs`
	runs := func(want string) {
		t.Helper()
		got := ""
		for range 90 {
			if got = sh(running); got == want {
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("running: %s, want %s\n%s", got, want, sh("docker ps -a"))
	}
	const all, databases = "2 2 1 1", "0 1 0 1"
	runs(all)
	sh(`c=$(docker ps -q --filter label=com.docker.compose.project=sw-stack --filter label=com.docker.compose.service=db); for i in $(seq 60); do docker exec $c psql -h 127.0.0.1 -U shop -d shop -c 'create table if not exists users(id int)' && exit 0; sleep 1; done; exit 1`)
	command := func() *exec.Cmd {
		c := exec.Command("bash", "-c", f.moveCommandLine(t))
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		return c
	}

	was := scriptComes
	defer func() { scriptComes = was }()
	scriptComes = 20 * time.Second // an app of the stack takes ten to stop
	f.start(t, `{"pause":true,"token":"key"}`)
	out, err := command().CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatalf("the command: %v", err)
	}
	f.cutover(t, state("switched"))
	runs(databases)
	f.mu.Lock()
	if len(f.loads) != 2 || len(f.loads[0]) == 0 || len(f.loads[1]) == 0 {
		t.Errorf("%d were put in place", len(f.loads))
	}
	f.mu.Unlock()
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusAccepted {
		t.Fatalf("Move Back: %d %s", code, body)
	}
	for range 60 {
		m, err := f.store.ProjectMigration(t.Context(), f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if co := m.env(f.env.ID).Cutover; co.State == "moved-back" {
			break
		} else if co.State == "failed" {
			t.Fatal(co.Error)
		}
		time.Sleep(time.Second)
	}
	runs(all)

	cancel := func(*exec.Cmd) {
		if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
			t.Errorf("Cancel: %d %s", code, body)
		}
	}
	// Ctrl-C, or Cancel in Servera, while an app of the stack is stopping: everything runs again. Where Servera
	// is lost, the command does that by itself.
	for name, stop := range map[string]func(c *exec.Cmd){
		"Ctrl-C": func(c *exec.Cmd) { _ = syscall.Kill(-c.Process.Pid, syscall.SIGINT) },
		"Cancel": cancel,
		"a crash": func(c *exec.Cmd) {
			lost.Store(true)
			_ = c.Wait()
			runs(all)
			lost.Store(false)
			cancel(c)
		},
	} {
		f.start(t, `{"pause":true,"token":"key"}`)
		c := command()
		said, err := os.Create(dir + "/said")
		if err != nil {
			t.Fatal(err)
		}
		c.Stdout, c.Stderr = said, said
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		stopping := false
		for range 300 {
			out, _ := os.ReadFile(dir + "/said")
			if stopping = strings.Contains(string(out), "Stopping worker"); stopping {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if !stopping {
			t.Fatalf("%s: the worker was never stopped", name)
		}
		time.Sleep(2 * time.Second) // it takes ten to stop
		stop(c)
		_ = c.Wait()
		_ = said.Close()
		for i := 0; i < 60 && f.now(t).Cutover.State == "running"; i++ {
			time.Sleep(time.Second)
		}
		co := f.cutover(t, func(co *Cutover) bool { return co.State != "running" })
		if co.State != "failed" || !strings.Contains(co.Error, "Everything was put back") {
			t.Errorf("after %s: %+v", name, co)
		}
		runs(all)
		// It has to last: one that was still stopping ran for a moment too.
		time.Sleep(12 * time.Second)
		runs(all)
		t.Logf("%s: %s", name, co.Error)
	}
}
