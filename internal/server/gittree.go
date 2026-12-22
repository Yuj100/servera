package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// The folders of a repository at a branch's head, for the root directory and watch path
// settings: each folder with the file types under it, so the dashboard can offer /apps/api/** and
// /apps/api/**/*.ts as GitHub, Gitea, Forgejo or GitLab list the files.

type gitTreeRequest struct {
	gitReposRequest
	Repo   string `query:"repo" required:"true" description:"A GitHub owner/name or the repository's HTTPS URL."`
	Branch string `query:"branch" description:"The branch; empty: the repository's default branch."`
}

type gitTreeFolder struct {
	// Path from the repository root, without slashes at either end; "" is the root itself.
	Path string `json:"path"`
	// The extensions (without the dot) of the files anywhere under the folder, most common first.
	Extensions []string `json:"extensions" nullable:"false"`
}

type gitTreeResponse struct {
	Commit  string          `json:"commit"`
	Folders []gitTreeFolder `json:"folders" nullable:"false"`
	// Apps are the folders an app can be deployed from, "" for the repository's root: more than one
	// in a monorepo, where Add asks which.
	Apps []string `json:"apps" nullable:"false" description:"The folders that hold an app of their own, in path order; an empty string is the root."`
	// Truncated: the provider listed only part of a very large repository, or Servera kept only
	// part of it; the folders are those it saw.
	Truncated bool `json:"truncated"`
}

const (
	treeMaxFiles      = 50000 // files read from a provider for one tree
	treeMaxFolders    = 3000  // folders answered
	treeMaxExtensions = 8     // extensions answered per folder
	treeCacheSize     = 64
)

// treeCache keeps trees by repository and commit: a commit's tree never changes.
var treeCache = struct {
	sync.Mutex
	order []string
	m     map[string]gitTreeResponse
}{m: map[string]gitTreeResponse{}}

func cachedTree(key string) (gitTreeResponse, bool) {
	treeCache.Lock()
	defer treeCache.Unlock()
	t, ok := treeCache.m[key]
	return t, ok
}

func storeTree(key string, t gitTreeResponse) {
	treeCache.Lock()
	defer treeCache.Unlock()
	if _, ok := treeCache.m[key]; ok {
		return
	}
	treeCache.m[key] = t
	treeCache.order = append(treeCache.order, key)
	for len(treeCache.order) > treeCacheSize {
		delete(treeCache.m, treeCache.order[0])
		treeCache.order = treeCache.order[1:]
	}
}

// githubTree answers GET /git/tree.
func (s *Server) githubTree(w http.ResponseWriter, r *http.Request) {
	if s.denyRestricted(w, r) {
		return
	}
	ws, err := s.githubWorkspace(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	tree, err := s.repoTree(r.Context(), ws, strings.TrimSpace(q.Get("repo")), strings.TrimSpace(q.Get("branch")))
	if errors.Is(err, errRepoUnreadable) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tree)
}

// repoTree reads a repository's folders at a branch's head (the default branch when empty), as
// repoBranches reads its branches: a GitHub repository through the App, the token or anonymously,
// any other through the workspace's connection on its host.
func (s *Server) repoTree(ctx context.Context, ws uuid.UUID, repo, branch string) (gitTreeResponse, error) {
	if strings.ContainsAny(branch, "\x00\n\r") || strings.Contains(branch, "..") {
		return gitTreeResponse{}, validationError{errors.New("branch is not a valid branch name")}
	}
	gh := strings.TrimSuffix(strings.TrimPrefix(repo, "https://github.com/"), ".git")
	if !strings.Contains(repo, "://") || strings.HasPrefix(repo, "https://github.com/") {
		if !githubRepoRe.MatchString(gh) || strings.Contains(gh, "..") {
			return gitTreeResponse{}, validationError{errors.New("repo must be owner/name on GitHub, or a repository's https URL")}
		}
		auth := ""
		if tok := s.tokenForRepo(ctx, ws, gh); tok != "" {
			auth = "Bearer " + tok
		}
		if branch == "" {
			var meta struct {
				DefaultBranch string `json:"default_branch"`
			}
			if err := s.github.do(ctx, http.MethodGet, "/repos/"+gh, auth, nil, &meta); err != nil {
				return gitTreeResponse{}, errRepoUnreadable
			}
			branch = meta.DefaultBranch
		}
		var head struct {
			Commit struct {
				SHA    string `json:"sha"`
				Commit struct {
					Tree struct {
						SHA string `json:"sha"`
					} `json:"tree"`
				} `json:"commit"`
			} `json:"commit"`
		}
		if err := s.github.do(ctx, http.MethodGet, "/repos/"+gh+"/branches/"+url.PathEscape(branch), auth, nil, &head); err != nil {
			return gitTreeResponse{}, errRepoUnreadable
		}
		key := "github/" + gh + "@" + head.Commit.SHA
		if t, ok := cachedTree(key); ok {
			return t, nil
		}
		var res struct {
			Tree []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			} `json:"tree"`
			Truncated bool `json:"truncated"`
		}
		if err := s.github.do(ctx, http.MethodGet, "/repos/"+gh+"/git/trees/"+head.Commit.Commit.Tree.SHA+"?recursive=1", auth, nil, &res); err != nil {
			return gitTreeResponse{}, errRepoUnreadable
		}
		files := make([]string, 0, len(res.Tree))
		for _, e := range res.Tree {
			if e.Type == "blob" {
				files = append(files, e.Path)
			}
		}
		t := foldersOf(files, res.Truncated)
		t.Commit = head.Commit.SHA
		storeTree(key, t)
		return t, nil
	}
	cred := s.gitCredential(ctx, ws, repo)
	if cred.conn == nil {
		return gitTreeResponse{}, errRepoUnreadable
	}
	t, err := cred.conn.tree(ctx, cred.repo, branch)
	if err != nil {
		return gitTreeResponse{}, errRepoUnreadable
	}
	return t, nil
}

// tree lists a repository's folders at a branch's head (the default branch when empty) through
// a Gitea, Forgejo or GitLab connection.
func (c GitConnection) tree(ctx context.Context, repo, branch string) (gitTreeResponse, error) {
	if branch == "" {
		def, _, _, err := c.branches(ctx, repo)
		if err != nil {
			return gitTreeResponse{}, err
		}
		branch = def
	}
	var files []string
	truncated := false
	if c.Kind == gitKindGitLab {
		var b struct {
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		if _, err := c.api(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/repository/branches/%s", gitlabID(repo), url.PathEscape(branch)), nil, &b); err != nil {
			return gitTreeResponse{}, err
		}
		key := "gitlab/" + c.BaseURL + "/" + repo + "@" + b.Commit.ID
		if t, ok := cachedTree(key); ok {
			return t, nil
		}
		const per = 100
		for page := 1; ; page++ {
			if len(files) >= treeMaxFiles {
				truncated = true
				break
			}
			var es []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			}
			if _, err := c.api(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/repository/tree?recursive=true&ref=%s&per_page=%d&page=%d",
				gitlabID(repo), url.QueryEscape(b.Commit.ID), per, page), nil, &es); err != nil {
				if page == 1 {
					return gitTreeResponse{}, err
				}
				truncated = true
				break
			}
			for _, e := range es {
				if e.Type == "blob" {
					files = append(files, e.Path)
				}
			}
			if len(es) < per {
				break
			}
		}
		t := foldersOf(files, truncated)
		t.Commit = b.Commit.ID
		storeTree(key, t)
		return t, nil
	}
	var b struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if _, err := c.api(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/branches/%s", repo, url.PathEscape(branch)), nil, &b); err != nil {
		return gitTreeResponse{}, err
	}
	key := "gitea/" + c.BaseURL + "/" + repo + "@" + b.Commit.ID
	if t, ok := cachedTree(key); ok {
		return t, nil
	}
	// Gitea pages a recursive tree; its default page size is 1000 entries.
	for page := 1; ; page++ {
		if len(files) >= treeMaxFiles {
			truncated = true
			break
		}
		var res struct {
			Tree []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			} `json:"tree"`
			Truncated  bool `json:"truncated"`
			TotalCount int  `json:"total_count"`
		}
		if _, err := c.api(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/git/trees/%s?recursive=true&per_page=1000&page=%d", repo, b.Commit.ID, page), nil, &res); err != nil {
			if page == 1 {
				return gitTreeResponse{}, err
			}
			truncated = true
			break
		}
		for _, e := range res.Tree {
			if e.Type == "blob" {
				files = append(files, e.Path)
			}
		}
		if !res.Truncated || len(res.Tree) == 0 {
			break
		}
	}
	t := foldersOf(files, truncated)
	t.Commit = b.Commit.ID
	storeTree(key, t)
	return t, nil
}

// foldersOf turns a repository's file paths into its folders, each with the file extensions found
// anywhere under it. Folders whose name starts with a dot (.github, .vscode) are left out: nothing
// in them goes into a build. The root ("") comes first, then folders in path order.
func foldersOf(files []string, truncated bool) gitTreeResponse {
	exts := map[string]map[string]int{} // folder → extension → files
	add := func(folder, ext string) {
		m := exts[folder]
		if m == nil {
			m = map[string]int{}
			exts[folder] = m
		}
		if ext != "" {
			m[ext]++
		}
	}
	for _, f := range files {
		f = strings.Trim(f, "/")
		if f == "" || hiddenPath(f) {
			continue
		}
		ext := fileExt(path.Base(f))
		dir := path.Dir(f)
		if dir == "." {
			dir = ""
		}
		add("", ext)
		for d := dir; d != ""; d = parentDir(d) {
			add(d, ext)
		}
	}
	out := gitTreeResponse{Folders: []gitTreeFolder{}, Apps: appsOf(files), Truncated: truncated}
	names := make([]string, 0, len(exts))
	for d := range exts {
		names = append(names, d)
	}
	sort.Strings(names)
	if len(names) > treeMaxFolders {
		// Keep the shallowest folders: they are the ones people watch.
		sort.SliceStable(names, func(i, j int) bool { return strings.Count(names[i], "/") < strings.Count(names[j], "/") })
		names = names[:treeMaxFolders]
		sort.Strings(names)
		out.Truncated = true
	}
	for _, d := range names {
		counts := exts[d]
		es := make([]string, 0, len(counts))
		for e := range counts {
			es = append(es, e)
		}
		sort.Slice(es, func(i, j int) bool {
			if counts[es[i]] != counts[es[j]] {
				return counts[es[i]] > counts[es[j]]
			}
			return es[i] < es[j]
		})
		if len(es) > treeMaxExtensions {
			es = es[:treeMaxExtensions]
		}
		out.Folders = append(out.Folders, gitTreeFolder{Path: d, Extensions: es})
	}
	return out
}

// appFiles are the files that make a folder an app, as for a folder dropped on the Mac (ADR 0083).
var appFiles = map[string]bool{
	"Dockerfile": true, "package.json": true, "requirements.txt": true, "pyproject.toml": true,
	"go.mod": true, "Gemfile": true, "composer.json": true, "Cargo.toml": true,
}

// notApps are folders beside a repository's apps whose package.json or requirements.txt runs
// tests, tools or examples.
var notApps = map[string]bool{"e2e": true, "example": true, "examples": true, "scripts": true, "test": true, "tests": true, "tools": true}

// appsOf finds the apps of a repository: its root, every folder of apps/ and services/, one of
// packages/ with a Dockerfile (the others are libraries), and, when its root is no app, the folders
// of the root ("frontend" and "backend").
func appsOf(files []string) []string {
	found, docker := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		f = strings.Trim(f, "/")
		if dir, name := parentDir(f), path.Base(f); appFiles[name] && !hiddenPath(f) {
			found[dir] = true
			docker[dir] = docker[dir] || name == "Dockerfile"
		}
	}
	out := []string{}
	for dir := range found {
		switch parent := parentDir(dir); {
		case dir == "", parent == "apps", parent == "services", parent == "packages" && docker[dir]:
			out = append(out, dir)
		case parent == "" && !found[""] && !notApps[dir]:
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

func parentDir(d string) string {
	if i := strings.LastIndex(d, "/"); i >= 0 {
		return d[:i]
	}
	return ""
}

func hiddenPath(f string) bool {
	for _, part := range strings.Split(path.Dir(f), "/") {
		if strings.HasPrefix(part, ".") && part != "." {
			return true
		}
	}
	return false
}

// fileExt is a file's extension when it is a plain one (letters and digits, up to 10): "tsx" for
// page.tsx, nothing for Dockerfile, .env or archive.tar.gz's "gz" stays "gz".
func fileExt(name string) string {
	if strings.HasPrefix(name, ".") {
		return ""
	}
	i := strings.LastIndex(name, ".")
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	e := strings.ToLower(name[i+1:])
	if len(e) > 10 {
		return ""
	}
	for _, r := range e {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return e
}
