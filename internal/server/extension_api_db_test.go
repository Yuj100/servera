package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const lampFile = `
x-servera:
  name: Night Lamp
  extension:
    contract: 1
    level: 1
    version: 1.0.0
    about: Turns the light on.
    permissions: [services, needs]
    links: [lamp.example.com]
services:
  app:
    image: ghcr.io/someone/night-lamp:1
`

const lampPage = `{"state":{"is":"fine","text":"On"},"main":"dim","blocks":[{"id":"rooms","kind":"rows","title":"Rooms","rows":[
	{"id":"hall","title":"Hall","menu":["name"]}]}],
	"actions":{"dim":{"label":"Dim"},"name":{"label":"Rename","fields":[{"id":"name","kind":"text","label":"Name","required":true,"max":10}]}}}`

// extensionFixture is an extension in development with one project, and one that is installed.
type extensionFixture struct {
	*askFixture
	id      uuid.UUID // the one in development
	token   string
	lodger  uuid.UUID // the installed one
	inside  string    // the token of its deployment
	insider http.Handler
	other   Project // which neither was given
}

func newExtensionFixture(t *testing.T) *extensionFixture {
	t.Helper()
	f := &extensionFixture{askFixture: newAskFixture(t)}
	f.insider = f.s.extensionInside()
	var out developExtensionResponse
	f.read(t, f.call(t, f.session, http.MethodPost, "/extensions/development", f.develop(lampFile, f.project.ID)), http.StatusCreated, &out)
	f.id, f.token = out.Extension.ID, out.Token
	var err error
	if f.other, _, err = f.store.CreateProject(t.Context(), f.project.WorkspaceID, "Secret Plans", ""); err != nil {
		t.Fatal(err)
	}
	// Installed: what the part that installs writes, with the fixture's running service as its container.
	f.lodger = uuid.New()
	f.exec(t, `INSERT INTO extensions (id, name, contract, level, permissions, source, service_id, environment_id) VALUES ($1,'Lodger',1,1,'{logs}','https://github.com/someone/lodger/compose.yaml',$2,$3)`,
		f.lodger, f.service.ID, f.env.ID)
	if f.inside, err = f.store.newExtensionToken(t.Context(), f.lodger, &f.deployment.ID, nil); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *extensionFixture) develop(file string, projects ...uuid.UUID) string {
	b, _ := json.Marshal(developExtensionRequest{Compose: file, Projects: projects})
	return string(b)
}

func (f *extensionFixture) read(t *testing.T, a answer, code int, into any) {
	t.Helper()
	if a.code != code {
		t.Fatalf("got %d, want %d: %s", a.code, code, a.body)
	}
	if into != nil {
		if err := json.Unmarshal([]byte(a.body), into); err != nil {
			t.Fatalf("%v: %s", err, a.body)
		}
	}
}

// ext is a call of the extension in development.
func (f *extensionFixture) ext(t *testing.T, method, path, body string) answer {
	t.Helper()
	return serveExtension(t.Context(), f.mux, f.token, method, "/api/ext/v1"+path, body)
}

func serveExtension(ctx context.Context, mux http.Handler, token, method, path, body string) answer {
	r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return answer{code: w.Code, body: w.Body.String(), question: w.Header().Get("Retry-After")}
}

func (f *extensionFixture) next(t *testing.T, after string, wait int) extensionNextAnswer {
	t.Helper()
	var out extensionNextAnswer
	f.read(t, f.ext(t, http.MethodPost, "/next", fmt.Sprintf(`{"after":%q,"wait":%d}`, after, wait)), http.StatusOK, &out)
	return out
}

// waiting starts a /next that waits, and returns when it does.
func (f *extensionFixture) waiting(t *testing.T, after string) <-chan extensionNextAnswer {
	t.Helper()
	got := make(chan extensionNextAnswer, 1)
	l := f.s.extensions.line(f.id)
	l.mu.Lock()
	before := l.turn
	l.mu.Unlock()
	ctx := t.Context()
	go func() {
		var out extensionNextAnswer
		a := serveExtension(ctx, f.mux, f.token, http.MethodPost, "/api/ext/v1/next", fmt.Sprintf(`{"after":%q,"wait":20}`, after))
		_ = json.Unmarshal([]byte(a.body), &out)
		got <- out
	}()
	soon(t, "the call waits", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.turn != nil && l.turn != before
	})
	return got
}

func heardFrom[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case v := <-from:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
		panic("unreachable")
	}
}

// The token of an extension opens the routes for extensions and nothing else: not one route of the API, no
// stream, and none of the doors for agents and servers. No other credential opens those.
func TestExtensionTokenOpensNothingElse(t *testing.T) {
	f := newExtensionFixture(t)
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusOK {
		t.Fatalf("its own door: %d %s", a.code, a.body)
	}
	if a := serveExtension(t.Context(), f.insider, f.inside, http.MethodGet, "/v1/", ""); a.code != http.StatusOK {
		t.Fatalf("the door inside: %d %s", a.code, a.body)
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	walked := 0
	err := chi.Walk(f.mux.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(pattern, extensionDoor) {
			return nil
		}
		path := param.ReplaceAllString(pattern, f.service.ID.String())
		for name, token := range map[string]string{"in development": f.token, "installed": f.inside} {
			walked++
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			a := serveExtension(ctx, f.mux, token, method, path, `{}`)
			cancel()
			if a.code != http.StatusUnauthorized {
				t.Errorf("%s %s with the token of an extension %s: %d %s", method, pattern, name, a.code, a.body)
			}
		}
		return nil
	})
	if err != nil || walked < 2*len(declaredRoutes) {
		t.Fatalf("walked %d routes: %v", walked, err)
	}
	for _, rt := range extensionRoutes {
		path := param.ReplaceAllString(rt.Path, f.id.String())
		for name, token := range map[string]string{"an API token": f.free, "a paired app": f.phone, "a session as a token": f.session, "no token": "", "a made-up one": extensionTokenPrefix + "x"} {
			for door, a := range map[string]answer{
				"outside": serveExtension(t.Context(), f.mux, token, rt.Method, "/api/ext/v1"+path, `{}`),
				"inside":  serveExtension(t.Context(), f.insider, token, rt.Method, "/v1"+path, `{}`),
			} {
				if a.code != http.StatusUnauthorized {
					t.Errorf("%s %s %s with %s: %d %s", rt.Method, rt.Path, door, name, a.code, a.body)
				}
			}
		}
		// Each token has its own door.
		if a := serveExtension(t.Context(), f.mux, f.inside, rt.Method, "/api/ext/v1"+path, `{}`); a.code != http.StatusUnauthorized {
			t.Errorf("%s %s outside with an installed token: %d", rt.Method, rt.Path, a.code)
		}
		if a := serveExtension(t.Context(), f.insider, f.token, rt.Method, "/v1"+path, `{}`); a.code != http.StatusUnauthorized {
			t.Errorf("%s %s inside with a development token: %d", rt.Method, rt.Path, a.code)
		}
	}
	// A session's cookie is no way in either.
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/ext/v1/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: f.session})
	w := httptest.NewRecorder()
	if f.mux.ServeHTTP(w, r); w.Code != http.StatusUnauthorized {
		t.Errorf("a session: %d", w.Code)
	}
}

// A token ends with its deployment, or at its end.
func TestExtensionTokenEnds(t *testing.T) {
	f := newExtensionFixture(t)
	works := func() bool {
		return serveExtension(t.Context(), f.insider, f.inside, http.MethodGet, "/v1", "").code == http.StatusOK
	}
	for status, want := range map[DeploymentStatus]bool{StatusQueued: true, StatusDeploying: true, StatusActive: true, StatusCrashed: true,
		StatusRemoved: false, StatusFailed: false, StatusCancelled: false} {
		f.exec(t, `UPDATE deployments SET status=$2 WHERE id=$1`, f.deployment.ID, status)
		if works() != want {
			t.Errorf("while its deployment is %s the token works: %v", status, !want)
		}
	}
	// It ends while a call waits: what is pressed then is not for that container any more.
	f.exec(t, `UPDATE deployments SET status='active' WHERE id=$1`, f.deployment.ID)
	l, ended, ctx := f.s.extensions.line(f.lodger), make(chan answer, 1), t.Context()
	go func() {
		ended <- serveExtension(ctx, f.insider, f.inside, http.MethodPost, "/v1/next", `{"after":"c_`+l.epoch+`_0"}`)
	}()
	soon(t, "the call waits", func() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.turn != nil })
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.deployment.ID)
	l.press(uuid.New(), nil)
	if a := heardFrom(t, ended); a.code != http.StatusUnauthorized || len(l.queue) != 1 {
		t.Errorf("a call that waited when its deployment ended: %d %s", a.code, a.body)
	}
	// This control plane stops while a call waits: that is no answer without words.
	f.exec(t, `UPDATE extensions SET permissions='{logs}' WHERE id=$1`, f.id)
	stopping, stop := context.WithCancel(t.Context())
	for path, body := range map[string]string{"/next": `{"after":"c_` + f.s.extensions.line(f.id).epoch + `_0"}`, "/logs?wait=20": ""} {
		method := map[bool]string{true: http.MethodGet, false: http.MethodPost}[body == ""]
		go func() { ended <- serveExtension(stopping, f.mux, f.token, method, "/api/ext/v1"+path, body) }()
	}
	time.Sleep(300 * time.Millisecond)
	stop()
	for range 2 {
		if a := heardFrom(t, ended); a.code != http.StatusServiceUnavailable || !strings.Contains(a.body, `"code":"stopping"`) {
			t.Errorf("a call that waited when this control plane stopped: %d %q", a.code, a.body)
		}
	}
	f.exec(t, `UPDATE extension_tokens SET expires_at=now() WHERE extension_id=$1`, f.id)
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusUnauthorized {
		t.Errorf("after its 30 days: %d", a.code)
	}
}

func TestExtensionPages(t *testing.T) {
	f := newExtensionFixture(t)
	changes := f.s.live.subscribe()
	defer f.s.live.unsubscribe(changes)
	told := func() (n int) {
		for {
			select {
			case c := <-changes:
				if c.Kind != "extension" || c.Action != extensionPageChanged || c.Target == nil || *c.Target != f.id {
					t.Errorf("told %+v", c)
				}
				n++
			default:
				return n
			}
		}
	}
	page := func(service, other uuid.UUID) string {
		return fmt.Sprintf(`{"blocks":[{"id":"a","kind":"rows","rows":[{"id":"1","title":{"service":%q},"opens":{"service":%q}},{"id":"2","title":{"project":%q},"opens":{"project":%q}},
			{"id":"3","title":"Page","opens":{"link":"https://lamp.example.com/x"}},{"id":"4","title":"Last","opens":{"deployment":%q}}]}]}`, service, service, other, other, f.deployment.ID)
	}
	f.read(t, f.ext(t, http.MethodPut, "/pages/home", page(f.service.ID, f.other.ID)), http.StatusNoContent, nil)
	if told() != 1 {
		t.Error("a new page was not told")
	}
	f.read(t, f.ext(t, http.MethodPut, "/pages/home", " "+page(f.service.ID, f.other.ID)), http.StatusNoContent, nil)
	if told() != 0 {
		t.Error("the same page was told again")
	}

	path := "/extensions/" + f.id.String() + "/pages/home"
	var view struct {
		Title  string
		Blocks []struct {
			Rows []struct {
				Title string
				Open  *struct{ ProjectID, EnvironmentID, ServiceID, DeploymentID *uuid.UUID }
			}
		}
	}
	f.read(t, f.call(t, f.free, http.MethodGet, path, ""), http.StatusOK, &view)
	rows := view.Blocks[0].Rows
	if view.Title != "Night Lamp" || rows[0].Title != "postgres" || rows[0].Open == nil || *rows[0].Open.ServiceID != f.service.ID || *rows[0].Open.EnvironmentID != f.env.ID {
		t.Errorf("a service it sees: %+v", view)
	}
	if rows[1].Title == f.other.Name || rows[1].Open != nil {
		t.Errorf("a project it was not given is on its page: %+v", rows[1])
	}
	if rows[3].Open == nil || *rows[3].Open.DeploymentID != f.deployment.ID || *rows[3].Open.ServiceID != f.service.ID {
		t.Errorf("a deployment: %+v", rows[3].Open)
	}

	// Asked again with its tag there is nothing to send, until a name on it changes.
	get := func(tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1"+path+"?level=1", nil)
		r.Header.Set("Authorization", "Bearer "+f.free)
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w
	}
	tag := get("").Header().Get("ETag")
	if again := get(tag); tag == "" || again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("the page the caller has: %d, tag %q", again.Code, tag)
	}
	f.exec(t, `UPDATE services SET name='orders' WHERE id=$1`, f.service.ID)
	if again := get(tag); again.Code != http.StatusOK || !strings.Contains(again.Body.String(), `"orders"`) {
		t.Errorf("after a rename: %d %s", again.Code, again.Body)
	}

	// What is wrong is said with its place, in the shape of this API.
	for body, want := range map[string]string{
		`{"blocks":[{"id":"a","kind":"rows","rows":[{"id":"1","title":"x","opens":{"link":"https://evil.example.com"}}]}]}`: `"path":"blocks[0].rows[0].opens.link"`,
		`{"blocks":[],"colour":"red"}`:                `"code":"page"`,
		`{"blocks":[]}` + strings.Repeat(" ", 64<<10): "at most 64 KB",
	} {
		if a := f.ext(t, http.MethodPut, "/pages/home", body); a.code != http.StatusUnprocessableEntity || !strings.Contains(a.body, want) || !strings.HasPrefix(a.body, `{"error":{`) {
			t.Errorf("%.60s: %d %s", body, a.code, a.body)
		}
	}
	for range 2 { // also where there is none
		f.read(t, f.ext(t, http.MethodDelete, "/pages/home", ""), http.StatusNoContent, nil)
	}
	if a := f.call(t, f.session, http.MethodGet, path, ""); a.code != http.StatusNotFound {
		t.Errorf("a page that was deleted: %d", a.code)
	}
}

// What a limit refuses, it says when to try again.
func TestExtensionLimits(t *testing.T) {
	f := newExtensionFixture(t)
	f.exec(t, `INSERT INTO extension_pages (extension_id, page, document) SELECT $1, 'p' || n, '{"title":"x","blocks":[]}' FROM generate_series(1, 100) n`, f.id)
	refused := func(a answer, says string) {
		t.Helper()
		if a.code != http.StatusTooManyRequests || a.question == "" || a.question == "0" || !strings.Contains(a.body, says) {
			t.Errorf("%d, again after %q: %s", a.code, a.question, a.body)
		}
	}
	refused(f.ext(t, http.MethodPut, "/pages/home", `{"blocks":[]}`), "100 pages")
	if n := f.count(t, `SELECT count(*) FROM extension_pages WHERE extension_id=$1`, f.id); n != 100 {
		t.Errorf("%d pages", n)
	}
	for i := range extensionWrites - 1 {
		if a := f.ext(t, http.MethodPut, "/pages/p1", `{"title":"y","blocks":[]}`); a.code != http.StatusNoContent {
			t.Fatalf("write %d: %d %s", i, a.code, a.body)
		}
	}
	refused(f.ext(t, http.MethodPut, "/pages/p1", `{"title":"z","blocks":[]}`), "60 writes")
	l := f.s.extensions.line(f.id)
	for l.calls.allow("") {
	}
	refused(f.ext(t, http.MethodGet, "/", ""), "300 calls")
	if a := serveExtension(t.Context(), f.insider, f.inside, http.MethodGet, "/v1", ""); a.code != http.StatusOK {
		t.Errorf("another extension pays for it: %d", a.code)
	}
}

// /next is told everything at first, then what changes in the projects it was given, and holds no
// connection to the database while it waits.
func TestExtensionNext(t *testing.T) {
	f := newExtensionFixture(t)
	first := f.next(t, "", 20)
	if !slices.Equal(first.Changed, []string{topicServices, topicSettings}) || first.Leaving || len(first.Presses) != 0 {
		t.Fatalf("at first: %+v", first)
	}
	if quiet := f.next(t, first.Cursor, 0); len(quiet.Changed) != 0 || quiet.Cursor != first.Cursor {
		t.Fatalf("nothing happened: %+v", quiet)
	}
	got := f.waiting(t, first.Cursor)
	soon(t, "no connection is held", func() bool { return f.store.db.Stat().AcquiredConns() == 0 })
	// Another project, and a topic it has no permission for: nothing to hear.
	f.s.publishChange(t.Context(), &f.other.ID, nil, "service", "service.create", nil)
	f.s.extensionChanged(t.Context(), f.id, topicVariables)
	select {
	case out := <-got:
		t.Fatalf("told about what it cannot see: %+v", out)
	case <-time.After(100 * time.Millisecond):
	}
	// Somebody saves a service of its project in the dashboard.
	if a := f.call(t, f.session, http.MethodPatch, "/services/"+f.web.ID.String(), `{"name":"front"}`); a.code != http.StatusOK {
		t.Fatalf("rename: %d %s", a.code, a.body)
	}
	out := heardFrom(t, got)
	if !slices.Equal(out.Changed, []string{topicServices}) {
		t.Fatalf("after a service changed: %+v", out)
	}

	// A newer call ends the one that waits, which is answered with nothing.
	older := f.waiting(t, out.Cursor)
	newer := f.waiting(t, out.Cursor)
	if o := heardFrom(t, older); len(o.Changed)+len(o.Presses) != 0 || o.Cursor != out.Cursor {
		t.Errorf("the older call: %+v", o)
	}
	// It is to leave: whoever waits hears it at once, and it may say that it has.
	if a := f.ext(t, http.MethodPost, "/left", ""); a.code != http.StatusConflict {
		t.Errorf("nobody asked it to leave: %d", a.code)
	}
	f.exec(t, `UPDATE extensions SET state='leaving', leaving_at=now() WHERE id=$1`, f.id)
	f.s.extensionWakes(f.id)
	if o := heardFrom(t, newer); !o.Leaving {
		t.Errorf("it is not told to leave: %+v", o)
	}
	f.read(t, f.ext(t, http.MethodPost, "/left", ""), http.StatusNoContent, nil)
	if a := f.ext(t, http.MethodPost, "/next", ""); a.code != http.StatusUnauthorized {
		t.Errorf("after it left: %d", a.code)
	}
	// Another run of the control plane does not know the place.
	f.s.extensions = extensionHub{}
	if a := serveExtension(t.Context(), f.insider, f.inside, http.MethodPost, "/v1/next", fmt.Sprintf(`{"after":%q}`, out.Cursor)); !strings.Contains(a.body, `"changed":["services","settings"]`) {
		t.Errorf("a place of another run: %d %s", a.code, a.body)
	}
}

// Its sign of life is known at once and written down now and then; when it comes back, open screens hear it.
func TestExtensionIsHeard(t *testing.T) {
	f := newExtensionFixture(t)
	view := func() (v Extension) {
		t.Helper()
		f.read(t, f.call(t, f.free, http.MethodGet, "/extensions/"+f.id.String(), ""), http.StatusOK, &v)
		return v
	}
	if v := view(); v.Answers || v.HeardAt != nil || v.Label != "Not heard from yet" || !v.Development || v.Settings == nil ||
		len(v.Permissions) != 2 || v.Permissions[0].Title != "See your services" || len(v.Projects) != 1 || v.Projects[0].Name != "shop" {
		t.Errorf("at first: %+v", v)
	}
	changes := f.s.live.subscribe()
	defer f.s.live.unsubscribe(changes)
	f.next(t, "", 0)
	if c := heardFrom(t, changes); c.Action != "extension.answers" {
		t.Errorf("told %+v", c)
	}
	var written time.Time
	f.one(t, &written, `SELECT heard_at FROM extensions WHERE id=$1`, f.id)
	f.next(t, "", 0)
	var again time.Time
	f.one(t, &again, `SELECT heard_at FROM extensions WHERE id=$1`, f.id)
	if v := view(); !again.Equal(written) || !v.Answers || v.Label != "Running" || !v.HeardAt.After(written) {
		t.Errorf("written %s, then %s; the view says %+v", written, again, v)
	}
	l := f.s.extensions.line(f.id)
	l.mu.Lock()
	l.heard = time.Now().Add(-3 * time.Minute)
	l.mu.Unlock()
	if v := view(); v.Answers || v.Label != "Last heard from 3 min ago" {
		t.Errorf("after three minutes: %+v", v)
	}
	var list []Extension
	f.read(t, f.call(t, f.phone, http.MethodGet, "/extensions", ""), http.StatusOK, &list)
	if len(list) != 2 || list[0].Name != "Lodger" || list[0].Standing.From != "github.com/someone/lodger/compose.yaml" || list[0].Label != "Not heard from yet" {
		t.Errorf("the list: %+v", list)
	}
}

// A press goes from the person to the extension once, and its end comes back with the page it changed.
func TestExtensionPress(t *testing.T) {
	f := newExtensionFixture(t)
	f.read(t, f.ext(t, http.MethodPut, "/pages/home", lampPage), http.StatusNoContent, nil)
	presses, member := "/extensions/"+f.id.String()+"/presses", f.signIn(t, f.person(t, "member@example.com", "admin"))
	type button struct{ Seen string }
	var view struct {
		Main   button
		Blocks []struct{ Rows []struct{ Menu []button } }
	}
	f.read(t, f.call(t, f.session, http.MethodGet, "/extensions/"+f.id.String()+"/pages/home", ""), http.StatusOK, &view)
	rename := func(key, seen, input string) string {
		return fmt.Sprintf(`{"key":%q,"page":"home","action":"name","block":"rooms","row":"hall","seen":%q,"input":%s}`, key, seen, input)
	}
	seen := view.Blocks[0].Rows[0].Menu[0].Seen
	good := rename("k1", seen, `{"name":"Cellar"}`)

	// A person, an administrator, what they saw, and answers that fit: in this order.
	for _, tok := range []string{f.asking, f.free, member} {
		if a := f.call(t, tok, http.MethodPost, presses, good); a.code != http.StatusForbidden {
			t.Errorf("pressed without the right: %d %s", a.code, a.body)
		}
	}
	for name, body := range map[string]string{"a button that says something else": rename("k0", view.Main.Seen, `{}`), "no word of what was seen": rename("k0", "", `{}`),
		"a page that is gone": strings.Replace(good, `"home"`, `"gone"`, 1)} {
		if a := f.call(t, f.session, http.MethodPost, presses, body); a.code != http.StatusConflict || !strings.Contains(a.body, `"code":"changed"`) {
			t.Errorf("%s: %d %s", name, a.code, a.body)
		}
	}
	if a := f.call(t, f.session, http.MethodPost, presses, rename("k0", seen, `{"name":"far too long a name"}`)); a.code != http.StatusUnprocessableEntity || !strings.Contains(a.body, `"fields":{"name":`) {
		t.Errorf("an answer that does not fit: %d %s", a.code, a.body)
	}
	if n := f.count(t, `SELECT count(*) FROM extension_presses`); n != 0 {
		t.Fatalf("%d presses were taken", n)
	}

	here := f.next(t, "", 0).Cursor
	got := f.waiting(t, here)
	var pressed ExtensionPress
	f.read(t, f.call(t, f.phone, http.MethodPost, presses, good), http.StatusOK, &pressed)
	out := heardFrom(t, got)
	if len(out.Presses) != 1 {
		t.Fatalf("handed out: %+v", out)
	}
	p := out.Presses[0]
	if p.ID != pressed.ID || p.Page != "home" || p.Action != "name" || p.Block != "rooms" || p.Row != "hall" || p.Input["name"] != "Cellar" ||
		p.By.Name != "Owner" || strings.Contains(p.By.ID, f.owner.ID.String()) || p.By.ID != extensionPersonID(f.id, f.owner.ID) || p.By.ID == extensionPersonID(f.lodger, f.owner.ID) {
		t.Errorf("the press: %+v", p)
	}
	if again := f.next(t, here, 0); len(again.Presses) != 0 {
		t.Error("a press was handed out twice")
	}

	ends := make(chan answer, 1)
	go func() { ends <- f.call(t, f.session, http.MethodGet, presses+"/"+pressed.ID.String()+"?wait=20", "") }()
	end := "/presses/" + pressed.ID.String()
	// Refused, with nothing stored: a page of it is wrong.
	if a := f.ext(t, http.MethodPost, end, `{"result":"done","pages":{"home":{"blocks":[]},"cellar":{"title":"","blocks":[]}}}`); a.code != http.StatusUnprocessableEntity || !strings.Contains(a.body, `"path":"pages.cellar.title"`) {
		t.Errorf("a wrong page: %d %s", a.code, a.body)
	}
	for _, body := range []string{`{"result":"maybe"}`, `{"result":"failed"}`, `{"result":"done","errors":{"name":"x"}}`, `{"result":"done","open":"https://x"}`, `{"result":"done","say":"a\nb"}`} {
		if a := f.ext(t, http.MethodPost, end, body); a.code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, a.code, a.body)
		}
	}
	if a := serveExtension(t.Context(), f.insider, f.inside, http.MethodPost, "/v1"+end, `{"result":"done"}`); a.code != http.StatusNotFound {
		t.Errorf("the press of another extension: %d %s", a.code, a.body)
	}
	f.read(t, f.ext(t, http.MethodPost, end, `{"result":"done","say":"Renamed","open":"cellar","pages":{"home":{"blocks":[]},"cellar":{"title":"Cellar","blocks":[]}}}`), http.StatusNoContent, nil)
	var ended ExtensionPress
	f.read(t, heardFrom(t, ends), http.StatusOK, &ended)
	if ended.State != pressDone || ended.Say != "Renamed" || ended.Open != "cellar" {
		t.Errorf("the end: %+v", ended)
	}
	if a := f.call(t, f.session, http.MethodGet, "/extensions/"+f.id.String()+"/pages/cellar", ""); a.code != http.StatusOK {
		t.Errorf("the page that came with it: %d", a.code)
	}
	if a := f.ext(t, http.MethodPost, end, `{"result":"failed","say":"No"}`); a.code != http.StatusConflict {
		t.Errorf("ended twice: %d %s", a.code, a.body)
	}

	// Sent again because the answer was lost, it is the same press, though the page is another now.
	var same ExtensionPress
	f.read(t, f.call(t, f.phone, http.MethodPost, presses, good), http.StatusOK, &same)
	if same.ID != pressed.ID || same.State != pressDone || f.count(t, `SELECT count(*) FROM extension_presses`) != 1 {
		t.Errorf("the same press again: %+v", same)
	}

	// Written down: what was pressed, by whom, and with what. Not what was answered.
	var kind, data, all string
	f.one(t, &kind, `SELECT actor_kind FROM audit_log WHERE action='extension.press' AND actor_id=$1 AND target_id=$2`, f.owner.ID, f.id)
	f.one(t, &data, `SELECT data::text FROM audit_log WHERE action='extension.press'`)
	if kind != "device" || !strings.Contains(data, `"Rename"`) || !strings.Contains(data, `"Hall"`) || !strings.Contains(data, `"Night Lamp"`) {
		t.Errorf("the log: %s %s", kind, data)
	}
	f.one(t, &all, `SELECT string_agg(p::text, ' ') || (SELECT string_agg(a::text, ' ') FROM audit_log a) FROM extension_presses p`)
	if strings.Contains(all, "Cellar") {
		t.Error("what was answered is in the database")
	}
}

// A press that nobody takes is withdrawn, and one that is never answered ends as unknown. Neither depends on
// the control plane running all the while.
func TestExtensionPressIsOver(t *testing.T) {
	f := newExtensionFixture(t)
	f.read(t, f.ext(t, http.MethodPut, "/pages/home", lampPage), http.StatusNoContent, nil)
	page, err := f.store.extensionPage(t.Context(), f.id, "home")
	if err != nil {
		t.Fatal(err)
	}
	seen := seenOf(page, "dim")
	press := func(key string) (p ExtensionPress) {
		t.Helper()
		f.read(t, f.call(t, f.session, http.MethodPost, "/extensions/"+f.id.String()+"/presses", fmt.Sprintf(`{"key":%q,"page":"home","action":"dim","seen":%q}`, key, seen)), http.StatusOK, &p)
		return p
	}
	state := func(id uuid.UUID) (p ExtensionPress) {
		t.Helper()
		f.read(t, f.call(t, f.free, http.MethodGet, "/extensions/"+f.id.String()+"/presses/"+id.String(), ""), http.StatusOK, &p)
		return p
	}
	late := press("late")
	if got := state(late.ID); got.State != pressWaiting {
		t.Fatalf("at first: %+v", got)
	}
	f.exec(t, `UPDATE extension_presses SET created_at = now() - interval '31 seconds' WHERE id=$1`, late.ID)
	if out := f.next(t, "", 0); len(out.Presses) != 0 {
		t.Error("handed out after its time")
	}
	if got := state(late.ID); got.State != pressNotTaken || got.Say == "" {
		t.Errorf("after 31 seconds: %+v", got)
	}
	if a := f.ext(t, http.MethodPost, "/presses/"+late.ID.String(), `{"result":"done"}`); a.code != http.StatusConflict {
		t.Errorf("an answer to what was withdrawn: %d %s", a.code, a.body)
	}

	silent := press("silent")
	if out := f.next(t, "", 0); len(out.Presses) != 1 {
		t.Fatalf("handed out: %+v", out)
	}
	if got := state(silent.ID); got.State != pressTaken {
		t.Errorf("under way: %+v", got)
	}
	waiting := press("waiting")

	// Servera restarts: what was not handed out is withdrawn, what was may still be answered.
	if err := f.store.startPresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.s.extensions = extensionHub{}
	if out := f.next(t, "", 0); len(out.Presses) != 0 {
		t.Error("handed out without its answers")
	}
	if a, b := state(waiting.ID), state(silent.ID); a.State != pressNotTaken || b.State != pressTaken {
		t.Errorf("after a restart: %+v, %+v", a, b)
	}
	f.exec(t, `UPDATE extension_presses SET taken_at = now() - interval '10 minutes' WHERE id=$1`, silent.ID)
	if got := state(silent.ID); got.State != pressUnknown {
		t.Errorf("after ten minutes: %+v", got)
	}
	f.read(t, f.ext(t, http.MethodPost, "/presses/"+silent.ID.String(), `{"result":"failed","say":"The lamp is out"}`), http.StatusNoContent, nil)
	if got := state(silent.ID); got.State != pressFailed || got.Say != "The lamp is out" {
		t.Errorf("answered after all: %+v", got)
	}

	// The timer does the same while nobody looks, and forgets what was answered.
	alone := press("alone")
	f.exec(t, `UPDATE extension_presses SET created_at = now() - interval '31 seconds' WHERE id=$1`, alone.ID)
	l := f.s.extensions.line(f.id)
	f.s.withdrawPress(f.id, alone.ID, l)
	var is string
	f.one(t, &is, `SELECT state FROM extension_presses WHERE id=$1`, alone.ID)
	if is != pressNotTaken || len(l.queue) != 0 || len(l.inputs) != 0 {
		t.Errorf("%s, in memory: %d", is, len(l.inputs))
	}

	f.exec(t, `UPDATE extensions SET state='leaving' WHERE id=$1`, f.id)
	if a := f.call(t, f.session, http.MethodPost, "/extensions/"+f.id.String()+"/presses", fmt.Sprintf(`{"key":"x","page":"home","action":"dim","seen":%q}`, seen)); a.code != http.StatusConflict {
		t.Errorf("pressed while it leaves: %d", a.code)
	}
}

func TestDevelopExtension(t *testing.T) {
	f := newExtensionFixture(t)
	develop := func(as, body string) answer {
		return f.call(t, as, http.MethodPost, "/extensions/development", body)
	}
	for _, tok := range []string{f.asking, f.free} {
		if a := develop(tok, f.develop(lampFile)); a.code != http.StatusForbidden {
			t.Errorf("with an API token: %d", a.code)
		}
	}
	// A project of a workspace the administrator is not in is not theirs to give.
	stranger := f.person(t, "stranger@example.com", "")
	ws, err := f.store.CreateWorkspace(t.Context(), stranger, "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	foreign, _, err := f.store.CreateProject(t.Context(), ws.ID, "Foreign", "")
	if err != nil {
		t.Fatal(err)
	}
	if a := develop(f.session, f.develop(lampFile, foreign.ID)); a.code != http.StatusNotFound {
		t.Errorf("somebody else's project: %d %s", a.code, a.body)
	}
	for name, body := range map[string]string{
		"no extension":              f.develop("services: {}"),
		"a permission there is not": f.develop(strings.Replace(lampFile, "needs", "everything", 1)),
		"a newer contract":          f.develop(strings.Replace(lampFile, "contract: 1", "contract: 2", 1)),
		"projects for nothing":      f.develop(strings.Replace(lampFile, "[services, needs]", "[needs]", 1), f.project.ID),
	} {
		if a := develop(f.session, body); a.code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, a.code, a.body)
		}
	}
	if a := develop(f.session, f.develop(strings.Replace(lampFile, "Night Lamp", "lodger", 1))); a.code != http.StatusConflict {
		t.Errorf("the name of an installed one: %d %s", a.code, a.body)
	}
	// Again with a changed file: the same extension, and the token from before ends.
	var out developExtensionResponse
	f.read(t, develop(f.session, f.develop(strings.Replace(lampFile, "1.0.0", "1.1.0", 1))), http.StatusCreated, &out)
	if out.Extension.ID != f.id || out.Extension.Version != "1.1.0" || len(out.Extension.Projects) != 0 || !strings.HasSuffix(out.URL, "/api/ext/v1") ||
		time.Until(out.ExpiresAt) < 29*24*time.Hour {
		t.Errorf("replaced: %+v", out)
	}
	if a := f.ext(t, http.MethodGet, "/", ""); a.code != http.StatusUnauthorized {
		t.Errorf("the token from before: %d", a.code)
	}
	f.token = out.Token
	var self extensionSelfAnswer
	f.read(t, f.ext(t, http.MethodGet, "/", ""), http.StatusOK, &self)
	if self.Name != "Night Lamp" || self.Contract != 1 || self.Servera != "v-test" || self.Projects == nil || self.Limits["pages"] != 100 {
		t.Errorf("GET /: %+v", self)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action='extension.development' AND target_id=$1`, f.id); n != 2 {
		t.Errorf("%d entries in the log", n)
	}
	// Whoever does not administer the installation does not know of extensions.
	if a := f.call(t, f.signIn(t, stranger), http.MethodGet, "/extensions", ""); a.code != http.StatusForbidden {
		t.Errorf("not an administrator: %d", a.code)
	}
}

// Open screens of administrators are told which extension changed; nobody else is told anything.
func TestExtensionChangesReachAdministrators(t *testing.T) {
	f := newExtensionFixture(t)
	srv := httptest.NewServer(f.mux)
	defer srv.Close()
	ctx, hangUp := context.WithCancel(t.Context())
	defer hangUp() // before the server closes, which waits for its streams
	follow := func(token string) <-chan string {
		t.Helper()
		r, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/changes", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		lines, opened := make(chan string, 20), make(chan struct{})
		go func() {
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				if sc.Text() == ": open" {
					close(opened)
				} else if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
					lines <- data
				}
			}
		}()
		heardFrom(t, opened)
		return lines
	}
	member, _ := f.askFixture.token(t, f.person(t, "member@example.com", "member"), "x", nil, true)
	mine, theirs := follow(f.free), follow(member)
	f.read(t, f.ext(t, http.MethodPut, "/pages/home", lampPage), http.StatusNoContent, nil)
	f.s.publishChange(t.Context(), &f.project.ID, nil, "service", "service.update", &f.web.ID)
	if got := heardFrom(t, mine); got != fmt.Sprintf(`{"kind":"extension","action":"extension.page","target":%q}`, f.id) {
		t.Errorf("an administrator is told %s", got)
	}
	if got := heardFrom(t, theirs); !strings.Contains(got, `"service.update"`) {
		t.Errorf("a member is told %s", got)
	}
}
