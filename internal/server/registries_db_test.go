package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// The registries a workspace keeps: admins add and change them, members only see them, and the
// token never comes back.
func TestRegistryCredentialsRoutes(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	invite, err := store.CreateInvite(ctx, workspace.ID, "member@example.com", "member", owner.ID, hashToken("member@example.com"), nil)
	if err != nil {
		t.Fatal(err)
	}
	member, err := store.CreateInvitedUser(ctx, invite, "member", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	bearer := func(userID uuid.UUID) string {
		t.Helper()
		token, hash := newToken(tokenPrefix)
		if _, err := store.CreateAPIToken(ctx, userID, "test", hash, token[:8]); err != nil {
			t.Fatal(err)
		}
		return token
	}
	ownerToken, memberToken := bearer(owner.ID), bearer(member.ID)
	mux := (&Server{store: store}).routes()
	call := func(token, method, path string, body any) (int, string) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/workspaces/"+workspace.ID.String()+path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	add := map[string]any{"registry": "https://GHCR.io/Acme", "username": "acme-bot", "password": "ghp_secret-token", "skipCheck": true}
	if code, _ := call(memberToken, http.MethodPost, "/registries", add); code != http.StatusForbidden {
		t.Fatalf("a member added credentials: %d", code)
	}
	code, body := call(ownerToken, http.MethodPost, "/registries", add)
	if code != http.StatusOK || strings.Contains(body, "ghp_secret-token") || !strings.Contains(body, `"registry":"ghcr.io/acme"`) {
		t.Fatalf("add: %d %s", code, body)
	}
	var saved saveRegistryResponse
	_ = json.Unmarshal([]byte(body), &saved)
	if code, body := call(ownerToken, http.MethodPost, "/registries", add); code != http.StatusConflict {
		t.Fatalf("the same registry twice: %d %s", code, body)
	}

	code, body = call(memberToken, http.MethodGet, "/registries", nil)
	if code != http.StatusOK || !strings.Contains(body, "acme-bot") || strings.Contains(body, "ghp_secret-token") {
		t.Fatalf("a member's list: %d %s", code, body)
	}

	// An empty token keeps the saved one; the username changes.
	id := saved.Registry.ID.String()
	if code, body := call(ownerToken, http.MethodPatch, "/registries/"+id, map[string]any{"username": "acme-ci", "skipCheck": true}); code != http.StatusOK {
		t.Fatalf("change: %d %s", code, body)
	}
	got, err := store.GetRegistryCredential(ctx, workspace.ID, saved.Registry.ID)
	if err != nil || got.Username != "acme-ci" || got.secret != "ghp_secret-token" {
		t.Fatalf("after the change: %+v, %v", got, err)
	}

	if code, _ := call(memberToken, http.MethodDelete, "/registries/"+id, nil); code != http.StatusForbidden {
		t.Fatalf("a member deleted credentials: %d", code)
	}
	if code, _ := call(ownerToken, http.MethodDelete, "/registries/"+id, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, body := call(ownerToken, http.MethodGet, "/registries", nil); code != http.StatusOK || !strings.Contains(body, `"registries":[]`) {
		t.Fatalf("after delete: %d %s", code, body)
	}
}

// What a workspace may run of the images on a server: anything while it is alone or for who administers
// the servers, else what the registry gives it or it ran before.
func TestImageCopies(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	const image = "ghcr.io/acme/api:1"
	digest := "sha256:" + strings.Repeat("a", 64)
	f.exec(t, `UPDATE deployments SET image=$2 WHERE id=$1`, f.deployment.ID, "ghcr.io/acme/api:0.9@"+digest)
	ask := func(service uuid.UUID, by *uuid.UUID, ref string) *protocol.ImageCopies {
		t.Helper()
		c, err := f.s.imageCopies(ctx, service, by, ref)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := ask(f.service.ID, nil, image); c != nil {
		t.Fatalf("alone: %+v", c)
	}

	invite, err := f.store.CreateInvite(ctx, workspaceOf(t, f), "member@example.com", "member", f.owner.ID, hashToken("member@example.com"), nil)
	if err != nil {
		t.Fatal(err)
	}
	member, err := f.store.CreateInvitedUser(ctx, invite, "member", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.store.CreateWorkspace(ctx, member.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	project, _, err := f.store.CreateProject(ctx, other.ID, "theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := f.store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if c := ask(theirs.ID, &f.owner.ID, image); c != nil {
		t.Errorf("an administrator: %+v", c)
	}
	if c := ask(f.service.ID, nil, image); c == nil || !slices.Equal(c.Known, []string{digest}) || !c.Unasked {
		t.Errorf("who ran it: %+v", c)
	}
	if c := ask(f.service.ID, nil, "ghcr.io/acme/web:1"); c == nil || len(c.Known) != 0 {
		t.Errorf("another repository: %+v", c)
	}
	if c := ask(theirs.ID, &member.ID, image); c == nil || len(c.Known) != 0 || !c.Unasked {
		t.Errorf("who did not: %+v", c)
	}
	if _, err := f.store.SaveRegistryCredential(ctx, RegistryCredential{workspaceID: workspaceOf(t, f), Registry: "ghcr.io/acme", Username: "bot", secret: "x"}); err != nil {
		t.Fatal(err)
	}
	if c := ask(theirs.ID, &member.ID, image); c == nil || c.Unasked {
		t.Errorf("a registry another workspace signs in to: %+v", c)
	}
	if c := ask(theirs.ID, &member.ID, "nginx:1"); c == nil || !c.Unasked {
		t.Errorf("a registry nobody signs in to: %+v", c)
	}
}

func workspaceOf(t *testing.T, f *keptFixture) uuid.UUID {
	t.Helper()
	return f.s.workspaceOfService(t.Context(), f.service.ID)
}

// A service's first deployment is its creator's: an administrator's runs an image that only the server
// has, also beside other workspaces.
func TestFirstDeploymentIsTheCreators(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.s.registry = newRegistryClient(&http.Client{Transport: noNetwork{}})
	for _, c := range []struct{ name, path, body string }{
		{"made", "/services", `{"name":"made","source":{"type":"image","image":"tools/only-here:1"},"deploy":true}`},
		{"composed", "/compose", `{"content":"services:\n  composed:\n    image: tools/only-here:1\n"}`},
	} {
		if res := f.ask(t, http.MethodPost, "/projects/"+f.project.ID.String()+c.path, c.body); res.Code != http.StatusCreated && res.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, res.Code, res.Body)
		}
		var by *uuid.UUID
		f.one(t, &by, `SELECT d.triggered_by FROM deployments d JOIN services s ON s.id=d.service_id WHERE s.name=$1 AND d.trigger='create'`, c.name)
		if by == nil || *by != f.owner.ID {
			t.Errorf("%s: asked for by %v, want the owner", c.name, by)
		}
	}
}
