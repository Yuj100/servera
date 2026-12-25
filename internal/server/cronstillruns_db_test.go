package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// oneOffAgent connects an agent on which every one-off command prints the same and ends the same, and
// tells of each.
func oneOffAgent(t *testing.T, f *visitFixture, features []string, answer protocol.ExecResult, prints ...string) <-chan protocol.ExecRequest {
	t.Helper()
	secret, url, _ := strings.Cut(f.url, " ")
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
				for _, line := range prints {
					_ = c.Send(t.Context(), protocol.TypeProgress, env.ID, []protocol.LogLine{{TS: time.Now(), Stream: "stdout", Line: line}})
				}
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
	return asked
}

// A cron run that a restart of Servera lost sight of still works on its server when the next is due:
// that one is skipped, also after a deploy. An older agent knows nothing of it, and runs as it did.
func TestCronRunSkippedWhileALostOneWorks(t *testing.T) {
	f := newVisitFixture(t)
	cfg := f.old.Config
	cfg.Deploy.CronSchedule, cfg.Deploy.StartCommand = "0 * * * *", "long-job"
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.old.ID, raw)
	run := func(features []string, answer protocol.ExecResult) (protocol.ExecRequest, CronRun) {
		t.Helper()
		asked := oneOffAgent(t, f, features, answer)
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

// A cron job that is a request (ADR 0118) runs as any other, with the command that sends it.
func TestCronRunSendsARequest(t *testing.T) {
	f := newVisitFixture(t)
	cfg := f.old.Config
	cfg.Deploy.CronSchedule = "0 * * * *"
	cfg.Source = model.SourceConfig{Type: model.SourceHTTP, Request: &model.RequestConfig{URL: "https://example.com/${{JOB}}"}}
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.old.ID, raw)
	asked := oneOffAgent(t, f, []string{protocol.FeatureExecWaits}, protocol.ExecResult{ExitCode: 22})
	last := func() CronRun {
		t.Helper()
		f.s.runCron(t.Context(), f.service.ID, f.env.ID, cronBySchedule, nil)
		runs, err := f.s.store.CronRuns(t.Context(), f.service.ID, f.env.ID, 1)
		if err != nil || len(runs) != 1 {
			t.Fatalf("%d runs on record (%v)", len(runs), err)
		}
		return runs[0]
	}
	if got := last(); got.Status != cronFailed || !strings.Contains(got.Detail, "${{JOB}}") || len(asked) != 0 {
		t.Errorf("without its variable the run is %s (%q), asked %d times", got.Status, got.Detail, len(asked))
	}
	if err := f.s.store.SetDeploymentEnv(t.Context(), f.old.ID, map[string]string{"JOB": "daily"}); err != nil {
		t.Fatal(err)
	}
	got := last()
	if got.Status != cronFailed || got.ExitCode == nil || *got.ExitCode != 22 {
		t.Errorf("a refused request is %s (%q)", got.Status, got.Detail)
	}
	if req := <-asked; len(req.Command) != 1 || !strings.Contains(req.Command[0], "'https://example.com/daily'") {
		t.Errorf("asked for %q", req.Command)
	}
}

// A cron job has no container to wait for, and its deployment says that it is live as any other does: to
// the open pages, the notifications and the Git host.
func TestCronDeploymentSaysItIsLive(t *testing.T) {
	f := newVisitFixture(t)
	ctx := t.Context()
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.new.ID)
	cfg := f.old.Config
	cfg.Deploy.CronSchedule = "0 * * * *"
	inst, err := f.s.store.GetInstance(ctx, f.service.ID, f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE service_instances SET config=$2 WHERE id=$1`, inst.ID, raw)
	oneOffAgent(t, f, nil, protocol.ExecResult{})
	changes := f.s.live.subscribe()
	defer f.s.live.unsubscribe(changes)
	dep := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &f.node.ID, Trigger: "manual", Config: cfg}
	if err := f.s.store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if dep, err = f.s.store.ClaimQueuedDeployment(ctx, true); err != nil {
		t.Fatal(err)
	}
	f.s.deployer.process(ctx, dep, &buildSlot{d: f.s.deployer})
	if dep, err = f.s.store.GetDeployment(ctx, dep.ID); err != nil || dep.Status != StatusActive {
		t.Fatalf("the deployment is %s (%q), %v", dep.Status, dep.StatusDetail, err)
	}
	for late := time.After(5 * time.Second); ; {
		select {
		case c := <-changes:
			if c.Action == EventDeploymentSucceeded {
				return
			}
		case <-late:
			t.Fatal("nobody was told that it is live")
		}
	}
}

// requests makes the fixture's live deployment a cron job that is a request.
func (f *visitFixture) requests(t *testing.T) {
	t.Helper()
	cfg := f.old.Config
	cfg.Deploy.CronSchedule = "0 * * * *"
	cfg.Source = model.SourceConfig{Type: model.SourceHTTP, Request: &model.RequestConfig{URL: "https://example.com/daily"}}
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.old.ID, raw)
}

// The log of a request's deployment has as much of an answer as its run, and then how it ended. Another
// cron job's log has all it prints.
func TestCronRequestKeepsLittleOfALongAnswer(t *testing.T) {
	f := newVisitFixture(t)
	f.requests(t)
	line := strings.Repeat("a", 1023)
	prints := append(slices.Repeat([]string{line}, 100), "HTTP 200 in 0.012 s")
	logged := func() (size int, lines []string) {
		t.Helper()
		f.exec(t, `DELETE FROM deployment_logs`)
		asked := oneOffAgent(t, f, []string{protocol.FeatureExecWaits}, protocol.ExecResult{}, prints...)
		f.s.runCron(t.Context(), f.service.ID, f.env.ID, cronBySchedule, nil)
		<-asked
		f.s.hub.Disconnect(f.node.ID, "done")
		logs, err := f.s.store.DeploymentLogs(t.Context(), f.old.ID, 0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range logs {
			size += len(l.Line)
			lines = append(lines, l.Line)
		}
		return size, lines
	}
	size, lines := logged()
	if n := len(lines); size > cronOutputMax+500 || n != 68 || lines[n-3] != "The rest of the answer is left out: the log keeps 64 KiB of each run" ||
		lines[n-2] != "HTTP 200 in 0.012 s" || lines[n-1] != "Cron run finished with exit code 0" {
		t.Errorf("%d bytes in %d lines, at the end %.200q", size, n, lines[max(0, n-3):])
	}
	runs, err := f.s.store.CronRuns(t.Context(), f.service.ID, f.env.ID, 1)
	if err != nil || len(runs) != 1 || !strings.HasSuffix(runs[0].Output, "\nHTTP 200 in 0.012 s") {
		t.Errorf("the run's own output lost its end: %d runs, %v", len(runs), err)
	}
	f.exec(t, `UPDATE deployments SET config=jsonb_set(config, '{source}', '{"type":"image","image":"shop:1"}') WHERE id=$1`, f.old.ID)
	if size, lines := logged(); len(lines) != 103 || size < 100*len(line) {
		t.Errorf("another job's log has %d bytes in %d lines", size, len(lines))
	}
}

// In a preview a request is sent only by hand: on its schedule every open pull request would send what
// the environment it was copied from sends already. Any other cron job runs there too.
func TestCronRequestWaitsForAPersonInAPreview(t *testing.T) {
	f := newVisitFixture(t)
	f.requests(t)
	ctx := t.Context()
	scheduled := func() bool {
		t.Helper()
		crons, err := f.s.store.ActiveCrons(ctx)
		if err != nil || len(crons) > 1 {
			t.Fatalf("%d crons, %v", len(crons), err)
		}
		return len(crons) == 1
	}
	mux := f.s.routes()
	ask := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/services/"+f.service.ID.String()+path+"?environment="+f.env.ID.String(), nil)
		req.Header.Set("Authorization", "Bearer "+f.token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	next := func() bool {
		t.Helper()
		var got cronRunsResponse
		if rec := ask(http.MethodGet, "/cron-runs"); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return got.NextRunAt != nil
	}
	if !scheduled() || !next() {
		t.Error("outside a preview it does not run on its schedule")
	}
	f.exec(t, `INSERT INTO previews (id, project_id, repo, number, head_ref, base_ref, state, environment_id) VALUES ($1,$2,'acme/shop',3,'x','main','active',$3)`, uuid.New(), f.project.ID, f.env.ID)
	if scheduled() || next() {
		t.Error("in a preview it runs on its schedule")
	}
	if runs, err := f.s.store.CronRuns(ctx, f.service.ID, f.env.ID, 1); err != nil || len(runs) != 0 {
		t.Errorf("a run that was not due is on record: %d, %v", len(runs), err)
	}
	asked := oneOffAgent(t, f, []string{protocol.FeatureExecWaits}, protocol.ExecResult{})
	if rec := ask(http.MethodPost, "/cron/run"); rec.Code != http.StatusAccepted {
		t.Fatalf("Run Now: %d %s", rec.Code, rec.Body)
	}
	select {
	case req := <-asked:
		if len(req.Command) != 1 || !strings.Contains(req.Command[0], "'https://example.com/daily'") {
			t.Errorf("asked for %q", req.Command)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run Now sent nothing")
	}
	for i := 0; ; i++ { // until it is over
		runs, err := f.s.store.CronRuns(ctx, f.service.ID, f.env.ID, 1)
		if err == nil && len(runs) == 1 && runs[0].Status == cronSucceeded {
			break
		}
		if i > 500 {
			t.Fatalf("the run by hand: %+v, %v", runs, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.exec(t, `UPDATE deployments SET source='{"upload":"u1"}' WHERE id=$1`, f.old.ID)
	if !scheduled() || !next() {
		t.Error("a directory deployed over the request does not run on its schedule")
	}
	f.exec(t, `UPDATE deployments SET source='{}', config=config #- '{source,type}' WHERE id=$1`, f.old.ID)
	if !scheduled() || !next() {
		t.Error("another cron job does not run in a preview")
	}
}

// A schedule that matches no date, such as 30 February, is kept as a way to switch a job off: it never
// comes due, has no next run, and its backups are not late.
func TestScheduleThatNeverComesDue(t *testing.T) {
	never, err := cron.ParseStandard("0 0 30 2 *")
	hourly, _ := cron.ParseStandard("0 * * * *")
	if err != nil {
		t.Fatal(err)
	}
	if (model.ServiceConfig{Deploy: model.DeployConfig{CronSchedule: "0 0 30 2 *"}}).Validate() != nil {
		t.Error("it is no longer accepted")
	}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if cameDue(never, now.Add(-time.Minute), now) || !cameDue(hourly, now.Add(-time.Minute), now) || cameDue(hourly, now, now.Add(time.Minute)) {
		t.Error("due: never, or not on the hour, or after it")
	}
	if _, late := backupLate(never, now.AddDate(-1, 0, 0), now); late {
		t.Error("its backups count as late")
	}
	if since, late := backupLate(hourly, now.Add(-5*time.Hour), now); !late || !since.Equal(now.Add(-4*time.Hour)) {
		t.Errorf("hourly backups that stopped five hours ago: late %v since %s", late, since)
	}
	if _, late := backupLate(hourly, now.Add(-3*time.Hour), now); late {
		t.Error("hourly backups are late after three hours")
	}

	f := newVisitFixture(t)
	f.requests(t)
	next := func() *time.Time {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/services/"+f.service.ID.String()+"/cron-runs?environment="+f.env.ID.String(), nil)
		req.Header.Set("Authorization", "Bearer "+f.token)
		rec := httptest.NewRecorder()
		f.s.routes().ServeHTTP(rec, req)
		var got cronRunsResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return got.NextRunAt
	}
	if next() == nil {
		t.Error("an hourly job has no next run")
	}
	f.exec(t, `UPDATE deployments SET config = jsonb_set(config, '{deploy,cronSchedule}', '"0 0 30 2 *"') WHERE id=$1`, f.old.ID)
	if at := next(); at != nil {
		t.Errorf("its next run is %s", at)
	}
}

// The image that sends a request is fetched, not built, and a newer one of its tag is no update to offer:
// a release names it.
func TestCronRequestImageIsServeras(t *testing.T) {
	f := newVisitFixture(t)
	f.requests(t)
	ctx := t.Context()
	f.exec(t, `UPDATE deployments SET image=$2::text || '@sha256:a', source=jsonb_build_object('image', $2::text) WHERE id=$1`, f.old.ID, requestImage)
	f.exec(t, `UPDATE deployments SET status='building', config=(SELECT config FROM deployments WHERE id=$2) WHERE id=$1`, f.new.ID, f.old.ID)
	states, err := f.s.instanceStates(ctx, &f.project.ID)
	if err != nil || len(states) != 1 || states[0].State.Is != isScheduled || states[0].State.Doing != string(StatusDeploying) {
		t.Errorf("while it is fetched: %+v, %v", states, err)
	}
	if deps, err := f.s.store.ImagedDeployments(ctx); err != nil || len(deps) != 0 {
		t.Errorf("%d images to look for updates of, %v", len(deps), err)
	}
	if entries, err := f.s.store.deploymentsOnTheirOwn(ctx, f.project.ID, f.env.ID, nil, 10); err != nil || len(entries) != 2 {
		t.Errorf("activity: %+v, %v", entries, err)
	} else {
		for _, e := range entries {
			if e.Deployment.Image != "" || e.Deployment.Source.Image != "" {
				t.Errorf("Activity names the image that sends the request: %+v", e.Deployment)
			}
		}
	}
	f.exec(t, `UPDATE deployments SET config=jsonb_set(config, '{source}', '{"type":"image","image":"shop:1"}') WHERE id=$1`, f.old.ID)
	if deps, err := f.s.store.ImagedDeployments(ctx); err != nil || len(deps) != 1 {
		t.Errorf("of an image source: %d, %v", len(deps), err)
	}
}

// Bringing tables back finds out what became of an attempt that Servera lost sight of: that one is ended for
// it, not waited for, as it may take hours.
func TestBringBackEndsTheOneBefore(t *testing.T) {
	f := newVisitFixture(t)
	asked := oneOffAgent(t, f, []string{protocol.FeatureExecWaits}, protocol.ExecResult{})
	dep := f.old
	dep.NodeID = &f.node.ID
	_, _ = f.s.backRun(t.Context(), DataLoss{ID: f.old.ID, EnvironmentID: f.env.ID}, &dbTarget{sv: f.service, dep: dep}, nil, map[string]string{"CLEAN": "1"})
	select {
	case req := <-asked:
		if !req.EndRunning {
			t.Error("it waits for the attempt before it")
		}
	default:
		t.Error("nothing was asked of the agent")
	}
}
