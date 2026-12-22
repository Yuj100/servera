package server

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A reference names a service: ${{api.PORT}}. When the service gets another name, every value that leads
// to it is written anew with that name, in the same transaction. Otherwise the next deployment would find
// no such service and put nothing in the reference's place.

// servicesByScope is what a reference's scope means in a project: a service's name or its slug, which it
// keeps from when it was made. Where one service's name is another's slug it is the one made last; services
// come in that order. The dashboard reads it the same way (web/src/lib/references.ts scopeService).
func servicesByScope(services []Service) map[string]Service {
	out := make(map[string]Service, 2*len(services))
	for _, sv := range services {
		out[strings.ToLower(sv.Slug)] = sv
		out[strings.ToLower(sv.Name)] = sv
	}
	return out
}

// servicesAndVariables reads a project's services and an environment's variables as they were at one
// moment: between two reads, a service that is being given another name would be found under neither.
func (s *Store) servicesAndVariables(ctx context.Context, projectID, envID uuid.UUID) (services []Service, vars []Variable, err error) {
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if services, err = listServices(ctx, tx, projectID); err != nil {
			return err
		}
		vars, err = s.listVariables(ctx, tx, `WHERE environment_id=$1 ORDER BY key`, envID)
		return err
	})
	return services, vars, err
}

// holdReferences makes whoever writes a project's references or its services' names take turns, from
// here to the end of the transaction: a value written while a service is being given another name would
// keep the old one. It comes first in a transaction, before any row of the project is held, and is the
// same lock for both, so that nobody waits in a circle.
func holdReferences(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM projects WHERE id=$1 FOR NO KEY UPDATE`, projectID)
	return err
}

// leadsTo says whether ${{scope.KEY}} is read as a reference to sv: a name may hold a brace or be
// "shared", and be what another service is called.
func leadsTo(is map[string]Service, scope string, sv Service) bool {
	ref := "${{" + scope + ".KEY}}"
	m := refRe.FindStringSubmatch(ref)
	return m != nil && m[0] == ref && strings.EqualFold(refScope(m[1]), scope) && !strings.EqualFold(scope, "shared") && is[strings.ToLower(scope)].ID == sv.ID
}

// scopeOf is what a new reference to a service calls it: its slug, which stays, or its name where that
// slug has become another service's name.
func scopeOf(services []Service, sv Service) string {
	if is := servicesByScope(services); !leadsTo(is, sv.Slug, sv) && leadsTo(is, sv.Name, sv) {
		return sv.Name
	}
	return sv.Slug
}

// asOwn writes the references to a service in one of its own values without its name: ${{KEY}}.
func asOwn(value string, services []Service, sv Service) string {
	is := servicesByScope(services)
	return refRe.ReplaceAllStringFunc(value, func(ref string) string {
		m := refRe.FindStringSubmatch(ref)
		if m[1] == "" || !leadsTo(is, refScope(m[1]), sv) {
			return ref
		}
		return "${{" + m[2] + "}}"
	})
}

// renamer returns what writes the references in a value anew once the services of a project are called
// otherwise, so that each leads to the service it led to before. One by a slug mostly stays, for a slug
// does not change; but a service that is made or renamed may be called what is another one's slug, and
// would take its references over. One that led nowhere stays as it is.
func renamer(before, after []Service) func(value string) string {
	was, is := servicesByScope(before), servicesByScope(after)
	now := make(map[uuid.UUID]Service, len(after))
	for _, sv := range after {
		now[sv.ID] = sv
	}
	return func(value string) string {
		return refRe.ReplaceAllStringFunc(value, func(ref string) string {
			m := refRe.FindStringSubmatch(ref)
			scope := refScope(m[1])
			sv, ok := was[strings.ToLower(scope)]
			if !ok || strings.EqualFold(scope, "shared") || is[strings.ToLower(scope)].ID == sv.ID {
				return ref
			}
			for _, s := range []string{now[sv.ID].Name, now[sv.ID].Slug} {
				if leadsTo(is, s, now[sv.ID]) {
					return "${{" + s + "." + m[2] + "}}"
				}
			}
			return ref
		})
	}
}

// followName makes a project's references lead to a service under the name it is about to get.
func (s *Store) followName(ctx context.Context, tx pgx.Tx, id uuid.UUID, name string) error {
	var projectID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT project_id FROM services WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&projectID); err != nil {
		return mapErr(err)
	}
	if err := holdReferences(ctx, tx, projectID); err != nil {
		return err
	}
	before, err := listServices(ctx, tx, projectID)
	if err != nil {
		return err
	}
	after := make([]Service, len(before))
	changed := false
	for i, sv := range before {
		after[i] = sv
		if sv.ID == id && sv.Name != name {
			after[i].Name, changed = name, true
		}
	}
	if !changed {
		return nil
	}
	return s.followNames(ctx, tx, projectID, before, after, time.Time{})
}

// followNames writes a project's references anew after its services changed from before to after. What
// its deployments were made of is written anew too: nothing about them changed, so nothing is to wait
// for a deployment, and Put Back is not to bring an old name back. For the same reason the variables keep
// the time of their last change. What was written before since is left alone: a service that is put back
// is found again by what led to it. The transaction holds the project's references (holdReferences).
func (s *Store) followNames(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, before, after []Service, since time.Time) error {
	was, is := servicesByScope(before), servicesByScope(after)
	same := true
	for scope, sv := range was {
		same = same && is[scope].ID == sv.ID
	}
	if same {
		return nil // as almost always when a service is made
	}
	anew := renamer(before, after)

	vars, err := s.listVariables(ctx, tx, `WHERE project_id=$1 AND updated_at > $2 ORDER BY id FOR NO KEY UPDATE`, projectID, since)
	if err != nil {
		return err
	}
	for _, v := range vars {
		value := anew(v.Value)
		if value == v.Value {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE variables SET value_enc=$2 WHERE id=$1`, v.ID, s.box.Seal([]byte(value), v.ID[:])); err != nil {
			return err
		}
	}

	rows, err := tx.Query(ctx, `SELECT d.id, d.service_id, d.vars_hash, d.vars_enc FROM deployments d JOIN services s ON s.id = d.service_id
		WHERE s.project_id=$1 AND d.vars_enc IS NOT NULL AND d.created_at > $2 ORDER BY d.id FOR NO KEY UPDATE OF d`, projectID, since)
	if err != nil {
		return err
	}
	type made struct {
		ID, ServiceID uuid.UUID
		Hash          string
		Enc           []byte
	}
	deployments, err := pgx.CollectRows(rows, pgx.RowToStructByPos[made])
	if err != nil {
		return err
	}
	for _, d := range deployments {
		raw, err := s.box.Open(d.Enc, varsSnapshotAAD(d.ID))
		if err != nil {
			continue // Put Back cannot read it either; a name is not refused for it
		}
		var snap VariablesSnapshot
		if json.Unmarshal(raw, &snap) != nil {
			continue
		}
		some := false
		for _, values := range []map[string]string{snap.Own, snap.Shared} {
			for k, v := range values {
				if value := anew(v); value != v {
					values[k], some = value, true
				}
			}
		}
		if !some {
			continue
		}
		if raw, err = json.Marshal(snap); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE deployments SET vars_hash=$2, vars_enc=$3 WHERE id=$1`, d.ID, snap.fingerprint(), s.box.Seal(raw, varsSnapshotAAD(d.ID))); err != nil {
			return err
		}
	}
	return nil
}
