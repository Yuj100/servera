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

	psql     func(stdin string) *protocol.ExecCaptureResult // answers before the database below does
	coming   sync.WaitGroup                                 // connections under way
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
	if a.psql != nil {
		if own := a.psql(p.Stdin); own != nil {
			return *own
		}
	}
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

// call sends a request of the fixture's owner to the API.
func (a *cutAgent) call(method, path string) *httptest.ResponseRecorder {
	a.t.Helper()
	token, hash := newToken(tokenPrefix)
	if _, err := a.f.store.CreateAPIToken(a.t.Context(), a.f.owner.ID, "test", hash, token[:8]); err != nil {
		a.t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(a.t.Context(), method, "/api/v1/services/"+a.f.service.ID.String()+path+"?environment="+a.f.env.ID.String(), strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	a.f.mux.ServeHTTP(rec, req)
	return rec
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

	// An agent up to v0.1.0-rc.41 says what being stopped did to its work, and the next one is cut off too.
	t.Run("twice, and an older agent", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		var cuts int
		a.answer = func(a *cutAgent, req protocol.Request) (protocol.Result, bool) {
			var p protocol.ExecCaptureRequest
			_ = json.Unmarshal(req.Payload, &p)
			switch {
			case req.Kind == protocol.RequestPGRebuild:
				return protocol.Result{Error: "the copy failed: context canceled"}, true
			case strings.Contains(p.Stdin, "RESET") && cuts == 0:
				cuts++
				return protocol.Result{Error: "context canceled"}, true
			case strings.Contains(p.Stdin, "RESET") && cuts == 1:
				cuts++
				back(a)
				return protocol.Result{}, false
			}
			return protocol.Result{OK: true}, true
		}
		a.connect()
		f.s.runRebuild(a.newRebuild("running", "checking"), dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, nil)
		if rb := a.rebuild(); a.isReadOnly() || cuts != 2 || rb.Status != "failed" || rb.Doc.ReadOnly != "" {
			t.Errorf("read-only: %v, after %d cuts, the rebuild: %+v", a.isReadOnly(), cuts, rb)
		}
	})

	// The answer to moving the archive aside is lost: the switch goes on, it does not go back.
	t.Run("an older agent stops while it switches", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		moves := 0
		a.answer = func(a *cutAgent, req protocol.Request) (protocol.Result, bool) {
			if strings.Contains(string(req.Payload), walArchiveDir) && moves == 0 {
				moves++
				return protocol.Result{Error: "context canceled"}, true
			}
			return protocol.Result{OK: true}, true
		}
		a.connect()
		done := make(chan struct{})
		go func() {
			defer close(done)
			f.s.runRebuild(a.newRebuild("running", "checking"), dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, nil)
		}()
		a.deployed(theCopy, StatusActive)
		a.until("it runs on the copy", func() bool { return a.rebuild().Status == "switched" })
		<-done
		if rb := a.rebuild(); moves != 1 || rb.Status != "switched" {
			t.Errorf("after %d moves, the rebuild: %+v", moves, rb)
		}
	})

	// Nobody is told that a deleted database takes no writes.
	t.Run("the database is deleted meanwhile", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
			if req.Kind == protocol.RequestPGRebuild {
				f.exec(t, `DELETE FROM rebuilds`)
				return protocol.Result{}, false
			}
			return protocol.Result{OK: true}, true
		}
		a.connect()
		f.s.runRebuild(a.newRebuild("running", "checking"), dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}, nil)
		time.Sleep(200 * time.Millisecond)
		if a.said() != "" {
			t.Errorf("told: %q", a.said())
		}
	})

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

	// Going back gave up on its deployment, Servera restarted twice, and that deployment came up after all.
	t.Run("after going back had failed", func(t *testing.T) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		a.readOnly = true
		if err := f.store.SetDeploymentEnv(t.Context(), f.deployment.ID, map[string]string{"PGDATA": theCopy}); err != nil {
			t.Fatal(err)
		}
		rb := a.newRebuild("switched", "")
		rb.Doc.ReadOnly = "Going back failed: x"
		if err := f.store.UpdateRebuild(t.Context(), rb); err != nil {
			t.Fatal(err)
		}
		first, stop := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			f.s.recoverRebuild(first, rb)
		}()
		a.connect()
		time.Sleep(200 * time.Millisecond)
		stop()
		<-stopped
		if rb := a.rebuild(); !a.isReadOnly() || rb.Status != "switched" {
			t.Errorf("it runs on the copy, and the old data is read-only: %v, the rebuild: %+v", a.isReadOnly(), rb)
		}
		f.s.recoverRebuilds(t.Context(), later())
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "rollback"}
		if err := f.store.CreateDeployment(t.Context(), &d); err != nil {
			t.Fatal(err)
		}
		a.deployed("/var/lib/postgresql/data", StatusActive)
		a.until("it takes writes on the old data", func() bool { return !a.isReadOnly() && a.rebuild().Status == "rolled-back" })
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

// Finish removes the old data, which a Put Back that failed on its way has left the settings pointing at: the
// next deployment would start on nothing. One that never left the copy can be finished, and is over then.
func TestFinishAfterPutBackFailed(t *testing.T) {
	begin := func(t *testing.T, settings string) (*cutAgent, *[]string) {
		f := newKeptFixture(t)
		a := newCutAgent(t, f)
		removed := &[]string{}
		a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
			var p protocol.ExecCaptureRequest
			_ = json.Unmarshal(req.Payload, &p)
			if len(p.Cmd) == 3 && p.Cmd[0] == "rm" {
				*removed = append(*removed, p.Cmd[2])
			}
			return protocol.Result{OK: true}, true
		}
		if err := f.store.SetDeploymentEnv(t.Context(), f.deployment.ID, map[string]string{"PGDATA": theCopy}); err != nil {
			t.Fatal(err)
		}
		if err := f.store.UpsertVariables(t.Context(), f.project.ID, f.env.ID, &f.service.ID, map[string]string{"PGDATA": settings}, nil); err != nil {
			t.Fatal(err)
		}
		rb := a.newRebuild("switched", "")
		rb.Detail, rb.Doc.ReadOnly = "Going back failed: x", "Going back failed: x"
		if err := f.store.UpdateRebuild(t.Context(), rb); err != nil {
			t.Fatal(err)
		}
		a.connect()
		return a, removed
	}

	t.Run("its settings name the old data", func(t *testing.T) {
		a, removed := begin(t, "/var/lib/postgresql/data")
		if rec := a.call(http.MethodPost, "/database/rebuild/finish"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "put it back first") {
			t.Errorf("finished: %d %s", rec.Code, rec.Body)
		}
		if len(*removed) != 0 || a.rebuild().Status != "switched" {
			t.Errorf("removed %q, the rebuild: %+v", *removed, a.rebuild())
		}
	})

	t.Run("it never left the copy", func(t *testing.T) {
		a, removed := begin(t, theCopy)
		if rec := a.call(http.MethodPost, "/database/rebuild/finish"); rec.Code != http.StatusOK || len(*removed) != 2 {
			t.Errorf("finished: %d %s, removed %q", rec.Code, rec.Body, *removed)
		}
		if rb := a.rebuild(); rb.Status != "finished" || rb.Doc.ReadOnly != "" {
			t.Errorf("another rebuild would be refused for ever: %+v", rb)
		}
		if left, err := a.f.store.UnsettledRebuilds(t.Context()); err != nil || len(left) != 0 {
			t.Errorf("still being undone: %+v, %v", left, err)
		}
	})
}

// A restore waits for its new database for ten minutes, however it is: it holds back updates and the next
// restore. A rebuild waits for as long as the server of its database is away.
func TestWaitDeploymentWithoutItsServer(t *testing.T) {
	f := newKeptFixture(t)
	d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "restore"}
	if err := f.store.CreateDeployment(t.Context(), &d); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='building', status_detail=$2 WHERE id=$1`, d.ID, waitingForServer)
	ctx, stop := context.WithTimeout(t.Context(), 7*time.Second)
	defer stop()
	if err := f.s.waitDeployment(ctx, d.ID, time.Second, false); err == nil || ctx.Err() != nil {
		t.Errorf("a restore: %v", err)
	}
	if err := f.s.waitDeployment(ctx, d.ID, time.Second, true); ctx.Err() == nil {
		t.Errorf("a rebuild: %v", err)
	}
}

// What a server that is gone for good keeps waiting asks less often than what a lost connection does.
func TestRebuildPauseGrows(t *testing.T) {
	patience, retry := rebuildPatience, rebuildRetry
	rebuildPatience, rebuildRetry = time.Minute, 50*time.Millisecond
	t.Cleanup(func() { rebuildPatience, rebuildRetry = patience, retry })
	took := func(ago time.Duration) time.Duration {
		began := time.Now()
		if err := rebuildPause(t.Context(), began.Add(-ago)); err != nil {
			t.Fatal(err)
		}
		return time.Since(began)
	}
	if first, later := took(0), took(time.Hour); first >= 250*time.Millisecond || later < 250*time.Millisecond {
		t.Errorf("it waited %s at first and %s after an hour", first, later)
	}
}
