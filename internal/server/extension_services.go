package server

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The permission "services" (ADR 0129): the services of the projects an extension was given, whether they
// run, and their deployments. What it does not name is not in here on purpose: no variable, no setting, no
// image and nobody's address. A new field is more than people agreed to, and needs a new permission.

var extensionServicesRoutes = []extensionRoute{
	{Method: http.MethodGet, Path: "/services", Permission: mayServices, Handler: (*Server).extensionServices},
	{Method: http.MethodGet, Path: "/deployments", Permission: mayServices, Handler: (*Server).extensionDeployments},
}

type extensionSubject struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type extensionEnvironment struct {
	extensionSubject
	Production bool `json:"production"` // the one the project opens with
}

// extensionService is a service in one environment.
type extensionService struct {
	extensionSubject
	Project     extensionSubject     `json:"project"`
	Environment extensionEnvironment `json:"environment"`
	Kind        string               `json:"kind"`
	State       string               `json:"state"` // ServiceState.Is
	Addresses   []string             `json:"addresses"`
	// Deployment is the newest that says something about the service: on its way, or the one that ended last.
	Deployment *extensionLastDeployment `json:"deployment"`
}

type extensionLastDeployment struct {
	ID        uuid.UUID        `json:"id"`
	Status    DeploymentStatus `json:"status"`
	Message   string           `json:"message"`
	By        string           `json:"by"`
	CreatedAt time.Time        `json:"createdAt"`
}

type extensionDeployment struct {
	extensionLastDeployment
	Service     uuid.UUID  `json:"service"`
	Environment uuid.UUID  `json:"environment"`
	Commit      string     `json:"commit"`
	ActiveAt    *time.Time `json:"activeAt"` // when it went live, if it did
}

// seenByExtension are the services and environments an extension sees now: read anew for each call, so
// that a project that is taken away is gone at once. $1 is the extension.
const seenByExtension = `services sv
	JOIN extension_projects ep ON ep.project_id = sv.project_id AND ep.extension_id = $1
	JOIN projects p ON p.id = sv.project_id AND p.deleted_at IS NULL
	JOIN environments en ON en.project_id = sv.project_id AND en.deleted_at IS NULL`

func (s *Server) extensionServices(w http.ResponseWriter, r *http.Request, e *extension) {
	out, err := s.servicesFor(r.Context(), e)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) servicesFor(ctx context.Context, e *extension) ([]extensionService, error) {
	out := []extensionService{}
	rows, err := s.store.db.Query(ctx, `SELECT sv.id, sv.name, sv.kind, p.id, p.name, en.id, en.name FROM `+seenByExtension+`
		JOIN service_instances i ON i.service_id = sv.id AND i.environment_id = en.id
		WHERE sv.deleted_at IS NULL ORDER BY lower(p.name), p.id, en.created_at, lower(sv.name), sv.id`, e.ID)
	if err != nil {
		return nil, err
	}
	projects, envs := map[uuid.UUID]bool{}, []uuid.UUID{}
	place := map[[2]uuid.UUID]int{}
	var n extensionService
	if _, err := pgx.ForEachRow(rows, []any{&n.ID, &n.Name, &n.Kind, &n.Project.ID, &n.Project.Name, &n.Environment.ID, &n.Environment.Name}, func() error {
		n.State, n.Addresses = isNone, []string{}
		projects[n.Project.ID] = true
		envs = append(envs, n.Environment.ID)
		place[[2]uuid.UUID{n.ID, n.Environment.ID}] = len(out)
		out = append(out, n)
		return nil
	}); err != nil {
		return nil, err
	}

	domains, err := s.store.EnvironmentsDomains(ctx, envs)
	if err != nil {
		return nil, err
	}
	for env, ds := range domains {
		for _, d := range ds {
			if i, ok := place[[2]uuid.UUID{d.ServiceID, env}]; ok && !strings.HasPrefix(d.Hostname, "*.") { // which cannot be opened
				out[i].Addresses = append(out[i].Addresses, s.openURL(d.Hostname))
			}
		}
	}

	newest := map[uuid.UUID]int{} // deployment: whose it is
	for p := range projects {
		states, err := s.instanceStates(ctx, &p)
		if err != nil {
			return nil, err
		}
		for _, st := range states {
			i, ok := place[[2]uuid.UUID{st.ServiceID, st.EnvironmentID}]
			if !ok {
				continue
			}
			if out[i].State = st.State.Is; st.DeploymentID != nil {
				newest[*st.DeploymentID] = i
			}
		}
	}
	ids := make([]uuid.UUID, 0, len(newest))
	for id := range newest {
		ids = append(ids, id)
	}
	deps, err := s.store.deploymentsFor(ctx, e.ID, `JOIN deployments d ON d.service_id = sv.id AND d.environment_id = en.id AND d.id = ANY($3)`, nil, ids)
	if err != nil {
		return nil, err
	}
	for i := range deps {
		out[newest[deps[i].ID]].Deployment = &deps[i].extensionLastDeployment
	}

	opening := s.store.openingEnvironments(ctx)
	for i := range out {
		out[i].Environment.Production = opening[out[i].Project.ID] == out[i].Environment.ID
	}
	return out, nil
}

// deploymentsFor reads deployments of what an extension sees, newest first. join says which are d, and may
// use $3 and on; without a limit they are all.
func (s *Store) deploymentsFor(ctx context.Context, extension uuid.UUID, join string, limit *int, args ...any) ([]extensionDeployment, error) {
	rows, err := s.db.Query(ctx, `SELECT d.id, d.service_id, d.environment_id, d.status, coalesce(nullif(d.change_message, ''), d.source->>'message', ''), coalesce(d.source->>'commit', ''),
			coalesce(nullif(u.name, ''), d.source->>'authorName', ''), d.created_at, d.live_at
		FROM `+seenByExtension+` `+join+` LEFT JOIN users u ON u.id = d.triggered_by
		WHERE sv.deleted_at IS NULL ORDER BY d.created_at DESC, d.id DESC LIMIT $2`, append([]any{extension, limit}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (extensionDeployment, error) {
		var d extensionDeployment
		err := r.Scan(&d.ID, &d.Service, &d.Environment, &d.Status, &d.Message, &d.Commit, &d.By, &d.CreatedAt, &d.ActiveAt)
		d.Message, d.By = withoutMail(firstLineOf(d.Message)), withoutMail(d.By)
		return d, err
	})
}

var mailRe = regexp.MustCompile(`\s*<?[^\s<>@]+@[^\s<>@]+\.[^\s<>@]+>?`)

// withoutMail takes addresses out of what people wrote: Git lets a name be one, and a message name others.
func withoutMail(s string) string { return strings.TrimSpace(mailRe.ReplaceAllString(s, "")) }

func firstLineOf(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

const (
	extensionDeploymentsUsual = 50
	extensionDeploymentsMost  = 200
)

// GET /deployments?service=&environment=&limit=
func (s *Server) extensionDeployments(w http.ResponseWriter, r *http.Request, e *extension) {
	ctx, q := r.Context(), r.URL.Query()
	var service, env *uuid.UUID
	for name, into := range map[string]**uuid.UUID{"service": &service, "environment": &env} {
		if v := q.Get(name); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				s.failExtension(w, ErrNotFound)
				return
			}
			*into = &id
		}
	}
	// Somebody else's service is not an empty list: it is not there, like one that never was.
	var there bool
	if err := s.store.db.QueryRow(ctx, `SELECT $2::uuid IS NULL AND $3::uuid IS NULL OR EXISTS (SELECT 1 FROM `+seenByExtension+`
		WHERE sv.deleted_at IS NULL AND ($2::uuid IS NULL OR sv.id = $2) AND ($3::uuid IS NULL OR en.id = $3))`, e.ID, service, env).Scan(&there); err != nil {
		s.failExtension(w, err)
		return
	}
	if !there {
		s.failExtension(w, ErrNotFound)
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = extensionDeploymentsUsual
	}
	limit = min(limit, extensionDeploymentsMost)
	// The newest of each first: a project keeps thousands.
	out, err := s.store.deploymentsFor(ctx, e.ID, `CROSS JOIN LATERAL (SELECT * FROM deployments x WHERE x.service_id = sv.id AND x.environment_id = en.id
			AND ($3::uuid IS NULL OR sv.id = $3) AND ($4::uuid IS NULL OR en.id = $4) ORDER BY x.created_at DESC, x.id DESC LIMIT $2) d`, &limit, service, env)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
