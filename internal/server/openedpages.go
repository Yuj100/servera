package server

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/pagecheck"
	"github.com/servera-build/servera/internal/protocol"
)

// Which pages people open (ADR 0105). The agents count them, in memory; they are saved here every
// hour and whenever a visit is planned, by path and without anybody's address, so that a restart does
// not forget them.

const (
	pagesKeptDays = 30
	pagesKept     = 50 // of each service in an environment
)

type openedPage struct{ service, environment, host, path string }

func pageOf(p protocol.PageCount) openedPage {
	return openedPage{p.ServiceID, p.EnvironmentID, p.Host, p.Path}
}

// pagesOpened are a service's pages as the agents count them now, with those saved before. What they
// say is saved: an agent that restarts during the visit has forgotten it, and is asked again.
func (s *Server) pagesOpened(ctx context.Context, serviceID, envID uuid.UUID) ([]protocol.PageCount, error) {
	saved, err := s.store.ServicePages(ctx, serviceID, envID)
	if err != nil {
		return nil, err
	}
	out := s.countedPages(ctx, 2*time.Second, protocol.PagesRequest{ServiceID: serviceID.String(), EnvironmentID: envID.String()})
	if err := s.store.SavePages(ctx, out); err != nil {
		s.log.Warn("save the pages people open", "service", serviceID, "err", err)
	}
	at := map[openedPage]int{}
	for i, p := range out {
		at[pageOf(p)] = i
	}
	for _, p := range saved {
		// Worth less with every day that passed: a saved count is that of the day before it.
		p.Opened = int(math.Ceil(float64(p.Opened) * math.Exp(-max(time.Since(p.SeenAt).Hours(), 0)/24)))
		if i, ok := at[pageOf(p)]; ok {
			out[i].Opened = max(out[i].Opened, p.Opened)
		} else {
			out = append(out, p)
		}
	}
	return out, nil
}

// countedPages asks the agents, and adds up what several servers' edges served of the same page. One that
// does not answer in time is left out.
func (s *Server) countedPages(ctx context.Context, wait time.Duration, req protocol.PagesRequest) []protocol.PageCount {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	out := []protocol.PageCount{}
	at := map[openedPage]int{}
	answers, _ := s.askNodes(ctx, protocol.FeaturePageCheck, protocol.RequestPages, req)
	for _, raw := range answers {
		var pages []protocol.PageCount
		if json.Unmarshal(raw, &pages) != nil {
			continue
		}
		for _, p := range pages {
			i, ok := at[pageOf(p)]
			if !ok {
				at[pageOf(p)] = len(out)
				out = append(out, p)
				continue
			}
			out[i].Opened += p.Opened
			if p.SeenAt.After(out[i].SeenAt) {
				out[i].SeenAt = p.SeenAt
			}
		}
	}
	return out
}

func (s *Server) runPageSaver(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.store.SavePages(ctx, s.countedPages(ctx, 8*time.Second, protocol.PagesRequest{})); err != nil && ctx.Err() == nil {
			s.log.Warn("save the pages people open", "err", err)
		}
	}
}

// SavePages merges counted pages into the saved ones. The larger count stays, the saved one worth less
// with every day: an agent that restarted counts from nothing.
func (s *Store) SavePages(ctx context.Context, pages []protocol.PageCount) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		for _, p := range pages {
			service, err1 := uuid.Parse(p.ServiceID)
			env, err2 := uuid.Parse(p.EnvironmentID)
			if err1 != nil || err2 != nil || p.Host == "" || pagecheck.Path(p.Path) != p.Path {
				continue
			}
			// The service may have gone since it was counted.
			if _, err := tx.Exec(ctx, `INSERT INTO service_pages (service_id, environment_id, host, path, opened, seen_at)
				SELECT $1, $2, $3, $4, $5, least($6, now()) WHERE EXISTS (SELECT 1 FROM service_instances WHERE service_id=$1 AND environment_id=$2)
				ON CONFLICT (service_id, environment_id, host, path) DO UPDATE SET
					opened = greatest(excluded.opened, service_pages.opened * exp(-greatest(extract(epoch FROM excluded.seen_at - service_pages.seen_at), 0) / 86400)),
					seen_at = greatest(excluded.seen_at, service_pages.seen_at)`,
				service, env, p.Host, p.Path, float64(p.Opened), p.SeenAt); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM service_pages p USING (
				SELECT service_id, environment_id, host, path, seen_at, row_number() OVER (PARTITION BY service_id, environment_id
					ORDER BY seen_at > now() - interval '1 day' DESC, opened DESC) AS n FROM service_pages) r
			WHERE (p.service_id, p.environment_id, p.host, p.path) = (r.service_id, r.environment_id, r.host, r.path)
				AND (r.n > $1 OR r.seen_at < now() - make_interval(days => $2))`, pagesKept, pagesKeptDays)
		return err
	})
}

// ServicePages are the saved pages of a service in an environment.
func (s *Store) ServicePages(ctx context.Context, serviceID, envID uuid.UUID) ([]protocol.PageCount, error) {
	rows, err := s.db.Query(ctx, `SELECT host, path, ceil(opened)::int, seen_at FROM service_pages WHERE service_id=$1 AND environment_id=$2`, serviceID, envID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (protocol.PageCount, error) {
		p := protocol.PageCount{ServiceID: serviceID.String(), EnvironmentID: envID.String()}
		return p, r.Scan(&p.Host, &p.Path, &p.Opened, &p.SeenAt)
	})
}
