package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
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
}

// restores remembers, per service and environment, the restore that runs or ran last.
type restores struct {
	mu sync.Mutex
	by map[string]*RestoreState
}

var errRestoring = conflictError{errors.New("its data is being brought back already: wait until that has finished")}

// run does a restore as the only one of its service, to its end: who asked for it can leave, and
// a proxy can give up waiting, without leaving a database half restored.
func (rs *restores) run(ctx context.Context, serviceID, envID uuid.UUID, kind string, to *time.Time, do func(context.Context) error) error {
	key := serviceID.String() + "/" + envID.String()
	st := &RestoreState{Kind: kind, To: to, StartedAt: time.Now().UTC()}
	rs.mu.Lock()
	if cur := rs.by[key]; cur != nil && cur.FinishedAt == nil {
		rs.mu.Unlock()
		return errRestoring
	}
	if rs.by == nil {
		rs.by = map[string]*RestoreState{}
	}
	rs.by[key] = st
	rs.mu.Unlock()
	err := do(context.WithoutCancel(ctx))
	now := time.Now().UTC()
	rs.mu.Lock()
	st.FinishedAt = &now
	if err != nil {
		st.Error = err.Error()
	}
	rs.mu.Unlock()
	return err
}

// short notes of the restore that runs that it cannot go up to its moment, but only to reached.
func (rs *restores) short(serviceID, envID uuid.UUID, reached *time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if st := rs.by[serviceID.String()+"/"+envID.String()]; st != nil && st.FinishedAt == nil {
		st.Short, st.Reached = true, reached
	}
}

// of is a copy: the state goes on changing while it is written out.
func (rs *restores) of(serviceID, envID uuid.UUID) *RestoreState {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	st := rs.by[serviceID.String()+"/"+envID.String()]
	if st == nil {
		return nil
	}
	cp := *st
	return &cp
}
