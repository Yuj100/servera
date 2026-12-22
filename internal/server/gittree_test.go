package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func folderMap(t gitTreeResponse) map[string]string {
	m := map[string]string{}
	for _, f := range t.Folders {
		m[f.Path] = strings.Join(f.Extensions, ",")
	}
	return m
}

func TestFoldersOf(t *testing.T) {
	tree := foldersOf([]string{
		"README.md", "go.mod",
		"apps/api/main.go", "apps/api/handlers/user.go", "apps/api/handlers/user_test.go",
		"apps/web/src/App.tsx", "apps/web/src/index.css", "apps/web/package.json",
		"www/Dockerfile", "www/public/index.html",
		".github/workflows/ci.yml", "apps/web/.vscode/settings.json", "apps/web/.env.example",
	}, false)
	m := folderMap(tree)
	want := map[string]string{
		"":                  "go,tsx,css,html,json,md,mod",
		"apps":              "go,tsx,css,json",
		"apps/api":          "go",
		"apps/api/handlers": "go",
		"apps/web":          "tsx,css,json",
		"apps/web/src":      "tsx,css",
		"www":               "html",
		"www/public":        "html",
	}
	if len(m) != len(want) {
		t.Errorf("folders = %v", m)
	}
	for k, v := range want {
		// The most common extension first, ties by name: compare the sets, and the first where
		// one extension outnumbers the rest.
		got, exp := strings.Split(m[k], ","), strings.Split(v, ",")
		sort.Strings(got)
		sort.Strings(exp)
		if strings.Join(got, ",") != strings.Join(exp, ",") {
			t.Errorf("%q: got %q, want the set %q", k, m[k], v)
		}
	}
	if m[""][:2] != "go" || m["apps"][:2] != "go" {
		t.Errorf("the most common extension must come first: %q, %q", m[""], m["apps"])
	}
	if _, ok := m[".github"]; ok {
		t.Error("a dot folder was listed")
	}
	if tree.Folders[0].Path != "" || tree.Truncated {
		t.Errorf("root first, not truncated: %+v", tree.Folders[0])
	}
	for i := 1; i < len(tree.Folders); i++ {
		if tree.Folders[i-1].Path > tree.Folders[i].Path {
			t.Fatal("folders are not in path order")
		}
	}
}

func TestAppsOf(t *testing.T) {
	for name, c := range map[string]struct {
		files string
		want  string
	}{
		"one app":              {"package.json src/index.ts lib/util/package.json", ""},
		"nothing recognised":   {"README.md notes/a.txt", "none"},
		"a workspace":          {"package.json apps/web/package.json apps/api/Dockerfile packages/ui/package.json", ",apps/api,apps/web"},
		"services":             {"services/mail/go.mod services/mail/cmd/main.go services/web/Gemfile README.md", "services/mail,services/web"},
		"a package that runs":  {"package.json packages/worker/Dockerfile packages/ui/package.json", ",packages/worker"},
		"front and back":       {"README.md backend/pyproject.toml frontend/package.json e2e/package.json", "backend,frontend"},
		"one folder":           {"README.md app/composer.json docs/index.md", "app"},
		"a root with a site":   {"go.mod web/package.json", ""},
		"dot folders are left": {".github/package.json app/.tools/go.mod app/go.mod", "app"},
	} {
		got := appsOf(strings.Fields(c.files))
		if joined := strings.Join(got, ","); joined != c.want && !(c.want == "none" && len(got) == 0) || c.want == "" && len(got) != 1 {
			t.Errorf("%s: apps = %q, want %q", name, got, c.want)
		}
	}
	if tree := foldersOf([]string{"README.md"}, false); tree.Apps == nil {
		t.Error("apps must never be null")
	}
}

func TestFoldersOfKeepsShallowFolders(t *testing.T) {
	var files []string
	for i := 0; i < treeMaxFolders+50; i++ {
		files = append(files, "deep/"+strings.Repeat("x", 1+i%5)+"/"+string(rune('a'+i%26))+"/"+strings.Repeat("y", i)+"/f.go")
	}
	files = append(files, "top/a.go")
	tree := foldersOf(files, false)
	if !tree.Truncated || len(tree.Folders) != treeMaxFolders {
		t.Fatalf("truncated %v, %d folders", tree.Truncated, len(tree.Folders))
	}
	if _, ok := folderMap(tree)["top"]; !ok {
		t.Error("a shallow folder was dropped for deep ones")
	}
}

func TestFileExt(t *testing.T) {
	for name, want := range map[string]string{
		"page.tsx": "tsx", "Dockerfile": "", ".env": "", "archive.tar.gz": "gz", "a.": "",
		"Main.GO": "go", "weird.ext-with-dash": "", "x.verylongextension": "",
	} {
		if got := fileExt(name); got != want {
			t.Errorf("fileExt(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestConnectionTrees(t *testing.T) {
	ctx := context.Background()
	_, gitea := newFakeGit(t, gitKindGitea, "gtok")
	tree, err := gitea.tree(ctx, "ayse/app", "main")
	if err != nil || tree.Commit != "c0ffee" {
		t.Fatalf("gitea tree = %+v, %v", tree, err)
	}
	if m := folderMap(tree); m["apps/api"] != "go,mod" || m[""] != "go,md,mod" || len(m) != 3 {
		t.Errorf("gitea folders = %v (both pages read?)", m)
	}
	// A second read of the same commit comes from the cache.
	if again, err := gitea.tree(ctx, "ayse/app", "main"); err != nil || len(again.Folders) != len(tree.Folders) {
		t.Errorf("cached tree = %+v, %v", again, err)
	}

	_, gitlab := newFakeGit(t, gitKindGitLab, "glpat")
	tree, err = gitlab.tree(ctx, "acme/sub/app", "main")
	if err != nil || tree.Commit != "beef" {
		t.Fatalf("gitlab tree = %+v, %v", tree, err)
	}
	if m := folderMap(tree); m["web/src"] != "tsx" || len(m) != 3 {
		t.Errorf("gitlab folders = %v", m)
	}
}

// A repository on a public server is read without a connection, and without a token; on any other
// server nothing is read.
func TestPublicServers(t *testing.T) {
	f, c := newFakeGit(t, gitKindGitLab, "")
	old := publicServers
	publicServers = []GitConnection{c}
	defer func() { publicServers = old }()
	srv := &Server{}
	repo := c.BaseURL + "/acme/sub/app.git"
	tree, err := srv.repoTree(t.Context(), uuid.Nil, repo, "")
	if err != nil || tree.Commit != "beef" || len(folderMap(tree)) != 3 {
		t.Fatalf("tree = %+v, %v", tree, err)
	}
	if def, _, branches, err := srv.repoBranches(t.Context(), uuid.Nil, repo); err != nil || def != "main" || len(branches) != 2 {
		t.Errorf("branches = %q %v %v", def, branches, err)
	}
	for _, a := range f.auth {
		if a != "" {
			t.Errorf("a token was sent: %q", a)
		}
	}
	if _, err := srv.repoTree(t.Context(), uuid.Nil, "https://git.example.com/acme/app", ""); !errors.Is(err, errRepoUnreadable) {
		t.Errorf("a server nobody connected: %v", err)
	}
	// Nothing listens there any more: the reason has no token to hide.
	gone := GitConnection{Kind: gitKindGitea, BaseURL: "http://127.0.0.1:1"}
	if _, err := gone.api(t.Context(), http.MethodGet, "/x", nil, nil); err == nil || strings.Contains(err.Error(), "<token>") {
		t.Errorf("an error without a token: %v", err)
	}
}

func TestGiteaCompare(t *testing.T) {
	ctx := context.Background()
	_, c := newFakeGit(t, gitKindGitea, "gtok")
	files, ok := c.compare(ctx, "ayse/app", "a", "b")
	if !ok || strings.Join(files, ",") != "www/index.html,go.mod" {
		t.Errorf("compare = %v %v", files, ok)
	}
	if _, ok := c.compare(ctx, "ayse/app", "old", "b"); ok {
		t.Error("commits without their files must read as unknown")
	}
	if _, ok := c.compare(ctx, "ayse/app", "", "b"); ok {
		t.Error("no base must read as unknown")
	}
}

// A public GitHub repository's tree, read anonymously: the default branch, its head commit, the
// recursive tree, and the cache for that commit.
func TestGitHubTree(t *testing.T) {
	var treeReads int
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a public repository is read anonymously")
		}
		switch r.URL.Path {
		case "/repos/acme/shop":
			_, _ = w.Write([]byte(`{"default_branch":"trunk"}`))
		case "/repos/acme/shop/branches/trunk":
			_, _ = w.Write([]byte(`{"commit":{"sha":"abc123","commit":{"tree":{"sha":"tree9"}}}}`))
		case "/repos/acme/shop/git/trees/tree9":
			treeReads++
			if r.URL.Query().Get("recursive") != "1" {
				t.Error("the tree must be read recursively")
			}
			_, _ = w.Write([]byte(`{"tree":[{"path":"apps","type":"tree"},{"path":"apps/api/main.go","type":"blob"},{"path":"Dockerfile","type":"blob"}],"truncated":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	old := githubAPI
	githubAPI = gh.URL
	defer func() { githubAPI = old }()
	srv := &Server{}
	srv.github = newGHClient(srv)
	for range 2 {
		tree, err := srv.repoTree(t.Context(), uuid.Nil, "https://github.com/acme/shop.git", "")
		if err != nil || tree.Commit != "abc123" || !tree.Truncated {
			t.Fatalf("tree = %+v, %v", tree, err)
		}
		if m := folderMap(tree); m["apps/api"] != "go" || len(m) != 3 {
			t.Errorf("folders = %v", m)
		}
	}
	if treeReads != 1 {
		t.Errorf("the tree of one commit was read %d times", treeReads)
	}
	if _, err := srv.repoTree(t.Context(), uuid.Nil, "acme/missing", ""); !errors.Is(err, errRepoUnreadable) {
		t.Errorf("a missing repository: %v", err)
	}
	if _, err := srv.repoTree(t.Context(), uuid.Nil, "acme/shop", "../x"); err == nil {
		t.Error("a branch with .. was taken")
	}
}
