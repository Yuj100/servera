package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A provider's groups decide the workspaces they map to, and only the memberships the provider made
// (ADR 0073).
func TestGroupMappings(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, a, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.CreateWorkspace(ctx, owner.ID, "Design")
	if err != nil {
		t.Fatal(err)
	}
	c, err := store.CreateWorkspace(ctx, owner.ID, "Ops")
	if err != nil {
		t.Fatal(err)
	}
	p := SignInProvider{ID: uuid.New(), Kind: "oidc", Name: "Acme ID", Issuer: "https://id.acme.test", ClientID: "servera", JoinRole: "member",
		AllowedDomains: []string{}, GroupMappings: []GroupMapping{
			{Group: "engineering", WorkspaceID: a.ID, Role: "member"},
			{Group: "platform", WorkspaceID: a.ID, Role: "admin"},
			{Group: "design", WorkspaceID: b.ID, Role: "viewer"},
			{Group: "ops", WorkspaceID: c.ID, Role: "member"},
		}}
	if err := store.SaveSignInProvider(ctx, p, "secret"); err != nil {
		t.Fatal(err)
	}
	u, err := store.CreateSSOUser(ctx, p, "sub-1", "dev@acme.test", "Dev", []string{"Engineering", "platform"})
	if err != nil {
		t.Fatalf("a mapped group gives an account: %v", err)
	}
	// Made by hand: the provider never touches it, whatever the groups say.
	if _, err := store.db.Exec(ctx, `INSERT INTO workspace_members (workspace_id,user_id,role) VALUES ($1,$2,'admin')`, c.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	roles := func() map[uuid.UUID]string {
		t.Helper()
		rows, err := store.db.Query(ctx, `SELECT workspace_id, role FROM workspace_members WHERE user_id=$1`, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[uuid.UUID]string{}
		for rows.Next() {
			var id uuid.UUID
			var role string
			_ = rows.Scan(&id, &role)
			out[id] = role
		}
		return out
	}
	if r := roles(); r[a.ID] != "admin" || len(r) != 2 || r[c.ID] != "admin" {
		t.Fatalf("highest role of the groups: %v", r)
	}
	// Moved to design and ops: the engineering workspace goes, design comes, ops stays as made.
	if err := store.ApplyGroupMappings(ctx, p, u.ID, []string{"design", "ops"}); err != nil {
		t.Fatal(err)
	}
	if r := roles(); r[a.ID] != "" || r[b.ID] != "viewer" || r[c.ID] != "admin" {
		t.Fatalf("after moving: %v", r)
	}
	// No groups: only what the provider gave goes.
	if err := store.ApplyGroupMappings(ctx, p, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if r := roles(); len(r) != 1 || r[c.ID] != "admin" {
		t.Fatalf("without groups: %v", r)
	}
	// Someone in no mapped group, with no invitation, gets no account.
	if _, err := store.CreateSSOUser(ctx, p, "sub-2", "guest@acme.test", "Guest", []string{"marketing"}); err != errNoInvitation {
		t.Fatalf("an unmapped group made an account: %v", err)
	}
}

// Signing in through a provider that requires a group, with the groups in the identity token.
func TestSignInRequiresGroup(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	idp := newFakeIdP(t)
	defer idp.Close()
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{PublicURL: "http://servera.test"},
		loginLimiter: newLimiter(1000, time.Minute), accountLimiter: newLimiter(1000, time.Minute), inviteLimiter: newLimiter(1000, time.Minute)}
	srv.github = newGHClient(srv)
	mux := srv.routes()
	prov := SignInProvider{ID: uuid.New(), Kind: "oidc", Name: "Acme ID", Issuer: idp.URL, ClientID: "servera", JoinRole: "member",
		AllowedDomains: []string{}, GroupsClaim: "roles", RequireGroup: true,
		GroupMappings: []GroupMapping{{Group: "servera-users", WorkspaceID: ws.ID, Role: "member"}}}
	if err := store.SaveSignInProvider(ctx, prov, "secret"); err != nil {
		t.Fatal(err)
	}
	signIn := func(claims map[string]any) (string, bool) {
		t.Helper()
		idp.mu.Lock()
		idp.claims = claims
		idp.mu.Unlock()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/sso/"+prov.ID.String()+"/start?redirect=/projects", nil))
		auth, _ := url.Parse(rec.Header().Get("Location"))
		idp.mu.Lock()
		idp.nonce = auth.Query().Get("nonce")
		idp.mu.Unlock()
		req := httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=c&state="+url.QueryEscape(auth.Query().Get("state")), nil)
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookie && c.Value != "" {
				return rec.Header().Get("Location"), true
			}
		}
		return rec.Header().Get("Location"), false
	}
	if loc, ok := signIn(map[string]any{"sub": "x1", "email": "dev@acme.test", "email_verified": true, "roles": []string{"other"}}); ok ||
		!strings.Contains(loc, "none+of+the+groups") {
		t.Fatalf("someone in no mapped group: %s %v", loc, ok)
	}
	if loc, ok := signIn(map[string]any{"sub": "x1", "email": "dev@acme.test", "email_verified": true, "roles": "servera-users"}); !ok {
		t.Fatalf("a mapped group: %s", loc)
	}
	var role string
	if err := store.db.QueryRow(ctx, `SELECT m.role FROM workspace_members m JOIN users u ON u.id=m.user_id
		WHERE u.email='dev@acme.test' AND m.workspace_id=$1 AND m.managed_by=$2`, ws.ID, prov.ID).Scan(&role); err != nil || role != "member" {
		t.Fatalf("membership: %q %v", role, err)
	}
	// A disabled account does not get in, groups or not.
	if _, err := store.db.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE email='dev@acme.test'`); err != nil {
		t.Fatal(err)
	}
	if loc, ok := signIn(map[string]any{"sub": "x1", "email": "dev@acme.test", "email_verified": true, "roles": "servera-users"}); ok ||
		!strings.Contains(loc, "disabled") {
		t.Fatalf("a disabled account: %s %v", loc, ok)
	}
}

// SCIM: the provider provisions, deactivates and groups people with its own token (ADR 0073).
func TestSCIM(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	admin, ws, err := store.CreateOwner(ctx, "owner@acme.test", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE users SET admin=true WHERE id=$1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{PublicURL: "http://servera.test"}}
	mux := srv.routes()
	prov := SignInProvider{ID: uuid.New(), Kind: "oidc", Name: "Acme ID", Issuer: "https://id.acme.test", ClientID: "servera", JoinRole: "member",
		AllowedDomains: []string{"acme.test"}, GroupMappings: []GroupMapping{{Group: "Engineering", WorkspaceID: ws.ID, Role: "member"}}}
	if err := store.SaveSignInProvider(ctx, prov, "secret"); err != nil {
		t.Fatal(err)
	}
	token, hash := newToken(scimTokenPrefix)
	if _, err := store.db.Exec(ctx, `UPDATE sign_in_providers SET scim_token_hash=$2 WHERE id=$1`, prov.ID, hash); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/scim/v2/" + prov.ID.String()
	call := func(tok, method, path string, body any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, base+path, &buf)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/scim+json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := call("scim_wrong", http.MethodGet, "/Users", nil); code != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d", code)
	}
	code, created := call(token, http.MethodPost, "/Users", map[string]any{"schemas": []string{scimUserSchema}, "userName": "dev@acme.test",
		"name": map[string]string{"givenName": "Dev", "familyName": "One"}, "externalId": "00u1", "active": true})
	if code != http.StatusCreated || created["userName"] != "dev@acme.test" || created["active"] != true {
		t.Fatalf("create: %d %v", code, created)
	}
	uid, _ := created["id"].(string)
	if code, _ := call(token, http.MethodPost, "/Users", map[string]any{"userName": "x@elsewhere.test"}); code != http.StatusForbidden {
		t.Fatalf("an address outside the provider's domains: %d", code)
	}
	if code, list := call(token, http.MethodGet, `/Users?filter=`+url.QueryEscape(`userName eq "dev@acme.test"`), nil); code != http.StatusOK || list["totalResults"] != float64(1) {
		t.Fatalf("filter: %d %v", code, list)
	}
	// A group with the person in it gives the mapped workspace; leaving it takes it away.
	code, group := call(token, http.MethodPost, "/Groups", map[string]any{"displayName": "Engineering", "members": []map[string]string{{"value": uid}}})
	if code != http.StatusCreated {
		t.Fatalf("group: %d %v", code, group)
	}
	gid, _ := group["id"].(string)
	member := func() bool {
		var ok bool
		_ = store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspace_members WHERE workspace_id=$1 AND user_id=$2)`, ws.ID, uuid.MustParse(uid)).Scan(&ok)
		return ok
	}
	if !member() {
		t.Fatal("the group did not give the workspace")
	}
	if code, _ := call(token, http.MethodPatch, "/Groups/"+gid, map[string]any{"schemas": []string{scimPatchSchema},
		"Operations": []map[string]any{{"op": "remove", "path": `members[value eq "` + uid + `"]`}}}); code != http.StatusOK || member() {
		t.Fatalf("leaving the group: %d %v", code, member())
	}
	// Deactivated: its token stops working at once.
	tok, th := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, uuid.MustParse(uid), "cli", th, tok[:8]); err != nil {
		t.Fatal(err)
	}
	if code, u := call(token, http.MethodPatch, "/Users/"+uid, map[string]any{"schemas": []string{scimPatchSchema},
		"Operations": []map[string]any{{"op": "Replace", "value": map[string]any{"active": "False"}}}}); code != http.StatusOK || u["active"] != false {
		t.Fatalf("deactivate: %d %v", code, u)
	}
	if _, _, err := store.APITokenScope(ctx, hashToken(tok)); err == nil {
		t.Fatal("a disabled account's token still works")
	}
	// The last administrator who can sign in without the provider stays.
	if code, _ := call(token, http.MethodDelete, "/Users/"+admin.ID.String(), nil); code != http.StatusForbidden {
		t.Fatalf("an administrator deactivated through SCIM: %d", code)
	}
	if code, _ := call(token, http.MethodDelete, "/Users/"+uid, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	var disabled bool
	if err := store.db.QueryRow(ctx, `SELECT disabled_at IS NOT NULL FROM users WHERE id=$1`, uuid.MustParse(uid)).Scan(&disabled); err != nil || !disabled {
		t.Fatalf("a deleted user is kept, disabled: %v %v", disabled, err)
	}
}
