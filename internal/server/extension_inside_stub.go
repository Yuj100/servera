package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
)

// TODO(ext-core): this file stands in for what the part "core" has in extension_api.go, extension_hub.go,
// extension_pages.go and routes_extensions.go. DELETE it when that part is merged.

const extensionTokenPrefix = "srvx_"

type extensionHub struct{}

func (h *extensionHub) forget(uuid.UUID) {}

func (s *Server) extensionInside() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusServiceUnavailable, "extensions are not served yet")
	})
}

func (s *Server) extensionChanged(context.Context, uuid.UUID, string) {}

func (s *Server) extensionWakes(uuid.UUID) {}

func (s *Server) publishExtension(id uuid.UUID, action string) {
	s.live.publish(liveChange{Kind: "extension", Action: action, Target: &id})
}

func (s *Store) newExtensionToken(ctx context.Context, extension uuid.UUID, deployment *uuid.UUID, expires *time.Time) (string, error) {
	token, hash := newToken(extensionTokenPrefix)
	_, err := s.db.Exec(ctx, `INSERT INTO extension_tokens (id, extension_id, token_hash, deployment_id, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		ids.New(), extension, hash, deployment, expires)
	return token, err
}

type extensionParams struct {
	ExtensionID uuid.UUID `path:"extensionID" json:"-"`
}

type Extension struct {
	ID            uuid.UUID          `json:"id"`
	Name          string             `json:"name"`
	About         string             `json:"about"`
	Version       string             `json:"version"`
	Standing      ExtensionStanding  `json:"standing"`
	State         string             `json:"state"`
	Tone          string             `json:"tone"`
	Busy          bool               `json:"busy"`
	Label         string             `json:"label"`
	HeardAt       *time.Time         `json:"heardAt"`
	Answers       bool               `json:"answers"`
	Permissions   []ExtensionGrant   `json:"permissions" nullable:"false"`
	Projects      []extensionProject `json:"projects" nullable:"false"`
	Settings      []ExtensionSetting `json:"settings" nullable:"false"`
	Source        string             `json:"source"`
	PublicURL     string             `json:"publicUrl"`
	Development   bool               `json:"development"`
	ProjectID     *uuid.UUID         `json:"projectId"`
	EnvironmentID *uuid.UUID         `json:"environmentId"`
	ServiceID     *uuid.UUID         `json:"serviceId"`
	Update        *ExtensionUpdate   `json:"update,omitempty"`
	CanGoBack     bool               `json:"canGoBack"`
	Left          []string           `json:"left,omitempty"`
}

type ExtensionStanding struct {
	Reviewed bool   `json:"reviewed" description:"Servera read exactly this version."`
	From     string `json:"from" description:"The host and path of its file. Empty in development."`
}

type ExtensionGrant struct {
	Permission string `json:"permission"`
	Title      string `json:"title"`
	Note       string `json:"note"`
}

type ExtensionSetting struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Value    string `json:"value,omitempty" description:"Never that of a secret."`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	Set      bool   `json:"set"`
}

type extensionProject struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Server) extensionFromURL(r *http.Request) (extension, error) {
	id, err := uuidParam(r, "extensionID")
	if err != nil {
		return extension{}, err
	}
	return s.store.Extension(r.Context(), id)
}

func (s *Server) extensionView(ctx context.Context, e *extension) (Extension, error) {
	v := Extension{ID: e.ID, Name: e.Name, About: e.About, Version: e.Version, State: e.State, HeardAt: e.HeardAt, Permissions: extensionGrants(e.Permissions),
		Standing: ExtensionStanding{Reviewed: e.Reviewed}, Source: e.Source, Development: e.Development,
		ProjectID: e.ProjectID, EnvironmentID: e.EnvironmentID, ServiceID: e.ServiceID, PublicURL: s.extensionPublicURL(ctx, e)}
	rows, err := s.store.db.Query(ctx, `SELECT id, name FROM projects WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY lower(name), id`, e.Projects)
	if err != nil {
		return v, err
	}
	if v.Projects, err = pgx.AppendRows([]extensionProject{}, rows, pgx.RowToStructByPos[extensionProject]); err != nil {
		return v, err
	}
	return v, s.extensionLife(ctx, e, &v)
}

func extensionGrants(permissions []string) []ExtensionGrant {
	out := []ExtensionGrant{}
	for _, p := range permissionOrder {
		if slices.Contains(permissions, p) {
			out = append(out, ExtensionGrant{Permission: p, Title: extensionPermissions[p].Title, Note: extensionPermissions[p].Note})
		}
	}
	return out
}

func (s *Server) projectsToGive(r *http.Request, permissions []string, chosen []uuid.UUID) ([]uuid.UUID, error) {
	if len(chosen) > 0 && !holdsForProjects(permissions) {
		return nil, validationError{errors.New("it asks for nothing in your projects, so none can be given to it")}
	}
	out := []uuid.UUID{}
	for _, id := range chosen {
		if err := s.authorizeProject(r, id, "member"); err != nil {
			return nil, err
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}
