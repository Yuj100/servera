package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

// deactivatedFixture is a project with a protected domain, and a person who can see it.
type deactivatedFixture struct {
	srv     *Server
	store   *Store
	mux     http.Handler
	owner   *User
	person  uuid.UUID
	ws      uuid.UUID
	project uuid.UUID
}

const protectedHost = "preview.example.com"

func newDeactivatedFixture(t *testing.T) *deactivatedFixture {
	t.Helper()
	store := newTestStore(t)
	ctx := t.Context()
	owner, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, ws.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	dom, err := store.CreateDomain(ctx, sv.ID, env.ID, protectedHost, "custom", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetDomainProtected(ctx, dom.ID, true); err != nil {
		t.Fatal(err)
	}
	person := uuid.New()
	if _, err := store.db.Exec(ctx, `INSERT INTO users (id,email,name,password_hash) VALUES ($1,'carol@example.com','Carol','x')`, person); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `INSERT INTO workspace_members (workspace_id,user_id,role) VALUES ($1,$2,'admin')`, ws.ID, person); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.cfg.PanelDomain = "panel.example.com"
	return &deactivatedFixture{srv: srv, store: store, mux: srv.routes(), owner: owner, person: person, ws: ws.ID, project: p.ID}
}

func (f *deactivatedFixture) signIn(t *testing.T, user uuid.UUID) string {
	t.Helper()
	tok, hash := newToken("s_")
	if err := f.store.CreateSession(t.Context(), hash, user, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	return tok
}

func (f *deactivatedFixture) setActive(t *testing.T, active bool) {
	t.Helper()
	if err := f.srv.scimSetActive(t.Context(), SignInProvider{Name: "Acme ID"}, f.person, active); err != nil {
		t.Fatal(err)
	}
}

// check asks as the edge does, for a page at uri.
func (f *deactivatedFixture) check(t *testing.T, uri, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/edge/check", nil)
	req.Header.Set("X-Servera-Host", protectedHost)
	req.Header.Set("X-Servera-Uri", uri)
	req.Header.Set("X-Servera-Proto", "https")
	req.Header.Set("X-Servera-Method", "GET")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: edgeCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

// grant is the address the dashboard sends a signed-in person back to.
func (f *deactivatedFixture) grant(t *testing.T, session string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/edge/signin?"+url.Values{"host": {protectedHost}, "path": {"/"}}.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	back, err := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || err != nil || back.Path != edgeAuthPath {
		t.Fatalf("sign in to the domain: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	return back.RequestURI()
}

// access is the domain's own cookie, seen to work.
func (f *deactivatedFixture) access(t *testing.T, session string) string {
	t.Helper()
	for _, c := range f.check(t, f.grant(t, session), "").Result().Cookies() {
		if c.Name == edgeCookie {
			f.opens(t, "a new cookie", c.Value, true)
			return c.Value
		}
	}
	t.Fatal("no access cookie")
	return ""
}

func (f *deactivatedFixture) opens(t *testing.T, what, cookie string, want bool) {
	t.Helper()
	if got := f.check(t, "/", cookie).Code == http.StatusNoContent; got != want {
		t.Errorf("%s opens the domain: %v, want %v", what, got, want)
	}
}

// A deactivated account is shut out of a protected domain with its next request, whatever was
// remembered of it, and its old cookies stay ended when it is active again.
func TestDeactivatedAccountLeavesProtectedDomain(t *testing.T) {
	t.Parallel()
	f := newDeactivatedFixture(t)
	session := f.signIn(t, f.person)
	cookie, unused := f.access(t, session), f.grant(t, session)
	f.setActive(t, false)
	f.opens(t, "a deactivated account's cookie", cookie, false)
	if rec := f.check(t, unused, ""); rec.Code != http.StatusForbidden {
		t.Errorf("a grant made before: %d", rec.Code)
	}
	f.setActive(t, true)
	f.opens(t, "its cookie after activation", cookie, false)
	f.opens(t, "a new sign-in's cookie", f.access(t, f.signIn(t, f.person)), true)
}

// The domain's cookie ends with the session it came from.
func TestProtectedDomainCookieEndsWithItsSession(t *testing.T) {
	t.Parallel()
	f := newDeactivatedFixture(t)
	laptop, phone := f.signIn(t, f.person), f.signIn(t, f.person)
	onLaptop, onPhone := f.access(t, laptop), f.access(t, phone)
	if err := f.store.deleteOtherSessions(t.Context(), f.person, hashToken(laptop)); err != nil {
		t.Fatal(err)
	}
	f.opens(t, "the session that was kept", onLaptop, true)
	f.opens(t, "a session signed out from elsewhere", onPhone, false)

	// Cookies of earlier releases do not name their session: any that was there when they were made does.
	before := f.srv.sealEdgeToken(edgeToken{Kind: "access", Host: protectedHost, User: f.person, Expiry: time.Now().Add(edgeAccessTTL).Unix() + 1})
	f.opens(t, "an earlier release's cookie", before, true)
	if _, err := ResetPassword(t.Context(), f.store, "carol@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(t.Context(), `UPDATE sessions SET created_at=now()+interval '1 minute' WHERE id_hash=$1`, hashToken(f.signIn(t, f.person))); err != nil {
		t.Fatal(err)
	}
	f.opens(t, "a cookie from before the password was reset", onLaptop, false)
	f.opens(t, "an earlier release's, from before too", before, false)
}

// Membership outlives deactivation; what it lets the person do does not. The others can still manage it.
func TestDeactivatedAccountHasNoRole(t *testing.T) {
	t.Parallel()
	f := newDeactivatedFixture(t)
	ctx := t.Context()
	if _, err := f.store.db.Exec(ctx, `UPDATE users SET admin=true WHERE id=$1`, f.person); err != nil {
		t.Fatal(err)
	}
	roles := func(want string, admin bool) {
		t.Helper()
		project, perr := f.store.ProjectRole(ctx, f.person, f.project)
		workspace, werr := f.store.WorkspaceRole(ctx, f.person, f.ws)
		if project != want || workspace != want || want == "" && (!errors.Is(perr, ErrNotFound) || !errors.Is(werr, ErrNotFound)) {
			t.Errorf("roles %q (%v) and %q (%v), want %q", project, perr, workspace, werr, want)
		}
		if got, err := f.store.IsAdmin(ctx, f.person); err != nil || got != admin {
			t.Errorf("administrator: %v (%v), want %v", got, err, admin)
		}
	}
	roles("admin", true)
	if _, err := f.store.db.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE id=$1`, f.person); err != nil {
		t.Fatal(err)
	}
	roles("", false)
	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/v1/workspaces/"+f.ws.String()+"/members/"+f.person.String(), nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: f.signIn(t, f.owner.ID)})
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("remove a deactivated member: %d %s", rec.Code, rec.Body)
	}
}

// A shell or a stream that is open when its person loses access ends too.
func TestOpenStreamEndsWithAccess(t *testing.T) {
	t.Parallel()
	f := newDeactivatedFixture(t)
	as := func(session string) *http.Request {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		p, err := f.srv.authenticate(req)
		if err != nil {
			t.Fatal(err)
		}
		return req.WithContext(context.WithValue(req.Context(), userKey, p))
	}
	over := func(r *http.Request, min, want string) {
		t.Helper()
		got := ""
		if err := f.srv.accessOver(r, &f.project, min, approval{}); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	first, second := as(f.signIn(t, f.person)), as(f.signIn(t, f.person))
	over(first, "admin", "")
	over(first, "owner", "you no longer have access to this service")
	if err := f.store.DeleteSession(t.Context(), currentSessionHash(first)); err != nil {
		t.Fatal(err)
	}
	over(first, "admin", "you are signed out: sign in again")
	over(second, "admin", "")

	open, stop := f.srv.whileAllowed(second, &f.project, "viewer")
	defer stop()
	f.setActive(t, false)
	over(second, "viewer", "you are signed out: sign in again")
	select {
	case <-open.Context().Done():
	case <-time.After(3 * streamLook):
		t.Error("the stream of a deactivated account is still open")
	}
}
