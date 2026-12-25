package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// What a badly written extension, or a bad moment, must not do to the server.

func (f *permFixture) logLines(t *testing.T, service, env uuid.UUID, from, n int, text string) {
	t.Helper()
	f.exec(t, `INSERT INTO service_logs (id, ts, environment_id, service_id, deployment_id, replica, stream, level, message) OVERRIDING SYSTEM VALUE
		SELECT n, now(), $1, $2, $3, 'r1', 'stdout', 'info', $4 FROM generate_series($5::bigint, $5::bigint + $6 - 1) n`, env, service, f.old.ID, text, from, n)
	f.exec(t, `SELECT setval('service_logs_id_seq', (SELECT max(id) FROM service_logs))`)
}

func TestExtensionLogsSayWhetherThereIsMore(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	read := func(q string) extensionLogPage {
		t.Helper()
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?"+q, nil, &page)
		return page
	}
	if read("after=start").More {
		t.Error("there is more of nothing")
	}
	f.logLines(t, f.service.ID, f.env.ID, 1, 10, "own")
	f.logLines(t, f.hidden.ID, f.otherEnv.ID, 11, 10, "a diary")
	for _, c := range []struct {
		q     string
		lines int
		more  bool
		at    string
	}{
		{"after=start&limit=4", 4, true, "4"},
		{"after=4&limit=4", 4, true, "8"},
		{"after=8&limit=4", 2, false, "20"},
		{"after=start&limit=10", 10, false, "20"}, // a full page, and nothing but others' lines behind it
		{"after=20", 0, false, "20"},
		{"", 0, false, "20"},
	} {
		if p := read(c.q); len(p.Lines) != c.lines || p.More != c.more || p.Cursor != c.at {
			t.Errorf("%q: %d lines, more %v, at %s; not %d, %v, %s", c.q, len(p.Lines), p.More, p.Cursor, c.lines, c.more, c.at)
		}
	}
	// The next one is far behind a page that is full.
	f.logLines(t, f.service.ID, f.env.ID, 3*extensionLogsWindow, 1, "far")
	p := read("after=start&limit=10")
	if !p.More {
		t.Error("the line behind many ids of others is not said to be there")
	}
	if p = read("limit=10&after=" + p.Cursor); len(p.Lines) != 1 || p.More || p.Lines[0].Text != "far" {
		t.Errorf("and then: %+v", p)
	}
	// A page is cut by its size.
	f.logLines(t, f.service.ID, f.env.ID, 3*extensionLogsWindow+1, 6, strings.Repeat("x", 1<<20))
	if p = read("after=" + p.Cursor); len(p.Lines) != 4 || !p.More {
		t.Errorf("of 6 MB: %d lines, more %v", len(p.Lines), p.More)
	}
	if p = read("after=" + p.Cursor); len(p.Lines) != 2 || p.More {
		t.Errorf("the rest of 6 MB: %d lines, more %v", len(p.Lines), p.More)
	}
}

// A service that is deleted while its lines are read takes them along, and nobody else's.
func TestExtensionLogsOfADeletedService(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	line := func(service, env uuid.UUID) extensionLogLine {
		return extensionLogLine{Service: service, Environment: env, Text: "hello"}
	}
	got, err := f.s.hideInLines(t.Context(), []extensionLogLine{line(uuid.New(), f.env.ID), line(f.service.ID, f.env.ID), line(f.service.ID, uuid.New())})
	if err != nil || len(got) != 1 || got[0].Service != f.service.ID {
		t.Errorf("%+v %v", got, err)
	}
}

// What a call costs does not grow by a dozen queries for each service.
func TestExtensionCallsAreCheap(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	const services = 30
	for i := range services {
		sv, err := st.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: fmt.Sprintf("s%d", i), Kind: "app", Config: f.old.Config})
		if err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: f.old.Config}
		if err := st.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		value, runs := "v", i%2 == 0
		if err := st.SetDeploymentEnv(ctx, d.ID, map[string]string{"SENTRY_DSN": map[bool]string{true: value, false: "old"}[runs]}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetDeploymentStatus(ctx, d.ID, StatusActive, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := st.saveExtensionVariable(ctx, f.ext, sv, f.env.ID, "SENTRY_DSN", value, func(bool) error { return nil }); err != nil {
			t.Fatal(err)
		}
		f.logLines(t, sv.ID, f.env.ID, i+1, 1, "hello")
	}
	queries := func(what string, most int64, path string, into any) {
		t.Helper()
		before := st.db.Stat().AcquireCount()
		f.as(t, f.ext, http.MethodGet, path, nil, into)
		if n := st.db.Stat().AcquireCount() - before; n > most {
			t.Errorf("%s: %d queries, not %d at most", what, n, most)
		}
	}
	var vars []extensionVariableRow
	queries("variables", 5, "/variables", &vars)
	live := 0
	for _, v := range vars {
		if v.Live {
			live++
		}
	}
	if len(vars) != services || live != services/2 {
		t.Errorf("%d variables, %d live", len(vars), live)
	}
	var page extensionLogPage
	queries("logs", 20+2*services, "/logs?after=start", &page)
	if len(page.Lines) != services {
		t.Errorf("%d lines", len(page.Lines))
	}
	queries("the same logs again", 10, "/logs?after=start", &page)
}

// What an extension has in a project goes with the project, also when it is written at that moment.
func TestExtensionLosesAProject(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	count := func(table string) (n int) {
		t.Helper()
		if err := st.db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE extension_id = $1`, f.ext).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fine := func(bool) error { return nil }
	give := func() {
		t.Helper()
		if err := st.setExtensionProjects(ctx, f.ext, []uuid.UUID{f.project.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.saveExtensionVariable(ctx, f.ext, f.service, f.env.ID, "SENTRY_DSN", "v", fine); err != nil {
			t.Fatal(err)
		}
		if _, _, err := st.saveExtensionNeed(ctx, f.ext, "a", extensionNeedLine{Rank: needBroken, Title: "x", Page: "home", Project: &f.project.ID}); err != nil {
			t.Fatal(err)
		}
	}
	give()
	if err := st.setExtensionProjects(ctx, f.ext, nil); err != nil {
		t.Fatal(err)
	}
	if v, n := count("extension_variables"), count("extension_needs"); v+n != 0 {
		t.Errorf("%d variables and %d lines are left", v, n)
	}
	// Two calls that were let in before it was taken away.
	if _, err := st.saveExtensionVariable(ctx, f.ext, f.service, f.env.ID, "SENTRY_DSN", "v", fine); !errors.Is(err, ErrNotFound) {
		t.Errorf("a variable: %v", err)
	}
	if _, _, err := st.saveExtensionNeed(ctx, f.ext, "a", extensionNeedLine{Rank: needBroken, Title: "x", Page: "home", Project: &f.project.ID}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a line: %v", err)
	}
	if v, n := count("extension_variables"), count("extension_needs"); v+n != 0 {
		t.Errorf("%d variables and %d lines came after", v, n)
	}
	// In development the file is what is agreed to: a new one without the project, the name or the permission.
	f.exec(t, `UPDATE extensions SET development = true WHERE id = $1`, f.ext)
	for what, file := range map[string]extension{
		"project": {VariableNames: []string{"SENTRY_DSN"}, Permissions: permissionOrder},
		"name":    {Permissions: []string{mayServices}, Projects: []uuid.UUID{f.project.ID}},
	} {
		give()
		file.Name, file.Contract, file.Level = "Errors", 1, 1
		if err := st.atomically(ctx, func(ctx context.Context) error {
			_, err := st.saveDevelopment(ctx, &file, f.owner.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if v, n := count("extension_variables"), count("extension_needs"); v+n != 0 {
			t.Errorf("a file without the %s: %d variables and %d lines are left", what, v, n)
		}
	}
}

// Moving a project to another workspace changes nothing for what an extension has in it: it is given
// projects, not workspaces.
func TestExtensionAndAMovedProject(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ship := f.write(t)
	if a := f.as(t, f.ext, "PUT", "/needs/a", map[string]any{"rank": "broken", "title": "Checkout fails", "project": f.project.ID}, nil); a.Code != 204 {
		t.Fatalf("a line: %d", a.Code)
	}
	variable := "/variables/" + f.service.ID.String() + "/" + f.env.ID.String() + "/SENTRY_DSN"
	if a := f.as(t, f.ext, "PUT", variable, map[string]any{"value": "one"}, nil); a.Code != 204 {
		t.Fatalf("a variable: %d %s", a.Code, a.Body)
	}
	ship(f.line(f.service.ID, f.env.ID, f.old.ID, time.Now(), "before"))
	var page extensionLogPage
	waitFor(t, func() bool { f.as(t, f.ext, "GET", "/logs?after=start", nil, &page); return len(page.Lines) == 1 })
	var before, after []extensionService
	f.as(t, f.ext, "GET", "/services", nil, &before)

	ws, err := f.s.store.CreateWorkspace(t.Context(), f.owner.ID, "Customers")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.store.MoveProject(t.Context(), f.project.ID, ws.ID); err != nil {
		t.Fatal(err)
	}
	if f.as(t, f.ext, "GET", "/services", nil, &after); len(before) == 0 || !reflect.DeepEqual(before, after) {
		t.Errorf("its services were %+v and are %+v", before, after)
	}
	ship(f.line(f.service.ID, f.env.ID, f.old.ID, time.Now(), "after"))
	waitFor(t, func() bool {
		f.as(t, f.ext, "GET", "/logs?after="+page.Cursor, nil, &page)
		return len(page.Lines) == 1
	})
	if page.Lines[0].Text != "after" {
		t.Errorf("the next line is %+v", page.Lines)
	}
	if rows := f.needs(t, true); len(rows) != 1 {
		t.Errorf("its line in What Needs You: %+v", rows)
	}
	var has []extensionVariableRow
	if f.as(t, f.ext, "GET", "/variables", nil, &has); len(has) != 1 {
		t.Errorf("its variables: %+v", has)
	}
	if a := f.as(t, f.ext, "PUT", variable, map[string]any{"value": "two"}, nil); a.Code != 204 {
		t.Errorf("a new value: %d %s", a.Code, a.Body)
	}
}

// A project in Recently Deleted does not exist for an extension, and is as it was when it is restored.
func TestExtensionAndADeletedProject(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	line := map[string]any{"rank": "broken", "title": "Checkout fails", "project": f.project.ID}
	put := func() int { t.Helper(); return f.as(t, f.ext, "PUT", "/needs/a", line, nil).Code }
	if code := put(); code != 204 || len(f.needs(t, true)) != 1 {
		t.Fatalf("a line: %d", code)
	}
	f.exec(t, `UPDATE projects SET deleted_at = now() WHERE id = $1`, f.project.ID)
	if rows := f.needs(t, true); len(rows) != 0 {
		t.Errorf("while its project is deleted: %+v", rows)
	}
	if code := put(); code != 404 {
		t.Errorf("a line about a deleted project: %d", code)
	}
	f.exec(t, `UPDATE projects SET deleted_at = NULL WHERE id = $1`, f.project.ID)
	if rows := f.needs(t, true); len(rows) != 1 {
		t.Errorf("after it was restored: %+v", rows)
	}
}

// The same line again wakes nobody.
func TestExtensionNeedAgain(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	changes := f.s.live.subscribe()
	defer f.s.live.unsubscribe(changes)
	for i, title := range []string{"One", "One", "Two", "Two"} {
		f.as(t, f.ext, "PUT", "/needs/a", map[string]any{"rank": "waiting", "title": title, "project": f.project.ID}, nil)
		told := false
		for more := true; more; {
			select {
			case c := <-changes:
				told = told || c.Action == "extension.needs"
			default:
				more = false
			}
		}
		if told != (i%2 == 0) {
			t.Errorf("%d, %s: told %v", i, title, told)
		}
	}
}

// Calls that wait hold something each: only so many are let in, and one past the limit asks the database
// for nothing.
func TestExtensionCallsAtOnce(t *testing.T) {
	f := newExtensionFixture(t)
	l := f.s.extensions.line(f.id)
	for range extensionAtOnce {
		if !l.enter() {
			t.Fatal("refused too early")
		}
	}
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusTooManyRequests || a.question != "1" || !strings.Contains(a.body, "10 calls at a time") {
		t.Errorf("one more: %d %s, again after %q", a.code, a.body, a.question)
	}
	l.leave()
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusOK || l.open != extensionAtOnce-1 {
		t.Errorf("after one ended: %d, %d open", a.code, l.open)
	}

	for l.calls.allow("") {
	}
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusTooManyRequests {
		t.Fatalf("past the limit: %d", a.code)
	}
	before := f.store.db.Stat().AcquireCount()
	a := f.ext(t, http.MethodGet, "/", "")
	if n := f.store.db.Stat().AcquireCount() - before; a.code != http.StatusTooManyRequests || a.question == "" || n != 0 {
		t.Errorf("again: %d after %d queries", a.code, n)
	}
}

// Whoever hangs up is noticed, also when the body came in chunks: what is pressed then waits for the next call.
func TestExtensionHangsUp(t *testing.T) {
	f := newExtensionFixture(t)
	srv := httptest.NewServer(f.mux)
	defer srv.Close()
	l := f.s.extensions.line(f.id)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	body := fmt.Sprintf(`{"after":"c_%s_0"}`, l.epoch)
	if _, err := fmt.Fprintf(conn, "POST /api/ext/v1/next HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", f.token, len(body), body); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := io.WriteString(conn, "0\r\n\r\n"); err != nil { // the end of the body comes by itself
		t.Fatal(err)
	}
	waits := func() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.turn != nil }
	soon(t, "the call waits", waits)
	_ = conn.Close()
	soon(t, "the call ends with its connection", func() bool { return !waits() })
}

func TestExtensionWaitsNoLongerThanItMay(t *testing.T) {
	f := newExtensionFixture(t)
	l := f.s.extensions.line(f.id)
	ctx, cancel := context.WithCancel(t.Context())
	defer time.AfterFunc(500*time.Millisecond, cancel).Stop()
	// More seconds than a duration can hold.
	if a := serveExtension(ctx, f.mux, f.token, http.MethodPost, "/api/ext/v1/next", fmt.Sprintf(`{"after":"c_%s_0","wait":9223372036854775807}`, l.epoch)); a.code != http.StatusServiceUnavailable {
		t.Errorf("it did not wait: %s", a.body)
	}
}

// An update that failed leaves the deployment before it running: that one is told again, and at once.
func TestExtensionAfterAFailedUpdate(t *testing.T) {
	f := newExtensionFixture(t)
	f.exec(t, `UPDATE extensions SET project_id=$2 WHERE id=$1`, f.lodger, f.project.ID)
	newer := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: f.deployment.Config}
	if err := f.store.CreateDeployment(t.Context(), &newer); err != nil {
		t.Fatal(err)
	}
	token, err := f.store.newExtensionToken(t.Context(), f.lodger, &newer.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := func(token string, wait int) <-chan answer {
		got, ctx := make(chan answer, 1), t.Context()
		go func() {
			got <- serveExtension(ctx, f.insider, token, http.MethodPost, "/v1/next", fmt.Sprintf(`{"after":"c_%s_0","wait":%d}`, f.s.extensions.line(f.lodger).epoch, wait))
		}()
		return got
	}
	if a := heardFrom(t, next(token, 0)); a.code != http.StatusOK {
		t.Fatalf("the newer one: %d %s", a.code, a.body)
	}
	old := next(f.inside, 20)
	time.Sleep(200 * time.Millisecond)
	press := uuid.New()
	f.s.extensions.line(f.lodger).press(press, nil)
	select {
	case a := <-old:
		t.Fatalf("the older one was answered: %d %s", a.code, a.body)
	case <-time.After(200 * time.Millisecond):
	}
	f.exec(t, `UPDATE deployments SET status='failed' WHERE id=$1`, newer.ID)
	f.s.extensionsFollow(t.Context(), liveChange{Kind: "deployment", Project: &f.project.ID})
	l := f.s.extensions.line(f.lodger)
	soon(t, "the older one leads", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.turn != nil && len(l.queue) == 0 || len(old) > 0
	})
}

// What changes in one burst is told once, and the variables of extensions are news to none.
func TestExtensionIsToldOnce(t *testing.T) {
	f := newExtensionFixture(t)
	here := f.next(t, "", 0).Cursor
	got := f.waiting(t, here)
	f.s.extensionsFollow(t.Context(), liveChange{Kind: "service", Action: extensionVariablesChanged, Project: &f.project.ID})
	select {
	case a := <-got:
		t.Fatalf("told of a variable: %+v", a)
	case <-time.After(2 * extensionGathers):
	}
	f.s.extensionChanged(t.Context(), f.id, topicServices)
	time.Sleep(extensionGathers / 4)
	f.s.extensionChanged(t.Context(), f.id, topicSettings)
	if a := heardFrom(t, got); !slices.Equal(a.Changed, []string{topicServices, topicSettings}) {
		t.Errorf("told of %v", a.Changed)
	}
}

// Two programs that set the same variable in turn do not fill the activity log.
func TestExtensionVariableTooOften(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	path := "/variables/" + f.service.ID.String() + "/" + f.env.ID.String() + "/SENTRY_DSN"
	put := func(v string) *httptest.ResponseRecorder {
		return f.as(t, f.ext, "PUT", path, map[string]string{"value": v}, nil)
	}
	for i := range extensionChanges {
		if rec := put(fmt.Sprint(i)); rec.Code != 204 {
			t.Fatalf("%d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := put(fmt.Sprint(extensionChanges - 1)); rec.Code != 204 {
		t.Errorf("the value it has: %d", rec.Code)
	}
	if rec := put("another"); refusal(t, rec) != "429 limit" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("once more: %d %s", rec.Code, rec.Body)
	}
	if rec := f.as(t, f.ext, "DELETE", path, nil, nil); rec.Code != 204 {
		t.Errorf("taking it back: %d", rec.Code)
	}
}

// A variable of an extension stays with its service, and goes nowhere else: not into a template, nor among
// what people set when an older deployment is put back.
func TestExtensionVariablesGoNowhereElse(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const value = "https://key@errors.example.com/1"
	path := "/variables/" + f.service.ID.String() + "/" + f.env.ID.String() + "/SENTRY_DSN"
	if rec := f.as(t, f.ext, "PUT", path, map[string]string{"value": value}, nil); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	env, _, err := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil)
	check(err)
	check(st.SetDeploymentEnv(ctx, f.old.ID, env))
	check(f.s.recordVariables(ctx, f.old))

	if code, raw := f.call(t, "GET", "/projects/"+f.project.ID.String()+"/template?environment="+f.env.ID.String(), nil); code != 200 || strings.Contains(raw, "SENTRY_DSN") || strings.Contains(raw, "errors.example.com") {
		t.Errorf("a template: %d %s", code, raw)
	}
	if code, raw := f.call(t, "PATCH", "/services/"+f.service.ID.String(), map[string]string{"name": "shop front"}); code != 200 {
		t.Fatalf("rename: %d %s", code, raw)
	}
	if env, _, err = f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil); err != nil || env["SENTRY_DSN"] != value {
		t.Errorf("under another name: %q %v", env["SENTRY_DSN"], err)
	}
	f.as(t, f.ext, "DELETE", path, nil, nil)
	if code, raw := f.call(t, "POST", "/deployments/"+f.old.ID.String()+"/redeploy?rollback=true", nil); code != 201 {
		t.Fatalf("roll back: %d %s", code, raw)
	}
	if env, _, err = f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil); err != nil || env["SENTRY_DSN"] != "" {
		t.Errorf("a rollback brought it back: %q %v", env["SENTRY_DSN"], err)
	}
	var n int
	check(st.db.QueryRow(ctx, `SELECT count(*) FROM variables WHERE key = 'SENTRY_DSN'`).Scan(&n))
	if n != 0 {
		t.Error("it is among the variables people set")
	}
}

// What changes the state of a service without a deployment is told too: that it sleeps or woke, and that
// its server is lost or back.
func TestExtensionHearsOfEveryState(t *testing.T) {
	f := newExtensionFixture(t)
	ctx := t.Context()
	f.s.platform = newPlatformMonitor()
	here := f.next(t, "", 0).Cursor
	told := func(what string, want bool) {
		t.Helper()
		a := f.next(t, here, 0)
		if here = a.Cursor; slices.Contains(a.Changed, topicServices) != want {
			t.Errorf("%s: told of %v", what, a.Changed)
		}
	}
	f.exec(t, `UPDATE service_instances SET asleep_at=now() WHERE service_id=$1`, f.service.ID)
	f.s.wake(ctx, f.service.ID, f.env.ID, "test")
	told("it woke", true)
	node, err := f.store.CreateNode(ctx, "attic", []byte("x"), false)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE nodes SET status='online' WHERE id=$1`, node.ID)
	f.s.checkPlatform(ctx)
	told("a server that is away for a moment", false)
	f.s.platform.offlineSeen[node.ID] = time.Now().Add(-lostAfter)
	f.s.checkPlatform(ctx)
	told("a server is lost", true)
	f.s.checkPlatform(ctx)
	told("it still is", false)
	delete(f.s.platform.offlineSeen, node.ID)
	f.s.checkPlatform(ctx)
	told("it is back", true)
}
