package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// cutAgent is the agent of a database's server, over a real connection that can be cut. What was set in
// the database outlives it, as the file it is kept in does.
type cutAgent struct {
	t           *testing.T
	f           *keptFixture
	url, secret string
	// answer says what a request comes to; false cuts the connection instead.
	answer func(a *cutAgent, req protocol.Request) (protocol.Result, bool)

	coming   sync.WaitGroup // connections under way
	mu       sync.Mutex
	readOnly bool
	refused  int // resets the database is not up yet to take
	events   []string
}

const theCopy = "/var/lib/postgresql/18/rebuild-x"

func newCutAgent(t *testing.T, f *keptFixture) *cutAgent {
	t.Helper()
	patience, retry := rebuildPatience, rebuildRetry
	rebuildPatience, rebuildRetry = 1500*time.Millisecond, 50*time.Millisecond
	a := &cutAgent{t: t, f: f}
	var hash []byte
	a.secret, hash = newToken("srvn_")
	f.exec(t, `UPDATE nodes SET token_hash=$2 WHERE id=$1`, *f.deployment.NodeID, hash)
	hub := httptest.NewServer(http.HandlerFunc(f.s.hub.handleConnect))
	a.url = "ws" + strings.TrimPrefix(hub.URL, "http")
	heard := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var ev struct{ Message string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &ev)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.events = append(a.events, ev.Message)
	}))
	f.s.outbound = http.DefaultClient
	if _, err := f.store.CreateWebhook(t.Context(), f.project.ID, Webhook{Name: "test", Events: []string{EventRebuildFailed, EventRebuildSwitched, EventDrillFailed}}, heard.URL, "secret"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a.coming.Wait()
		f.s.hub.Disconnect(*f.deployment.NodeID, "the test is over")
		hub.Close()
		heard.Close()
		rebuildPatience, rebuildRetry = patience, retry
	})
	return a
}

func (a *cutAgent) connect() {
	a.t.Helper()
	ctx := context.Background()
	ws, _, err := websocket.Dial(ctx, a.url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + a.secret}}})
	if err != nil {
		a.t.Error(err)
		return
	}
	c := wire.New(ws)
	_ = c.Send(ctx, protocol.TypeHello, "", protocol.Hello{ProtocolVersion: protocol.Version, AgentVersion: "v-test", Boot: "boot", Features: []string{protocol.FeatureJobs}})
	go func() {
		for {
			env, err := c.Recv(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if env.Type != protocol.TypeRequest || json.Unmarshal(env.Data, &req) != nil {
				continue
			}
			res, stays := protocol.Result{OK: true}, true
			if a.answer != nil {
				res, stays = a.answer(a, req)
			}
			if !stays {
				_ = c.Close("cut")
				return
			}
			if res.OK && req.Kind == protocol.RequestExecCapture {
				res.Data, _ = json.Marshal(a.exec(req))
			}
			_ = c.Send(ctx, protocol.TypeResult, env.ID, res)
		}
	}()
	a.until("the agent is connected", func() bool { return a.f.s.hub.Online(*a.f.deployment.NodeID) })
}

func (a *cutAgent) exec(req protocol.Request) (res protocol.ExecCaptureResult) {
	var p protocol.ExecCaptureRequest
	_ = json.Unmarshal(req.Payload, &p)
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case strings.Contains(p.Stdin, "ALTER SYSTEM SET default_transaction_read_only = on"):
		a.readOnly = true
	case strings.Contains(p.Stdin, "ALTER SYSTEM RESET default_transaction_read_only") && a.refused > 0:
		a.refused--
		return protocol.ExecCaptureResult{ExitCode: 2, Stderr: "FATAL:  the database system is starting up"}
	case strings.Contains(p.Stdin, "ALTER SYSTEM RESET default_transaction_read_only"):
		a.readOnly = false
	}
	return res
}

func (a *cutAgent) isReadOnly() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.readOnly
}

func (a *cutAgent) said() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return strings.Join(a.events, "\n")
}

func (a *cutAgent) until(what string, is func() bool) {
	a.t.Helper()
	for end := time.Now().Add(15 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			a.t.Fatalf("it never came that %s; the rebuild is %+v, events: %q", what, a.rebuild(), a.said())
		}
	}
}

func (a *cutAgent) rebuild() Rebuild {
	rb, _ := a.f.store.LatestRebuild(context.Background(), a.f.service.ID, a.f.env.ID)
	return rb
}

func (a *cutAgent) newRebuild(status, step string) Rebuild {
	a.t.Helper()
	rb, err := a.f.store.CreateRebuild(a.t.Context(), ids.New(), a.f.service.ID, a.f.env.ID, rebuildDoc{
		FromImage: "servera/postgres:17", ToImage: "servera/postgres:18", FromPGData: "/var/lib/postgresql/data", ToPGData: theCopy, Archive: walArchiveDir + "-x"}, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	rb.Status, rb.Step = status, step
	if err := a.f.store.UpdateRebuild(a.t.Context(), rb); err != nil {
		a.t.Fatal(err)
	}
	return rb
}

// deployed ends the deployment on its way as the deployer would, on a data directory.
func (a *cutAgent) deployed(pgdata string, status DeploymentStatus) {
	a.t.Helper()
	var dep Deployment
	a.until("a deployment is on its way", func() bool {
		found, err := a.f.store.InFlightDeployments(a.t.Context(), a.f.env.ID)
		dep = found[a.f.service.ID]
		return err == nil && dep.Trigger != ""
	})
	a.f.exec(a.t, `UPDATE deployments SET status='removed' WHERE service_id=$1 AND id<>$2 AND status='active'`, a.f.service.ID, dep.ID)
	if err := a.f.store.SetDeploymentEnv(a.t.Context(), dep.ID, map[string]string{"PGDATA": pgdata}); err != nil {
		a.t.Fatal(err)
	}
	a.f.exec(a.t, `UPDATE deployments SET node_id=$2, status=$3 WHERE id=$1`, dep.ID, *a.f.deployment.NodeID, status)
}

// The database is read-only while it is copied, by a setting that outlasts restarts. However the copy
// ends, it takes writes again once it can be reached, and nothing is said before that it does.
func TestRebuildCutLeavesDatabaseWritable(t *testing.T) {
	back := func(a *cutAgent) {
		a.coming.Go(func() { time.Sleep(300 * time.Millisecond); a.connect() })
	}
	for _, tc := range []struct {
		name, why string
		copied    func(a *cutAgent) (protocol.Result, bool)
	}{
		{"the copy fails", "no space left", func(a *cutAgent) (protocol.Result, bool) {
			return protocol.Result{Error: "exit 1: no space left"}, true
		}},
		{"the database is still starting", "no space left", func(a *cutAgent) (protocol.Result, bool) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.refused = 3
			return protocol.Result{Error: "exit 1: no space left"}, true
		}},
		{"the connection drops", protocol.AgentGone, func(a *cutAgent) (protocol.Result, bool) {
			back(a)
			return protocol.Result{}, false
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeptFixture(t)
			a := newCutAgent(t, f)
			a.answer = func(a *cutAgent, req protocol.Request) (protocol.Result, bool) {
				if req.Kind == protocol.RequestPGRebuild {
					return tc.copied(a)
				}
				return protocol.Result{OK: true}, true
			}
			a.connect()
			f.s.runRebuild(a.newRebuild("running", "checking"), dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, nil)
			if rb := a.rebuild(); a.isReadOnly() || rb.Status != "failed" || !strings.HasSuffix(rb.Detail, tc.why) || rb.Doc.ReadOnly != "" {
				t.Errorf("read-only: %v, the rebuild: %+v", a.isReadOnly(), rb)
			}
			a.until("it is told", func() bool { return strings.Contains(a.said(), "the database runs as before: ") })
		})
	}

	t.Run("its server stays away", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
			return protocol.Result{OK: true}, req.Kind != protocol.RequestPGRebuild
		}
		a.connect()
		done := make(chan struct{})
		go func() {
			defer close(done)
			f.s.runRebuild(a.newRebuild("running", "checking"), dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, nil)
		}()
		a.until("the rebuild failed", func() bool { return a.rebuild().Status == "failed" })
		a.until("it is told", func() bool { return a.said() != "" })
		if rb := a.rebuild(); !strings.HasSuffix(rb.Detail, "; the database takes no writes until it can be reached") || strings.Contains(a.said(), "runs as before") {
			t.Errorf("read-only: %v, but the rebuild says %q, and the event %q", a.isReadOnly(), rb.Detail, a.said())
		}
		if _, err := f.s.startRebuild(t.Context(), &dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, dbRebuildRequest{}, nil); err == nil {
			t.Error("another rebuild started meanwhile")
		}
		a.connect()
		<-done
		if rb := a.rebuild(); a.isReadOnly() || rb.Detail != protocol.AgentGone || rb.Doc.ReadOnly != "" {
			t.Errorf("its server is back, read-only: %v, the rebuild: %+v", a.isReadOnly(), rb)
		}
	})
}

// A restart of Servera breaks a rebuild off, and the database's server may be away just then.
func TestRestartLeavesRebuiltDatabaseWritable(t *testing.T) {
	later := func() time.Time { return time.Now().Add(time.Hour) }

	t.Run("while it was copied", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		a.newRebuild("running", "copying")
		f.s.recoverRebuilds(t.Context(), later())
		a.until("the rebuild failed", func() bool { return a.rebuild().Status == "failed" })
		if rb := a.rebuild(); !strings.Contains(rb.Detail, "takes no writes") {
			t.Errorf("nobody could reach the database, and the rebuild says %q", rb.Detail)
		}
		a.connect()
		a.until("the database takes writes", func() bool { return !a.isReadOnly() && a.rebuild().Doc.ReadOnly == "" })
		if rb := a.rebuild(); rb.Detail != "Servera restarted during the rebuild" {
			t.Errorf("the rebuild says %q", rb.Detail)
		}
	})

	t.Run("after it had failed", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		rb := a.newRebuild("failed", "copying")
		rb.Detail, rb.Doc.ReadOnly = "no space left; the database takes no writes until it can be reached", "no space left"
		if err := f.store.UpdateRebuild(t.Context(), rb); err != nil {
			t.Fatal(err)
		}
		a.connect()
		f.s.recoverRebuilds(t.Context(), later())
		a.until("the database takes writes", func() bool { return !a.isReadOnly() && a.rebuild().Detail == "no space left" })
	})

	// The deployment onto the copy goes on after a restart: writes the old data took meanwhile would be lost.
	t.Run("while it switched", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		a.newRebuild("running", "switching")
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "rebuild"}
		if err := f.store.CreateDeployment(t.Context(), &d); err != nil {
			t.Fatal(err)
		}
		a.connect()
		f.s.recoverRebuilds(t.Context(), later())
		time.Sleep(500 * time.Millisecond)
		if rb := a.rebuild(); !a.isReadOnly() || rb.Status != "running" {
			t.Errorf("the copy is on its way; the old data is read-only: %v, the rebuild: %+v", a.isReadOnly(), rb)
		}
		a.deployed(theCopy, StatusActive)
		a.until("it runs on the copy", func() bool { return a.rebuild().Status == "switched" })
	})

	t.Run("while it switched, and the copy does not start", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		a.newRebuild("running", "switching")
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "rebuild"}
		if err := f.store.CreateDeployment(t.Context(), &d); err != nil {
			t.Fatal(err)
		}
		a.connect()
		a.deployed(theCopy, StatusFailed)
		f.s.recoverRebuilds(t.Context(), later())
		a.deployed("/var/lib/postgresql/data", StatusActive)
		a.until("it takes writes on the old data", func() bool { return !a.isReadOnly() && a.rebuild().Status == "failed" })
	})

	t.Run("while the old data was put back", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		a.newRebuild("switched", "rolling-back")
		a.connect()
		f.s.recoverRebuilds(t.Context(), later())
		a.deployed("/var/lib/postgresql/data", StatusActive)
		a.until("it takes writes on the old data", func() bool { return !a.isReadOnly() && a.rebuild().Status == "rolled-back" })
	})
}
