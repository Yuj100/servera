package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// switchFixture is a project from a Dokploy with a database, an application and an app in a stack.
type switchFixture struct {
	*moveFixture
	token string // of an administrator of the installation

	dmu   sync.Mutex
	asked []string      // what Dokploy was told to do
	deny  string        // a procedure that fails there, or "all"
	code  int           // with what, 500 without one
	times int           // how often it fails; 0 is always
	says  string        // what Dokploy itself says of it; empty as from a proxy
	slow  time.Duration // what it takes to do something
	busy  int           // what it does at this moment, and the most of it so far
	most  int
	there map[string]string // what Dokploy says of an app or the project, by its ID
}

func init() { stopsWithin, scriptComes = 100*time.Millisecond, time.Second }

func newSwitchFixture(t *testing.T) *switchFixture {
	f := &switchFixture{moveFixture: newMoveFixture(t)}
	dokploy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		do := strings.TrimPrefix(r.URL.Path, "/api/")
		if r.Method == http.MethodPost {
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.dmu.Lock()
			f.busy++
			f.most = max(f.most, f.busy)
			f.dmu.Unlock()
			time.Sleep(f.slow)
			f.dmu.Lock()
			defer f.dmu.Unlock()
			f.busy--
			for _, id := range in {
				f.asked = append(f.asked, do+" "+id)
			}
			if do == f.deny || f.deny == "all" {
				if f.times--; f.times == 0 {
					f.deny = ""
				}
				w.WriteHeader(cmp.Or(f.code, http.StatusInternalServerError))
				_, _ = w.Write([]byte(f.says))
				return
			}
			if id := in["composeId"]; do == "compose.redeploy" {
				f.there[id] = strings.Replace(f.there[id], `"deployments":[`, `"deployments":[{"deploymentId":"new","status":"done"},`, 1)
			}
			_, _ = w.Write([]byte("{}"))
			return
		}
		f.dmu.Lock()
		defer f.dmu.Unlock()
		q := r.URL.Query()
		said := f.there[q.Get("applicationId")+q.Get("composeId")+q.Get("projectId")+q.Get("appName")]
		if said == "closed" { // to this key
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"You don't have access to this service","code":"UNAUTHORIZED"}`))
			return
		}
		if said == "gone" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found","code":"NOT_FOUND"}`))
			return
		}
		_, _ = w.Write([]byte(cmp.Or(said, "{}")))
	}))
	t.Cleanup(dokploy.Close)
	f.there = map[string]string{}
	f.exec(t, `UPDATE migrations SET source_url=$2, token_enc=NULL WHERE project_id=$1`, f.project.ID, dokploy.URL)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		e := &m.Environments[0]
		e.Services = append(e.Services,
			MigrationService{SourceID: "app-1", ServiceID: uuid.New(), Name: "web", Kind: "app", Container: "shop-web"},
			MigrationService{SourceID: "stack-1/worker", ServiceID: uuid.New(), Name: "worker", Kind: "app", Container: "shop-stack/worker"},
			MigrationService{SourceID: "stack-1/mail", ServiceID: uuid.New(), Name: "mail", Kind: "app", Container: "shop-stack/mail"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(tokenPrefix)
	if _, err := f.store.CreateAPIToken(t.Context(), f.owner.ID, "switch", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET admin=true WHERE id=$1`, f.owner.ID)
	f.token = token
	return f
}

func (f *switchFixture) call(method, path, body string) (int, string) {
	req := httptest.NewRequest(method, "https://panel.example.com/api/v1/projects/"+f.project.ID.String()+"/migration"+path+"?environment="+f.env.ID.String(), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (f *switchFixture) did() []string {
	f.dmu.Lock()
	defer f.dmu.Unlock()
	return slices.Clone(f.asked)
}

// cutover waits until the switch is as ok wants it.
func (f *switchFixture) cutover(t *testing.T, ok func(co *Cutover) bool) *Cutover {
	t.Helper()
	var co *Cutover
	for range 200 {
		m, err := f.store.ProjectMigration(t.Context(), f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if co = m.env(f.env.ID).Cutover; co != nil && ok(co) {
			return co
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the switch stands at %+v", co)
	return nil
}

func state(want string) func(co *Cutover) bool {
	return func(co *Cutover) bool { return co.State == want }
}

func (f *switchFixture) start(t *testing.T, body string) {
	t.Helper()
	if code, out := f.call(http.MethodPost, "/cutover", body); code != http.StatusAccepted {
		t.Fatalf("switch: %d %s", code, out)
	}
}

// script fetches what a command runs, and the token it asks with whether it may read.
func (f *switchFixture) script(t *testing.T, command string) (token, script string) {
	t.Helper()
	_, script = f.send(command, http.MethodGet, "/script", "")
	_, rest, ok := strings.Cut(script, "\nswitching ")
	if !ok {
		t.Fatalf("not the script of a switch: %s", script)
	}
	return strings.Fields(rest)[0], script
}

// run fetches the script, and waits as it does until it may read.
func (f *switchFixture) run(t *testing.T) (token, script string) {
	t.Helper()
	token, script = f.script(t, f.command(t))
	code := 0
	for range 200 {
		if code, _ = f.send(token, http.MethodGet, "/switch", ""); code != http.StatusAccepted {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code != http.StatusNoContent {
		t.Fatalf("the script may not read: %d", code)
	}
	return token, script
}

// ended asks as the script does what became of the apps, until Servera knows.
func (f *switchFixture) ended(t *testing.T, token string) int {
	t.Helper()
	for range 200 {
		if code, _ := f.send(token, http.MethodDelete, "/switch", ""); code != http.StatusAccepted {
			return code
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("Servera does not say what became of the apps")
	return 0
}

// add gives the environment more of what Dokploy runs.
func (f *switchFixture) add(t *testing.T, more ...MigrationService) {
	t.Helper()
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		m.Environments[0].Services = append(more, m.Environments[0].Services...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A project imported before its data could be copied must not be switched to databases that are empty.
func TestDokploySwitchKnowsTheData(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		for i := range m.Environments[0].Services {
			m.Environments[0].Services[i].Container = ""
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"key"}`); code != http.StatusConflict || !strings.Contains(body, "Import it again") || len(f.did()) > 0 {
		t.Errorf("switch: %d %s, did %v", code, body, f.did())
	}
	// Apps alone left nothing there: Dokploy's API stops them, without a command.
	web, err := f.store.CreateService(t.Context(), NewService{ProjectID: f.project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		e := &m.Environments[0]
		for i := range e.Services {
			if e.Services[i].SourceID == "app-1" {
				e.Services[i].ServiceID = web.ID
			}
		}
		e.Services = slices.DeleteFunc(e.Services, func(ms MigrationService) bool { return ms.Kind == "database" })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	f.cutover(t, state("switched"))
	if did := f.did(); !slices.Equal(did, []string{"application.stop app-1", "compose.stop stack-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}
}

// One command stops the apps and brings the data; Move Back starts them again.
func TestDokploySwitch(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	leftover := f.command(t)
	if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"wrong"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "does not accept") {
		t.Errorf("with a wrong key: %d %s", code, body)
	}
	if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "API key") {
		t.Errorf("without a key: %d %s", code, body)
	}
	if code, body := f.call(http.MethodPost, "/cutover", `{"skipCopy":true}`); code != http.StatusUnprocessableEntity {
		t.Errorf("without data that never came: %d %s", code, body)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	if _, script := f.send(leftover, http.MethodGet, "/script", ""); !strings.Contains(script, moveRefused) {
		t.Errorf("a command from before the switch still works: %s", script)
	}
	if c := f.now(t).Command; c != nil {
		t.Errorf("it is still waited for: %+v", c)
	}
	// One whose sudo asked for a password that was mistyped, and then one that was lost.
	again := f.command(t)
	first, _ := f.script(t, again)
	f.script(t, again)
	time.Sleep(2 * moveSwitchLook)
	if did := f.did(); len(did) > 0 {
		t.Errorf("%v before the command ran", did)
	}
	if code, _ := f.send(first, http.MethodGet, "/switch", ""); code != http.StatusGone {
		t.Errorf("two scripts go by one switch: %d", code)
	}
	run, script := f.run(t)
	if did := f.did(); !slices.Equal(did, []string{"application.stop app-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}
	halts := strings.Index(script, "halt web shop-web '' worker shop-stack worker mail shop-stack mail\n")
	if halts < 0 || halts > strings.Index(script, "\ndatabase svm_") || halts < strings.Index(script, "\nswitching svm_") {
		t.Errorf("the script does not stop the apps first:\n%s", script[len(script)-900:])
	}
	db, vol := itemTokens(t, script)
	for token, what := range map[string]string{db: "a dump", vol: "files"} {
		f.send(token, http.MethodPut, "/data/00000", what)
		f.send(token, http.MethodPost, "/done", "pieces\t1\n")
	}
	co := f.cutover(t, state("switched"))
	if c := f.now(t).Command; c != nil {
		t.Errorf("the command is waited for after the switch: %+v", c)
	}
	if !slices.Equal(co.Stopped, []string{"application:app-1", "compose:stack-1"}) {
		t.Errorf("stopped: %v", co.Stopped)
	}
	// Its script stayed for the apps, and may go now without starting them.
	if code, _ := f.send(run, http.MethodGet, "/switch", ""); code != http.StatusGone {
		t.Errorf("the script stays after the switch: %d", code)
	}
	if code := f.ended(t, run); code != http.StatusNoContent {
		t.Errorf("the script is told %d after the switch", code)
	}
	if code, body := f.call(http.MethodPost, "/command", "{}"); code != http.StatusConflict {
		t.Errorf("a copy over what was written since: %d %s", code, body)
	}
	if code, _ := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusUnprocessableEntity {
		t.Errorf("Move Back without the key: %d", code)
	}
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusAccepted {
		t.Fatalf("Move Back: %d %s", code, body)
	}
	if co = f.cutover(t, state("moved-back")); len(co.Stopped) > 0 {
		t.Errorf("still stopped: %v", co.Stopped)
	}
	if did := f.did()[1:]; !slices.Equal(slices.Sorted(slices.Values(did)), []string{"application.start app-1", "compose.start stack-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}

	// The data is here: without another copy there is no command, and Dokploy stops the whole stack.
	f.start(t, `{"pause":true,"skipCopy":true,"token":"key"}`)
	if co = f.cutover(t, state("switched")); hasStep(co, "command") || hasStep(co, "copy") {
		t.Errorf("steps: %+v", co.Steps)
	}
	if did := f.did()[3:]; !slices.Equal(did, []string{"application.stop app-1", "compose.stop stack-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}
}

// Whatever ends a switch early, the apps run on Dokploy again.
func TestDokploySwitchFails(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	started := []string{"application.start app-1", "application.stop app-1", "compose.start stack-1"}
	did := func() []string { return slices.Sorted(slices.Values(f.did())) }
	reset := func() { f.dmu.Lock(); f.asked, f.deny = nil, ""; f.dmu.Unlock() }

	f.start(t, `{"pause":true,"token":"key"}`)
	f.cutover(t, func(co *Cutover) bool { return co.Steps[0].State == "running" })
	if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
		t.Fatalf("cancel: %d %s", code, body)
	}
	if co := f.cutover(t, state("failed")); co.Error != "Nothing was switched. It was cancelled." || !co.Cancelled || len(f.did()) > 0 {
		t.Errorf("cancelled before the command: %q %v", co.Error, f.did())
	}

	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.run(t)
	// A zero byte, which Postgres refuses, does not keep the switch from ending.
	if code, _ := f.send(token, http.MethodDelete, "/switch", "worker does\x00 not stop\n"); code != http.StatusAccepted {
		t.Errorf("the script is told %d before the apps were started", code)
	}
	if co := f.cutover(t, state("failed")); !strings.HasSuffix(co.Error, "Worker does not stop.") || co.Cancelled || !slices.Equal(did(), started) {
		t.Errorf("the script ended: %q %v", co.Error, f.did())
	}
	if code, _ := f.send(token, http.MethodGet, "/switch", ""); code != http.StatusGone {
		t.Errorf("a script goes on after its switch: %d", code)
	}
	// It starts the apps itself only where Servera does not know its switch any more.
	if code, _ := f.send(token, http.MethodDelete, "/switch", ""); code != http.StatusOK {
		t.Errorf("Servera started the apps, but says: %d", code)
	}
	if code, _ := f.send("svm_other", http.MethodDelete, "/switch", ""); code != http.StatusGone {
		t.Errorf("a switch nobody knows: %d", code)
	}

	reset()
	f.start(t, `{"pause":true,"token":"key"}`)
	_, script := f.run(t)
	db, vol := itemTokens(t, script)
	f.send(db, http.MethodPost, "/done", "failed\tconnection\x00 lost\n")
	if co := f.cutover(t, state("failed")); !strings.Contains(co.Error, "Connection lost") && !strings.Contains(co.Error, "connection lost") || !slices.Equal(did(), started) {
		t.Errorf("a copy failed: %q %v", co.Error, f.did())
	}
	if code, _ := f.send(vol, http.MethodPut, "/data/00000", "x"); code != http.StatusGone {
		t.Errorf("more is taken in after the switch failed: %d", code)
	}
	if c := f.now(t).Command; c != nil {
		t.Errorf("the command is waited for after the switch failed: %+v", c)
	}

	// What was under way does not stand as running, which would keep the next switch from starting.
	reset()
	f.start(t, `{"pause":true,"token":"key"}`)
	token, script = f.run(t)
	db, _ = itemTokens(t, script)
	f.send(db, http.MethodPut, "/data/00000", "half a dump")
	f.send(token, http.MethodDelete, "/switch", "")
	if co := f.cutover(t, state("failed")); !strings.HasSuffix(co.Error, "The command on Dokploy's server was stopped.") {
		t.Errorf("stopped: %q", co.Error)
	}
	if c := f.copied(t, ""); c.State != "failed" || c.Error != "The switch ended" {
		t.Errorf("the copy under way: %+v", c)
	}

	reset()
	f.deny = "application.stop"
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.script(t, f.command(t))
	f.send(token, http.MethodGet, "/switch", "")
	if co := f.cutover(t, state("failed")); !strings.Contains(co.Error, "Could not stop web on Dokploy") || !slices.Equal(did(), started[:2]) {
		t.Errorf("Dokploy refused: %q %v", co.Error, f.did())
	}
}

// What was deleted here is neither copied nor missed.
func TestDokploySwitchWithoutWhatWasDeleted(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		e := &m.Environments[0]
		e.Services = append(e.Services, MigrationService{SourceID: "gone", ServiceID: uuid.New(), Name: "gone", Kind: "database", Engine: "redis", Container: "shop-gone"})
		e.Copies = []MigrationCopy{{ServiceID: f.service.ID, State: "done"}, {ServiceID: f.service.ID, Path: "/data", State: "done"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m, err := f.store.ProjectMigration(t.Context(), f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.s.cutoverPlan(t.Context(), m, m.env(f.env.ID))
	if err != nil || !plan.Copied || !slices.Equal(plan.Databases, []string{"It's db", "It's db /data"}) {
		t.Errorf("%+v %v", plan, err)
	}
	f.start(t, `{"token":"key"}`)
	if co := f.cutover(t, state("running")); !co.Copied {
		t.Errorf("the switch does not say that all of it was here: %+v", co)
	}
}

// Everything is put back as it was: what was stopped there stays so, and the script gives each app the replicas it
// had. Where that is gone, Dokploy sets them up again from its settings.
func TestDokploySwitchPutsBackAsItWas(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		e := &m.Environments[0]
		for _, id := range []string{"old", "deleted", "swarm/api", "off/cron"} {
			e.Services = append(e.Services, MigrationService{SourceID: id, ServiceID: uuid.New(), Name: strings.ReplaceAll(id, "/", "-"), Kind: "app", Container: "shop-" + id})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.there = map[string]string{
		"app-1": `{"applicationStatus":"done","replicas":4,"appName":"shop-web"}`, "old": `{"applicationStatus":"idle"}`, "deleted": "gone",
		"stack-1": `{"composeStatus":"error","composeType":"docker-compose"}`, "off": `{"composeStatus":"idle","composeType":"stack"}`,
		"swarm": `{"composeStatus":"done","composeType":"stack","deployments":[{"deploymentId":"was","status":"done"}]}`,
		"p": `{"environments":[{"environmentId":"e","applications":[{"name":"web","applicationId":"app-1","applicationStatus":"done"},{"name":"cron","applicationId":"x","applicationStatus":"done"},
			{"name":"unused","applicationId":"y","applicationStatus":"idle"}],"compose":[{"name":"mail","composeId":"z","composeStatus":"done"}]},
			{"environmentId":"staging","applications":[{"name":"else","applicationId":"w"}]}]}`,
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	token, script := f.run(t)
	for _, want := range []string{"\napp web shop-web ''\n", "\nidle old shop-old ''\nidle deleted shop-deleted ''\napp swarm-api shop-swarm api\nidle off-cron shop-off cron\nthere ", "\nhalt web shop-web '' worker shop-stack worker mail shop-stack mail swarm-api shop-swarm api\ndatabase "} {
		if !strings.Contains(script, want) {
			t.Errorf("the script has no %q:\n%s", want, script[len(script)-1200:])
		}
	}
	if code := f.ended(t, token); code != http.StatusOK {
		t.Errorf("the script is told %d where some is left to it", code)
	}
	co := f.cutover(t, state("failed"))
	if !strings.HasPrefix(co.Error, "Everything was put back: DNS and the apps on Dokploy are as they were.") || len(co.Stopped) > 0 || !slices.Equal(co.Others, []string{"cron", "mail"}) {
		t.Errorf("%+v", co)
	}
	if did := slices.Sorted(slices.Values(f.did())); !slices.Equal(did, []string{"application.start app-1", "application.stop app-1", "compose.start stack-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}

	f.dmu.Lock()
	f.asked = nil
	f.dmu.Unlock()
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.run(t)
	f.send(token, http.MethodDelete, "/switch", "") // and nothing more comes from it
	co = f.cutover(t, state("failed"))
	if !strings.HasPrefix(co.Error, "Everything was put back: DNS is as it was, and the apps on Dokploy run again with the settings saved there.") || len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
	if did := f.did(); !slices.Equal(did[:1], []string{"application.stop app-1"}) || len(did) != 6 || !slices.Contains(did, "application.reload app-1") ||
		!slices.Contains(did, "application.reload shop-web") || !slices.Contains(did, "compose.start stack-1") || !slices.Contains(did, "compose.redeploy swarm") {
		t.Errorf("Dokploy was told %v", did)
	}
}

// The script says which apps it cannot start again, as they run on another server of Dokploy's: those are set up
// from what is saved there. One that ran with more replicas than are saved is left to the script too.
func TestDokploySwitchOfAnAppElsewhere(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.there["app-1"] = `{"applicationStatus":"done","replicas":3,"appName":"shop-web"}`
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.script(t, f.command(t))
	f.send(token, http.MethodGet, "/switch?not=shop-web,shop-cron", "")
	f.cutover(t, func(co *Cutover) bool {
		return slices.ContainsFunc(co.Steps, func(st CutoverStep) bool { return st.ID == "pause" && st.State == "done" })
	})
	f.send(token, http.MethodGet, "/switch", "") // it goes on asking, without saying it again
	if code := f.ended(t, token); code != http.StatusOK {
		t.Errorf("the script is told %d", code)
	}
	co := f.cutover(t, state("failed"))
	if !strings.Contains(co.Error, "run again with the settings saved there") || len(co.Stopped) > 0 || !slices.Contains(f.did(), "application.reload app-1") || slices.Contains(f.did(), "application.start app-1") {
		t.Errorf("%+v, Dokploy was told %v", co, f.did())
	}

	f.dmu.Lock()
	f.asked, f.there["app-1"] = nil, `{"applicationStatus":"done","replicas":1,"appName":"shop-web"}`
	f.dmu.Unlock()
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.run(t)
	if code := f.ended(t, token); code != http.StatusOK || !slices.Contains(f.did(), "application.start app-1") {
		t.Errorf("the script does not hear that it may put the replicas right: %d %v", code, f.did())
	}
	f.cutover(t, state("failed"))
}

// What the script started itself runs as it did. Dokploy deploys it again only with Move Back, but starts what the
// script could not.
func TestDokploySwitchLeavesWhatTheScriptStarted(t *testing.T) {
	was := startPause
	t.Cleanup(func() { startPause = was })
	startPause = 200 * time.Millisecond
	for name, tc := range map[string]struct{ not, starts, says, stays string }{
		"it runs":        {"", "", startedByThem + "Could not put everything back (web: Dokploy still shows it as stopped)", "application:app-1"},
		"it is not here": {"?not=shop-web", "application.reload app-1", "Everything was put back", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSwitchFixture(t)
			f.there["app-1"] = `{"applicationStatus":"done","replicas":4,"appName":"shop-web"}`
			f.start(t, `{"pause":true,"token":"key"}`)
			token, script := f.run(t)
			f.dmu.Lock()
			f.deny, f.code, f.asked = "all", http.StatusBadGateway, nil
			f.dmu.Unlock()
			f.send(token, http.MethodDelete, "/switch", "")
			f.cutover(t, (*Cutover).puttingBack)
			back := strings.Fields(script[strings.Index(script, "\nswitching ")+1:])[3]
			if code, body := f.send(back, http.MethodPost, "/switch"+tc.not, ""); code != http.StatusNoContent {
				t.Fatalf("%d %s", code, body)
			}
			f.dmu.Lock()
			f.deny, f.asked = "", nil
			f.dmu.Unlock()
			co := f.cutover(t, state("failed"))
			if !strings.HasPrefix(co.Error, tc.says) || strings.Join(co.Stopped, " ") != tc.stays || tc.starts != "" && !slices.Contains(f.did(), tc.starts) ||
				tc.starts == "" && slices.ContainsFunc(f.did(), func(d string) bool { return strings.HasPrefix(d, "application.") }) {
				t.Errorf("%+v, Dokploy was told %v", co, f.did())
			}
		})
	}
}

// After a restart of Servera the script names the apps it could not start, and the panel does too.
func TestSayThereNamesWhatIsStillStopped(t *testing.T) {
	t.Parallel()
	services := []MigrationService{{SourceID: "a", Name: "web", Kind: "app", Container: "shop-web"}, {SourceID: "b", Name: "api", Kind: "app", Container: "shop-api"},
		{SourceID: "s/job", Name: "job", Kind: "app", Container: "shop-s/job"}}
	for not, want := range map[string]string{
		"":                             startedByThem + "It broke.",
		"shop-api":                     startedSome + "api, which did not run there. Press Move Back to start what is still stopped. It broke.",
		"shop-web":                     startedByThem + "It broke.", // Dokploy has started it since
		"shop-api,shop-s_job,shop-old": startedSome + "api, job, which did not run there. Press Move Back to start what is still stopped. It broke.",
	} {
		co := Cutover{State: "failed", Error: "It broke.", Stopped: []string{"application:b", "stack:s"}}
		for range 2 {
			if co.sayThere(services, strings.Split(not, ",")); co.Error != want {
				t.Errorf("%q: %q", not, co.Error)
			}
		}
	}
}

// The random token of a script names no environment, also where it looks a little like one that does.
func TestMoveBackTokenIsNoOther(t *testing.T) {
	t.Parallel()
	if env := uuid.New(); moveBackEnv("svm_"+env.String()+"_ab12") != env {
		t.Error("it does not say its environment")
	}
	for _, token := range []string{"", "svm_", "svm_" + strings.Repeat("f1Zx", 8) + "_0123456789", "svm_" + strings.Repeat("Q", 43)} {
		if env := moveBackEnv(token); env != uuid.Nil {
			t.Errorf("%s names %s", token, env)
		}
	}
}

// Dokploy may take a while to answer what Move Back asks of it: a switch that began meanwhile goes on.
func TestMoveBackLeavesANewSwitch(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.exec(t, `UPDATE migrations SET doc=jsonb_set(doc, '{0,cutover}', '{"state":"failed","steps":[],"domains":[],"stopped":["application:app-1"]}') WHERE project_id=$1`, f.project.ID)
	before, err := f.store.ProjectMigration(t.Context(), f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	if _, err := f.s.startMoveBack(t.Context(), f.owner.ID, before, f.env.ID, "key"); !errors.Is(err, errNothingToMoveBack) {
		t.Errorf("Move Back takes over a switch that runs: %v", err)
	}
	if co := f.now(t).Cutover; co.State != "running" {
		t.Errorf("%+v", co)
	}
}

// While a switch waits, its command is the switch: only who may start one gets it, and it copies everything.
func TestDokploySwitchCommandRights(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	if code, body := f.call(http.MethodPost, "/command", "{}"); code != http.StatusCreated {
		t.Fatalf("a copy: %d %s", code, body)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	if code, body := f.call(http.MethodPost, "/command", `{"serviceIds":["`+f.service.ID.String()+`"]}`); code != http.StatusUnprocessableEntity {
		t.Errorf("only some of it: %d %s", code, body)
	}
	command := f.command(t)
	f.exec(t, `UPDATE users SET admin=false WHERE id=$1`, f.owner.ID)
	if code, body := f.call(http.MethodPost, "/command", "{}"); code != http.StatusForbidden {
		t.Errorf("an owner of the project alone: %d %s", code, body)
	}
	f.script(t, command) // still the one that counts
	f.exec(t, `UPDATE users SET admin=true WHERE id=$1`, f.owner.ID)
	if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
		t.Errorf("cancel: %d %s", code, body)
	}
	f.cutover(t, state("failed"))
	for action, want := range map[string]int{"migration.cutover.cancel": 1, "migration.cutover.fail": 0} {
		var n int
		if err := f.store.db.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action=$1 AND target_id=$2`, action, f.project.ID).Scan(&n); err != nil || n != want {
			t.Errorf("%s was written down %d times: %v", action, n, err)
		}
	}
	if code, body := f.call(http.MethodPost, "/command", "{}"); code != http.StatusCreated {
		t.Errorf("a copy after it: %d %s", code, body)
	}
}

// A command that is asked for at the moment a switch without a copy starts does not outlive it.
func TestMoveCommandWhileASwitchStarts(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	tx, err := f.store.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context()) //nolint:errcheck
	if _, err := tx.Exec(t.Context(), `UPDATE migrations SET doc=jsonb_set(doc, '{0,cutover}', '{"state":"switched","steps":[],"domains":[],"stopped":[]}') WHERE project_id=$1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	answered := make(chan int)
	go func() {
		code, _ := f.call(http.MethodPost, "/command", "{}")
		answered <- code
	}()
	commands := func() int {
		f.s.sends.mu.Lock()
		defer f.s.sends.mu.Unlock()
		return len(f.s.sends.list)
	}
	for range 100 {
		if commands() > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code := <-answered; code != http.StatusConflict || commands() > 0 {
		t.Errorf("%d, and %d commands are left", code, commands())
	}
}

// Dokploy may be away for a moment just when a switch failed, and its key is gone afterwards. Cancel is no error
// meanwhile. Not in parallel, as it shortens the times.
func TestDokploySwitchWaitsForDokploy(t *testing.T) {
	was := []time.Duration{startPause, startAgain, moveSwitchLimit, moveSwitchQuiet}
	t.Cleanup(func() { startPause, startAgain, moveSwitchLimit, moveSwitchQuiet = was[0], was[1], was[2], was[3] })
	startPause = 200 * time.Millisecond
	f := newSwitchFixture(t)
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.run(t)
	f.dmu.Lock()
	f.deny, f.code, f.times = "application.start", http.StatusBadGateway, 3
	f.dmu.Unlock()
	f.send(token, http.MethodDelete, "/switch", "")
	if co := f.cutover(t, (*Cutover).puttingBack); co.Cancelled || co.Copied {
		t.Errorf("nobody cancelled it, or copied before: %+v", co)
	}
	if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
		t.Errorf("cancel while it is put back: %d %s", code, body)
	}
	if co := f.cutover(t, state("failed")); !strings.HasPrefix(co.Error, "Everything was put back") || len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
	if did := f.did(); len(did) != 6 {
		t.Errorf("Dokploy was told %v", did)
	}

	// Cancel shows as such while the apps start, and no more once one of them could not.
	was2 := startAgain
	f.dmu.Lock()
	f.asked, f.deny, f.times = nil, "compose.start", 0
	f.dmu.Unlock()
	f.start(t, `{"pause":true,"token":"key"}`)
	f.run(t)
	startAgain = 2 * time.Second
	if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
		t.Errorf("cancel: %d %s", code, body)
	}
	if co := f.cutover(t, (*Cutover).puttingBack); !co.Cancelled {
		t.Errorf("a cancelled switch looks like one that failed: %+v", co)
	}
	if co := f.cutover(t, state("failed")); co.Cancelled || !strings.HasPrefix(co.Error, "Could not put everything back") {
		t.Errorf("%+v", co)
	}
	startAgain = was2
	f.dmu.Lock()
	f.deny = ""
	f.dmu.Unlock()

	// A script that is gone without a word, and one that takes too long.
	moveSwitchQuiet = 0
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.script(t, f.command(t))
	f.send(token, http.MethodGet, "/switch", "")
	if co := f.cutover(t, state("failed")); !strings.HasSuffix(co.Error, "Nothing more came from Dokploy's server.") {
		t.Errorf("%q", co.Error)
	}
	moveSwitchQuiet, startAgain = time.Hour, 0
	f.dmu.Lock()
	f.asked, f.deny, f.times = nil, "compose.start", 0
	f.dmu.Unlock()
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.script(t, f.command(t))
	moveSwitchLimit = 2 * time.Second
	f.send(token, http.MethodGet, "/switch", "")
	co := f.cutover(t, state("failed"))
	if !strings.Contains(co.Error, "The copy took longer than") || !strings.HasPrefix(co.Error, "Could not put everything back") || !slices.Equal(co.Stopped, []string{"compose:stack-1"}) {
		t.Errorf("%+v", co)
	}
}

// After a restart it says what is left to do, which is nothing where nothing had been switched.
func TestRecoverSwitch(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	for want, co := range map[string]Cutover{
		"Nothing was switched.": {Steps: []CutoverStep{{ID: "command", State: "running"}, {ID: "dns", State: "pending"}}},
		"Check the domains.":    {Steps: []CutoverStep{{ID: "dns", State: "running"}}},
		"Check the domains; Move Back puts DNS and the apps back.": {Stopped: []string{"application:app-1"}},
	} {
		co.State = "running"
		if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
			m.Environments[0].Cutover = &co
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f.s.recoverMigrations(t.Context())
		if e := f.now(t); e.Cutover.State != "failed" || e.Cutover.Error != "Interrupted by a restart of Servera. "+want {
			t.Errorf("%+v", e.Cutover)
		}
	}
}

// A key that may read but not deploy. It is no application's stop that finds it out where all apps are in stacks,
// which the command stops: then only the command can start them.
func TestDokploySwitchKeyWithoutDeploy(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.deny, f.code = "all", http.StatusForbidden
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.script(t, f.command(t))
	f.send(token, http.MethodGet, "/switch", "")
	co := f.cutover(t, state("failed"))
	if co.Error != "Nothing was switched. Could not stop web on Dokploy: this API key may not stop and start apps there." || len(co.Stopped) > 0 {
		t.Errorf("%q, stopped %v", co.Error, co.Stopped)
	}
	if code := f.ended(t, token); code != http.StatusNoContent {
		t.Errorf("the script is told %d where nothing stopped", code)
	}

	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		e := &m.Environments[0]
		e.Services = slices.DeleteFunc(e.Services, func(ms MigrationService) bool { return ms.SourceID == "app-1" })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ = f.run(t)
	if code := f.ended(t, token); code != http.StatusConflict {
		t.Errorf("the script is told %d where Servera could not start the apps", code)
	}
	co = f.cutover(t, state("failed"))
	if !strings.HasPrefix(co.Error, "Could not put everything back (worker, mail: this API key may not stop and start apps there)") || !slices.Equal(co.Stopped, []string{"compose:stack-1"}) {
		t.Errorf("%q, stopped %v", co.Error, co.Stopped)
	}
	// Then it did.
	if code, _ := f.send(f.s.moveBackToken(f.env.ID, co), http.MethodPost, "/switch", ""); code != http.StatusNoContent {
		t.Errorf("the script is told %d", code)
	}
	if got := f.now(t).Cutover.Error; !strings.HasPrefix(got, startedByThem+"Could not put everything back (worker, mail: this API key may not") || strings.Contains(got, "check DNS") {
		t.Errorf("%q", got)
	}
}

// Servera's own database may be away for a moment just when a switch fails, which can be why it fails.
func TestDokploySwitchWithoutItsDatabase(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.start(t, `{"pause":true,"token":"key"}`)
	token, script := f.run(t)
	db, _ := itemTokens(t, script)
	f.send(db, http.MethodPut, "/data/00000", "half a dump")
	f.exec(t, `ALTER TABLE migrations RENAME TO migrations_away`)
	if code := f.ended(t, token); code != http.StatusOK {
		t.Errorf("the script is told %d", code)
	}
	if did := f.did(); len(did) != 3 || !slices.Contains(did, "application.start app-1") || !slices.Contains(did, "compose.start stack-1") {
		t.Errorf("without the database Dokploy was told %v", did)
	}
	time.Sleep(2 * moveSwitchLook)
	f.exec(t, `ALTER TABLE migrations_away RENAME TO migrations`)
	if co := f.cutover(t, state("failed")); !strings.HasPrefix(co.Error, "Everything was put back") || len(co.Stopped) > 0 || co.Steps[2].State != "failed" {
		t.Errorf("%+v", co)
	}
	if c := f.copied(t, ""); c.State != "failed" || f.now(t).Command != nil {
		t.Errorf("the copy under way: %+v, command %+v", c, f.now(t).Command)
	}
	f.start(t, `{"pause":true,"token":"key"}`)
}

// What cannot be written down is not stopped: nothing would start it again.
func TestDokploySwitchStopsWhatIsWrittenDown(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.script(t, f.command(t))
	// Only writing fails, as with a full disk.
	f.exec(t, `CREATE FUNCTION no() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'disk full'; END $$ LANGUAGE plpgsql`)
	f.exec(t, `CREATE TRIGGER no BEFORE UPDATE ON migrations FOR EACH ROW EXECUTE FUNCTION no()`)
	f.send(token, http.MethodGet, "/switch", "")
	for i := 0; f.s.sends.switchIn(f.env.ID) != nil; i++ {
		if i > 200 {
			t.Fatal("the switch goes on")
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.exec(t, `DROP TRIGGER no ON migrations`)
	if co := f.cutover(t, state("failed")); co.Error != "Nothing was switched. Could not write down that web stops, so it was not stopped." || len(f.did()) > 0 {
		t.Errorf("%q, Dokploy was told %v", co.Error, f.did())
	}
}

// A stack of a Swarm that Dokploy has only queued keeps no other app from starting.
func TestDokploySwitchStartsEachByItself(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.add(t, MigrationService{SourceID: "a-swarm/api", ServiceID: uuid.New(), Name: "api", Kind: "app", Container: "shop-swarm/api"})
	says := func(deployments string) {
		f.dmu.Lock()
		defer f.dmu.Unlock()
		f.there["a-swarm"] = `{"composeStatus":"done","composeType":"stack","deployments": [` + deployments + `]}` // the space keeps the stand-in from deploying it
	}
	says(`{"deploymentId":"was","status":"done"}`)
	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.run(t)
	f.send(token, http.MethodDelete, "/switch", "")
	for i := 0; len(f.did()) < 4; i++ {
		if i > 100 {
			t.Fatalf("Dokploy was told only %v", f.did())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if co := f.now(t).Cutover; co.State != "running" {
		t.Errorf("it ended while one is not there yet: %+v", co)
	}
	says(`{"deploymentId":"new","status":"done"},{"deploymentId":"was","status":"done"}`)
	if co := f.cutover(t, state("failed")); !strings.HasPrefix(co.Error, "Everything was put back") || len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
}

// What was deleted on Dokploy since does not keep Move Back from ending. A proxy that knows no Dokploy just now
// does not count as that.
func TestMoveBackWithoutWhatWasDeletedThere(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.exec(t, `UPDATE migrations SET doc=jsonb_set(doc, '{0,cutover}', '{"state":"switched","steps":[],"domains":[],"stopped":["application:app-1","compose:stack-1"]}') WHERE project_id=$1`, f.project.ID)
	f.there["app-1"] = "gone"
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusAccepted {
		t.Fatalf("Move Back: %d %s", code, body)
	}
	if co := f.cutover(t, state("moved-back")); len(co.Stopped) > 0 || !slices.Equal(f.did(), []string{"compose.start stack-1"}) {
		t.Errorf("%+v, Dokploy was told %v", co, f.did())
	}
	proxy := httptest.NewServer(http.NotFoundHandler())
	defer proxy.Close()
	d, err := newDokployClient(proxy.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.start(t.Context(), "application:app-1", false, false, nil); err == nil {
		t.Error("an app that nobody started counts as started")
	}
}

// A private installation says so with the plan, before anybody looks for a key.
func TestCutoverPlanOfAPrivateInstallation(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.s.cfg.Door = doorNone
	f.s.loadDoor(t.Context())
	if code, body := f.call(http.MethodGet, "/cutover", ""); code != http.StatusOK || !strings.Contains(body, `"blocker":"This installation is private`) {
		t.Errorf("the plan: %d %s", code, body)
	}
	if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"key"}`); code != http.StatusConflict || !strings.Contains(body, "This installation is private") {
		t.Errorf("the switch: %d %s", code, body)
	}
}

// The script of a switch is told what it has to know to stay, to go, and to start the apps.
func TestMoveSwitchTellsItsScript(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.s.sends.begin(f.env.ID, nil, nil, "")
	sw := f.s.sends.switchIn(f.env.ID)
	token, _ := f.script(t, f.command(t))
	f.send(token, http.MethodGet, "/switch", "")
	f.s.sends.mu.Lock()
	sw.ready = true
	f.s.sends.mu.Unlock()
	f.s.sends.drop(f.project.ID, f.env.ID) // all is in place: the domains come next
	for _, tc := range []struct {
		apps       movedApps
		goes, left int
	}{
		{appsStay, http.StatusNoContent, http.StatusNoContent},
		{appsStart, http.StatusGone, http.StatusAccepted},
		{appsHalf, http.StatusGone, http.StatusOK},
		{appsDown, http.StatusGone, http.StatusConflict},
		{appsDone, http.StatusGone, http.StatusNoContent},
	} {
		f.s.sends.tell(sw, tc.apps, nil)
		goes, _ := f.send(token, http.MethodGet, "/switch", "")
		if left, _ := f.send(token, http.MethodDelete, "/switch", ""); goes != tc.goes || left != tc.left {
			t.Errorf("%d: it is told %d and %d, want %d and %d", tc.apps, goes, left, tc.goes, tc.left)
		}
	}
}

// The end of a switch is written down as soon as the database is there, however long that takes: one that stands
// as running can be neither cancelled nor made again.
func TestCutoverEndIsKept(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	m, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		m.Environments[0].Cutover = &Cutover{State: "running", Steps: []CutoverStep{}, Domains: []CutoverDomain{}, Stopped: []string{}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `ALTER TABLE migrations RENAME TO migrations_away`)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		f.s.newCutoverJob(f.owner.ID, m, f.env.ID, "key").end(func(co *Cutover) { co.State = "switched" })
	}()
	time.Sleep(moveSwitchLook)
	f.exec(t, `ALTER TABLE migrations_away RENAME TO migrations`)
	<-ended
	if co := f.now(t).Cutover; co.State != "switched" {
		t.Errorf("%+v", co)
	}
}

// Where the script started the apps, Servera says that they run, and that Move Back has Dokploy show it: after a
// restart, and while it is still trying itself.
func TestDokploySwitchSaysThatTheyRun(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	co := Cutover{State: "running", StartedAt: time.Now().UTC(), Steps: []CutoverStep{{ID: "copy", State: "running"}}, Stopped: []string{"application:app-1"}}
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		m.Environments[0].Cutover = &co
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	token := f.s.moveBackToken(f.env.ID, &co)
	f.s.recoverMigrations(t.Context())
	interrupted := f.now(t).Cutover.Error
	older := co
	older.StartedAt = older.StartedAt.Add(-time.Hour)
	for _, wrong := range []string{"", "svm_", "svm_other", token[:len(token)-1], f.s.moveBackToken(f.env.ID, &older), f.s.moveBackToken(uuid.New(), &co)} {
		if code, _ := f.send(wrong, http.MethodPost, "/switch", ""); code != http.StatusGone {
			t.Errorf("%q is taken: %d", wrong, code)
		}
	}
	if got := f.now(t).Cutover.Error; got != interrupted {
		t.Errorf("%q", got)
	}
	for range 2 { // once more after a broken connection
		if code, body := f.send(token, http.MethodPost, "/switch", ""); code != http.StatusNoContent {
			t.Errorf("%d %s", code, body)
		}
		if got := f.now(t).Cutover.Error; got != startedByThem+"Interrupted by a restart of Servera." {
			t.Errorf("%q", got)
		}
	}

	// One that goes on trying says it at its end.
	f.there["a-swarm"] = `{"composeStatus":"done","composeType":"stack","deployments": []}` // it never gets there
	f.add(t, MigrationService{SourceID: "a-swarm/api", ServiceID: uuid.New(), Name: "api", Kind: "app", Container: "shop-swarm/api"})
	f.start(t, `{"pause":true,"token":"key"}`)
	_, script := f.run(t)
	run := strings.Fields(script[strings.Index(script, "\nswitching ")+1:])
	f.send(run[1], http.MethodDelete, "/switch", "")
	f.cutover(t, (*Cutover).puttingBack)
	for i := 0; !slices.Contains(f.did(), "compose.redeploy a-swarm"); i++ { // the script did not come back for it
		if i > 200 {
			t.Fatalf("Dokploy was told only %v", f.did())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code, body := f.send(run[3], http.MethodPost, "/switch", ""); code != http.StatusNoContent {
		t.Errorf("while it is put back: %d %s", code, body)
	}
	f.dmu.Lock()
	f.there["a-swarm"] = `{"composeStatus":"done","composeType":"stack","deployments": [{"deploymentId":"new","status":"error"}]}`
	f.dmu.Unlock()
	if co := f.cutover(t, state("failed")); !strings.HasPrefix(co.Error, startedByThem+"Could not put everything back (api: its deployment there failed)") {
		t.Errorf("%q", co.Error)
	}
	// Move Back has a say of its own.
	f.dmu.Lock()
	f.deny, f.code = "compose.redeploy", http.StatusForbidden
	f.dmu.Unlock()
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusAccepted {
		t.Fatalf("Move Back: %d %s", code, body)
	}
	f.cutover(t, state("failed"))
	f.send(run[3], http.MethodPost, "/switch", "")
	if co := f.now(t).Cutover; !strings.HasPrefix(co.Error, "Move Back did not finish.") {
		t.Errorf("%q", co.Error)
	}
}

// Dokploy says of an app on every server that it stopped, and leaves it running.
func TestDokploySwitchOfAGlobalApp(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
		for i := range m.Environments[0].Services {
			m.Environments[0].Services[i].Global = m.Environments[0].Services[i].SourceID == "app-1"
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code, body := f.call(http.MethodGet, "/cutover", ""); code != http.StatusOK || !strings.Contains(body, `"global":["web"]`) {
		t.Errorf("the plan: %d %s", code, body)
	}
	for _, status := range []string{"done", "idle"} {
		f.there["app-1"] = `{"applicationStatus":"` + status + `","appName":"shop-web","modeSwarm":{"Global":{}}}`
		if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"key"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "web has the Swarm mode Global") || !strings.Contains(body, "Set web to Replicated on Dokploy, run “docker service rm shop-web” on that server") {
			t.Errorf("%s: %d %s", status, code, body)
		}
	}
	if co := f.now(t).Cutover; co != nil || len(f.did()) > 0 {
		t.Errorf("%+v, Dokploy was told %v", co, f.did())
	}
	// It was changed there since.
	f.there["app-1"] = `{"applicationStatus":"done","modeSwarm":{"Replicated":{"Replicas":1}}}`
	f.start(t, `{"pause":true,"token":"key"}`)
}

// What Move Back would set up again from settings whose deployment failed is not stopped at all.
func TestDokploySwitchOfAFailedDeployment(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	for _, tc := range []struct{ app, stack, says string }{
		{`{"applicationStatus":"error","replicas":2}`, "", "the last deployment of web on Dokploy failed"},
		{`{"applicationStatus":"error","restartPolicySwarm":{"Condition":"any"}}`, "", "the last deployment of web on Dokploy failed"},
		{"", `{"composeStatus":"error","composeType":"stack"}`, "the last deployment of worker on Dokploy failed"},
	} {
		f.there["app-1"], f.there["stack-1"] = tc.app, tc.stack
		if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"key"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, tc.says) {
			t.Errorf("%s%s: %d %s", tc.app, tc.stack, code, body)
		}
	}
	if len(f.did()) > 0 {
		t.Errorf("Dokploy was told %v", f.did())
	}
	// These start as they are.
	f.there["app-1"], f.there["stack-1"] = `{"applicationStatus":"error","replicas":1}`, `{"composeStatus":"error","composeType":"docker-compose"}`
	f.start(t, `{"pause":true,"token":"key"}`)
}

// A script that had sent everything asks a Servera that restarted what became of the switch.
func TestDokploySwitchInterrupted(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	stopped := []string{"application:app-1"}
	steps := func(states ...string) (steps []CutoverStep) {
		for i, id := range []string{"copy", "dns", "resume"} {
			if i < len(states) && states[i] != "" {
				steps = append(steps, CutoverStep{ID: id, State: states[i]})
			}
		}
		return steps
	}
	for name, tc := range map[string]struct {
		co   Cutover
		want int
	}{
		"in the copy":                {Cutover{State: "running", Steps: steps("running", "pending"), Stopped: stopped}, http.StatusConflict},
		"after it":                   {Cutover{State: "running", Steps: steps("done", "running"), Stopped: stopped}, http.StatusGone},
		"a domain points here":       {Cutover{State: "running", Steps: steps("done", "failed"), Stopped: stopped, Domains: []CutoverDomain{{Switched: true}}}, http.StatusGone},
		"all of them were put back":  {Cutover{State: "running", Steps: steps("done", "failed"), Stopped: stopped}, http.StatusConflict},
		"nothing had stopped":        {Cutover{State: "running", Steps: steps("running")}, http.StatusNoContent},
		"it switched":                {Cutover{State: "switched", Steps: steps("done", "done"), Stopped: stopped}, http.StatusNoContent},
		"Move Back is under way":     {Cutover{State: "moving-back", Steps: steps("", "", "running"), Stopped: stopped}, http.StatusConflict},
		"Move Back could not either": {Cutover{State: "failed", Steps: steps("", "", "failed"), Stopped: stopped}, http.StatusConflict},
	} {
		tc.co.StartedAt = time.Now().UTC()
		if _, err := f.store.UpdateMigration(t.Context(), f.project.ID, func(m *Migration) error {
			m.Environments[0].Cutover = &tc.co
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		token := f.s.moveBackToken(f.env.ID, &tc.co)
		if code, _ := f.send(token, http.MethodDelete, "/switch", ""); tc.co.State == "moving-back" && code != http.StatusAccepted {
			t.Errorf("%s: it is told %d", name, code)
		}
		f.s.recoverMigrations(t.Context())
		if code, _ := f.send(token, http.MethodDelete, "/switch", ""); code != tc.want {
			t.Errorf("%s: it is told %d after the restart, want %d", name, code, tc.want)
		}
		if code, _ := f.send(token+"x", http.MethodDelete, "/switch", ""); code != http.StatusGone {
			t.Errorf("%s: a wrong token is told %d", name, code)
		}
	}
}

// Applications that Dokploy stopped take no place among those that the script stops.
func TestHaltLines(t *testing.T) {
	t.Parallel()
	env, runs := &MigrationEnv{}, map[string]string{}
	add := func(id, container string) {
		ms := MigrationService{SourceID: id, Name: "n" + strconv.Itoa(len(env.Services)), Kind: "app", Container: container}
		env.Services = append(env.Services, ms)
		runs[dokployApp(ms)] = dokployApp(ms)
	}
	for i := range 5 {
		add(fmt.Sprintf("a%d", i), "app")
	}
	if _, halt := haltLines(env, runs); len(halt) != 1 || strings.Count(halt[0], " app ''") != 5 {
		t.Errorf("applications alone: %q", halt)
	}
	for i := range 5 {
		add(fmt.Sprintf("s/w%d", i), fmt.Sprintf("stack/w%d", i))
	}
	first, halt := haltLines(env, runs)
	if len(first) != 10 || len(halt) != 2 || strings.Count(halt[0], " app ''") != 5 || strings.Count(halt[0], " stack w") != 4 || halt[1] != "halt n9 stack w4" {
		t.Errorf("%q", halt)
	}
}

// A key may see the project and only some of its apps, which is no wrong key. It is found before anything moves.
func TestDokploySwitchKeyForSomeApps(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.there["stack-1"] = "closed"
	if code, body := f.call(http.MethodPost, "/cutover", `{"pause":true,"token":"key"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "this API key has no access to worker on Dokploy") {
		t.Errorf("switch: %d %s", code, body)
	}
	f.exec(t, `UPDATE migrations SET doc=jsonb_set(doc, '{0,cutover}', '{"state":"switched","steps":[],"domains":[],"stopped":["application:app-1","compose:stack-1"]}') WHERE project_id=$1`, f.project.ID)
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "this API key has no access to worker, mail on Dokploy") {
		t.Errorf("Move Back: %d %s", code, body)
	}
	if co := f.now(t).Cutover; co.State != "switched" || len(f.did()) > 0 {
		t.Errorf("%+v, Dokploy was told %v", co, f.did())
	}
}

// The apps stop a few at a time, but for the first: a key that may not has stopped nothing else.
func TestDokploySwitchStopsAFewAtOnce(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.slow = 300 * time.Millisecond
	for i := range 8 {
		f.add(t, MigrationService{SourceID: fmt.Sprintf("app-2%d", i), ServiceID: uuid.New(), Name: fmt.Sprintf("more%d", i), Kind: "app", Container: fmt.Sprintf("shop-more%d", i)})
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	begun := time.Now()
	token, script := f.run(t)
	if took := time.Since(begun); f.most != stopAtOnce || took > 9*f.slow || f.did()[0] != "application.stop app-1" || len(f.did()) != 9 {
		t.Errorf("%d at once, %s, %v", f.most, took, f.did())
	}
	if n := strings.Count(script, "\nhalt "); n != 1 {
		t.Errorf("the script stops %d times:\n%s", n, script[len(script)-1500:])
	}
	f.send(token, http.MethodDelete, "/switch", "")
	if co := f.cutover(t, state("failed")); len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
}

// The script refuses a source that the database here cannot load, before it asks whether it may read.
func TestDokploySwitchKnowsTheVersions(t *testing.T) {
	t.Parallel()
	f := newSwitchFixture(t)
	f.exec(t, `UPDATE deployments SET image='postgres:16-alpine' WHERE service_id=$1`, f.service.ID)
	const has = "PostgreSQL 16 17 '' 'give It'\\''s db a newer version in Servera'\n"
	if _, script := f.send(f.command(t), http.MethodGet, "/script", ""); !strings.Contains(script, " 'It'\\''s db' shop-db-a1b2c3 '' postgres "+has) || strings.Contains(script, "\nfits ") {
		t.Errorf("a copy:\n%s", script[len(script)-600:])
	}
	f.start(t, `{"pause":true,"token":"key"}`)
	_, script := f.script(t, f.command(t))
	for _, line := range []string{"\nfits 'It'\\''s db' shop-db-a1b2c3 '' " + has, "\nthere 'It'\\''s db' shop-db-a1b2c3 '' ''\n", "\nthere 'It'\\''s db' shop-db-a1b2c3 '' /data\n"} {
		if at := strings.Index(script, line); at < 0 || at > strings.Index(script, "\nswitching ") {
			t.Errorf("a switch has no %q:\n%s", line, script[len(script)-900:])
		}
	}
}

// What Dokploy itself answers is its answer, and not that it is away: it is shown, and not asked for ten minutes.
// An app that never had a service is nothing to start. Not in parallel, as it shortens the times.
func TestDokploySwitchTakesItsAnswer(t *testing.T) {
	was := startPause
	t.Cleanup(func() { startPause = was })
	startPause = 50 * time.Millisecond
	f := newSwitchFixture(t)
	f.there["app-1"] = `{"applicationStatus":"error","appName":"shop-web"}`
	fails := func(says string, times int) *Cutover {
		t.Helper()
		f.dmu.Lock()
		f.asked, f.deny, f.says, f.times = nil, "", says, times
		f.dmu.Unlock()
		f.start(t, `{"pause":true,"token":"key"}`)
		token, _ := f.run(t)
		f.dmu.Lock()
		f.deny = "application.start"
		f.dmu.Unlock()
		f.send(token, http.MethodDelete, "/switch", "")
		return f.cutover(t, state("failed"))
	}
	starts := func() (n int) {
		for _, did := range f.did() {
			if did == "application.start app-1" {
				n++
			}
		}
		return n
	}
	const none = `{"message":"Command execution failed: Command failed: docker service scale shop-web=1\nservice shop-web not found\n","code":"INTERNAL_SERVER_ERROR"}`
	if co := fails(none, 0); !strings.HasPrefix(co.Error, "Everything was put back") || len(co.Stopped) > 0 || starts() != 1 {
		t.Errorf("without a service: %+v, asked %d times", co, starts())
	}
	co := fails(`{"message":"Command failed: docker login -p secret\n the image is\tgone ","code":"INTERNAL_SERVER_ERROR"}`, 0)
	if !strings.HasPrefix(co.Error, "Could not put everything back (web: Dokploy answered application.start with the image is gone)") || starts() != startTries {
		t.Errorf("its answer: %q, asked %d times", co.Error, starts())
	}
	// Move Back copes with it too.
	f.dmu.Lock()
	f.says = none
	f.dmu.Unlock()
	if code, body := f.call(http.MethodPost, "/move-back", `{"token":"key"}`); code != http.StatusAccepted {
		t.Fatalf("Move Back: %d %s", code, body)
	}
	if co := f.cutover(t, state("moved-back")); len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
	// Its database is not there yet: it is waited for, and what it says holds values.
	if co := fails(`{"message":"Failed query: select $1\nparams: secret","code":"INTERNAL_SERVER_ERROR"}`, startTries+3); !strings.HasPrefix(co.Error, "Everything was put back") {
		t.Errorf("a Dokploy that starts: %+v", co)
	}
	// While its database is away it knows no key at all.
	f.code = http.StatusUnauthorized
	if co := fails(`{"message":"Unauthorized"}`, startTries+3); !strings.HasPrefix(co.Error, "Everything was put back") || starts() != startTries+4 {
		t.Errorf("a Dokploy without its database: %+v, asked %d times", co, starts())
	}
	if co := fails(`{"message":"You don't have access to do this","code":"UNAUTHORIZED"}`, 0); !strings.Contains(co.Error, "this API key may not stop and start apps there") || starts() != 1 {
		t.Errorf("a key that may not: %+v, asked %d times", co, starts())
	}
}

// Without a command nobody sees whether the apps ended, so DNS waits for as long as Docker gives them. Not in
// parallel, as it changes the times.
func TestDokploySwitchWaitsForTheLastWriter(t *testing.T) {
	was := stopsWithin
	t.Cleanup(func() { stopsWithin = was })
	stopsWithin = time.Second
	f := newSwitchFixture(t)
	f.exec(t, `UPDATE migrations SET doc=jsonb_set(doc, '{0,copies}', $2::jsonb) WHERE project_id=$1`, f.project.ID,
		fmt.Sprintf(`[{"serviceId":%q,"state":"done"},{"serviceId":%q,"path":"/data","state":"done"}]`, f.service.ID, f.service.ID))
	f.start(t, `{"pause":true,"skipCopy":true,"token":"key"}`)
	for range 100 {
		if len(f.did()) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopped := time.Now()
	if co := f.cutover(t, state("switched")); time.Since(stopped) < stopsWithin-100*time.Millisecond {
		t.Errorf("switched %s after the last stop: %+v", time.Since(stopped), co)
	}
}

// Dokploy says that it stopped an app also where Docker did not do it: DNS stays then.
func TestDokploySwitchSeesWhatStillRuns(t *testing.T) {
	was := stopsAtLast
	t.Cleanup(func() { stopsAtLast = was })
	stopsAtLast = 3 * time.Second
	f := newSwitchFixture(t)
	f.exec(t, `UPDATE migrations SET doc=jsonb_set(doc, '{0,copies}', $2::jsonb) WHERE project_id=$1`, f.project.ID,
		fmt.Sprintf(`[{"serviceId":%q,"state":"done"},{"serviceId":%q,"path":"/data","state":"done"}]`, f.service.ID, f.service.ID))
	says := func(web string) {
		f.dmu.Lock()
		defer f.dmu.Unlock()
		f.there["shop-web"] = web
	}
	f.there["app-1"], f.there["stack-1"] = `{"applicationStatus":"done","appName":"shop-web"}`, `{"composeStatus":"done","composeType":"docker-compose","appName":"shop-stack"}`
	f.there["shop-stack"] = `[{"name":"any","state":"exited"}]`
	says(`[{"name":"shop-web.1.x","state":"running"},{"name":"shop-website.1.x","state":"running"}]`)
	f.start(t, `{"pause":true,"skipCopy":true,"token":"key"}`)
	if co := f.cutover(t, state("failed")); !strings.Contains(co.Error, "ould not stop web on Dokploy: it still runs, though Dokploy says that it stopped") || len(co.Stopped) > 0 {
		t.Errorf("%+v", co)
	}
	f.start(t, `{"pause":true,"skipCopy":true,"token":"key"}`)
	time.Sleep(time.Second)
	if co := f.now(t).Cutover; co.State != "running" {
		t.Errorf("it does not wait: %+v", co)
	}
	says(`[{"name":"shop-web.1.x","state":"exited"},{"name":"shop-website.1.x","state":"running"}]`)
	f.cutover(t, state("switched"))
}
