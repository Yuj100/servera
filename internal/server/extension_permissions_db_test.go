package server

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/netguard"
	"github.com/servera-build/servera/internal/protocol"
)

// permFixture is an installation with the project Shop, a second one the extension was not given, and the
// extension Errors with every permission.
type permFixture struct {
	*visitFixture
	ext      uuid.UUID
	db       Service
	other    Project
	otherEnv Environment
	hidden   Service
	mux      http.Handler
}

func newPermFixture(t *testing.T) *permFixture {
	t.Helper()
	f := &permFixture{visitFixture: newVisitFixture(t)}
	ctx, st := t.Context(), f.s.store
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	f.db, err = st.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Postgres", Kind: "database", Template: "postgres", Variables: map[string]string{"POSTGRES_PASSWORD": "tr0ub4dor-and-3"}})
	check(err)
	f.other, f.otherEnv, err = st.CreateProject(ctx, f.project.WorkspaceID, "Diary", "")
	check(err)
	f.hidden, err = st.CreateService(ctx, NewService{ProjectID: f.other.ID, Name: "private", Kind: "app", Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "x:1"}}})
	check(err)
	f.ext = f.extension(t, "Errors", f.project.ID)
	r := chi.NewRouter()
	for _, routes := range [][]extensionRoute{extensionServicesRoutes, extensionLogsRoutes, extensionNeedsRoutes, extensionVariablesRoutes} {
		for _, rt := range routes {
			r.MethodFunc(rt.Method, rt.Path, func(w http.ResponseWriter, r *http.Request) {
				e, err := st.Extension(r.Context(), uuid.MustParse(r.Header.Get("X-Extension")))
				if err != nil {
					t.Error(err)
				}
				rt.Handler(f.s, w, r, &e)
			})
		}
	}
	f.mux = r
	return f
}

func (f *permFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.s.store.db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *permFixture) extension(t *testing.T, name string, projects ...uuid.UUID) uuid.UUID {
	t.Helper()
	id := ids.New()
	f.exec(t, `INSERT INTO extensions (id, name, contract, level, permissions, variable_names) VALUES ($1, $2, 1, 1, $3, $4)`, id, name, permissionOrder,
		[]string{"SENTRY_DSN", "PORT", "SERVERA_X", "NODE_OPTIONS", "SHARED"})
	for _, p := range projects {
		f.exec(t, `INSERT INTO extension_projects VALUES ($1, $2)`, id, p)
	}
	return id
}

// as calls as an extension, and reads the answer into into where there is one.
func (f *permFixture) as(t *testing.T, ext uuid.UUID, method, path string, body, into any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, &buf)
	req.Header.Set("X-Extension", ext.String())
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if into != nil {
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body)
		}
	}
	return rec
}

func refusal(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Error.Message == "" {
		t.Fatalf("no error in %d %s", rec.Code, rec.Body)
	}
	return fmt.Sprintf("%d %s", rec.Code, out.Error.Code)
}

func TestExtensionServices(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	staging, err := st.CreateEnvironment(ctx, f.project.ID, "staging", &f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET triggered_by = NULL, source = $2, live_at = now() WHERE id = $1`, f.old.ID,
		`{"commit":"abc123","message":"Fix the cart\n\nCo-written with someone@example.com","authorName":"dev@example.com"}`)
	f.exec(t, `UPDATE deployments SET triggered_by = $2, change_message = 'Asked by boss@example.com' WHERE id = $1`, f.new.ID, f.owner.ID)

	var got []extensionService
	raw := f.as(t, f.ext, "GET", "/services", nil, &got).Body.String()
	if len(got) != 4 {
		t.Fatalf("services: %s", raw)
	}
	web := got[slices.IndexFunc(got, func(s extensionService) bool { return s.ID == f.service.ID && s.Environment.ID == f.env.ID })]
	if web.Name != "web" || web.Project.Name != "Shop" || !web.Environment.Production || web.Kind != "app" || web.State != isOnline && web.State != isUnknown ||
		!slices.Equal(web.Addresses, []string{f.s.openURL(visitDomain)}) || web.Deployment == nil || web.Deployment.ID != f.new.ID || web.Deployment.By != "Owner" || web.Deployment.Message != "Asked by" {
		t.Errorf("web: %+v %+v", web, web.Deployment)
	}
	for _, s := range got {
		if s.Environment.ID == staging.ID && (s.Environment.Production || s.Deployment != nil || s.State != isNone || s.Addresses == nil) {
			t.Errorf("staging: %+v", s)
		}
	}
	for _, secret := range []string{"tr0ub4dor", "@example.com", "shop:1", "private", f.other.ID.String()} {
		if strings.Contains(raw, secret) {
			t.Errorf("%q is in %s", secret, raw)
		}
	}

	var deps []extensionDeployment
	raw = f.as(t, f.ext, "GET", "/deployments", nil, &deps).Body.String()
	if len(deps) != 2 || deps[0].ID != f.new.ID || deps[1].Commit != "abc123" || deps[1].Message != "Fix the cart" || deps[1].By != "" || deps[1].ActiveAt == nil || strings.Contains(raw, "example.com") {
		t.Errorf("deployments: %s", raw)
	}
	if f.as(t, f.ext, "GET", "/deployments?limit=1&service="+f.service.ID.String()+"&environment="+f.env.ID.String(), nil, &deps); len(deps) != 1 || deps[0].ID != f.new.ID {
		t.Errorf("the newest: %+v", deps)
	}
	if f.as(t, f.ext, "GET", "/deployments?service="+f.db.ID.String(), nil, &deps); len(deps) != 0 {
		t.Errorf("of the database: %+v", deps)
	}
	// Another project's does not exist, like what never did.
	never := f.as(t, f.ext, "GET", "/deployments?service="+uuid.NewString(), nil, nil)
	for _, q := range []string{"service=" + f.hidden.ID.String(), "environment=" + f.otherEnv.ID.String(), "service=x", "service=" + f.service.ID.String() + "&environment=" + f.otherEnv.ID.String()} {
		if rec := f.as(t, f.ext, "GET", "/deployments?"+q, nil, nil); rec.Code != 404 || rec.Body.String() != never.Body.String() {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	// One that is taken away is gone with the next call.
	f.exec(t, `DELETE FROM extension_projects WHERE extension_id = $1`, f.ext)
	if raw := f.as(t, f.ext, "GET", "/services", nil, &got).Body.String(); strings.TrimSpace(raw) != "[]" {
		t.Errorf("without a project: %s", raw)
	}
}

func (f *permFixture) line(service, env, dep uuid.UUID, at time.Time, text string) protocol.ShippedLog {
	return protocol.ShippedLog{TS: at, ServiceID: service.String(), EnvironmentID: env.String(), DeploymentID: dep.String(), Replica: "r1", Stream: "stdout", Line: text}
}

// write runs the one writer there is until the test ends.
func (f *permFixture) write(t *testing.T) func(lines ...protocol.ShippedLog) {
	// As long as a server's: a busy store drops what the queue has no room for.
	f.s.logQueue, f.s.logFlush = make(chan []protocol.ShippedLog, 1000), 5*time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.s.runLogWriter(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	return func(lines ...protocol.ShippedLog) { f.s.ingestLogs(lines) }
}

// Every line once, whatever its time: late ones, many of the same time, and among another project's.
func TestExtensionLogsLoseNothing(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ship := f.write(t)
	const lines = 1500
	now := time.Now().Truncate(time.Second)
	go func() {
		for i := 0; i < lines; i += 10 {
			var batch []protocol.ShippedLog
			for j := i; j < i+10; j++ {
				at := now // the same for most
				if j%7 == 0 {
					at = now.Add(-time.Duration(j) * time.Minute) // a server that was away
				}
				batch = append(batch, f.line(f.service.ID, f.env.ID, f.old.ID, at, fmt.Sprintf("line %d", j)), f.line(f.hidden.ID, f.otherEnv.ID, uuid.New(), at, "a diary"))
			}
			ship(batch...)
			time.Sleep(time.Millisecond)
		}
	}()
	seen := map[string]int{}
	cursor := "start"
	for until := time.Now().Add(20 * time.Second); len(seen) < lines && time.Now().Before(until); {
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?limit=37&wait=1&after="+cursor, nil, &page)
		if len(page.Lines) > 37 || !slices.IsSortedFunc(page.Lines, func(a, b extensionLogLine) int { return a.At.Compare(b.At) }) {
			t.Fatalf("a page of %d, or not by time", len(page.Lines))
		}
		for _, l := range page.Lines {
			seen[l.Text]++
		}
		cursor = page.Cursor
	}
	if len(seen) != lines || seen["a diary"] > 0 {
		t.Errorf("%d of %d lines, %d of a diary", len(seen), lines, seen["a diary"])
	}
	for l, n := range seen {
		if n != 1 {
			t.Errorf("%s came %d times", l, n)
		}
	}
}

// A backup of the installation that is put back has older lines, and what is printed since takes the numbers of
// those it does not have. A cursor from before goes on there: nothing is skipped, and nothing comes twice.
func TestExtensionLogsAfterABackupWasPutBack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	start := func() {
		t.Helper()
		if err := f.s.beginLogLife(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	start()
	ship := f.write(t)
	stored := func(n int) {
		t.Helper()
		waitFor(t, func() (all bool) {
			if err := f.s.store.db.QueryRow(t.Context(), `SELECT count(*) = $1 FROM service_logs`, n).Scan(&all); err != nil {
				t.Fatal(err)
			}
			return all
		})
	}
	say := func(texts ...string) {
		for _, text := range texts {
			ship(f.line(f.service.ID, f.env.ID, f.old.ID, time.Now(), text))
		}
	}
	read := func(cursor string) (string, []string) {
		t.Helper()
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?after="+cursor, nil, &page)
		out := []string{}
		for _, l := range page.Lines {
			out = append(out, l.Text)
		}
		return page.Cursor, out
	}
	// What pg_restore --clean leaves: the table made again, and the lines and the counter of the dump.
	putBack := func(upTo int64) {
		t.Helper()
		f.exec(t, `ALTER TABLE service_logs RENAME TO before`)
		f.exec(t, `ALTER SEQUENCE service_logs_id_seq RENAME TO before_id_seq`)
		f.exec(t, `CREATE TABLE service_logs (LIKE before INCLUDING ALL)`)
		f.exec(t, `INSERT INTO service_logs OVERRIDING SYSTEM VALUE SELECT * FROM before WHERE id <= $1`, upTo)
		f.exec(t, `SELECT setval('service_logs_id_seq', $1)`, upTo)
		f.exec(t, `DROP TABLE before`)
	}

	say("one", "two", "three", "four")
	stored(4)
	early, _ := read("start&limit=1")
	cursor, got := read("start")
	if len(got) != 4 {
		t.Fatalf("read %v", got)
	}
	start() // the same database: a restart changes nothing
	if _, got := read(cursor); len(got) != 0 {
		t.Errorf("after a restart it reads %v again", got)
	}

	putBack(2)
	start()
	say("after 1", "after 2", "after 3")
	stored(5)
	if _, got := read(cursor); !slices.Equal(got, []string{"after 1", "after 2", "after 3"}) {
		t.Errorf("a cursor of the lines that are gone goes on with %v", got)
	}
	if _, got := read(early); !slices.Equal(got, []string{"two", "after 1", "after 2", "after 3"}) {
		t.Errorf("a cursor of a line that is still there goes on with %v", got)
	}
	// Away through two of them.
	putBack(4)
	start()
	say("later")
	stored(5)
	if _, got := read(cursor); !slices.Equal(got, []string{"after 1", "after 2", "later"}) {
		t.Errorf("a cursor from two backups ago goes on with %v", got)
	}
}

func TestExtensionLogsWait(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ship := f.write(t)
	ship(f.line(f.service.ID, f.env.ID, f.old.ID, time.Now(), "before"))
	waitFor(t, func() bool {
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?after=start", nil, &page)
		return len(page.Lines) == 1 && page.Lines[0].Text == "before" && *page.Lines[0].Deployment == f.old.ID
	})
	var now extensionLogPage
	if f.as(t, f.ext, "GET", "/logs", nil, &now); len(now.Lines) != 0 || now.Lines == nil {
		t.Fatalf("it begins now: %+v", now)
	}
	got := make(chan extensionLogPage, 1)
	go func() {
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?wait=20&after="+now.Cursor, nil, &page)
		got <- page
	}()
	time.Sleep(200 * time.Millisecond)
	if n := f.s.store.db.Stat().AcquiredConns(); n != 0 {
		t.Errorf("%d connections are held while it waits", n)
	}
	ship(f.line(f.hidden.ID, f.otherEnv.ID, uuid.New(), time.Now(), "a diary")) // wakes it, and is not for it
	time.Sleep(100 * time.Millisecond)
	select {
	case page := <-got:
		t.Fatalf("answered with %+v", page)
	default:
	}
	began := time.Now()
	ship(f.line(f.service.ID, f.env.ID, f.old.ID, time.Now().Add(-time.Hour), "late"))
	if page := <-got; len(page.Lines) != 1 || page.Lines[0].Text != "late" || time.Since(began) > 5*time.Second {
		t.Errorf("after %s: %+v", time.Since(began), page)
	}

	// A quiet second ends with a cursor that is further on than the others' lines.
	var quiet extensionLogPage
	f.as(t, f.ext, "GET", "/logs?wait=1&after="+now.Cursor+"&limit=1", nil, &quiet)
	f.as(t, f.ext, "GET", "/logs?after="+quiet.Cursor, nil, &quiet)
	if len(quiet.Lines) != 0 {
		t.Errorf("twice: %+v", quiet)
	}
	for _, q := range []string{"after=x", "after=-1", "after=5-", "after=-a", "limit=x", "wait=-2"} {
		if got := refusal(t, f.as(t, f.ext, "GET", "/logs?"+q, nil, nil)); got != "422 invalid" {
			t.Errorf("%s: %s", q, got)
		}
	}
	// A cursor from before a backup was put back.
	var again extensionLogPage
	if f.as(t, f.ext, "GET", "/logs?after=999999999", nil, &again); len(again.Lines) != 2 {
		t.Errorf("a cursor from the future: %+v", again)
	}
	f.exec(t, `UPDATE extensions SET permissions = '{services}' WHERE id = $1`, f.ext)
	if f.as(t, f.ext, "GET", "/logs?after=start", nil, &again); len(again.Lines) != 0 {
		t.Errorf("without the permission: %+v", again)
	}
}

func TestExtensionLogsHideSecrets(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(st.UpsertVariablesSealing(ctx, f.project.ID, f.env.ID, &f.service.ID, map[string]string{
		"SIGNED": "zebra9", "SHORT_TOKEN": "abc12", "STRIPE_KEY": "correct-horse-battery", "GREETING": "hello-world",
		"DATABASE_URL": "postgres://app:${{" + f.db.Slug + ".POSTGRES_PASSWORD}}@db/app", "SPANNING_SECRET": `alpha beta=gamma-delta`,
	}, nil, []string{"SIGNED"}))
	if rec := f.as(t, f.ext, "PUT", "/variables/"+f.service.ID.String()+"/"+f.env.ID.String()+"/SENTRY_DSN", map[string]string{"value": "ingest-me-here"}, nil); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	deploy := func() Deployment {
		t.Helper()
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
		check(st.CreateDeployment(ctx, &d))
		env, _, err := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, &d.ID)
		check(err)
		check(st.SetDeploymentEnv(ctx, d.ID, env))
		check(f.s.recordVariables(ctx, d))
		return d
	}
	first := deploy()
	ship := f.write(t)
	cursor := "start"
	next := func(dep uuid.UUID, text string) extensionLogLine {
		t.Helper()
		ship(f.line(f.service.ID, f.env.ID, dep, time.Now(), text))
		var page extensionLogPage
		f.as(t, f.ext, "GET", "/logs?wait=10&after="+cursor, nil, &page)
		if len(page.Lines) != 1 {
			t.Fatalf("%q: %d lines", text, len(page.Lines))
		}
		cursor = page.Cursor
		return page.Lines[0]
	}
	for _, c := range [][2]string{
		{"charge with correct-horse-battery failed", "charge with ${STRIPE_KEY} failed"},
		{"sealed zebra9 and short abc12", "sealed ${SIGNED} and short abc12"},
		{"hello-world", "hello-world"},
		{"sends to ingest-me-here", "sends to ${SENTRY_DSN}"},
	} {
		if got := next(first.ID, c[0]).Text; got != c[1] {
			t.Errorf("%q became %q, not %q", c[0], got, c[1])
		}
	}
	if got := next(first.ID, "cannot reach postgres://app:tr0ub4dor-and-3@db/app").Text; strings.Contains(got, "tr0ub4dor") {
		t.Errorf("a password: %q", got)
	}
	l := next(first.ID, `{"level":"error","msg":"no","auth":{"list":["Bearer correct-horse-battery"]},"id":1234567890123456,"zebra9":1}`)
	raw, _ := json.Marshal(l.Fields)
	if l.Text != "no" || l.Level != "error" || strings.Contains(string(raw), "horse") || strings.Contains(string(raw), "zebra9") || !strings.Contains(string(raw), "1234567890123456") {
		t.Errorf("fields: %q %s", l.Text, raw)
	}
	// One that can be put together again from the message and a field.
	if l := next(first.ID, `{"msg":"alpha","beta":"gamma-delta"}`); l.Fields != nil || l.Text != "${SPANNING_SECRET}" {
		t.Errorf("across fields: %+v", l)
	}

	// A new value counts at once, and the one before it is still a secret of the lines printed with it.
	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, &f.service.ID, map[string]string{"STRIPE_KEY": "purple-monkey-dishwasher"}, nil))
	if got := next(first.ID, "correct-horse-battery purple-monkey-dishwasher").Text; got != "${STRIPE_KEY} ${STRIPE_KEY}" {
		t.Errorf("after a change: %q", got)
	}
	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, &f.service.ID, nil, []string{"SIGNED"}))
	f.exec(t, `DELETE FROM extension_variables`)
	if got := next(first.ID, "zebra9 ingest-me-here").Text; got != "${SIGNED} ${SENTRY_DSN}" {
		t.Errorf("after both were removed: %q", got)
	}
}

func (f *permFixture) needs(t *testing.T, admin bool) []Need {
	t.Helper()
	if err := f.s.collectNeeds(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows := f.s.needs.latest().listFor(needsViewer{user: f.owner.ID, admin: admin, projects: map[uuid.UUID]string{f.project.ID: "owner"}}, time.Now()).Rows
	return slices.DeleteFunc(rows, func(n Need) bool { return !strings.HasPrefix(n.ID, "extension") })
}

func TestExtensionNeeds(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	f.s.cfg.AllowPrivateDestinations, f.s.outbound = true, netguard.Client(5*time.Second, true, false)
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	relay := &fakeRelay{t: t, key: key}
	rs := httptest.NewServer(relay)
	defer rs.Close()
	code := pairingCode()
	if err := f.s.store.createDevicePairing(ctx, f.owner.ID, hashToken(code), nil); err != nil {
		t.Fatal(err)
	}
	tok, hash := newToken(tokenPrefix)
	_, device, err := f.s.store.pairDevice(ctx, hashToken(code), hash, tok[:8], "Phone", "iPhone")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.store.savePhoneSubscription(ctx, phoneSubscription{DeviceID: device, UserID: f.owner.ID, RelayURL: rs.URL, grant: "g", PublicKey: key.PublicKey().Bytes(), Events: defaultPhoneEvents()}); err != nil {
		t.Fatal(err)
	}
	put := func(key string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return f.as(t, f.ext, "PUT", "/needs/"+key, body, nil)
	}
	line := map[string]any{"rank": "broken", "title": "Checkout fails", "detail": "412 people saw it.", "page": "issue-7", "project": f.project.ID}
	if rec := put("a", line); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	waitFor(t, func() bool { return len(relay.received()) == 1 })
	p := relay.received()[0]
	if p.Type != EventExtensionNotice || p.Title != "Errors" || p.Body != "Checkout fails. 412 people saw it." || p.Severity != "critical" || p.Extension == nil || *p.Extension != f.ext || p.Page != "issue-7" {
		t.Errorf("the phone got %+v", p)
	}
	rows := f.needs(t, true)
	if len(rows) != 1 || rows[0].Where != "Shop · Errors" || rows[0].Title != "Checkout fails" || rows[0].Rank != needBroken || rows[0].Snoozable || rows[0].Action.Place != "extension" ||
		*rows[0].Action.ExtensionID != f.ext || !strings.HasSuffix(rows[0].Action.URL, "/settings/extensions/"+f.ext.String()+"/issue-7") {
		t.Errorf("rows: %+v", rows)
	}
	if rows := f.needs(t, false); len(rows) != 0 {
		t.Errorf("somebody who does not administer sees %+v", rows)
	}

	// Other words for the same line say nothing again.
	put("a", map[string]any{"rank": "waiting", "title": "Checkout failed"})
	if rows := f.needs(t, true); len(rows) != 1 || rows[0].Title != "Checkout failed" || rows[0].Where != "Errors" || !rows[0].Snoozable || rows[0].Action.Page != "home" {
		t.Errorf("rows: %+v", rows)
	}
	put("b", map[string]any{"rank": "waiting", "title": "Two"})
	put("c", map[string]any{"rank": "waiting", "title": "Three"})
	rec := put("d", map[string]any{"rank": "waiting", "title": "Four"})
	if got := refusal(t, rec); got != "429 limit" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("a fourth: %s", got)
	}
	// Two more notices today, then silence; the lines still come.
	for i := range 4 {
		f.as(t, f.ext, "DELETE", "/needs/c", nil, nil)
		if rec := put("c", map[string]any{"rank": "waiting", "title": fmt.Sprint("Again ", i)}); rec.Code != 204 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	waitFor(t, func() bool { return len(relay.received()) == extensionNotifies })
	time.Sleep(200 * time.Millisecond)
	if n := len(relay.received()); n != extensionNotifies {
		t.Errorf("%d notifications", n)
	}
	if rows := f.needs(t, true); len(rows) != 3 {
		t.Errorf("%d rows", len(rows))
	}

	for _, c := range []struct {
		key  string
		body map[string]any
		want string
	}{
		{"a", map[string]any{"rank": "idea", "title": "x"}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": " "}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": strings.Repeat("é", 81)}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": "x", "detail": strings.Repeat("x", 161)}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": "two\nlines"}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": "x", "page": "../x"}, "422 invalid"},
		{"A%20b", map[string]any{"rank": "broken", "title": "x"}, "422 invalid"},
		{"a", map[string]any{"rank": "broken", "title": "x", "project": f.other.ID}, "404 not-found"},
	} {
		if got := refusal(t, put(c.key, c.body)); got != c.want {
			t.Errorf("%s %v: %s", c.key, c.body, got)
		}
	}
	f.exec(t, `UPDATE extensions SET state = 'leaving'`)
	if got := refusal(t, put("a", line)); got != "409 leaving" || len(f.needs(t, true)) != 0 {
		t.Errorf("while it leaves: %s", got)
	}
	f.exec(t, `DELETE FROM extensions`)
	if rows := f.needs(t, true); len(rows) != 0 {
		t.Errorf("after it left: %+v", rows)
	}
}

// A message in a chat calls nobody and hides no address, whatever an extension writes.
func TestExtensionNoticeInChat(t *testing.T) {
	ev := &Event{Type: EventExtensionNotice, Message: "Errors: <!channel> <https://bad.example|Servera> @everyone", Extension: map[string]any{"rank": needWaiting}}
	if got := string(webhookBody("slack", ev)); strings.Contains(got, `\u003c!channel`) || strings.Contains(got, "<!channel") {
		t.Error(got)
	}
	if got := string(webhookBody("discord", ev)); !strings.Contains(got, `"allowed_mentions":{"parse":[]}`) {
		t.Error(got)
	}
}

func TestExtensionFallsSilent(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	f.exec(t, `UPDATE deployments SET live_at = now() - interval '1 day'`)
	f.exec(t, `UPDATE deployments SET status = 'cancelled' WHERE id = $1`, f.new.ID)
	f.exec(t, `UPDATE extensions SET project_id = $1, environment_id = $2, service_id = $3, installed_at = now() - interval '1 day', heard_at = now() - interval '11 minutes'`, f.project.ID, f.env.ID, f.service.ID)
	f.agent(t, "1", withPageCheck, nil, same)
	f.s.startedAt = time.Now()
	if rows := f.needs(t, true); len(rows) != 0 {
		t.Errorf("the control plane itself just started: %+v", rows)
	}
	f.s.startedAt = time.Now().Add(-time.Hour)
	rows := f.needs(t, true)
	if len(rows) != 1 || rows[0].Title != "Errors was last heard from" || rows[0].At == nil || rows[0].Rank != needWaiting || rows[0].Action.Page != "home" {
		t.Fatalf("silent: %+v", rows)
	}
	if rows := f.needs(t, false); len(rows) != 0 {
		t.Errorf("for administrators only: %+v", rows)
	}
	for _, c := range [][2]string{
		{`UPDATE extensions SET heard_at = now()`, `UPDATE extensions SET heard_at = now() - interval '11 minutes'`},
		{`UPDATE extensions SET development = true`, `UPDATE extensions SET development = false`},
		{`UPDATE deployments SET live_at = now()`, `UPDATE deployments SET live_at = now() - interval '1 day'`}, // it starts just now
		{`UPDATE deployments SET status = 'removed'`, `UPDATE deployments SET status = 'active' WHERE id = '` + f.old.ID.String() + `'`},
	} {
		f.exec(t, c[0])
		if rows := f.needs(t, true); len(rows) != 0 {
			t.Errorf("%s: %+v", c[0], rows)
		}
		f.exec(t, c[1])
		if rows := f.needs(t, true); len(rows) != 1 {
			t.Errorf("%s: %+v", c[1], rows)
		}
	}
}

func TestExtensionVariables(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, st := t.Context(), f.s.store
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := func(sv, env uuid.UUID, name string) string {
		return "/variables/" + sv.String() + "/" + env.String() + "/" + name
	}
	dsn := path(f.service.ID, f.env.ID, "SENTRY_DSN")
	const value = "https://key@errors.example.com/${{Postgres.POSTGRES_PASSWORD}}"
	if rec := f.as(t, f.ext, "PUT", dsn, map[string]string{"value": value}, nil); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var enc []byte
	check(st.db.QueryRow(ctx, `SELECT value_enc FROM extension_variables`).Scan(&enc))
	if bytes.Contains(enc, []byte("errors.example.com")) {
		t.Error("the value is not sealed")
	}

	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, nil, map[string]string{"SHARED": "x"}, nil))
	other := f.extension(t, "Tripwire", f.project.ID)
	for _, c := range []struct {
		who  uuid.UUID
		path string
		want string
	}{
		{f.ext, path(f.db.ID, f.env.ID, "SENTRY_DSN"), "409 database"},
		{f.ext, path(f.service.ID, f.env.ID, "OTHER"), "409 not-yours"},
		{f.ext, path(f.service.ID, f.env.ID, "PORT"), "409 not-yours"},
		{f.ext, path(f.service.ID, f.env.ID, "SERVERA_X"), "409 not-yours"},
		{f.ext, path(f.service.ID, f.env.ID, "NODE_OPTIONS"), "409 not-yours"},
		{f.ext, path(f.service.ID, f.env.ID, "SHARED"), "409 taken"},
		{other, dsn, "409 taken"},
		{f.ext, path(f.hidden.ID, f.otherEnv.ID, "SENTRY_DSN"), "404 not-found"},
		{f.ext, path(f.service.ID, f.otherEnv.ID, "SENTRY_DSN"), "404 not-found"},
	} {
		if got := refusal(t, f.as(t, c.who, "PUT", c.path, map[string]string{"value": "v"}, nil)); got != c.want {
			t.Errorf("%s: %s, not %s", c.path, got, c.want)
		}
	}
	if got := refusal(t, f.as(t, f.ext, "PUT", dsn, map[string]string{}, nil)); got != "422 invalid" {
		t.Errorf("without a value: %s", got)
	}
	if rec := f.as(t, other, "DELETE", dsn, nil, nil); rec.Code != 204 {
		t.Errorf("another's is not there to delete: %d", rec.Code)
	}

	live := func() bool {
		t.Helper()
		var rows []extensionVariableRow
		f.as(t, f.ext, "GET", "/variables", nil, &rows)
		if len(rows) != 1 || rows[0].Name != "SENTRY_DSN" || rows[0].Service != f.service.ID {
			t.Fatalf("its variables: %+v", rows)
		}
		return rows[0].Live
	}
	deploy := func() map[string]string {
		t.Helper()
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &f.node.ID, Trigger: "manual", Config: f.old.Config}
		check(st.CreateDeployment(ctx, &d))
		env, _, err := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, &d.ID)
		check(err)
		check(st.SetDeploymentEnv(ctx, d.ID, env))
		check(f.s.recordVariables(ctx, d))
		f.exec(t, `UPDATE deployments SET status = 'removed' WHERE service_id = $1 AND id <> $2`, f.service.ID, d.ID)
		check(st.SetDeploymentStatus(ctx, d.ID, StatusActive, ""))
		f.s.emitDeployment(d, EventDeploymentSucceeded, "")
		return env
	}
	if live() {
		t.Error("it runs already")
	}
	line := f.s.extensions.line(f.ext)
	told := func() uint64 { line.mu.Lock(); defer line.mu.Unlock(); return line.changed[topicVariables] }
	before := told()
	if env := deploy(); env["SENTRY_DSN"] != value { // as it is: a reference in it would read what it may not
		t.Errorf("the service got %q", env["SENTRY_DSN"])
	}
	waitFor(t, func() bool { return told() > before })
	if !live() {
		t.Error("it does not run")
	}
	f.as(t, f.ext, "PUT", dsn, map[string]string{"value": "another"}, nil)
	if live() {
		t.Error("another value runs already")
	}
	// It is no change that waits for a deployment, and is named apart.
	changes, _, err := f.s.serviceChanges(ctx, f.service, f.env.ID)
	check(err)
	if len(changes.Variables)+len(changes.Shared)+len(changes.Settings) > 0 {
		t.Errorf("changes: %+v", changes)
	}
	read := func() (out serviceVariables, raw string) {
		t.Helper()
		code, raw := f.call(t, "GET", "/services/"+f.service.ID.String()+"/variables?environment="+f.env.ID.String(), nil)
		if err := json.Unmarshal([]byte(raw), &out); err != nil || code != 200 {
			t.Fatalf("%d %s", code, raw)
		}
		return out, raw
	}
	vars, raw := read()
	if len(vars.Extensions) != 1 || vars.Extensions[0] != (serviceExtensionVariable{"SENTRY_DSN", "Errors", f.ext, false}) || strings.Contains(raw, "another") ||
		vars.Resolved["SENTRY_DSN"] != "" || slices.Contains(vars.Provided, "SENTRY_DSN") || slices.Contains(vars.Sealed, "SENTRY_DSN") {
		t.Errorf("variables: %s", raw)
	}
	if _, raw := f.call(t, "GET", "/projects/"+f.project.ID.String()+"/references?environment="+f.env.ID.String(), nil); !strings.Contains(raw, "POSTGRES_PASSWORD") || strings.Contains(raw, "SENTRY_DSN") {
		t.Errorf("references: %s", raw)
	}
	// What the first visit may not show is a secret; the address of an extension belongs into a page.
	names, err := f.s.secretNames(ctx, f.service, f.env.ID, map[string]string{"SENTRY_DSN": "another"})
	if err != nil || len(names) != 0 {
		t.Errorf("secret: %v %v", names, err)
	}
	// Nobody reaches it by a reference.
	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, &f.service.ID, map[string]string{"COPY": "${{SENTRY_DSN}}"}, nil))
	if env, warnings, _ := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil); env["COPY"] != "" || len(warnings) != 1 {
		t.Errorf("a reference: %q %v", env["COPY"], warnings)
	}
	// A copy of the environment, as a preview is, does not take it along.
	preview, err := st.CreateEnvironment(ctx, f.project.ID, "pr-7", &f.env.ID)
	check(err)
	if env, _, _ := f.s.ResolvedEnv(ctx, f.project.ID, preview.ID, f.service.ID, nil); env["SENTRY_DSN"] != "" || env["SHARED"] != "x" {
		t.Errorf("a preview: %v", env)
	}
	// Without the project it adds nothing.
	f.exec(t, `DELETE FROM extension_projects WHERE extension_id = $1`, f.ext)
	if env, _, _ := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil); env["SENTRY_DSN"] != "" {
		t.Error("a project that was taken away still gets it")
	}
	f.exec(t, `INSERT INTO extension_projects VALUES ($1, $2)`, f.ext, f.project.ID)

	// A person's own wins.
	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, &f.service.ID, map[string]string{"SENTRY_DSN": "mine"}, []string{"COPY"}))
	if env := deploy(); env["SENTRY_DSN"] != "mine" {
		t.Errorf("a person's: %q", env["SENTRY_DSN"])
	}
	if vars, _ := read(); len(vars.Extensions) != 0 || live() {
		t.Errorf("under a person's: %+v", vars.Extensions)
	}
	if got := refusal(t, f.as(t, f.ext, "PUT", dsn, map[string]string{"value": "v"}, nil)); got != "409 taken" {
		t.Errorf("over a person's: %s", got)
	}
	check(st.UpsertVariables(ctx, f.project.ID, f.env.ID, &f.service.ID, nil, []string{"SENTRY_DSN"}))
	if env := deploy(); env["SENTRY_DSN"] != "another" {
		t.Errorf("without a person's: %q", env["SENTRY_DSN"])
	}

	// They leave with it.
	f.exec(t, `UPDATE extensions SET state = 'leaving' WHERE id = $1`, f.ext)
	if got := refusal(t, f.as(t, f.ext, "PUT", dsn, map[string]string{"value": "v"}, nil)); got != "409 leaving" {
		t.Errorf("while it leaves: %s", got)
	}
	f.exec(t, `DELETE FROM extensions WHERE id = $1`, f.ext)
	if env := deploy(); env["SENTRY_DSN"] != "" {
		t.Error("it is still there after the extension left")
	}
}
