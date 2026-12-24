package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/model"
)

// What happened in an environment and who did it (docs/design/experience.md, "Health"): changes
// deployed together (ADR 0056), and every deployment that came another way (a push, a redeploy, a
// move), newest first.

const activityPage = 30

type activityRequest struct {
	projectEnvParams
	Before string `query:"before" json:"-" description:"The at of the last entry of the previous page."`
}

type activityResponse struct {
	Entries []activityEntry `json:"entries" nullable:"false"`
}

// activityEntry is one thing that happened: a change set or a deployment, never both.
type activityEntry struct {
	At         time.Time           `json:"at"`
	ChangeSet  *ChangeSet          `json:"changeSet,omitempty"`
	Deployment *activityDeployment `json:"deployment,omitempty"`
}

type activityDeployment struct {
	ID           uuid.UUID        `json:"id"`
	ServiceID    uuid.UUID        `json:"serviceId"`
	Service      string           `json:"service"`
	Status       DeploymentStatus `json:"status"`
	StatusDetail string           `json:"statusDetail,omitempty"`
	Trigger      string           `json:"trigger"`
	Author       string           `json:"author,omitempty" description:"Who asked for it; for a push, who wrote the commit."`
	Source       DeploymentSource `json:"source"`
	Image        string           `json:"image,omitempty"`
}

func (s *Server) environmentActivity(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.projectEnv(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	var before *time.Time
	if b := r.URL.Query().Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			s.fail(w, validationError{errors.New("before is a time from this list")})
			return
		}
		before = &t
	}
	sets, err := s.store.ChangeSets(r.Context(), envID, before, activityPage)
	if err != nil {
		s.fail(w, err)
		return
	}
	entries, err := s.store.deploymentsOnTheirOwn(r.Context(), p.ID, envID, before, activityPage)
	if err != nil {
		s.fail(w, err)
		return
	}
	for i := range sets {
		entries = append(entries, activityEntry{At: sets[i].CreatedAt, ChangeSet: &sets[i]})
	}
	slices.SortStableFunc(entries, func(a, b activityEntry) int { return b.At.Compare(a.At) })
	writeJSON(w, http.StatusOK, activityResponse{Entries: entries[:min(len(entries), activityPage)]})
}

// deploymentsOnTheirOwn are the deployments of an environment's services that no change set holds,
// newest first. Each service's newest are read through its own index.
func (s *Store) deploymentsOnTheirOwn(ctx context.Context, projectID, envID uuid.UUID, before *time.Time, limit int) ([]activityEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT d.id, d.service_id, s.name, d.status, d.status_detail, d.trigger, coalesce(nullif(u.name, ''), u.email, ''), d.source, d.image, coalesce(d.config->'source'->>'type', ''), d.created_at
		FROM services s
		CROSS JOIN LATERAL (
			SELECT * FROM deployments
			WHERE service_id = s.id AND environment_id = $2 AND change_set_id IS NULL AND ($3::timestamptz IS NULL OR created_at < $3)
			ORDER BY created_at DESC LIMIT $4
		) d
		LEFT JOIN users u ON u.id = d.triggered_by
		WHERE s.project_id = $1 AND s.deleted_at IS NULL
		ORDER BY d.created_at DESC LIMIT $4`, projectID, envID, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (activityEntry, error) {
		var d activityDeployment
		var at time.Time
		var source []byte
		var kind string
		if err := r.Scan(&d.ID, &d.ServiceID, &d.Service, &d.Status, &d.StatusDetail, &d.Trigger, &d.Author, &source, &d.Image, &kind, &at); err != nil {
			return activityEntry{}, err
		}
		if err := json.Unmarshal(source, &d.Source); err != nil {
			return activityEntry{}, err
		}
		if kind == model.SourceHTTP { // the image that sends a request is Servera's: nobody chose it
			d.Image, d.Source.Image = "", ""
		}
		if d.Trigger == "push" {
			d.Author = d.Source.AuthorName
		}
		return activityEntry{At: at, Deployment: &d}, nil
	})
}
