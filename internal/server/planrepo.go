package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// ---- Reading a repository for a plan (ADR 0106) -------------------------------------------------
//
// A Git host packs a repository as it is at a branch: one request, whatever its size, where reading
// file by file would use up what the host allows. The copy is only looked at; the build clones.

type repositoryCopy struct {
	body   io.ReadCloser
	name   string // the repository's own, without its owner
	repo   string // as a service's settings name it
	branch string
}

// repositoryArchive asks the repository's host for it, with the workspace's own access.
func (s *Server) repositoryArchive(ctx context.Context, ws uuid.UUID, in planRepository) (*repositoryCopy, error) {
	in.Repository, in.Branch = strings.TrimSpace(in.Repository), strings.TrimSpace(in.Branch)
	if strings.ContainsAny(in.Branch, "\x00\n\r") || strings.Contains(in.Branch, "..") {
		return nil, validationError{errors.New("branch is not a valid branch name")}
	}
	if clean := path.Clean("/" + in.Path); in.Path != "" && clean != "/"+strings.Trim(in.Path, "/") {
		return nil, validationError{errors.New("the path must be a folder of the repository")}
	}
	repoURL, err := model.NormalizeRepoURL(in.Repository)
	if err != nil {
		return nil, validationError{err}
	}
	out := &repositoryCopy{repo: in.Repository, branch: in.Branch, name: strings.TrimSuffix(path.Base(repoURL), ".git")}
	if gh, ok := strings.CutPrefix(repoURL, "https://github.com/"); ok {
		gh = strings.TrimSuffix(gh, ".git")
		if !githubRepoRe.MatchString(gh) || strings.Contains(gh, "..") {
			return nil, validationError{errors.New("the repository must be owner/name on GitHub, or a repository's https URL")}
		}
		at := githubAPI + "/repos/" + gh + "/tarball"
		if in.Branch != "" {
			at += "/" + url.PathEscape(in.Branch)
		}
		head := http.Header{"Accept": {"application/vnd.github+json"}}
		if tok := s.tokenForRepo(ctx, ws, gh); tok != "" {
			head.Set("Authorization", "Bearer "+tok)
		}
		out.body, err = fetchArchive(ctx, s.github.http, at, head)
		return out, err
	}
	cred := s.gitCredential(ctx, ws, in.Repository)
	if cred.conn == nil {
		return nil, errRepoUnreadable
	}
	c, branch := cred.conn, in.Branch
	if branch == "" {
		if branch, _, _, err = c.branches(ctx, cred.repo); err != nil {
			return nil, errRepoUnreadable
		}
	}
	if c.Kind == gitKindGitLab {
		out.body, err = fetchArchive(ctx, c.httpClient(), c.BaseURL+"/api/v4/projects/"+gitlabID(cred.repo)+"/repository/archive.tar.gz?sha="+url.QueryEscape(branch),
			http.Header{"Private-Token": {c.token}})
		return out, err
	}
	out.body, err = fetchArchive(ctx, c.httpClient(), c.BaseURL+"/api/v1/repos/"+cred.repo+"/archive/"+url.PathEscape(branch)+".tar.gz",
		http.Header{"Authorization": {"token " + c.token}})
	return out, err
}

// fetchArchive downloads with a host's own client, which decides where it may connect, but not in
// the seconds that client gives a question.
func fetchArchive(ctx context.Context, client *http.Client, at string, head http.Header) (io.ReadCloser, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header = head
	req.Header.Set("User-Agent", "servera")
	long := *client
	long.Timeout = 0
	resp, err := long.Do(req)
	if err != nil {
		cancel()
		return nil, errRepoUnreadable
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, errRepoUnreadable
	}
	return closer{resp.Body, cancel}, nil
}

type closer struct {
	io.ReadCloser
	also func()
}

func (c closer) Close() error {
	defer c.also()
	return c.ReadCloser.Close()
}
