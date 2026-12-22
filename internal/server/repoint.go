package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A restore to a moment makes a new database, and the services go on using the one it was made from.
// Pointing them to it rewrites their variables; as any change of a variable, it waits for a deployment.

// pointedTo rewrites the references to one service in a value, and its private address, to another.
func pointedTo(value string, services []Service, from, to Service) string {
	host := regexp.MustCompile(`(?i)(^|[^a-z0-9.-])` + regexp.QuoteMeta(from.Slug) + `\.(servera|railway)\.internal\b`)
	return host.ReplaceAllString(referencesTo(value, services, from, to), "${1}"+to.Slug+".servera.internal")
}

// referencesTo rewrites the references to one service in a value to another.
func referencesTo(value string, services []Service, from, to Service) string {
	is, scope := servicesByScope(services), scopeOf(services, to)
	return refRe.ReplaceAllStringFunc(value, func(ref string) string {
		m := refRe.FindStringSubmatch(ref)
		if m[1] == "" || !leadsTo(is, refScope(m[1]), from) {
			return ref
		}
		return "${{" + scope + "." + m[2] + "}}"
	})
}

// PointVariables makes the variables of an environment that lead to one database lead to another, in
// one transaction, and returns the services whose own variables changed and the shared ones that did.
func (s *Store) PointVariables(ctx context.Context, envID uuid.UUID, from, to Service) (services []uuid.UUID, shared []string, err error) {
	services, shared = []uuid.UUID{}, []string{}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := holdReferences(ctx, tx, from.ProjectID); err != nil {
			return err
		}
		all, err := listServices(ctx, tx, from.ProjectID)
		if err != nil {
			return err
		}
		// Its own variables stay, and those of its standbys and of the databases restored from it.
		kept := map[uuid.UUID]bool{from.ID: true, to.ID: true}
		for _, sv := range all {
			if sv.StandbyOf != nil || sv.RestoredFrom != nil && *sv.RestoredFrom == from.ID {
				kept[sv.ID] = true
			}
		}
		// Held until they are written: what somebody saves at that moment is not undone.
		vars, err := s.listVariables(ctx, tx, `WHERE environment_id=$1 ORDER BY id FOR UPDATE`, envID)
		if err != nil {
			return err
		}
		for _, v := range vars {
			if v.ServiceID != nil && kept[*v.ServiceID] {
				continue
			}
			value := pointedTo(v.Value, all, from, to)
			if value == v.Value {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE variables SET value_enc=$2, updated_at=now() WHERE id=$1`, v.ID, s.box.Seal([]byte(value), v.ID[:])); err != nil {
				return err
			}
			if v.ServiceID == nil {
				shared = append(shared, v.Key)
			} else if !slices.Contains(services, *v.ServiceID) {
				services = append(services, *v.ServiceID)
			}
		}
		return nil
	})
	return services, shared, err
}

type repointed struct {
	Services []uuid.UUID `json:"services" nullable:"false" description:"The services whose variables lead to this database now."`
	Shared   []string    `json:"shared" nullable:"false" description:"The shared variables that do."`
}

func (s *Server) useInstead(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if sv.RestoredFrom == nil {
		s.fail(w, validationError{fmt.Errorf("%s was not restored from another database", sv.Name)})
		return
	}
	if sv.RestoringTo != nil {
		s.fail(w, conflictError{fmt.Errorf("the data of %s is still being restored: use it once that is done", sv.Name)})
		return
	}
	from, err := s.store.GetService(r.Context(), *sv.RestoredFrom)
	if errors.Is(err, ErrNotFound) {
		s.fail(w, validationError{errors.New("the database it was restored from is deleted")})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	services, shared, err := s.store.PointVariables(r.Context(), env.ID, from, sv)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "database.use_instead", "service", &sv.ID, map[string]any{"environment": env.ID, "from": from.ID, "services": services, "shared": shared})
	writeJSON(w, http.StatusOK, repointed{Services: services, Shared: shared})
}
