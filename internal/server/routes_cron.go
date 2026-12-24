package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/words"
)

// Cron runs (ADR 0055). A cron service's runs were lines in its deployment's log ("Cron run
// started", "finished with exit code 1"); each now has a record: how it started, how it ended, and
// the end of its output. The last cronRunsKept are kept per service and environment.

const (
	cronBySchedule = "schedule"
	cronByHand     = "manual"

	cronRunning   = "running"
	cronSucceeded = "succeeded"
	cronFailed    = "failed"
	cronSkipped   = "skipped"
	cronStopped   = "stopped"

	cronOutputMax = 64 << 10
	cronRunsKept  = 100

	EventCronFailed = "cron.failed"
)

var cronRoutes = []route{
	{Method: http.MethodGet, Path: "/services/{serviceID}/cron-runs", Access: accessViewer,
		Description: "The service's last runs, newest first, and when the next is due. One that is running has what it printed so far.",
		Request:     listCronRunsRequest{}, Response: cronRunsResponse{}, Handler: (*Server).listCronRuns},
	{Method: http.MethodPost, Path: "/services/{serviceID}/cron/stop", Access: accessMember, NoAsk: changesBack,
		Description: "Stops the run that is under way. The schedule goes on. Returns 409 when nothing runs.",
		Request:     serviceEnvParams{}, Response: stopCronResponse{}, Status: http.StatusAccepted, Handler: (*Server).stopCronRun},
}

type listCronRunsRequest struct {
	serviceEnvParams
	Limit int `query:"limit" json:"-" minimum:"1" maximum:"100" default:"100" description:"A limit outside 1-100 gives the default."`
}

// CronRun is one run of a cron service.
type CronRun struct {
	ID            uuid.UUID  `json:"id"`
	ServiceID     uuid.UUID  `json:"serviceId"`
	EnvironmentID uuid.UUID  `json:"environmentId"`
	DeploymentID  *uuid.UUID `json:"deploymentId,omitempty"`
	Trigger       string     `json:"trigger" enum:"schedule,manual"`
	TriggeredBy   *uuid.UUID `json:"triggeredBy,omitempty"`
	// TriggeredByName is who ran it by hand.
	TriggeredByName string     `json:"triggeredByName,omitempty"`
	Status          string     `json:"status" enum:"running,succeeded,failed,skipped,stopped"`
	ExitCode        *int       `json:"exitCode,omitempty"`
	Detail          string     `json:"detail,omitempty"`
	Output          string     `json:"output" description:"The last 64 KiB of what the run printed."`
	StartedAt       time.Time  `json:"startedAt"`
	FinishedAt      *time.Time `json:"finishedAt,omitempty"`
}

type cronRunsResponse struct {
	Runs      []CronRun  `json:"runs" nullable:"false"`
	NextRunAt *time.Time `json:"nextRunAt,omitempty" description:"When the deployed schedule next runs it. Absent without one, for one that never comes due, and for a request in a preview, which is sent only by hand."`
}

func (s *Server) listCronRuns(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > cronRunsKept {
		limit = cronRunsKept
	}
	runs, err := s.store.CronRuns(r.Context(), sv.ID, env.ID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.addRunningOutput(runs)
	out := cronRunsResponse{Runs: runs}
	if dep, err := s.store.ActiveDeployment(r.Context(), sv.ID, env.ID); err == nil && dep.Config.Deploy.CronSchedule != "" {
		parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
		byHand, err := s.store.RunsOnlyByHand(r.Context(), dep.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		if sch, err := parser.Parse(dep.Config.Deploy.CronSchedule); err == nil && !byHand {
			// The zero time: it never comes due.
			if next := sch.Next(time.Now().UTC()); !next.IsZero() {
				out.NextRunAt = &next
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type stopCronResponse struct {
	Status string `json:"status" enum:"stopping"`
}

// cronJob is a run under way: what it printed so far, and how it is stopped.
type cronJob struct {
	out  *tailBuffer
	stop context.CancelCauseFunc
}

// errCronStopped is why a run a person stopped was cancelled.
var errCronStopped = errors.New("stopped by a person")

func (s *Server) stopCronRun(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	job, ok := s.cronRunning.Load(cronKey(sv.ID, env.ID))
	if !ok {
		writeError(w, http.StatusConflict, "nothing runs now")
		return
	}
	s.audit(r, &sv.ProjectID, "cron.stop", "service", &sv.ID, nil)
	job.(*cronJob).stop(errCronStopped)
	writeJSON(w, http.StatusAccepted, stopCronResponse{Status: "stopping"})
}

// addRunningOutput gives the run that is under way what it printed so far: it is recorded only at
// its end.
func (s *Server) addRunningOutput(runs []CronRun) {
	for i, run := range runs {
		if run.Status != cronRunning {
			continue
		}
		if job, ok := s.cronRunning.Load(cronKey(run.ServiceID, run.EnvironmentID)); ok {
			runs[i].Output = strings.ToValidUTF8(job.(*cronJob).out.String(), "�")
		}
	}
}

func cronKey(serviceID, envID uuid.UUID) string { return serviceID.String() + "/" + envID.String() }

const cronRunCols = `r.id, r.service_id, r.environment_id, r.deployment_id, r.trigger, r.triggered_by, coalesce(u.name, u.email, ''),
	r.status, r.exit_code, r.detail, r.output, r.started_at, r.finished_at`

// StartCronRun records a run that starts now (or, skipped, that did not start).
func (s *Store) StartCronRun(ctx context.Context, run CronRun) (CronRun, error) {
	run.ID = ids.New()
	run.StartedAt = time.Now().UTC()
	if run.Status == cronSkipped {
		run.FinishedAt = &run.StartedAt
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cron_runs (id, service_id, environment_id, deployment_id, trigger, triggered_by, status, detail, started_at, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, run.ID, run.ServiceID, run.EnvironmentID, run.DeploymentID, run.Trigger, run.TriggeredBy,
			run.Status, run.Detail, run.StartedAt, run.FinishedAt); err != nil {
			return err
		}
		// The newest are kept; a long-lived job every minute would otherwise grow without end. The one
		// that runs is never among those that go: it still has to say how it ended.
		_, err := tx.Exec(ctx, `DELETE FROM cron_runs WHERE service_id = $1 AND environment_id = $2 AND id NOT IN (
			SELECT id FROM cron_runs WHERE service_id = $1 AND environment_id = $2 ORDER BY status = 'running' DESC, started_at DESC LIMIT $3)`,
			run.ServiceID, run.EnvironmentID, cronRunsKept)
		return err
	})
	if err != nil {
		return CronRun{}, err
	}
	return run, nil
}

// FinishCronRun records how a run ended.
func (s *Store) FinishCronRun(ctx context.Context, run CronRun) error {
	_, err := s.db.Exec(ctx, `UPDATE cron_runs SET status = $2, exit_code = $3, detail = $4, output = $5, finished_at = now() WHERE id = $1`,
		run.ID, run.Status, run.ExitCode, storable(run.Detail), storable(run.Output))
	return err
}

// CronRuns are a service's last runs in an environment: the one that runs now, however long ago it
// started, then the newest.
func (s *Store) CronRuns(ctx context.Context, serviceID, envID uuid.UUID, limit int) ([]CronRun, error) {
	rows, err := s.db.Query(ctx, `SELECT `+cronRunCols+` FROM cron_runs r LEFT JOIN users u ON u.id = r.triggered_by
		WHERE r.service_id = $1 AND r.environment_id = $2 ORDER BY r.status = 'running' DESC, r.started_at DESC LIMIT $3`, serviceID, envID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CronRun{}
	for rows.Next() {
		var c CronRun
		if err := rows.Scan(&c.ID, &c.ServiceID, &c.EnvironmentID, &c.DeploymentID, &c.Trigger, &c.TriggeredBy, &c.TriggeredByName,
			&c.Status, &c.ExitCode, &c.Detail, &c.Output, &c.StartedAt, &c.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// InterruptCronRuns closes the runs a control plane that stopped left open: their end was never
// heard, nor is what the job on its server prints from then on.
func (s *Store) InterruptCronRuns(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `UPDATE cron_runs SET status = 'failed', finished_at = now(),
		detail = 'Servera restarted while it ran, so how it ended is not known' WHERE status = 'running'`)
	return err
}

func (s *Server) emitCronFailed(run CronRun) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if sv, err := s.store.GetService(ctx, run.ServiceID); err == nil {
			s.publishChange(ctx, &sv.ProjectID, nil, "service", EventCronFailed, &run.ServiceID)
		}
		ev, err := s.newServiceEvent(ctx, EventCronFailed, run.ServiceID, run.EnvironmentID)
		if err != nil {
			return
		}
		ev.Message = fmt.Sprintf("%s (%s/%s) cron run failed: %s", ev.Service.Name, ev.Project.Name, ev.Environment.Name, words.Cut(words.Why(run.Detail).String(), 300))
		s.dispatch(ctx, ev)
	}()
}

// tailBuffer keeps the last max bytes of a run's output: whole lines, but of one so long that little would
// be left without it, its end.
type tailBuffer struct {
	mu    sync.Mutex
	max   int
	size  int
	lines []string
	cut   bool
	begun bool // the first line has lost its beginning
}

func newTailBuffer(max int) *tailBuffer { return &tailBuffer{max: max} }

func (t *tailBuffer) WriteLine(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, line)
	t.size += len(line) + 1
	for t.size > t.max {
		first := t.lines[0]
		rest := t.size - len(first) - 1
		t.cut = true
		if rest >= t.max/2 {
			t.size, t.lines, t.begun = rest, t.lines[1:], false
			continue
		}
		// An answer is often one long line, and the status that comes after it must not push all of it out.
		end := first[len(first)-(t.max-rest-1):]
		for i := 0; i < utf8.UTFMax-1 && end != "" && !utf8.RuneStart(end[0]); i++ {
			end = end[1:] // the rest of a character that was cut in two
		}
		if len(first) > t.max {
			end = strings.Clone(end) // or all of the line stays in memory with its end
		}
		t.size, t.lines[0], t.begun = rest+len(end)+1, end, true
	}
}

// last are its last n lines.
func (t *tailBuffer) last(n int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.lines[max(0, len(t.lines)-n):])
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := strings.Join(t.lines, "\n")
	switch {
	case t.begun:
		return "…" + out
	case t.cut:
		return "…\n" + out
	}
	return out
}
