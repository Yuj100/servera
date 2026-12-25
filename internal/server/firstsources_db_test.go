package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Who connects GitHub sees its repositories in the workspace they did it from: in the first one of a new
// installation, and in one that was made before there was a GitHub to choose.
func TestConnectedGitHubIsSeenWhereItWasConnected(t *testing.T) {
	f := newKeptFixture(t)
	f.s.github = newGHClient(f.s)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/app/installations":
			_, _ = io.WriteString(w, `[{"id":7,"account":{"login":"Acme","type":"User"}},{"id":8,"account":{"login":"Friends","type":"Organization"}}]`)
		case strings.HasSuffix(r.URL.Path, "/access_tokens"):
			_ = json.NewEncoder(w).Encode(map[string]any{"token": strings.Split(r.URL.Path, "/")[3], "expires_at": time.Now().Add(time.Hour)})
		case r.URL.Path == "/installation/repositories" && r.Header.Get("Authorization") == "Bearer 7":
			_, _ = io.WriteString(w, `{"repositories":[{"full_name":"Acme/shop","private":true}]}`)
		case r.URL.Path == "/installation/repositories":
			_, _ = io.WriteString(w, `{"repositories":[{"full_name":"Friends/blog","private":true}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	old := githubAPI
	githubAPI = gh.URL
	defer func() { githubAPI = old }()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.saveSealed(t.Context(), settingGitHubApp, githubApp{ID: 42, Slug: "servera", Owner: "Acme",
		PEM: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetSetting(t.Context(), approvedGitHubSetting, []string{"acme"}); err != nil {
		t.Fatal(err)
	}
	ask := f.signedIn(t)
	repos := func(ws uuid.UUID) string {
		t.Helper()
		w := ask(t.Context(), http.MethodGet, "/git/repos?workspace="+ws.String(), "")
		var list []gitRepo
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		names := []string{}
		for _, r := range list {
			names = append(names, r.FullName)
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	// trip goes to GitHub from a workspace and comes back with an installation.
	trip := func(body, installation string) {
		t.Helper()
		w := ask(t.Context(), http.MethodPost, "/github/install", body)
		var link githubInstallLinkResponse
		if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil || link.URL == "" {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		u, err := url.Parse(link.URL)
		if err != nil {
			t.Fatal(err)
		}
		if w := ask(t.Context(), http.MethodGet, "/github/setup?installation_id="+installation+"&state="+u.Query().Get("state"), ""); w.Code != http.StatusFound {
			t.Fatalf("back from GitHub: %d %s", w.Code, w.Body)
		}
	}
	first := f.project.WorkspaceID
	if got := repos(first); got != "Acme/shop" {
		t.Errorf("the first workspace of a new installation sees %q", got)
	}
	second, err := f.store.CreateWorkspace(t.Context(), f.owner.ID, "Clients")
	if err != nil {
		t.Fatal(err)
	}
	trip(`{"returnTo":"new"}`, "7") // an app from before this says no workspace
	if got := repos(second.ID); got != "" {
		t.Errorf("a workspace that was given nothing sees %q", got)
	}
	trip(`{"returnTo":"new","workspace":"`+second.ID.String()+`"}`, "8")
	if got := repos(second.ID); got != "Friends/blog" {
		t.Errorf("the workspace it was connected from sees %q", got)
	}
	if got := repos(first); got != "Acme/shop Friends/blog" {
		t.Errorf("the workspace with every account sees %q", got)
	}
	// One that has gone meanwhile stops nobody from coming back.
	trip(`{"workspace":"`+uuid.NewString()+`"}`, "7")
}

// An installation made without it gets it with the update, unless somebody chose the accounts.
func TestTheOnlyWorkspaceGetsItsSourcesBack(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../db/migrations/00087_first_workspace_sources.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	for name, c := range map[string]struct {
		before func(t *testing.T, f *keptFixture)
		want   string
	}{
		"nothing was given": {func(*testing.T, *keptFixture) {}, "*"},
		"only a GitLab": {func(t *testing.T, f *keptFixture) {
			f.exec(t, `INSERT INTO github_access VALUES ($1,'gitlab:x')`, f.project.WorkspaceID)
		}, "* gitlab:x"},
		"an account was chosen": {func(t *testing.T, f *keptFixture) {
			f.exec(t, `INSERT INTO github_access VALUES ($1,'acme')`, f.project.WorkspaceID)
		}, "acme"},
		"none was chosen": {func(t *testing.T, f *keptFixture) {
			f.exec(t, `INSERT INTO audit_log (id,action,target_id) VALUES ($1,'workspace.github',$2)`, uuid.New(), f.project.WorkspaceID)
		}, ""},
		"there are two": {func(t *testing.T, f *keptFixture) {
			if _, err := f.store.CreateWorkspace(t.Context(), f.owner.ID, "Clients"); err != nil {
				t.Fatal(err)
			}
		}, ""},
		"it is not the first": {func(t *testing.T, f *keptFixture) {
			f.exec(t, `INSERT INTO workspaces (id,name,slug,created_at,deleted_at) VALUES ($1,'Old','old',now() - interval '1 day',now())`, uuid.New())
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newKeptFixture(t)
			f.exec(t, `DELETE FROM github_access`)
			c.before(t, f)
			for range 2 {
				if err := f.store.atomically(t.Context(), func(ctx context.Context) error {
					_, err := f.store.db.Exec(ctx, up)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			var got string
			f.one(t, &got, `SELECT coalesce(string_agg(account, ' ' ORDER BY account COLLATE "C"), '') FROM github_access WHERE workspace_id=$1`, f.project.WorkspaceID)
			if got != c.want {
				t.Errorf("it may use %q, not %q", got, c.want)
			}
		})
	}
}
