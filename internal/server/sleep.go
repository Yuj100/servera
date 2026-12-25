package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// ---- services that sleep (ADR 0066) -----------------------------------------------------------
//
// A pull request's preview mostly waits for someone to look at it, holding memory meanwhile. A
// preview's app with a domain that nobody asked for in a while falls asleep: its containers go, its
// domain stays, and the edge sends its requests to the agent, which wakes it, waits for it and
// sends the client back. Databases, workers and cron jobs stay as they are: nothing asks them
// through a domain to wake them.

// defaultSleepMinutes is how long a preview's app may sit unasked for before it sleeps.
const defaultSleepMinutes = 30

// sleepAfter is how long a project's previews stay awake unasked; zero never sleeps them.
func (ps PreviewSettings) sleepAfter() time.Duration {
	switch {
	case ps.SleepMinutes < 0:
		return 0
	case ps.SleepMinutes == 0:
		return defaultSleepMinutes * time.Minute
	}
	return time.Duration(ps.SleepMinutes) * time.Minute
}

// lastRequests is when each service was last asked for, by any server's edge.
type lastRequests struct {
	mu   sync.Mutex
	last map[[2]uuid.UUID]time.Time
}

func (l *lastRequests) note(seen map[string]int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[[2]uuid.UUID]time.Time{}
	}
	for k, u := range seen {
		svc, env, ok := strings.Cut(k, "/")
		sid, err1 := uuid.Parse(svc)
		eid, err2 := uuid.Parse(env)
		if !ok || err1 != nil || err2 != nil {
			continue
		}
		if t := time.Unix(u, 0); t.After(l.last[[2]uuid.UUID{sid, eid}]) {
			l.last[[2]uuid.UUID{sid, eid}] = t
		}
	}
}

func (l *lastRequests) at(key [2]uuid.UUID) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last[key]
}

// AsleepInstances are the services that sleep, by service and environment.
func (s *Store) AsleepInstances(ctx context.Context) (map[[2]uuid.UUID]time.Time, error) {
	rows, err := s.db.Query(ctx, `SELECT service_id, environment_id, asleep_at FROM service_instances WHERE asleep_at IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	out := map[[2]uuid.UUID]time.Time{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var sid, eid uuid.UUID
		var at time.Time
		err := r.Scan(&sid, &eid, &at)
		out[[2]uuid.UUID{sid, eid}] = at
		return struct{}{}, err
	})
	return out, err
}

// SetAsleep puts a service to sleep or wakes it; false when it already was.
func (s *Store) SetAsleep(ctx context.Context, serviceID, envID uuid.UUID, asleep bool) (bool, error) {
	q := `UPDATE service_instances SET asleep_at=now() WHERE service_id=$1 AND environment_id=$2 AND asleep_at IS NULL`
	if !asleep {
		q = `UPDATE service_instances SET asleep_at=NULL, woke_at=now() WHERE service_id=$1 AND environment_id=$2 AND asleep_at IS NOT NULL`
	}
	tag, err := s.db.Exec(ctx, q, serviceID, envID)
	return err == nil && tag.RowsAffected() > 0, err
}

// sleepCandidate is a preview's app with a domain that could fall asleep.
type sleepCandidate struct {
	ServiceID, EnvironmentID, ProjectID uuid.UUID
	Settings                            []byte
	Since                               time.Time // went live or last woke, whichever is later
}

func (s *Store) sleepCandidates(ctx context.Context) ([]sleepCandidate, error) {
	rows, err := s.db.Query(ctx, `SELECT si.service_id, si.environment_id, p.id, p.previews,
			greatest(d.updated_at, coalesce(si.woke_at, d.updated_at))
		FROM service_instances si
		JOIN services sv ON sv.id=si.service_id AND sv.deleted_at IS NULL AND sv.kind='app'
		JOIN environments e ON e.id=si.environment_id AND e.deleted_at IS NULL
		JOIN previews pr ON pr.environment_id=e.id
		JOIN projects p ON p.id=sv.project_id AND p.deleted_at IS NULL
		JOIN LATERAL (SELECT updated_at, config FROM deployments WHERE service_id=si.service_id AND environment_id=si.environment_id
			AND status='active' ORDER BY created_at DESC LIMIT 1) d ON true
		WHERE si.asleep_at IS NULL
			AND EXISTS (SELECT 1 FROM domains WHERE service_id=si.service_id AND environment_id=si.environment_id)
			AND coalesce(d.config->'deploy'->>'cronSchedule','') = ''`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (sleepCandidate, error) {
		var c sleepCandidate
		return c, r.Scan(&c.ServiceID, &c.EnvironmentID, &c.ProjectID, &c.Settings, &c.Since)
	})
}

// runSleep puts previews' apps to sleep once nobody asked for them for their project's while.
func (s *Server) runSleep(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.sleepIdle(ctx, time.Now())
	}
}

func (s *Server) sleepIdle(ctx context.Context, now time.Time) {
	// Every server's edge must be able to wake what sleeps: with an older agent anywhere, nothing does.
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return
	}
	for _, n := range nodes {
		if n.Status != "disabled" && !s.hub.hasFeature(n.ID, protocol.FeatureSleep) {
			return
		}
	}
	cands, err := s.store.sleepCandidates(ctx)
	if err != nil {
		s.log.Warn("sleep", "err", err)
		return
	}
	slept := false
	for _, c := range cands {
		var ps PreviewSettings
		if err := jsonUnmarshal(c.Settings, &ps); err != nil {
			continue
		}
		after := ps.sleepAfter()
		if after == 0 {
			continue
		}
		last := c.Since
		if r := s.lastReqs.at([2]uuid.UUID{c.ServiceID, c.EnvironmentID}); r.After(last) {
			last = r
		}
		if now.Sub(last) < after {
			continue
		}
		if ok, err := s.store.SetAsleep(ctx, c.ServiceID, c.EnvironmentID, true); err == nil && ok {
			slept = true
			s.extensionsSeeing(ctx, c.ProjectID, topicServices)
			s.log.Info("asleep", "service", c.ServiceID, "environment", c.EnvironmentID, "idle", now.Sub(last).Round(time.Minute))
		}
	}
	if slept {
		s.hub.PushAll(ctx)
	}
}

// wake wakes a service that sleeps; the agents start it at once.
func (s *Server) wake(ctx context.Context, serviceID, envID uuid.UUID, why string) {
	if ok, err := s.store.SetAsleep(ctx, serviceID, envID, false); err == nil && ok {
		s.log.Info("woke", "service", serviceID, "environment", envID, "by", why)
		s.hub.PushAll(ctx)
		s.extensionsSeeing(ctx, serviceID, topicServices)
	}
}

// onWakeEvent handles an agent's "a request is waiting for this service".
func (s *Server) onWakeEvent(name string) {
	svc, env, ok := strings.Cut(name, "/")
	sid, err1 := uuid.Parse(svc)
	eid, err2 := uuid.Parse(env)
	if !ok || err1 != nil || err2 != nil {
		return
	}
	s.wake(context.Background(), sid, eid, "request")
}

// POST /services/{id}/wake: wake it from the dashboard.
func (s *Server) wakeService(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.wake(r.Context(), sv.ID, env.ID, "dashboard")
	w.WriteHeader(http.StatusNoContent)
}

var sleepRoutes = []route{
	{Method: http.MethodPost, Path: "/services/{serviceID}/wake", Access: accessMember, NoAsk: changesBack,
		Description: "Wakes a preview's app that sleeps; its first request would too.",
		Request:     serviceEnvParams{}, Status: http.StatusNoContent, Handler: (*Server).wakeService},
}
