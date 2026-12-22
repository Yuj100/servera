package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/words"
)

// ---- restore drills ---------------------------------------------------------------------------
//
// A backup that was never restored is a hope, not a backup. A drill restores a database's
// latest successful logical backup into a throwaway container on a node (from the off-site
// copy when there is one, which is the disaster-recovery path), counts what came back and
// records the result. Production databases are not touched. Drills run every
// backup.drillIntervalDays (default 7) and on demand; failures are sent to the project's
// webhooks as backup.drill_failed.

type RestoreDrill struct {
	ID            uuid.UUID  `json:"id"`
	ServiceID     uuid.UUID  `json:"serviceId"`
	EnvironmentID uuid.UUID  `json:"environmentId"`
	BackupID      *uuid.UUID `json:"backupId"`
	Trigger       string     `json:"trigger"`
	Status        string     `json:"status" enum:"running,succeeded,failed"`
	Detail        string     `json:"detail"`
	Source        string     `json:"source"`
	Tables        int        `json:"tables"`
	Rows          int64      `json:"rows"`
	DurationMS    int64      `json:"durationMs"`
	StartedAt     time.Time  `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
}

const drillCols = `id,service_id,environment_id,backup_id,trigger,status,detail,source,tables,rows_estimate,duration_ms,started_at,finished_at`

func scanDrill(r pgx.Row) (RestoreDrill, error) {
	var d RestoreDrill
	err := r.Scan(&d.ID, &d.ServiceID, &d.EnvironmentID, &d.BackupID, &d.Trigger, &d.Status, &d.Detail, &d.Source, &d.Tables, &d.Rows, &d.DurationMS, &d.StartedAt, &d.FinishedAt)
	return d, mapErr(err)
}

func (s *Store) ListDrills(ctx context.Context, serviceID, envID uuid.UUID, limit int) ([]RestoreDrill, error) {
	rows, err := s.db.Query(ctx, `SELECT `+drillCols+` FROM restore_drills WHERE service_id=$1 AND environment_id=$2 ORDER BY started_at DESC LIMIT $3`, serviceID, envID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RestoreDrill, error) { return scanDrill(r) })
}

// drillLocks keeps one drill per database at a time, and few drills in parallel overall.
var (
	drillLocks sync.Map
	drillSlots = make(chan struct{}, 2)
)

// runRestoreDrill drills the latest successful logical backup of a database and records it.
func (s *Server) runRestoreDrill(ctx context.Context, serviceID, envID uuid.UUID, trigger string) (RestoreDrill, error) {
	run, err := s.beginRestoreDrill(serviceID, envID, trigger)
	if err != nil {
		return RestoreDrill{}, err
	}
	return run(ctx, ids.New())
}

// beginRestoreDrill refuses a second test restore of a database; what it returns runs this one, under
// the id given.
func (s *Server) beginRestoreDrill(serviceID, envID uuid.UUID, trigger string) (func(context.Context, uuid.UUID) (RestoreDrill, error), error) {
	key := serviceID.String() + "/" + envID.String()
	if _, busy := drillLocks.LoadOrStore(key, true); busy {
		return nil, errors.New("a test restore of this database is already running")
	}
	return func(ctx context.Context, id uuid.UUID) (RestoreDrill, error) {
		defer drillLocks.Delete(key)
		drillSlots <- struct{}{}
		defer func() { <-drillSlots }()
		return s.restoreDrill(ctx, id, serviceID, envID, trigger)
	}, nil
}

func (s *Server) restoreDrill(ctx context.Context, id, serviceID, envID uuid.UUID, trigger string) (RestoreDrill, error) {
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return RestoreDrill{}, err
	}
	engine := engineOf(sv.Template)
	if engine == "" {
		return RestoreDrill{}, errors.New("test restores are for databases")
	}
	backup, err := s.drillBackup(ctx, serviceID, envID)
	if err != nil {
		return RestoreDrill{}, err
	}
	d := RestoreDrill{ID: id, ServiceID: serviceID, EnvironmentID: envID, Trigger: trigger, Status: "running", StartedAt: time.Now().UTC()}
	if backup != nil {
		d.BackupID = &backup.ID
	}
	if _, err := s.store.db.Exec(ctx, `INSERT INTO restore_drills (id,service_id,environment_id,backup_id,trigger,status) VALUES ($1,$2,$3,$4,$5,'running')`,
		d.ID, serviceID, envID, d.BackupID, trigger); err != nil {
		return d, err
	}
	res, derr := s.drill(ctx, sv, envID, engine, backup)
	if cutOff(derr) || errors.Is(derr, errDrillUnreachable) {
		// Nothing was tested, so nothing failed: the next one is due as if this had not been.
		if _, err := s.store.db.Exec(context.WithoutCancel(ctx), `DELETE FROM restore_drills WHERE id=$1`, d.ID); err != nil {
			s.log.Error("remove a restore drill that was broken off", "err", err)
		}
		return RestoreDrill{}, fmt.Errorf("the test restore was broken off, test it again: %w", derr)
	}
	now := time.Now().UTC()
	d.FinishedAt = &now
	if derr != nil {
		d.Status, d.Detail = "failed", derr.Error()
	} else {
		d.Status, d.Source, d.Tables, d.Rows, d.DurationMS = "succeeded", res.Source, res.Tables, res.Rows, res.DurationMS
		d.Detail = fmt.Sprintf("restored %d tables/collections (%d rows/keys) from the %s copy", res.Tables, res.Rows, res.Source)
	}
	_, err = s.store.db.Exec(context.WithoutCancel(ctx), `UPDATE restore_drills SET status=$2, detail=$3, source=$4, tables=$5, rows_estimate=$6, duration_ms=$7, finished_at=now() WHERE id=$1`,
		d.ID, d.Status, d.Detail, d.Source, d.Tables, d.Rows, d.DurationMS)
	if err != nil {
		s.log.Error("save restore drill", "err", err)
	}
	if derr != nil {
		s.emitDrillFailed(d, derr.Error())
	}
	return d, derr
}

// drillBackup is the backup a test restore takes: the newest good one, nil when there is none.
func (s *Server) drillBackup(ctx context.Context, serviceID, envID uuid.UUID) (*Backup, error) {
	bs, err := s.store.ListBackups(ctx, serviceID, envID)
	for i := range bs {
		if bs[i].Kind == "logical" && bs[i].Status == "succeeded" {
			return &bs[i], err
		}
	}
	return nil, err
}

var errDrillUnreachable = errors.New("the server holding the backup is offline, and no copy of it is kept elsewhere")

// drillNode picks the server a backup is tested on: the one holding the file, or any online one when
// the off-site copy can be used.
func (s *Server) drillNode(b Backup, ref *protocol.OffsiteRef) (uuid.UUID, error) {
	if b.NodeID != nil && s.hub.Online(*b.NodeID) {
		return *b.NodeID, nil
	}
	if ref == nil {
		return uuid.Nil, errDrillUnreachable
	}
	if online := s.hub.OnlineNodes(); len(online) > 0 {
		return online[0], nil
	}
	return uuid.Nil, ErrNodeOffline
}

func (s *Server) drill(ctx context.Context, sv Service, envID uuid.UUID, engine string, b *Backup) (*protocol.RestoreDrillResult, error) {
	if b == nil {
		return nil, errors.New("there is no successful backup to restore")
	}
	ref := s.offsiteRef(ctx, *b)
	nodeID, err := s.drillNode(*b, ref)
	if err != nil {
		return nil, err
	}
	image := ""
	if dep, err := s.store.ActiveDeployment(ctx, sv.ID, envID); err == nil && dep.Image != "" {
		image = dep.Image
	} else if inst, err := s.store.GetInstance(ctx, sv.ID, envID); err == nil && inst.Config.Source.Image != "" {
		image = inst.Config.Source.Image // the image the database runs, so the backup is read by the same build
	}
	if image == "" {
		return nil, errors.New("cannot tell which image to restore into")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	var res protocol.RestoreDrillResult
	err = s.hub.RequestOK(ctx, nodeID, protocol.RequestRestoreDrill, protocol.RestoreDrillRequest{
		BackupID: b.ID.String(), Engine: engine, Image: image, Location: b.Location, SHA256: b.SHA256,
		Offsite: ref, PreferOffsite: ref != nil, MemoryMB: 2048,
	}, nil, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *Server) emitDrillFailed(d RestoreDrill, detail string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ev, err := s.newServiceEvent(ctx, EventDrillFailed, d.ServiceID, d.EnvironmentID)
		if err != nil {
			return
		}
		ev.Backup = map[string]any{"id": d.BackupID, "drill": d.ID, "detail": detail}
		ev.Message = fmt.Sprintf("The test restore of %s (%s/%s) failed: the newest backup could not be restored: %s", ev.Service.Name, ev.Project.Name, ev.Environment.Name, words.Cut(words.Why(detail).String(), 200))
		s.dispatch(ctx, ev)
	}()
}

// scheduleDrills starts the drills that are due. It runs hourly from the scheduler.
func (s *Server) scheduleDrills(ctx context.Context) {
	insts, err := s.store.ScheduledInstances(ctx)
	if err != nil {
		return
	}
	for _, si := range insts {
		cfg := si.Config.Defaults()
		if si.Config.Backup.Schedule == "" || cfg.Backup.DrillIntervalDays < 0 {
			continue
		}
		sv, err := s.store.GetService(ctx, si.ServiceID)
		if err != nil || engineOf(sv.Template) == "" {
			continue
		}
		var last *time.Time
		_ = s.store.db.QueryRow(ctx, `SELECT max(started_at) FROM restore_drills WHERE service_id=$1 AND environment_id=$2`, si.ServiceID, si.EnvironmentID).Scan(&last)
		if last != nil && time.Since(*last) < time.Duration(cfg.Backup.DrillIntervalDays)*24*time.Hour {
			continue
		}
		var hasBackup bool
		_ = s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM backups WHERE service_id=$1 AND environment_id=$2 AND kind='logical' AND status='succeeded')`,
			si.ServiceID, si.EnvironmentID).Scan(&hasBackup)
		if !hasBackup {
			continue
		}
		go func(si ServiceInstance) {
			if _, err := s.runRestoreDrill(context.Background(), si.ServiceID, si.EnvironmentID, "schedule"); err != nil {
				s.log.Warn("restore drill failed", "service", si.ServiceID, "err", err)
			}
		}(si)
	}
}

// ---- API ----------------------------------------------------------------------------------------

func (s *Server) listDrills(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	ds, err := s.store.ListDrills(r.Context(), sv.ID, env.ID, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

type drillAccepted struct {
	Status string    `json:"status" enum:"running"`
	ID     uuid.UUID `json:"id" description:"The test restore; it is listed once it has begun."`
}

// POST /services/{id}/backups/drills?environment=&wait=true
func (s *Server) createDrill(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if engineOf(sv.Template) == "" {
		writeError(w, http.StatusUnprocessableEntity, "test restores are for databases")
		return
	}
	if b, err := s.drillBackup(r.Context(), sv.ID, env.ID); err == nil && b != nil {
		if _, err := s.drillNode(*b, s.offsiteRef(r.Context(), *b)); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	}
	run, err := s.beginRestoreDrill(sv.ID, env.ID, "manual")
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(r, &sv.ProjectID, "backup.drill", "service", &sv.ID, nil)
	ctx, id := context.WithoutCancel(r.Context()), ids.New()
	if r.URL.Query().Get("wait") != "true" {
		go func() { _, _ = run(ctx, id) }()
		writeJSON(w, http.StatusAccepted, drillAccepted{Status: "running", ID: id})
		return
	}
	d, err := run(ctx, id)
	if err != nil && d.ID == uuid.Nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}
