package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// A Git server's token is replaced in place: what was made with the old one stays.
func TestReplaceGitToken(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, ask := t.Context(), f.signedIn(t)
	_, c := newFakeGit(t, gitKindGitLab, "expired")
	c.Account, c.Name = "bot-1", "git.example.com · bot-1"
	c, err := f.store.CreateGitConnection(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.grantGit(ctx, f.project.WorkspaceID, c.grantName()); err != nil {
		t.Fatal(err)
	}
	if err := f.store.saveGitHook(ctx, c.ID, gitHook{repo: "acme/sub/app", hookID: "41", secret: "s3cret"}); err != nil {
		t.Fatal(err)
	}
	path := "/git/connections/" + c.ID.String()
	for _, body := range []string{`{"token":" "}`, `{"token":"wrong"}`} {
		if w := ask(ctx, http.MethodPatch, path, body); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if got, _ := f.store.GetGitConnection(ctx, c.ID); got.token != "expired" || got.Account != "bot-1" {
		t.Fatalf("a refused token took the place of the old one: %+v", got)
	}
	w := ask(ctx, http.MethodPatch, path, `{"token":" glpat "}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "glpat") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got, err := f.store.GetGitConnection(ctx, c.ID)
	if err != nil || got.token != "glpat" || got.Account != "tayfun" || got.Name != "git.example.com · tayfun" || got.BaseURL != c.BaseURL {
		t.Errorf("%+v (%v)", got, err)
	}
	if grant, err := f.store.GitHubAccess(ctx, f.project.WorkspaceID); err != nil || !grant.connection(got) {
		t.Errorf("its workspace lost it: %v %v", grant, err)
	}
	if w := ask(ctx, http.MethodPatch, "/git/connections/"+uuid.NewString(), `{"token":"glpat"}`); w.Code != http.StatusNotFound {
		t.Errorf("one that is not there: %d", w.Code)
	}
}
