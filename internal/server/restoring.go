package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// RestoreState is data being brought back into a service now, or how the last time ended. It is
// held in memory: a restore runs in the control plane and ends with it.
type RestoreState struct {
	Kind       string     `json:"kind" enum:"backup,moment,import" description:"A backup put back in place, a new database as it was at a moment, or data copied from another database."`
	To         *time.Time `json:"to,omitempty" description:"The time of the backup, or the moment chosen."`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
	Short      bool       `json:"short,omitempty" description:"A part of the database's log is missing: the new database ends before the moment chosen."`
	Reached    *time.Time `json:"reached,omitempty" description:"The last change the new database holds then, when that is known."`
	ServiceID  *uuid.UUID `json:"serviceId,omitempty" description:"The new database a restore to a moment made, once it is there."`

	Imported *protocol.ImportDBResult `json:"imported,omitempty" description:"What an import has copied, once it is done."`

	loss bool // for lost tables (ADR 0107), whose own row says how it goes and how it ended
}

// restores remembers, per service and environment, the restore that runs or ran last.
type restores struct {
	mu sync.Mutex
	by map[string]*RestoreState
}

var errRestoring = conflictError{errors.New("its data is being brought back already: wait until that has finished")}

// errDataComing refuses to start a database whose data is on its way: it would start empty, or break
// off what is being brought.
var errDataComing = conflictError{errors.New("its data is still being restored: wait until that is done")}

// run does a restore as the only one of its service, to its end: who asked for it can leave, and
// a proxy can give up waiting, without leaving a database half restored.
func (rs *restores) run(ctx context.Context, serviceID, envID uuid.UUID, kind string, to *time.Time, do func(context.Context) error) error {
	finish, err := rs.begin(serviceID, envID, &RestoreState{Kind: kind, To: to})
	if err != nil {
		return err
	}
	return finish(ctx, do)
}

// begin notes that a restore runs, or refuses it while another does; what it returns then does it.
func (rs *restores) begin(serviceID, envID uuid.UUID, st *RestoreState) (func(context.Context, func(context.Context) error) error, error) {
	key := serviceID.String() + "/" + envID.String()
	rs.mu.Lock()
	if cur := rs.by[key]; cur != nil && cur.FinishedAt == nil {
		rs.mu.Unlock()
		return nil, errRestoring
	}
	if rs.by == nil {
		rs.by = map[string]*RestoreState{}
	}
	st.StartedAt = time.Now().UTC()
	rs.by[key] = st
	rs.mu.Unlock()
	return func(ctx context.Context, do func(context.Context) error) error {
		err := do(context.WithoutCancel(ctx))
		now := time.Now().UTC()
		rs.mu.Lock()
		st.FinishedAt = &now
		if err != nil {
			st.Error = err.Error()
		}
		rs.mu.Unlock()
		return err
	}, nil
}

// made notes which database the restore that runs has made.
func (rs *restores) made(serviceID, envID, database uuid.UUID) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if st := rs.by[serviceID.String()+"/"+envID.String()]; st != nil && st.FinishedAt == nil {
		st.ServiceID = &database
	}
}

// imported notes what the import that runs has copied.
func (rs *restores) imported(serviceID, envID uuid.UUID, res *protocol.ImportDBResult) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if st := rs.by[serviceID.String()+"/"+envID.String()]; st != nil && st.FinishedAt == nil {
		st.Imported = res
	}
}

// busy says whether a restore of the service runs now.
func (rs *restores) busy(serviceID, envID uuid.UUID) bool {
	st := rs.last(serviceID, envID)
	return st != nil && st.FinishedAt == nil
}

// short notes of the restore that runs that it cannot go up to its moment, but only to reached.
func (rs *restores) short(serviceID, envID uuid.UUID, reached *time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if st := rs.by[serviceID.String()+"/"+envID.String()]; st != nil && st.FinishedAt == nil {
		st.Short, st.Reached = true, reached
	}
}

// of is the restore that a screen tells of.
func (rs *restores) of(serviceID, envID uuid.UUID) *RestoreState {
	if st := rs.last(serviceID, envID); st != nil && !st.loss {
		return st
	}
	return nil
}

// last is a copy: the state goes on changing while it is written out.
func (rs *restores) last(serviceID, envID uuid.UUID) *RestoreState {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	st := rs.by[serviceID.String()+"/"+envID.String()]
	if st == nil {
		return nil
	}
	cp := *st
	return &cp
}

// Restored says that the data of a database made by a restore is there.
func (s *Store) Restored(ctx context.Context, id uuid.UUID) (Service, error) {
	return scanService(s.db.QueryRow(ctx, `UPDATE services SET restoring_to=NULL, restoring_in=NULL WHERE id=$1 AND deleted_at IS NULL RETURNING `+serviceCols, id))
}

var errRestoreCut = errors.New("Servera restarted before the data was there, and the new database was removed: restore it again")

// recoverMomentRestores removes the databases whose data a restart kept from coming, as a restore that
// fails does: beside the original, an empty or half filled one would be taken for the restored one. The
// original says what happened. The copy of lost tables is left to recoverLosses, which goes on with it.
func (s *Server) recoverMomentRestores(ctx context.Context) {
	type cut struct {
		id, from, env *uuid.UUID
		to, began     time.Time
	}
	rows, err := s.store.db.Query(ctx, `SELECT id, restored_from, restoring_in, restoring_to, created_at FROM services WHERE restoring_to IS NOT NULL AND deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM data_losses l WHERE l.copy_service_id = services.id AND l.copy_state = 'preparing')`)
	if err != nil {
		s.log.Error("read the restores a restart broke off", "err", err)
		return
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c cut, err error) {
		return c, r.Scan(&c.id, &c.from, &c.env, &c.to, &c.began)
	})
	if err != nil {
		s.log.Error("read the restores a restart broke off", "err", err)
		return
	}
	for _, c := range list {
		if err := s.store.SoftDeleteService(ctx, *c.id, nil); err != nil {
			s.log.Error("remove the database of a restore that was broken off", "service", *c.id, "err", err)
			continue
		}
		s.log.Warn("a restore was broken off by a restart: its database was removed", "service", *c.id, "source", c.from)
		if c.from != nil && c.env != nil {
			s.restores.ended(*c.from, *c.env, RestoreState{Kind: "moment", To: &c.to, StartedAt: c.began}, errRestoreCut)
		}
	}
}

// ended notes how a restore ended that this process did not run.
func (rs *restores) ended(serviceID, envID uuid.UUID, st RestoreState, err error) {
	now := time.Now().UTC()
	st.FinishedAt, st.Error = &now, err.Error()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.by == nil {
		rs.by = map[string]*RestoreState{}
	}
	rs.by[serviceID.String()+"/"+envID.String()] = &st
}
