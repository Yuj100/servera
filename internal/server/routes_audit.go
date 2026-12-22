package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The audit log (ADR 0054): who did what, when, to which service, project or setting. Every
// change through the API has been recorded since the first release; this reads it back, to the
// workspace's owners and admins, newest first, a page at a time. The installation's administrator
// also sees the installation's own entries (servers, settings, upgrades), which belong to no
// workspace.
var auditRoutes = []route{
	{Method: http.MethodGet, Path: "/workspaces/{workspaceID}/audit-log", Access: accessAdmin,
		Description: "Newest first, 50 at a time; pass the response's next as before for the page after it. installation=true adds the installation's own entries, for its administrator.",
		Request:     auditLogRequest{}, Response: auditLogResponse{}, Handler: (*Server).auditLog},
}

type auditLogRequest struct {
	workspaceParams
	Before       string    `query:"before" json:"-" description:"The next of the previous page."`
	Category     string    `query:"category" json:"-" description:"The first part of the actions to keep, such as service, deployment or domain; several with commas between them."`
	Actor        uuid.UUID `query:"actor" json:"-" description:"Only what this user did."`
	Installation bool      `query:"installation" json:"-" description:"Add the installation's own entries (its administrator only)."`
}

type auditLogResponse struct {
	Entries []AuditEntry `json:"entries" nullable:"false"`
	// Next is the cursor of the page after this one; empty on the last.
	Next string `json:"next,omitempty"`
	// Actors are the people in this log, for the filter; on the first page only.
	Actors []AuditActor `json:"actors,omitempty"`
}

// AuditEntry is one recorded change, with the names of what it touched as they are now (or were,
// for something deleted since: soft-deleted rows keep their names).
type AuditEntry struct {
	ID         uuid.UUID       `json:"id"`
	At         time.Time       `json:"at"`
	Actor      AuditActor      `json:"actor"`
	Action     string          `json:"action"`
	TargetKind string          `json:"targetKind"`
	TargetID   *uuid.UUID      `json:"targetId,omitempty"`
	TargetName string          `json:"targetName,omitempty"`
	Person     string          `json:"person,omitempty" description:"Whose membership, invitation or account it changed: a name, or an email."`
	ProjectID  *uuid.UUID      `json:"projectId,omitempty"`
	Project    string          `json:"project,omitempty"`
	Data       json.RawMessage `json:"data" description:"What the action recorded: names, settings changed, never secret values."`
}

type AuditActor struct {
	ID   *uuid.UUID `json:"id,omitempty"`
	Kind string     `json:"kind" description:"session or user (the dashboard), device (a paired app), token (a user's API token) or system."`
	// Token is the name of the token or the app it was done with, as it was then: it may be revoked since.
	Token   string     `json:"token,omitempty"`
	TokenID *uuid.UUID `json:"tokenId,omitempty"`
	// Agent is what the token's holder said it is, such as Claude Code (ADR 0108): its own word, not checked.
	Agent string `json:"agent,omitempty" description:"What the token's holder said it is, such as Claude Code. Not checked."`
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	// Avatar is the person's picture, for a user or their token; empty without one (ADR 0084).
	Avatar string `json:"avatar,omitempty"`
}

const auditPage = 50

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	var before *auditCursor
	if c := q.Get("before"); c != "" {
		cur, err := parseAuditCursor(c)
		if err != nil {
			s.fail(w, validationError{errors.New("before is not a cursor from this log")})
			return
		}
		before = &cur
	}
	var actor *uuid.UUID
	if a := q.Get("actor"); a != "" {
		id, err := uuid.Parse(a)
		if err != nil {
			s.fail(w, validationError{errors.New("actor is not a user id")})
			return
		}
		actor = &id
	}
	var categories []string // nil: every action
	if c := strings.TrimSpace(q.Get("category")); c != "" {
		if len(c) > 256 {
			s.fail(w, validationError{errors.New("category is the first part of an action, such as service")})
			return
		}
		categories = strings.Split(c, ",")
	}
	installation := q.Get("installation") == "true" && s.isInstanceAdmin(r)
	entries, err := s.store.AuditEntries(r.Context(), ws, installation, before, categories, actor, auditPage+1)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := auditLogResponse{Entries: entries}
	if len(entries) > auditPage {
		out.Entries = entries[:auditPage]
		last := out.Entries[auditPage-1]
		out.Next = auditCursor{at: last.At, id: last.ID}.String()
	}
	if before == nil {
		if out.Actors, err = s.store.AuditActors(r.Context(), ws, installation); err != nil {
			s.fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// auditCursor is where a page ends: the time and id of its last entry.
type auditCursor struct {
	at time.Time
	id uuid.UUID
}

func (c auditCursor) String() string {
	return c.at.UTC().Format(time.RFC3339Nano) + "_" + c.id.String()
}

func parseAuditCursor(s string) (auditCursor, error) {
	at, id, ok := strings.Cut(s, "_")
	if !ok {
		return auditCursor{}, errors.New("no separator")
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return auditCursor{}, err
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return auditCursor{}, err
	}
	return auditCursor{at: t, id: u}, nil
}

// AuditEntries reads a workspace's log (and, with installation, the entries of no workspace),
// newest first, with the names of what each entry touched.
func (s *Store) AuditEntries(ctx context.Context, ws uuid.UUID, installation bool, before *auditCursor, categories []string, actor *uuid.UUID, limit int) ([]AuditEntry, error) {
	var beforeAt *time.Time
	var beforeID *uuid.UUID
	if before != nil {
		beforeAt, beforeID = &before.at, &before.id
	}
	rows, err := s.db.Query(ctx, `SELECT a.id, a.created_at, a.actor_kind, a.actor_id, coalesce(u.name, ''), coalesce(u.email, ''), u.avatar_updated_at,
			a.action, a.target_kind, a.target_id, a.data,
			coalesce(sv.name, dsv.name, p.name, e.name, n.name, w.name, ''), coalesce(nullif(tu.name, ''), tu.email, i.email, ''),
			coalesce(sp.id, dp.id, p.id, ep.id, qp.id), coalesce(sp.name, dp.name, p.name, ep.name, qp.name, ''),
			a.token_id, coalesce(a.token_name, ''), coalesce(a.agent_name, '')
		FROM audit_log a
		LEFT JOIN users u ON u.id = a.actor_id
		LEFT JOIN services sv ON a.target_kind = 'service' AND sv.id = a.target_id
		LEFT JOIN projects sp ON sp.id = sv.project_id
		LEFT JOIN deployments d ON a.target_kind = 'deployment' AND d.id = a.target_id
		LEFT JOIN services dsv ON dsv.id = d.service_id
		LEFT JOIN projects dp ON dp.id = dsv.project_id
		LEFT JOIN projects p ON a.target_kind = 'project' AND p.id = a.target_id
		LEFT JOIN environments e ON a.target_kind = 'environment' AND e.id = a.target_id
		LEFT JOIN projects ep ON ep.id = e.project_id
		LEFT JOIN nodes n ON a.target_kind = 'node' AND n.id = a.target_id
		LEFT JOIN workspaces w ON a.target_kind = 'workspace' AND w.id = a.target_id
		LEFT JOIN users tu ON tu.id = CASE WHEN a.target_kind = 'user' THEN a.target_id
			WHEN a.action IN ('workspace.member.role', 'workspace.member.remove') THEN (a.data->>'user')::uuid END
		LEFT JOIN workspace_invites i ON i.id = CASE WHEN a.action = 'workspace.invite.revoke' THEN (a.data->>'invite')::uuid END
		LEFT JOIN approvals q ON a.target_kind = 'approval' AND q.id = a.target_id
		LEFT JOIN projects qp ON qp.id = q.project_id
		WHERE (a.workspace_id = $1 OR ($2 AND a.workspace_id IS NULL))
			AND ($3::timestamptz IS NULL OR (a.created_at, a.id) < ($3, $4))
			AND ($5::text[] IS NULL OR EXISTS (SELECT 1 FROM unnest($5::text[]) c WHERE a.action = c OR starts_with(a.action, c || '.')))
			AND ($6::uuid IS NULL OR a.actor_id = $6)
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $7`, ws, installation, beforeAt, beforeID, categories, actor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var data []byte
		var avatar *time.Time
		if err := rows.Scan(&e.ID, &e.At, &e.Actor.Kind, &e.Actor.ID, &e.Actor.Name, &e.Actor.Email, &avatar, &e.Action, &e.TargetKind, &e.TargetID,
			&data, &e.TargetName, &e.Person, &e.ProjectID, &e.Project, &e.Actor.TokenID, &e.Actor.Token, &e.Actor.Agent); err != nil {
			return nil, err
		}
		if avatar != nil && e.Actor.ID != nil {
			e.Actor.Avatar = userAvatarURL(*e.Actor.ID, *avatar)
		}
		e.Data = data
		if e.TargetName == "" {
			e.TargetName = auditDataName(data)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// auditDataName is the name an entry recorded itself, for what has no table to look it up in (a
// domain, a token) or no longer has a row.
func auditDataName(data []byte) string {
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return ""
	}
	for _, k := range []string{"name", "hostname", "registry", "email", "image", "what"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// AuditActors are the people who appear in a workspace's log, for its filter.
func (s *Store) AuditActors(ctx context.Context, ws uuid.UUID, installation bool) ([]AuditActor, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT u.id, u.name, u.email FROM audit_log a JOIN users u ON u.id = a.actor_id
		WHERE a.workspace_id = $1 OR ($2 AND a.workspace_id IS NULL) ORDER BY u.name, u.email`, ws, installation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditActor{}
	for rows.Next() {
		a := AuditActor{Kind: "user"}
		var id uuid.UUID
		if err := rows.Scan(&id, &a.Name, &a.Email); err != nil {
			return nil, err
		}
		a.ID = &id
		out = append(out, a)
	}
	return out, rows.Err()
}
