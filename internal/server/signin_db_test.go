package server

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
)

// fakeIdP is an OpenID provider that signs whatever identity the test sets.
type fakeIdP struct {
	*httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	claims map[string]any
	nonce  string // the last authorization request's
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": f.URL, "authorization_endpoint": f.URL + "/auth",
			"token_endpoint": f.URL + "/token", "jwks_uri": f.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		claims := map[string]any{"iss": f.URL, "aud": "servera", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "nonce": f.nonce}
		for k, v := range f.claims {
			claims[k] = v
		}
		f.mu.Unlock()
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		if err != nil {
			t.Error(err)
			return
		}
		payload, _ := json.Marshal(claims)
		sig, _ := signer.Sign(payload)
		tok, _ := sig.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": tok})
	})
	f.Server = httptest.NewServer(mux)
	return f
}

// Signing in through an OpenID provider: the trip is bound to the browser, only checked addresses
// count, a new person needs an invitation (or a domain the provider lets join), an existing account
// is linked once, and the session lasts a day (ADR 0065).
func TestSignInWithProvider(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE users SET admin=true WHERE id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	idp := newFakeIdP(t)
	defer idp.Close()
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{PublicURL: "http://servera.test"},
		loginLimiter: newLimiter(1000, time.Minute), accountLimiter: newLimiter(1000, time.Minute), inviteLimiter: newLimiter(1000, time.Minute)}
	srv.github = newGHClient(srv)
	srv.deployer = &deployer{srv: srv, wake: make(chan struct{}, 1)}
	mux := srv.routes()
	prov := SignInProvider{ID: uuid.New(), Kind: "oidc", Name: "Acme ID", Issuer: idp.URL, ClientID: "servera", JoinRole: "member", AllowedDomains: []string{}}
	if err := store.SaveSignInProvider(ctx, prov, "secret"); err != nil {
		t.Fatal(err)
	}

	var joinedNote string     // the workspaces the last sign-in joined, as the dashboard reads them
	var signedIn *http.Cookie // a session the browser already has, when connecting a provider
	proto := "http"           // how the browser reaches the dashboard
	var trip *http.Cookie     // what bound the last trip to the browser
	// signIn walks the browser trip and returns where it ends and the session cookie it got.
	signIn := func(claims map[string]any, tamper bool) (string, *http.Cookie) {
		t.Helper()
		idp.mu.Lock()
		idp.claims = claims
		idp.mu.Unlock()
		rec := httptest.NewRecorder()
		out := httptest.NewRequest("GET", "/api/v1/auth/sso/"+prov.ID.String()+"/start?redirect=/projects", nil)
		out.Header.Set("X-Forwarded-Proto", proto)
		mux.ServeHTTP(rec, out)
		if rec.Code != http.StatusFound {
			t.Fatalf("start: %d %s", rec.Code, rec.Body)
		}
		auth, _ := url.Parse(rec.Header().Get("Location"))
		q := auth.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("client_id") != "servera" ||
			q.Get("redirect_uri") != "http://servera.test/api/v1/auth/sso/callback" {
			t.Fatalf("authorization request: %s", auth)
		}
		idp.mu.Lock()
		idp.nonce = q.Get("nonce")
		idp.mu.Unlock()
		req := httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=c&state="+url.QueryEscape(q.Get("state")), nil)
		req.Header.Set("X-Forwarded-Proto", proto)
		if signedIn != nil {
			req.AddCookie(signedIn)
		}
		for _, c := range rec.Result().Cookies() {
			if strings.HasSuffix(c.Name, ssoStateCookie) {
				trip = c
			}
		}
		if tamper { // another site of the domain sets what it can
			req.AddCookie(&http.Cookie{Name: "servera_sso", Value: ssoBinding("another trip")})
			if proto == "https" {
				req.AddCookie(&http.Cookie{Name: "servera_sso", Value: ssoBinding(q.Get("state"))})
			}
		} else {
			req.AddCookie(trip)
		}
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var session *http.Cookie
		joinedNote = ""
		for _, c := range rec.Result().Cookies() {
			if strings.HasSuffix(c.Name, sessionCookie) && c.Value != "" {
				session = c
			}
			if c.Name == joinedCookie {
				joinedNote, _ = url.QueryUnescape(c.Value)
			}
		}
		return rec.Header().Get("Location"), session
	}
	refused := func(loc string, session *http.Cookie, want string) {
		t.Helper()
		if session != nil || !strings.HasPrefix(loc, "/login?sso_error=") || !strings.Contains(loc, url.QueryEscape(want)[:10]) {
			t.Fatalf("not refused as %q: %s %v", want, loc, session)
		}
	}

	// Another browser's trip (no binding cookie) signs nobody in.
	loc, session := signIn(map[string]any{"sub": "u1", "email": "owner@example.com", "email_verified": true}, true)
	refused(loc, session, "another browser")
	if trip.Name != ssoStateCookie || trip.Secure {
		t.Errorf("the binding over plain HTTP: %+v", trip)
	}
	// Over HTTPS one that another site of the domain could have set does not count.
	proto = "https"
	loc, session = signIn(map[string]any{"sub": "u1", "email": "owner@example.com", "email_verified": true}, true)
	refused(loc, session, "The sign-in link expired")
	if !hostOnly(trip) {
		t.Errorf("the binding over HTTPS: %+v", trip)
	}
	if loc, _ = signIn(map[string]any{"sub": "u1", "email": "owner@example.com", "email_verified": false}, false); strings.Contains(loc, "another+browser") {
		t.Errorf("over HTTPS the browser's own trip is not known: %s", loc)
	}
	proto = "http"
	// An address the provider did not check is no one's.
	loc, session = signIn(map[string]any{"sub": "u1", "email": "owner@example.com", "email_verified": false}, false)
	refused(loc, session, "did not confirm")
	// An administrator's account is not opened by a provider claiming its address: its owner
	// connects the provider while signed in with the password.
	loc, session = signIn(map[string]any{"sub": "u1", "email": "Owner@Example.com", "email_verified": "true"}, false)
	refused(loc, session, "signs in to Servera with a password first")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"owner@example.com","password":"correct-horse-battery"}`)))
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			signedIn = c
		}
	}
	if signedIn == nil {
		t.Fatalf("password sign-in: %d %s", rec.Code, rec.Body)
	}
	// Connecting another address than the account's is refused.
	loc, _ = signIn(map[string]any{"sub": "u9", "email": "someone-else@example.com", "email_verified": true}, false)
	if !strings.HasPrefix(loc, "/projects?sso_error=") {
		t.Fatalf("connected another address: %s", loc)
	}
	loc, session = signIn(map[string]any{"sub": "u1", "email": "Owner@Example.com", "email_verified": "true"}, false)
	if loc != "/projects" || session != nil {
		t.Fatalf("connecting: %s %v", loc, session)
	}
	owned := signedIn
	signedIn = nil
	if uid, err := store.IdentityUser(ctx, prov.ID, "u1"); err != nil || uid != owner.ID {
		t.Fatalf("identity: %v %v", uid, err)
	}
	// Linked: the provider's id finds it even when the address changed.
	if loc, session = signIn(map[string]any{"sub": "u1", "email": "renamed@example.com", "email_verified": true}, false); session == nil {
		t.Fatalf("by subject: %s", loc)
	}
	// The session lasts a day and does not slide.
	var exp time.Time
	var sso bool
	if err := store.db.QueryRow(ctx, `SELECT expires_at, sso FROM sessions WHERE id_hash=$1`, hashToken(session.Value)).Scan(&exp, &sso); err != nil ||
		!sso || exp.After(time.Now().Add(ssoSessionTTL+time.Minute)) {
		t.Fatalf("session: %v %v %v", exp, sso, err)
	}
	if _, err := store.SessionUser(ctx, hashToken(session.Value), sessionTTL, sessionMaxAge); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	_ = store.db.QueryRow(ctx, `SELECT expires_at FROM sessions WHERE id_hash=$1`, hashToken(session.Value)).Scan(&after)
	if !after.Equal(exp) {
		t.Fatalf("an SSO session slid: %v → %v", exp, after)
	}

	// A new person needs an invitation.
	loc, session = signIn(map[string]any{"sub": "u2", "email": "new@example.com", "email_verified": true}, false)
	refused(loc, session, "There is no Servera account")
	if _, err := store.db.Exec(ctx, `INSERT INTO workspace_invites (id,workspace_id,email,role,token_hash,invited_by,expires_at)
		VALUES ($1,$2,'new@example.com','viewer',$3,$4,now()+interval '1 day')`, uuid.New(), workspace.ID, []byte("h"), owner.ID); err != nil {
		t.Fatal(err)
	}
	if loc, session = signIn(map[string]any{"sub": "u2", "email": "new@example.com", "email_verified": true, "name": "New Person"}, false); session == nil {
		t.Fatalf("invited: %s", loc)
	}
	u, err := store.UserByEmail(ctx, "new@example.com")
	if err != nil || u.Name != "New Person" {
		t.Fatalf("user: %+v %v", u, err)
	}
	if role, _ := store.WorkspaceRole(ctx, u.ID, workspace.ID); role != "viewer" {
		t.Fatalf("role %q", role)
	}
	// It has no password to sign in with, and its account says so.
	if checkPassword(u.hash, "") {
		t.Fatal("an empty password works")
	}
	hasPassword := func(c *http.Cookie) bool {
		t.Helper()
		req, rec := httptest.NewRequest("GET", "/api/v1/me/security", nil), httptest.NewRecorder()
		req.AddCookie(c)
		mux.ServeHTTP(rec, req)
		var out accountSecurity
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("security: %d %s", rec.Code, rec.Body)
		}
		return out.Password
	}
	if hasPassword(session) || !hasPassword(owned) {
		t.Fatal("an account made by a provider has a password, or the owner's has none")
	}
	// A second step it could not turn off again is not turned on.
	setup := func(c *http.Cookie) int {
		t.Helper()
		req, rec := httptest.NewRequest("POST", "/api/v1/me/two-step/setup", nil), httptest.NewRecorder()
		req.AddCookie(c)
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	if with, without := setup(owned), setup(session); with != http.StatusOK || without != http.StatusConflict {
		t.Fatalf("two-step sign-in: %d with a password, %d without", with, without)
	}

	// An invitation for an existing account's address joins its workspace at the next sign-in: the
	// provider vouches for the address as it did for the new account.
	projects, err := store.CreateWorkspace(ctx, owner.ID, "Projects")
	if err != nil {
		t.Fatal(err)
	}
	invite := func(ws uuid.UUID, email, role string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := store.db.Exec(ctx, `INSERT INTO workspace_invites (id,workspace_id,email,role,token_hash,invited_by,expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,now()+interval '1 day')`, id, ws, email, role, id[:], owner.ID); err != nil {
			t.Fatal(err)
		}
		return id
	}
	invite(projects.ID, "NEW@example.com", "member")
	if loc, session = signIn(map[string]any{"sub": "u2", "email": "new@example.com", "email_verified": true}, false); session == nil {
		t.Fatalf("existing invited: %s", loc)
	}
	if role, _ := store.WorkspaceRole(ctx, u.ID, projects.ID); role != "member" {
		t.Fatalf("joined at sign-in as %q", role)
	}
	if joinedNote != `["Projects"]` {
		t.Fatalf("joined note %q", joinedNote)
	}
	// Nothing left to join: no note.
	if signIn(map[string]any{"sub": "u2", "email": "new@example.com", "email_verified": true}, false); joinedNote != "" {
		t.Fatalf("note without joining: %q", joinedNote)
	}

	// Signed in already, the account sees its open invitations and joins or declines them itself.
	call := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, nil)
		req.Header.Set("Origin", "http://"+req.Host)
		req.AddCookie(session)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	third, err := store.CreateWorkspace(ctx, owner.ID, "Third")
	if err != nil {
		t.Fatal(err)
	}
	joinID := invite(workspace.ID, "new@example.com", "admin") // a higher role in a workspace it is in
	declineID := invite(third.ID, "new@example.com", "viewer")
	othersID := invite(third.ID, "someone@example.com", "viewer")
	invite(workspace.ID, "new@example.com", "viewer") // no higher than its role: not offered
	var me meResponse
	if err := json.NewDecoder(call("GET", "/me").Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if len(me.Invitations) != 2 {
		t.Fatalf("invitations: %+v", me.Invitations)
	}
	if rec := call("POST", "/me/invites/"+othersID.String()+"/accept"); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's invitation: %d %s", rec.Code, rec.Body)
	}
	if rec := call("POST", "/me/invites/"+joinID.String()+"/accept"); rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	if role, _ := store.WorkspaceRole(ctx, u.ID, workspace.ID); role != "admin" {
		t.Fatalf("accepted as %q", role)
	}
	if rec := call("POST", "/me/invites/"+declineID.String()+"/decline"); rec.Code != http.StatusNoContent {
		t.Fatalf("decline: %d %s", rec.Code, rec.Body)
	}
	if _, err := store.WorkspaceRole(ctx, u.ID, third.ID); err == nil {
		t.Fatal("a declined invitation joined")
	}
	if rec := call("POST", "/me/invites/"+declineID.String()+"/accept"); rec.Code != http.StatusNotFound {
		t.Fatalf("accept after declining: %d", rec.Code)
	}

	// A provider may let an allowed domain join a workspace; other domains may not sign in at all.
	prov.AllowedDomains, prov.JoinWorkspaceID, prov.JoinRole = []string{"acme.test"}, &workspace.ID, "member"
	if err := store.SaveSignInProvider(ctx, prov, ""); err != nil {
		t.Fatal(err)
	}
	if loc, session = signIn(map[string]any{"sub": "u3", "email": "dev@acme.test", "email_verified": true}, false); session == nil {
		t.Fatalf("joined: %s", loc)
	}
	loc, session = signIn(map[string]any{"sub": "u4", "email": "x@other.test", "email_verified": true}, false)
	refused(loc, session, "may not sign in")

	// Providers only: passwords are left to the installation's administrators.
	if err := store.SetSetting(ctx, signInPolicySetting, signInPolicy{ProvidersOnly: true}); err != nil {
		t.Fatal(err)
	}
	member, _ := store.UserByEmail(ctx, "dev@acme.test")
	if _, err := store.db.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, member.ID, hashPassword("member-password-1")); err != nil {
		t.Fatal(err)
	}
	login := func(email, pw string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"`+pw+`"}`))
		req.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := login("dev@acme.test", "member-password-1"); c != http.StatusForbidden {
		t.Fatalf("member with a password: %d", c)
	}
	if c := login("owner@example.com", "correct-horse-battery"); c != http.StatusOK {
		t.Fatalf("administrator with a password: %d", c)
	}
	// Another site's form cannot sign a visitor in (login CSRF): a text/plain body that is JSON.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"owner@example.com","password":"correct-horse-battery"}`))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Origin", "https://evil.example")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) > 0 {
		t.Fatalf("a cross-site login: %d %v", rec.Code, rec.Result().Cookies())
	}
}

func TestLocalRedirect(t *testing.T) {
	for in, want := range map[string]string{
		"/projects?x=1": "/projects?x=1", "": "/", "https://evil.test": "/", "//evil.test": "/",
		"/\\evil.test": "/", "javascript:alert(1)": "/", "/a\r\nSet-Cookie: x": "/",
		// Browsers drop tabs and newlines in a URL: "/\t/evil.test" would be "//evil.test".
		"/\t/evil.test": "/", "/\n/evil.test": "/", "/x\\y": "/",
	} {
		if got := localRedirect(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// The server-side recovery signs an account out everywhere, its API tokens included: a token made
// from a stolen session must not outlive it.
func TestResetRevokesTokens(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	u, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		_ = store.db.QueryRow(ctx, `SELECT count(*) FROM api_tokens WHERE user_id=$1`, u.ID).Scan(&n)
		return n
	}
	if _, err := store.CreateAPIToken(ctx, u.ID, "ci", []byte("hash-1"), "sv_x"); err != nil || count() != 1 {
		t.Fatalf("token: %v %d", err, count())
	}
	if _, err := ResetPassword(ctx, store, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if count() != 0 {
		t.Fatalf("tokens left after a password reset: %d", count())
	}
}
