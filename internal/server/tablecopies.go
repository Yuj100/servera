package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/words"
)

// Opening lost tables again (ADR 0107): a copy of the database beside it, recovered to right before
// they went. The live database is not touched. The work goes on in the background and is written down
// as it goes, so a restart of Servera picks it up.

const (
	copyLimit  = 6 * time.Hour // for all of it; a long log takes long to replay
	copyStart  = 15 * time.Minute
	copyDown   = 2 * time.Minute
	copySpare  = 1 << 30   // what recovery writes for itself, and room to breathe
	copyMemory = 256 << 20 // what a Postgres takes that nobody uses yet
	copyMySQL  = 512 << 20 // … and a MySQL
)

// lossUntil is how long a loss can be opened again: while its time is inside the recovery window.
func (s *Server) lossUntil(ctx context.Context, l DataLoss) time.Time {
	inst, err := s.store.GetInstance(ctx, l.ServiceID, l.EnvironmentID)
	if err != nil {
		return l.targetAt
	}
	backup := inst.Config.Defaults().Backup
	if s.lossEngine(ctx, l) == "mysql" { // for as long as the dump is kept that the log is read into
		from := l.targetAt
		if id, _, _, err := s.mysqlBase(ctx, l.ServiceID, l.EnvironmentID, l.targetAt); err == nil {
			if b, err := s.store.GetBackup(ctx, id); err == nil {
				from = b.CreatedAt
			}
		}
		return from.AddDate(0, 0, backup.RetentionDays)
	}
	return l.targetAt.Add(time.Duration(backup.PITRDays) * 24 * time.Hour)
}

// lossEngine is what the database speaks.
func (s *Server) lossEngine(ctx context.Context, l DataLoss) string {
	sv, err := s.store.GetService(ctx, l.ServiceID)
	if err != nil {
		return ""
	}
	return engineOf(sv.Template)
}

// copyBase is the size of the backup a copy starts from, or why there is none.
func (s *Server) copyBase(ctx context.Context, l DataLoss) (size int64, problem string) {
	off := "Point-in-time recovery has been turned off for " + l.Service + ", and with it what the tables could be opened from."
	none := upperFirst(l.they()) + " cannot be opened again: " + l.Service + " had no "
	unread := "The backups could not be read. Try again in a moment."
	if s.lossEngine(ctx, l) == "mysql" {
		rec := s.mysqlRecovery(ctx, l.ServiceID, l.EnvironmentID)
		if !rec.Enabled {
			return 0, off
		}
		id, _, _, err := s.mysqlBase(ctx, l.ServiceID, l.EnvironmentID, l.targetAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, none + "backup yet."
		}
		if err == nil && (rec.Earliest == nil || l.targetAt.Before(*rec.Earliest)) {
			return 0, upperFirst(l.they()) + " cannot be opened again: a part of the binary log since the last backup is missing."
		}
		b, err2 := s.store.GetBackup(ctx, id)
		if errors.Join(err, err2) != nil {
			return 0, unread
		}
		return b.SizeBytes, ""
	}
	if inst, err := s.store.GetInstance(ctx, l.ServiceID, l.EnvironmentID); err == nil {
		if sv, err := s.store.GetService(ctx, l.ServiceID); err == nil && !pitrOn(sv, inst.Config) {
			return 0, off
		}
	}
	base, err := s.baseFor(ctx, l.ServiceID, l.EnvironmentID, l.targetAt)
	if errors.Is(err, errNoBase) {
		problem := none + "base backup yet."
		var others bool
		if s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM backups WHERE service_id=$1 AND environment_id=$2 AND kind <> 'base' AND status='succeeded' AND created_at < $3)`, l.ServiceID, l.EnvironmentID, l.targetAt).Scan(&others) == nil && others {
			problem += " An older backup is under Backups."
		}
		return 0, problem
	}
	if err != nil {
		return 0, unread
	}
	return base.SizeBytes, ""
}

// copyProblem says why a copy cannot be made right now, in a sentence; empty when it can. It is asked
// before anything is started, so that nothing fails half way for a reason known before.
func (s *Server) copyProblem(ctx context.Context, l DataLoss) string {
	if time.Now().After(s.lossUntil(ctx, l)) {
		return "It is longer ago than the database's recovery window reaches."
	}
	size, problem := s.copyBase(ctx, l)
	if problem != "" {
		return problem
	}
	dep, err := s.store.ActiveDeployment(ctx, l.ServiceID, l.EnvironmentID)
	if err != nil || dep.NodeID == nil {
		return l.Service + " is not running. Start it first: its log is needed for the copy."
	}
	server := "Its server"
	if n, err := s.store.GetNode(ctx, *dep.NodeID); err == nil {
		server = n.Name
	}
	if !s.hub.Online(*dep.NodeID) {
		return server + " does not answer at the moment."
	}
	if s.restores.busy(l.ServiceID, l.EnvironmentID) {
		return "Another restore of " + l.Service + " is running. Try again when it has finished."
	}
	need := l.clusterBytes + copySpare
	if ws, err := s.store.GetWALShipping(ctx, l.ServiceID, l.EnvironmentID); err == nil && ws != nil && ws.ArchiveBytes != nil {
		need += *ws.ArchiveBytes
	}
	memory := int64(copyMemory)
	if s.lossEngine(ctx, l) == "mysql" {
		memory = copyMySQL
	}
	return s.noRoom(*dep.NodeID, server, "The copy", max(need, size), memory)
}

// noRoom says what a server lacks for something, or nothing.
func (s *Server) noRoom(node uuid.UUID, server, what string, disk, memory int64) string {
	st, ok := s.hub.NodeStatus(node)
	if !ok {
		return ""
	}
	if free := int64(st.Capacity.DiskFree); st.Capacity.DiskBytes > 0 && free < disk {
		return fmt.Sprintf("%s needs about %s on the disk of %s, which has %s left. Free some space and try again.", what, words.Bytes(float64(disk)), server, words.Bytes(float64(free)))
	}
	if free := int64(st.Capacity.MemoryBytes) - int64(st.Capacity.MemoryUsed); st.Capacity.MemoryBytes > 0 && free < memory {
		return fmt.Sprintf("%s needs about %s of memory on %s, which has %s left. Stop something there and try again.", what, words.Bytes(float64(memory)), server, words.Bytes(float64(max(free, 0))))
	}
	return ""
}

// reopenLossRequest: the zone of whoever asks, which their name for the copy speaks in, is not known here.
type reopenLossRequest struct {
	lossParams
	Name string `json:"name,omitempty" description:"Name of the copy. By default the time in UTC, then the database's name."`
}

func (s *Server) reopenLoss(w http.ResponseWriter, r *http.Request) {
	l, err := s.lossFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in reopenLossRequest
	if r.ContentLength != 0 {
		if err := decode(r, &in); err != nil {
			s.fail(w, err)
			return
		}
	}
	if l.Copy == nil || l.Copy.State == "failed" {
		if problem := s.copyProblem(r.Context(), l); problem != "" {
			s.fail(w, conflictError{errors.New(problem)})
			return
		}
		uid := principal(r.Context()).UserID
		// One of two people who press at the same time makes the copy; the other sees it being made.
		tag, err := s.store.db.Exec(r.Context(), `UPDATE data_losses SET state='open', quiet=false, ended_at=NULL, ended_by=NULL, ended_why='', looked_at=NULL,
			copy_state='preparing', copy_service_id=NULL, copy_detail='', copy_by=$2, copy_started_at=now(), copy_ready_at=NULL, copy_upto=NULL, back_state='', back_detail=''
			WHERE id=$1 AND (copy_state IN ('', 'failed') OR copy_state='ready' AND NOT EXISTS (SELECT 1 FROM services WHERE id=copy_service_id AND deleted_at IS NULL))`, l.ID, uid)
		if err != nil {
			s.fail(w, err)
			return
		}
		if tag.RowsAffected() > 0 {
			s.audit(r, &l.ProjectID, "database.reopen", "service", &l.ServiceID, map[string]any{"lossId": l.ID, "targetTime": l.targetAt, "title": l.Title})
			go s.makeCopy(l.ID, in.Name)
		}
	}
	s.answerLoss(w, r, http.StatusAccepted, l.ID)
}

// makeCopy makes the copy and waits until the tables can be read in it. One that is made once more keeps
// its name.
func (s *Server) makeCopy(id uuid.UUID, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), copyLimit)
	defer cancel()
	l, err := s.store.loss(ctx, id)
	if err != nil {
		return
	}
	var copied *Service
	short := ""
	finish := func(state, detail string, upTo *time.Time) {
		done := context.WithoutCancel(ctx)
		if state == "failed" && copied != nil {
			s.discardCopy(done, *copied)
		}
		if _, err := s.store.db.Exec(done, `UPDATE data_losses SET copy_state=$2, copy_detail=$3, copy_upto=$4, copy_ready_at = CASE WHEN $2 = 'ready' THEN now() END WHERE id=$1`, id, state, detail, upTo); err != nil {
			s.log.Error("copy of lost tables", "err", err)
		}
		s.publishChange(done, &l.ProjectID, nil, "service", "database.reopen_"+state, &l.ServiceID)
	}
	fail := func(err error) {
		s.log.Warn("lost tables could not be opened again", "service", l.Service, "err", err)
		finish("failed", reason(err), nil)
	}
	if l.Copy != nil && l.Copy.ServiceID != nil { // begun before a restart
		sv, err := s.store.GetService(ctx, *l.Copy.ServiceID)
		if err == nil {
			copied = &sv
		}
	}
	// MySQL runs before its data is complete: the dump and the log are read into it.
	if copied == nil || !s.wasDeployed(ctx, copied.ID, l.EnvironmentID) || copied.RestoringTo != nil && engineOf(copied.Template) == "mysql" {
		if copied != nil { // its data was not complete yet: once more from the beginning
			name = copied.Name
			s.discardCopy(ctx, *copied)
			copied = nil
		}
		src, err := s.store.GetService(ctx, l.ServiceID)
		if err != nil {
			fail(err)
			return
		}
		finish, err := s.restores.begin(l.ServiceID, l.EnvironmentID, &RestoreState{Kind: "moment", To: &l.targetAt, loss: true})
		if err != nil {
			fail(err)
			return
		}
		if err := finish(ctx, func(context.Context) error {
			_, err := s.recoverBeside(ctx, src, l.EnvironmentID, recoverTo{target: l.targetAt, lsn: l.targetLSN, name: name, by: l.copyBy, made: func(sv Service) error {
				copied = &sv
				_, err := s.store.db.Exec(ctx, `UPDATE data_losses SET copy_service_id=$2 WHERE id=$1`, id, sv.ID)
				return err
			}})
			return err
		}); err != nil {
			fail(err)
			return
		}
		if st := s.restores.last(l.ServiceID, l.EnvironmentID); st != nil && st.Short {
			short = "A part of the database's log is missing: what was written last is not in it."
		}
	}
	if copied.RestoringTo != nil { // stopped between its deployment and the note that its data is there
		if _, err := s.store.Restored(ctx, copied.ID); err != nil {
			fail(err)
			return
		}
	}
	t, list, err := s.copyIsUp(ctx, copied.ID, l.EnvironmentID)
	if err != nil {
		fail(err)
		return
	}
	missing := absent(l.lost, list)
	if len(missing) == len(l.lost) {
		fail(errors.New("the tables are not in the copy either: they were gone before the time it was recovered to"))
		return
	}
	detail := short
	if !l.Exact || slices.ContainsFunc(l.lost, func(t lostTable) bool { return t.Went.After(l.HappenedAt) }) {
		detail = strings.TrimSpace(detail + " Rows written after " + l.targetAt.UTC().Format("15:04:05") + " UTC are not in it.")
	}
	if len(missing) > 0 {
		detail = strings.TrimSpace(detail + " Not in it: " + strings.Join(missing, ", ") + ".")
	}
	finish("ready", detail, s.settleCopy(ctx, t))
}

// discardCopy deletes half a copy, which helps nobody, and its data as soon as nothing uses it: left for a
// day like the data of other deleted services, it would take the room of the next attempt.
func (s *Server) discardCopy(ctx context.Context, sv Service) {
	if _, err := s.store.GetService(ctx, sv.ID); errors.Is(err, ErrNotFound) {
		return // somebody deleted it, and can put it back
	}
	if err := s.store.SoftDeleteService(ctx, sv.ID, nil); err != nil {
		s.log.Warn("remove a copy that failed", "service", sv.Name, "err", err)
		return
	}
	if _, err := s.store.db.Exec(ctx, `UPDATE volumes SET deleted_at = now() - make_interval(secs => $2) WHERE service_id=$1 AND purged_at IS NULL`, sv.ID, s.cfg.VolumeGCGrace.Seconds()+1); err != nil {
		s.log.Warn("remove the data of a copy that failed", "service", sv.Name, "err", err)
		return
	}
	s.hub.PushAll(ctx)
	for range 12 {
		s.collectVolumes(ctx)
		var left bool
		if err := s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM volumes WHERE service_id=$1 AND purged_at IS NULL AND node_id IS NOT NULL)`, sv.ID).Scan(&left); err != nil || !left {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// wasDeployed: a copy is started when its data is complete.
func (s *Server) wasDeployed(ctx context.Context, service, env uuid.UUID) bool {
	deps, err := s.store.ListDeployments(ctx, service, env, 1)
	return err == nil && len(deps) > 0
}

// copyIsUp waits until the copy runs, has replayed the log and takes connections.
func (s *Server) copyIsUp(ctx context.Context, service, env uuid.UUID) (*dbTarget, tableCensus, error) {
	started := time.Now()
	var last error
	var down time.Time // since when it lies there crashed; Docker starts it again a few times
	for {
		sv, err := s.store.GetService(ctx, service)
		if err != nil {
			return nil, tableCensus{}, errors.New("the copy was deleted while it was being made")
		}
		deps, err := s.store.ListDeployments(ctx, service, env, 1)
		if err == nil && len(deps) > 0 {
			switch d := deps[0]; d.Status {
			case StatusActive:
				down = time.Time{}
				t := &dbTarget{sv: sv, env: Environment{ID: env, ProjectID: sv.ProjectID}, dep: d, engine: engineOf(sv.Template)}
				if d.NodeID != nil {
					list, err := s.takeCensus(ctx, t)
					if err == nil {
						return t, list, nil
					}
					last = err
				}
			case StatusFailed:
				return nil, tableCensus{}, fmt.Errorf("the copy did not start: %s", d.StatusDetail)
			case StatusCrashed:
				if down.IsZero() {
					down = time.Now()
				}
				if time.Since(down) > copyDown {
					return nil, tableCensus{}, fmt.Errorf("the copy stopped while it read the log: %s", cmp.Or(d.StatusDetail, "its logs say why"))
				}
			default:
				if time.Since(started) > copyStart {
					return nil, tableCensus{}, errors.New("the copy did not start in time")
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil, tableCensus{}, fmt.Errorf("the copy did not get ready in %s: %w", words.Duration(copyLimit), errors.Join(last, ctx.Err()))
		case <-time.After(3 * time.Second):
		}
	}
}

// absent are the lost tables that a list does not have with rows.
func absent(lost []lostTable, list tableCensus) []string {
	var out []string
	for _, l := range lost {
		db := list.db(censusDB{OID: l.DatabaseID, Name: l.Database})
		if db == nil || !slices.ContainsFunc(db.Tables, func(t censusTable) bool { return t.Schema == l.Schema && t.Name == l.Name && t.hasRows() }) {
			out = append(out, l.Name)
		}
	}
	return out
}

// settleCopy makes the copy a database like any other: the log it was replayed from is not needed any
// more, and its password is the one its variables say, which a change since then left behind (roles are
// from back then too). It answers with the last change that is in it.
func (s *Server) settleCopy(ctx context.Context, t *dbTarget) *time.Time {
	if t.engine == "mysql" { // its accounts are its own, made with it, and it keeps no log it was read from
		return nil
	}
	res, err := s.dbExec(ctx, t, []string{"sh", "-c", settleScript}, nil, "", time.Minute)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(psqlError(res.Stderr))
	}
	if err != nil {
		s.log.Warn("settle a copy", "service", t.sv.Name, "err", err)
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(res.Stdout))
	if err != nil {
		return nil
	}
	return &at
}

// The local socket is trusted in the image, as when a password is changed (dbpassword.go). psql quotes
// the password itself, so it is on no command line and in no statement that a quote could end.
const settleScript = `rm -rf /var/lib/postgresql/restore-wal
export PGDATABASE=postgres
q() { psql -U "$POSTGRES_USER" -X -qAt -v ON_ERROR_STOP=1; }
q <<'SQL' || exit 1
\set password ` + "`printf '%s' \"$POSTGRES_PASSWORD\"`" + `
set log_statement = 'none';
alter user current_user with password :'password';
SQL
echo "select to_char(pg_last_xact_replay_timestamp() at time zone 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')" | q`

// reason makes an error the end of a sentence that begins "The copy could not be made: ".
func reason(err error) string {
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return "something went wrong."
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:499]) + "…"
	}
	return msg
}

// lookedAt ends the alarm when a person opens the copy: its rows, a query or a shell. An agent that
// looks does not end it: somebody still has to know.
func (s *Server) lookedAt(ctx context.Context, service uuid.UUID) {
	p := principal(ctx)
	if p == nil || p.Scope != nil && !p.Scope.Device {
		return
	}
	tag, err := s.store.db.Exec(ctx, `UPDATE data_losses SET looked_at=coalesce(looked_at, now()), state='copied', ended_at=now(), ended_why='looked', ended_by=$2
		WHERE copy_service_id=$1 AND state='open' AND copy_state='ready' AND back_state NOT IN ('running', 'failed')`, service, p.UserID)
	if err == nil && tag.RowsAffected() > 0 {
		if sv, err := s.store.GetService(ctx, service); err == nil {
			s.publishChange(ctx, &sv.ProjectID, nil, "service", "database.loss_ended", &service)
		}
	}
}

// recoverLosses goes on with what a stopped server had begun: copies being made, tables being brought
// back, and databases it had been writing to.
func (s *Server) recoverLosses(ctx context.Context, started time.Time) {
	if _, err := s.store.db.Exec(ctx, `UPDATE table_census_holds SET until=now() + interval '10 minutes' WHERE until > now() + interval '10 minutes' AND since < $1`, started); err != nil {
		s.log.Warn("table census: holds", "err", err)
	}
	begun, err := s.store.losses(ctx, "(l.copy_state='preparing' AND l.copy_started_at < $1) OR (l.back_state='running' AND l.back_started_at < $1)", started)
	if err != nil {
		s.log.Warn("lost tables: what was begun", "err", err)
		return
	}
	for _, l := range begun {
		if l.Copy != nil && l.Copy.State == "preparing" {
			go s.makeCopy(l.ID, "")
		}
		if l.BringBack != nil && l.BringBack.State == "running" {
			go s.bringBack(l, nil, nil, nil)
		}
	}
}
