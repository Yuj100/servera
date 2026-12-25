package server

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Extensions (ADR 0129, docs/architecture/extensions.md): apps with the few rights a person agreed to.
// This file is what the others share: extension_api.go is what an extension calls, extension_pages.go its
// pages and presses, extension_life.go installing and removing, extension_*.go one permission each.

// Extension is a row of extensions, with the projects its permissions hold for.
type extension struct {
	ID            uuid.UUID
	Name          string
	About         string
	Version       string
	Contract      int
	Level         int
	Permissions   []string
	Links         []string
	VariableNames []string
	PublicPort    *int
	Development   bool
	State         string // installed or leaving
	Source        string
	Reviewed      bool
	Compose       string
	Image         string
	Consent       string
	ProjectID     *uuid.UUID
	EnvironmentID *uuid.UUID
	ServiceID     *uuid.UUID
	InstalledAt   time.Time
	HeardAt       *time.Time
	LeavingAt     *time.Time
	Projects      []uuid.UUID
	BuildServers  ExtensionBuildServers
}

const extensionColumns = `e.id, e.name, e.about, e.version, e.contract, e.level, e.permissions, e.links, e.variable_names, e.public_port,
	e.development, e.state, e.source, e.reviewed, e.compose, e.image, e.consent, e.project_id, e.environment_id, e.service_id,
	e.installed_at, e.heard_at, e.leaving_at, ARRAY(SELECT ep.project_id FROM extension_projects ep WHERE ep.extension_id = e.id ORDER BY 1),
	e.build_servers, e.build_servers_hourly`

func scanExtension(r pgx.CollectableRow) (extension, error) {
	var e extension
	err := r.Scan(&e.ID, &e.Name, &e.About, &e.Version, &e.Contract, &e.Level, &e.Permissions, &e.Links, &e.VariableNames, &e.PublicPort,
		&e.Development, &e.State, &e.Source, &e.Reviewed, &e.Compose, &e.Image, &e.Consent, &e.ProjectID, &e.EnvironmentID, &e.ServiceID,
		&e.InstalledAt, &e.HeardAt, &e.LeavingAt, &e.Projects,
		&e.BuildServers.Most, &e.BuildServers.Hourly)
	return e, err
}

func (s *Store) Extensions(ctx context.Context) ([]extension, error) {
	rows, err := s.db.Query(ctx, `SELECT `+extensionColumns+` FROM extensions e ORDER BY lower(e.name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanExtension)
}

func (s *Store) Extension(ctx context.Context, id uuid.UUID) (extension, error) {
	rows, err := s.db.Query(ctx, `SELECT `+extensionColumns+` FROM extensions e WHERE e.id = $1`, id)
	if err != nil {
		return extension{}, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scanExtension)
	return e, mapErr(err)
}

// may says whether it holds a permission; sees whether a project is one of those it was given. Every
// other project does not exist for it.
func (e *extension) may(permission string) bool  { return slices.Contains(e.Permissions, permission) }
func (e *extension) sees(project uuid.UUID) bool { return slices.Contains(e.Projects, project) }

// The permissions. More is always a new name: none is ever widened.
const (
	mayServices     = "services"
	mayLogs         = "logs"
	mayNeeds        = "needs"
	mayOwnVariables = "own-variables"
	mayBuildServers = "build-servers"
)

// extensionPermission is what the rest reads about a permission. Its sentences are Servera's: an extension
// cannot play down what it gets.
type extensionPermission struct {
	Title    string
	Note     string
	Projects bool // it holds for projects, which a person chooses
}

var extensionPermissions = map[string]extensionPermission{
	mayServices:     {Title: "See your services", Note: "Names, addresses, whether they run, and their deployments, in the projects you choose.", Projects: true},
	mayLogs:         {Title: "Read logs", Note: "In the projects you choose. Values of secrets are left out; what your apps print about people is not.", Projects: true},
	mayNeeds:        {Title: "Notify you", Note: "Up to 3 lines in What Needs You, and 5 notifications a day."},
	mayOwnVariables: {Title: "Add variables of its own", Note: "In the projects you choose. It cannot read or change yours.", Projects: true},
	mayBuildServers: {Title: "Add build servers", Note: "They build the services of the projects you choose that are set to build on a build server, and get the source and the variables of what they build. Whoever runs them can read both.", Projects: true},
}

// permissionOrder is the order in which people read them.
var permissionOrder = []string{mayServices, mayLogs, mayOwnVariables, mayBuildServers, mayNeeds}

// What /next can say has changed. An event says "look again" and carries nothing.
const (
	topicServices  = "services"
	topicVariables = "variables"
	topicSettings  = "settings"
	topicBuilds    = "builds"
)
