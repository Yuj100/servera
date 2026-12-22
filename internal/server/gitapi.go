package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Git connections in the API (ADR 0044): the installation's administrator lists, adds and removes
// them; adding one checks its token and gives it to the workspaces named. A token can be replaced.

type gitConnectionParams struct {
	ConnectionID uuid.UUID `path:"connectionID"`
}

type createGitConnectionRequest struct {
	Kind       string      `json:"kind" enum:"gitlab,gitea"`
	BaseURL    string      `json:"baseUrl"`
	Token      string      `json:"token"`
	Name       string      `json:"name,omitempty"`
	Workspaces []uuid.UUID `json:"workspaces,omitempty" description:"Workspaces given access to the connection when it is created."`
}

func (s *Server) listGitConnections(w http.ResponseWriter, r *http.Request) {
	conns, err := s.store.ListGitConnections(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if conns == nil {
		conns = []GitConnection{}
	}
	for i := range conns {
		if e, ok := gitHookErrors.Load(conns[i].ID); ok {
			conns[i].HookError = e.(string)
		}
	}
	writeJSON(w, http.StatusOK, conns)
}

func (s *Server) createGitConnection(w http.ResponseWriter, r *http.Request) {
	var in createGitConnectionRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Kind != gitKindGitLab && in.Kind != gitKindGitea {
		writeError(w, http.StatusUnprocessableEntity, `kind must be "gitlab" or "gitea" (Gitea and Forgejo)`)
		return
	}
	base, err := normalizeGitBase(in.BaseURL)
	if err != nil {
		s.fail(w, err)
		return
	}
	token, err := typedToken(in.Token)
	if err != nil {
		s.fail(w, err)
		return
	}
	c := GitConnection{Kind: in.Kind, BaseURL: base, token: token}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if c.Account, err = c.whoami(ctx); err != nil {
		s.fail(w, err)
		return
	}
	c.Flavor = c.flavorOf(ctx)
	c.Name = strings.TrimSpace(in.Name)
	if c.Name == "" {
		// The server's address names it; its account too when another connection has that address.
		u, _ := url.Parse(base)
		c.Name = strings.TrimSuffix(u.Host+u.Path, "/")
		if all, err := s.store.ListGitConnections(ctx); err == nil {
			for _, o := range all {
				if o.BaseURL == c.BaseURL {
					c.Name += " · " + c.Account
					break
				}
			}
		}
	}
	if c.Name, err = givenName(c.Name, otherNameMax); err != nil {
		s.fail(w, err)
		return
	}
	c, err = s.store.CreateGitConnection(r.Context(), c)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, ws := range in.Workspaces {
		if err := s.store.grantGit(r.Context(), ws, c.grantName()); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.audit(r, nil, "git.connection.create", "git_connection", &c.ID, map[string]string{"kind": c.Kind, "baseUrl": c.BaseURL, "account": c.Account})
	go s.reconcileGitHooks(context.WithoutCancel(r.Context()))
	writeJSON(w, http.StatusCreated, c)
}

func typedToken(typed string) (string, error) {
	token := strings.TrimSpace(typed)
	if token == "" || len(token) > 512 || strings.ContainsAny(token, " \t\r\n") {
		return "", validationError{errors.New("enter the access token")}
	}
	return token, nil
}

type replaceGitTokenRequest struct {
	gitConnectionParams
	Token string `json:"token"`
}

// replaceGitToken gives a connection a new token of the same server: they expire, and everything else
// about the connection goes on.
func (s *Server) replaceGitToken(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "connectionID")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in replaceGitTokenRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetGitConnection(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if c.token, err = typedToken(in.Token); err != nil {
		s.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	was := c.Account
	if c.Account, err = c.whoami(ctx); err != nil {
		s.fail(w, err)
		return
	}
	// A project's or a group's token is an account of its own; where the name says whose, it follows.
	if name, ok := strings.CutSuffix(c.Name, " · "+was); ok {
		c.Name = name + " · " + c.Account
	}
	if err := s.store.SetGitToken(r.Context(), c); err != nil {
		s.fail(w, err)
		return
	}
	gitHookErrors.Delete(c.ID) // it was the old token's; what the new one cannot do is said anew
	s.audit(r, nil, "git.connection.token", "git_connection", &c.ID, map[string]string{"kind": c.Kind, "baseUrl": c.BaseURL, "account": c.Account})
	go s.reconcileGitHooks(context.WithoutCancel(r.Context()))
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteGitConnection(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "connectionID")
	if err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetGitConnection(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The webhooks it made go with it, while the token still works (best effort).
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	hooks, _ := s.store.gitHooks(ctx, c.ID)
	for _, h := range hooks {
		if err := c.deleteHook(ctx, h.repo, h.hookID); err != nil {
			s.log.Warn("git connection: remove webhook", "connection", c.Name, "repo", h.repo, "err", err)
		}
	}
	if err := s.store.DeleteGitConnection(r.Context(), c); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "git.connection.delete", "git_connection", &c.ID, map[string]string{"kind": c.Kind, "baseUrl": c.BaseURL})
	w.WriteHeader(http.StatusNoContent)
}

// grantGit gives a workspace one more account or connection.
func (s *Store) grantGit(ctx context.Context, workspaceID uuid.UUID, account string) error {
	tag, err := s.db.Exec(ctx, `INSERT INTO github_access (workspace_id,account)
		SELECT id,$2 FROM workspaces WHERE id=$1 AND deleted_at IS NULL ON CONFLICT DO NOTHING`, workspaceID, account)
	if err == nil && tag.RowsAffected() == 0 {
		var exists bool
		_ = s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1 AND deleted_at IS NULL)`, workspaceID).Scan(&exists)
		if !exists {
			return validationError{errors.New("a workspace named does not exist")}
		}
	}
	return err
}
