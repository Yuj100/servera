package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	asked []string // what Dokploy was told to do
	deny  string   // a procedure that fails there
}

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
			defer f.dmu.Unlock()
			for _, id := range in {
				f.asked = append(f.asked, do+" "+id)
			}
			if do == f.deny {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(dokploy.Close)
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
	token, _, _ = strings.Cut(rest, "\n")
	return token, script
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
	_, script := f.run(t)
	if did := f.did(); !slices.Equal(did, []string{"application.stop app-1"}) {
		t.Errorf("Dokploy was told %v", did)
	}
	halts := strings.Index(script, "halt web shop-web ''\nhalt worker shop-stack worker\nhalt mail shop-stack mail\n")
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
	if did := f.did()[1:]; !slices.Equal(did, []string{"application.start app-1", "compose.start stack-1"}) {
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
	started := []string{"application.stop app-1", "application.start app-1", "compose.start stack-1"}
	reset := func() { f.dmu.Lock(); f.asked, f.deny = nil, ""; f.dmu.Unlock() }

	f.start(t, `{"pause":true,"token":"key"}`)
	f.cutover(t, func(co *Cutover) bool { return co.Steps[0].State == "running" })
	if code, body := f.call(http.MethodPost, "/move-back", "{}"); code != http.StatusAccepted {
		t.Fatalf("cancel: %d %s", code, body)
	}
	if co := f.cutover(t, state("failed")); co.Error != "Nothing was switched. It was cancelled." || len(f.did()) > 0 {
		t.Errorf("cancelled before the command: %q %v", co.Error, f.did())
	}

	f.start(t, `{"pause":true,"token":"key"}`)
	token, _ := f.run(t)
	f.send(token, http.MethodDelete, "/switch", "worker does not stop\n")
	if co := f.cutover(t, state("failed")); !strings.HasSuffix(co.Error, "Worker does not stop.") || !slices.Equal(f.did(), started) {
		t.Errorf("the script ended: %q %v", co.Error, f.did())
	}
	if code, _ := f.send(token, http.MethodGet, "/switch", ""); code != http.StatusGone {
		t.Errorf("a script goes on after its switch: %d", code)
	}

	reset()
	f.start(t, `{"pause":true,"token":"key"}`)
	_, script := f.run(t)
	db, vol := itemTokens(t, script)
	f.send(db, http.MethodPost, "/done", "failed\tconnection lost\n")
	if co := f.cutover(t, state("failed")); !strings.Contains(co.Error, "Connection lost") && !strings.Contains(co.Error, "connection lost") || !slices.Equal(f.did(), started) {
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
	if co := f.cutover(t, state("failed")); !strings.Contains(co.Error, "Could not stop web on Dokploy") || !slices.Equal(f.did()[:2], started[:2]) {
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
}
