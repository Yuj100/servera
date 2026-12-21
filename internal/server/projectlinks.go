package server

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"
)

// The projects page draws each project as its canvas has it: the services where they stand, and a
// line from each service to those it uses. The lines come from the variables (connections.go), so
// they are kept until a variable or a service of the project changes: the page is asked for on
// every change of any project, and reading every secret of the installation each time would be
// slow and careless.

// ProjectLink says that one service of a project uses another.
type ProjectLink struct {
	From uuid.UUID `json:"from"`
	To   uuid.UUID `json:"to"`
}

type linkCache struct {
	mu sync.Mutex
	// byProject holds a project's links with the state they were read from.
	byProject map[uuid.UUID]cachedLinks
}

type cachedLinks struct {
	state string
	links []ProjectLink
}

// linkState is what a project's links depend on, without a variable's value: the environment it
// opens with (production, or else the oldest), its variables' count and last change, and its
// services' names.
type linkState struct {
	env   uuid.UUID
	state string
}

// ProjectLinkStates returns the state of every live project's links.
func (s *Store) ProjectLinkStates(ctx context.Context) (map[uuid.UUID]linkState, error) {
	rows, err := s.db.Query(ctx, `
		SELECT e.project_id, e.id, concat_ws('|', e.id, v.n, v.last, sv.names)
		FROM (SELECT DISTINCT ON (project_id) project_id, id FROM environments
			WHERE deleted_at IS NULL ORDER BY project_id, (slug='production') DESC, created_at) e
		LEFT JOIN LATERAL (SELECT count(*) AS n, max(updated_at) AS last FROM variables WHERE environment_id=e.id) v ON true
		LEFT JOIN LATERAL (SELECT string_agg(s.id::text || s.slug || '/' || s.name, ',' ORDER BY s.id) AS names
			FROM service_instances i JOIN services s ON s.id=i.service_id AND s.deleted_at IS NULL WHERE i.environment_id=e.id) sv ON true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]linkState{}
	for rows.Next() {
		var project uuid.UUID
		var l linkState
		if err := rows.Scan(&project, &l.env, &l.state); err != nil {
			return nil, err
		}
		out[project] = l
	}
	return out, rows.Err()
}

// projectLinks returns the links of each project, reading variables only of those that changed. A
// project whose links cannot be read shows none: the list matters more than its lines.
func (s *Server) projectLinks(ctx context.Context, projects []Project) map[uuid.UUID][]ProjectLink {
	out := make(map[uuid.UUID][]ProjectLink, len(projects))
	for _, p := range projects {
		out[p.ID] = []ProjectLink{}
	}
	states, err := s.store.ProjectLinkStates(ctx)
	if err != nil {
		s.log.Warn("projects: connections", "err", err)
		return out
	}
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	if s.links.byProject == nil {
		s.links.byProject = map[uuid.UUID]cachedLinks{}
	}
	for _, p := range projects {
		now, ok := states[p.ID]
		if !ok {
			continue
		}
		if c, ok := s.links.byProject[p.ID]; ok && c.state == now.state {
			out[p.ID] = c.links
			continue
		}
		services, err := s.store.ListServices(ctx, p.ID)
		if err != nil {
			s.log.Warn("projects: connections", "project", p.ID, "err", err)
			continue
		}
		vars, err := s.store.ListVariables(ctx, now.env, nil, true)
		if err != nil {
			s.log.Warn("projects: connections", "project", p.ID, "err", err)
			continue
		}
		links := make([]ProjectLink, 0)
		for _, c := range serviceConnections(services, vars) {
			links = append(links, ProjectLink{From: c.From, To: c.To})
		}
		s.links.byProject[p.ID] = cachedLinks{state: now.state, links: slices.Clip(links)}
		out[p.ID] = links
	}
	return out
}
