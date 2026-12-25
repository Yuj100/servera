package server

import (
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
