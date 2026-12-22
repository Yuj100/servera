package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// A cron run that a restart of Servera lost sight of still works on its server when the next is due:
// that one is skipped, also after a deploy. An older agent knows nothing of it, and runs as it did.
func TestCronRunSkippedWhileALostOneWorks(t *testing.T) {
	f := newVisitFixture(t)
	cfg := f.old.Config
	cfg.Deploy.CronSchedule, cfg.Deploy.StartCommand = "0 * * * *", "long-job"
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.old.ID, raw)
	secret, url, _ := strings.Cut(f.url, " ")
	run := func(features []string, answer protocol.ExecResult) (protocol.ExecRequest, CronRun) {
		t.Helper()
		ws, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}}})
		if err != nil {
			t.Fatal(err)
		}
		c := wire.New(ws)
		if err := c.Send(t.Context(), protocol.TypeHello, "", protocol.Hello{ProtocolVersion: protocol.Version, AgentVersion: "v-test", Boot: "b", Features: features}); err != nil {
			t.Fatal(err)
		}
		asked := make(chan protocol.ExecRequest, 1)
		go func() {
			for {
				env, err := c.Recv(t.Context())
				if err != nil {
					return
				}
				var req protocol.Request
				if env.Type != protocol.TypeRequest || json.Unmarshal(env.Data, &req) != nil {
					continue
				}
				res := protocol.Result{OK: true, Data: json.RawMessage(`{}`)}
				if req.Kind == protocol.RequestExec {
					var e protocol.ExecRequest
					_ = json.Unmarshal(req.Payload, &e)
					res.Data, _ = json.Marshal(answer)
					asked <- e
				}
				_ = c.Send(t.Context(), protocol.TypeResult, env.ID, res)
			}
		}()
		for i := 0; !f.s.hub.Online(f.node.ID); i++ {
			if i > 500 {
				t.Fatal("the agent never came")
			}
			time.Sleep(10 * time.Millisecond)
		}
		f.s.runCron(t.Context(), f.service.ID, f.env.ID, cronBySchedule, nil)
		runs, err := f.s.store.CronRuns(t.Context(), f.service.ID, f.env.ID, 1)
		if err != nil || len(runs) != 1 || len(asked) != 1 {
			t.Fatalf("asked %d times, %d runs on record (%v)", len(asked), len(runs), err)
		}
		// Before the next one connects.
		f.s.hub.Disconnect(f.node.ID, "done")
		return <-asked, runs[0]
	}
	first, got := run([]string{protocol.FeatureExecWaits}, protocol.ExecResult{StillRunning: true})
	if !first.SkipIfRunning || got.Status != cronSkipped || got.Detail != "the previous run was still running" || got.FinishedAt == nil {
		t.Errorf("skip asked %t; the run is %s (%q)", first.SkipIfRunning, got.Status, got.Detail)
	}
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.old.ID)
	f.exec(t, `UPDATE deployments SET status='active', config=$2 WHERE id=$1`, f.new.ID, raw)
	second, got := run([]string{protocol.FeatureExecWaits}, protocol.ExecResult{})
	if second.Name != first.Name || got.Status != cronSucceeded {
		t.Errorf("after a deploy it is called %s, before it %s; the run is %s", second.Name, first.Name, got.Status)
	}
	if old, got := run(nil, protocol.ExecResult{}); old.Name != "srv-cron-"+compactID(f.new.ID) || got.Status != cronSucceeded {
		t.Errorf("an older agent is asked for %s; the run is %s", old.Name, got.Status)
	}
}
