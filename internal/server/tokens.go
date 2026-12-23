package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---- API tokens -------------------------------------------------------------------------------
//
// A token acts as its user, optionally narrowed: Role caps the user's role on every project
// (viewer, member, admin) and Projects limits it to some projects. Restricted tokens cannot
// administer the installation, create projects or create further tokens, and projects outside
// their scope look like they do not exist.

type APIToken struct {
	ID         uuid.UUID   `json:"id"`
	Name       string      `json:"name"`
	Prefix     string      `json:"prefix"`
	Role       *string     `json:"role"`
	Projects   []uuid.UUID `json:"projects"`
	CreatedAt  time.Time   `json:"createdAt"`
	LastUsedAt *time.Time  `json:"lastUsedAt"`
	ExpiresAt  *time.Time  `json:"expiresAt"`
	// Asks: what would lose data or open it to strangers waits for a person's yes (ADR 0108).
	Asks bool `json:"asks" description:"What would lose data or open it to strangers waits for a person's yes. False for tokens from before this existed, until a person turns it on."`
}

// TokenScope is the narrowing of a token; the zero value means none.
type TokenScope struct {
	TokenID     uuid.UUID
	Name        string      // what the log says did it: an agent, a script, a paired app
	Asks        bool        // asks a person first (ADR 0108)
	Role        string      // "" = no ceiling
	Projects    []uuid.UUID // nil = all
	Device      bool        // a paired app's token (ADR 0075)
	ConfirmedAt *time.Time  // when the app last confirmed the account's password (ADR 0079)
}

func (t *TokenScope) restricted() bool { return t != nil && (t.Role != "" || t.Projects != nil) }

func (t *TokenScope) allowsProject(id uuid.UUID) bool {
	return t == nil || t.Projects == nil || slices.Contains(t.Projects, id)
}

// capRole returns the lower of the user's role and the token's ceiling.
func (t *TokenScope) capRole(role string) string {
	if t == nil || t.Role == "" || roleRank[role] <= roleRank[t.Role] {
		return role
	}
	return t.Role
}

func (s *Store) APITokenScope(ctx context.Context, hash []byte) (uuid.UUID, *TokenScope, error) {
	var uid uuid.UUID
	sc := &TokenScope{}
	var role *string
	var kind string
	err := s.db.QueryRow(ctx, `UPDATE api_tokens SET last_used_at=now() WHERE token_hash=$1
		AND (expires_at IS NULL OR expires_at > now())
		AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id=api_tokens.user_id AND u.disabled_at IS NOT NULL)
		RETURNING user_id, id, name, asks, role, project_ids, kind, confirmed_at`, hash).Scan(&uid, &sc.TokenID, &sc.Name, &sc.Asks, &role, &sc.Projects, &kind, &sc.ConfirmedAt)
	if role != nil {
		sc.Role = *role
	}
	sc.Device = kind == "device"
	return uid, sc, mapErr(err)
}

func (s *Store) CreateScopedToken(ctx context.Context, userID uuid.UUID, name string, hash []byte, prefix string, role *string, projects []uuid.UUID, expires *time.Time, asks bool) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := s.db.Exec(ctx, `INSERT INTO api_tokens (id,user_id,name,token_hash,prefix,role,project_ids,expires_at,asks) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, userID, name, hash, prefix, role, projects, expires, asks)
	return id, err
}

func (s *Store) ListAPITokens(ctx context.Context, userID uuid.UUID) ([]APIToken, error) {
	rows, err := s.db.Query(ctx, `SELECT id,name,prefix,role,project_ids,created_at,last_used_at,expires_at,asks FROM api_tokens WHERE user_id=$1 AND kind='api' ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIToken, error) {
		var t APIToken
		return t, r.Scan(&t.ID, &t.Name, &t.Prefix, &t.Role, &t.Projects, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt, &t.Asks)
	})
}

// DeleteAPIToken removes one of the account's tokens, which stops working at once, and returns its
// name: the log says what was revoked.
func (s *Store) DeleteAPIToken(ctx context.Context, userID, id uuid.UUID) (string, error) {
	var name string
	err := s.db.QueryRow(ctx, `DELETE FROM api_tokens WHERE id=$1 AND user_id=$2 RETURNING name`, id, userID).Scan(&name)
	return name, mapErr(err)
}

type createTokenRequest struct {
	Name          string   `json:"name"`
	Role          string   `json:"role,omitempty" enum:"viewer,member,admin," description:"Maximum project role. Empty uses the user's role."`
	Projects      []string `json:"projects,omitempty" description:"Project IDs, names or slugs. Empty allows all the user's projects."`
	ExpiresInDays int      `json:"expiresInDays,omitempty" minimum:"0" maximum:"3650" description:"Zero sets no end of its own. A token never lasts longer than the token that makes it, or than 30 days when made in an identity provider's session: expiresAt in the answer is its end."`
	Asks          *bool    `json:"asks,omitempty" description:"Whether what would lose data or open it to strangers waits for a person's yes; true when omitted. Only a person can send false, from the dashboard or a paired app."`
}

type createTokenResponse struct {
	Asks      bool        `json:"asks"`
	ExpiresAt *time.Time  `json:"expiresAt"`
	ID        uuid.UUID   `json:"id"`
	Projects  []uuid.UUID `json:"projects"`
	Role      *string     `json:"role"`
	Token     string      `json:"token" description:"Secret shown only when the token is created."`
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope.restricted() {
		writeError(w, http.StatusForbidden, "a restricted token cannot create tokens")
		return
	}
	var in createTokenRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	asks := in.Asks == nil || *in.Asks
	if !asks && !s.personTurnsOff(w, r) {
		return
	}
	var err error
	if in.Name, err = givenName(in.Name, tokenNameMax); err != nil {
		s.fail(w, err)
		return
	}
	var role *string
	switch in.Role {
	case "":
	case "viewer", "member", "admin":
		role = &in.Role
	default:
		writeError(w, http.StatusUnprocessableEntity, "role must be viewer, member or admin")
		return
	}
	var projects []uuid.UUID
	if len(in.Projects) > 0 {
		mine, err := s.store.ListProjects(r.Context(), p.UserID)
		if err != nil {
			s.fail(w, err)
			return
		}
		for _, ref := range in.Projects {
			found := false
			for _, pr := range mine {
				if strings.EqualFold(pr.ID.String(), ref) || strings.EqualFold(pr.Name, ref) || strings.EqualFold(pr.Slug, ref) {
					if !slices.Contains(projects, pr.ID) {
						projects = append(projects, pr.ID)
					}
					found = true
				}
			}
			if !found {
				writeError(w, http.StatusUnprocessableEntity, "unknown project "+ref)
				return
			}
		}
	}
	var expires *time.Time
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		writeError(w, http.StatusUnprocessableEntity, "expiresInDays must be between 0 (never) and 3650")
		return
	}
	if in.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour)
		expires = &t
	}
	if expires, err = s.capToken(r, expires); err != nil {
		s.fail(w, err)
		return
	}
	tok, hash := newToken(tokenPrefix)
	id, err := s.store.CreateScopedToken(r.Context(), p.UserID, in.Name, hash, tok[:8], role, projects, expires, asks)
	if err != nil {
		s.fail(w, err)
		return
	}
	facts := map[string]any{"name": in.Name, "role": in.Role, "projects": projects, "asks": asks}
	if expires != nil {
		facts["expiresAt"] = expires // the end it got, not the one asked for
	} else {
		facts["expiresInDays"] = 0
	}
	s.store.Audit(r.Context(), nil, &p.UserID, p.actorKind(), "token.create", "api_token", &id, facts)
	writeJSON(w, http.StatusCreated, createTokenResponse{Asks: asks, ID: id, Token: tok, Role: role, Projects: projects, ExpiresAt: expires})
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope.restricted() {
		writeError(w, http.StatusForbidden, "a restricted token cannot manage tokens")
		return
	}
	ts, err := s.store.ListAPITokens(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

type tokenParams struct {
	TokenID uuid.UUID `path:"tokenID" json:"-"`
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	id, err := uuidParam(r, "tokenID")
	if err != nil {
		s.fail(w, err)
		return
	}
	// A restricted token may revoke only itself (e.g. `servera logout`).
	if p.Scope.restricted() && p.Scope.TokenID != id {
		writeError(w, http.StatusForbidden, "a restricted token can only revoke itself")
		return
	}
	name, err := s.store.DeleteAPIToken(r.Context(), p.UserID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(r.Context(), nil, &p.UserID, p.actorKind(), "token.revoke", "api_token", &id, map[string]string{"name": name})
	w.WriteHeader(http.StatusNoContent)
}

type updateTokenRequest struct {
	tokenParams
	Asks *bool `json:"asks" description:"Whether what would lose data or open it to strangers waits for a person's yes."`
}

// personTurnsOff refuses an API token that would stop another from asking: whoever has to ask could
// make itself one that does not (ADR 0108).
func (s *Server) personTurnsOff(w http.ResponseWriter, r *http.Request) bool {
	p := principal(r.Context())
	if p.Kind == "session" || p.device() {
		return true
	}
	writeError(w, http.StatusForbidden, "only a person can make a token that does not ask, in the dashboard or a paired app")
	return false
}

// PATCH /tokens/{tokenID}: whether a token asks a person first.
func (s *Server) updateToken(w http.ResponseWriter, r *http.Request) {
	if !s.personTurnsOff(w, r) {
		return
	}
	p := principal(r.Context())
	id, err := uuidParam(r, "tokenID")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in updateTokenRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Asks == nil {
		writeError(w, http.StatusUnprocessableEntity, "nothing to change")
		return
	}
	var name string
	err = s.store.db.QueryRow(r.Context(), `UPDATE api_tokens SET asks=$3 WHERE id=$1 AND user_id=$2 AND kind='api' RETURNING name`, id, p.UserID, *in.Asks).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(r.Context(), nil, &p.UserID, p.actorKind(), "token.update", "api_token", &id, map[string]any{"name": name, "asks": *in.Asks})
	ts, err := s.store.ListAPITokens(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, t := range ts {
		if t.ID == id {
			writeJSON(w, http.StatusOK, t)
			return
		}
	}
	s.fail(w, ErrNotFound)
}

type currentSessionResponse struct {
	Kind string `json:"kind" enum:"session"`
}

type currentAPITokenResponse struct {
	Asks     bool        `json:"asks"`
	ID       uuid.UUID   `json:"id"`
	Kind     string      `json:"kind" enum:"token"`
	Projects []uuid.UUID `json:"projects"`
	Role     string      `json:"role" enum:"viewer,member,admin,"`
}

type currentTokenResponse struct{}

func (currentTokenResponse) JSONSchemaAnyOf() []any {
	return []any{currentSessionResponse{}, currentAPITokenResponse{}}
}

// GET /tokens/current: the token the request was made with (for `servera whoami`).
func (s *Server) currentToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope == nil {
		writeJSON(w, http.StatusOK, currentSessionResponse{Kind: p.Kind})
		return
	}
	writeJSON(w, http.StatusOK, currentAPITokenResponse{Asks: p.asks(), Kind: p.Kind, ID: p.Scope.TokenID, Role: p.Scope.Role, Projects: p.Scope.Projects})
}

// denyRestricted refuses tokens limited to projects or a role on installation-level endpoints
// (nodes, GitHub): such a token is meant for one project's automation.
func (s *Server) denyRestricted(w http.ResponseWriter, r *http.Request) bool {
	if principal(r.Context()).Scope.restricted() {
		writeError(w, http.StatusForbidden, "this API token is limited to projects or a role; use the dashboard or an unrestricted token")
		return true
	}
	return false
}

// providerTokenTTL is the longest a token made while signed in through an identity provider lasts:
// someone the provider shuts out keeps Servera for a day through the session (ADR 0065), and no
// more than this through a token.
const providerTokenTTL = 30 * 24 * time.Hour

// capToken is a new token's expiry: the one asked for, but no later than what makes it allows. A token
// makes none that outlives it, or its own end would mean nothing; a provider's session none that lasts
// longer than providerTokenTTL.
func (s *Server) capToken(r *http.Request, expires *time.Time) (*time.Time, error) {
	p := principal(r.Context())
	var limit *time.Time
	switch {
	case p.Kind == "token":
		var err error
		if limit, err = s.store.tokenExpiry(r.Context(), p.Scope.TokenID); err != nil {
			return nil, err
		}
	case p.Kind == "session":
		var sso bool
		if err := s.store.db.QueryRow(r.Context(), `SELECT sso FROM sessions WHERE id_hash=$1`, currentSessionHash(r)).Scan(&sso); err != nil {
			return nil, mapErr(err)
		}
		if sso {
			t := time.Now().Add(providerTokenTTL)
			limit = &t
		}
	}
	if limit != nil && (expires == nil || expires.After(*limit)) {
		return limit, nil
	}
	return expires, nil
}

// confirmWindow is how long a paired app's password confirmation opens the most sensitive settings
// to its token (ADR 0079): long enough for one change, short enough that a token taken from an
// unlocked phone later finds them closed.
const confirmWindow = 10 * time.Minute

// device reports whether the request comes with a paired app's token.
func (p *Principal) device() bool {
	return p != nil && p.Kind == "token" && p.Scope != nil && p.Scope.Device
}

// actorKind is who the log says acted: a person in the dashboard (session) or in a paired app
// (device), or a token, which an agent or a script holds.
func (p *Principal) actorKind() string {
	if p.device() {
		return "device"
	}
	return p.Kind
}

// confirmed reports whether the request may use the most sensitive settings: from the dashboard,
// or from a paired app that confirmed the account's password within confirmWindow.
func (p *Principal) confirmed(now time.Time) bool {
	if p == nil {
		return false
	}
	if p.Kind == "session" {
		return true
	}
	return p.device() && p.Scope.ConfirmedAt != nil && now.Sub(*p.Scope.ConfirmedAt) < confirmWindow
}

// requireSession keeps the most sensitive settings (the backup recovery key and where backups go,
// sign-in providers, the SCIM token, pairing another app) to the account's owner at hand: a
// dashboard session, or a paired app that has just confirmed the password. Other API tokens, even
// unrestricted ones, cannot read or change them (ADR 0072).
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) bool {
	p := principal(r.Context())
	switch {
	case p.confirmed(time.Now()):
		return true
	case p.device():
		writeJSON(w, http.StatusForbidden, apiError{Error: "confirm your password to change this", Code: codeConfirmIdentity})
	default:
		writeError(w, http.StatusForbidden, "this setting can only be used from the dashboard or a paired app")
	}
	return false
}

// requireOwner is requireSession for actions that check the password themselves, or that change
// nothing an attacker could use: a paired app needs no separate confirmation.
func (s *Server) requireOwner(w http.ResponseWriter, r *http.Request) bool {
	p := principal(r.Context())
	if p != nil && (p.Kind == "session" || p.device()) {
		return true
	}
	writeError(w, http.StatusForbidden, "this setting can only be used from the dashboard or a paired app")
	return false
}
