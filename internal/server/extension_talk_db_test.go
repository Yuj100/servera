package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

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
