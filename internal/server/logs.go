package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// ---- the central log store (ADR 0020) -------------------------------------------------------

const (
	runtimeLogFlushInterval    = 500 * time.Millisecond
	runtimeLogFallbackInterval = 15 * time.Second
)

type logKey struct {
	serviceID     uuid.UUID
	environmentID uuid.UUID
}

// everyLog is subscribed to by who follows many services at once (extension_logs.go).
var everyLog = logKey{}

// logNotifier wakes live log streams after new lines are stored for a (service, environment)
// pair. Kept minimal so a multi-control-plane deployment can later swap in Postgres
// LISTEN/NOTIFY without touching runtimeLogs or runLogWriter.
type logNotifier interface {
	subscribe(key logKey) (<-chan struct{}, func())
	notify(key logKey)
}

// logFeed is an in-process logNotifier. Each subscriber gets a 1-buffered channel so repeated
// signals coalesce and notify never blocks runLogWriter.
type logFeed struct {
	mu   sync.Mutex
	subs map[logKey]map[chan struct{}]struct{}
}

func (f *logFeed) subscribe(key logKey) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	f.mu.Lock()
	if f.subs == nil {
		f.subs = make(map[logKey]map[chan struct{}]struct{})
	}
	if f.subs[key] == nil {
		f.subs[key] = make(map[chan struct{}]struct{})
	}
	f.subs[key][ch] = struct{}{}
	f.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			f.mu.Lock()
			if set := f.subs[key]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(f.subs, key)
				}
			}
			f.mu.Unlock()
		})
	}
	return ch, unsub
}

func (f *logFeed) notify(key logKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range [...]logKey{key, everyLog} {
		for ch := range f.subs[k] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Server) logsSignal() logNotifier {
	if s.logNotify != nil {
		return s.logNotify
	}
	return &s.logFeed
}

// logRetention is how long runtime logs are kept: SERVERA_LOG_RETENTION, 7 days by default.
func logRetention() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("SERVERA_LOG_RETENTION")); err == nil && d >= time.Hour {
		return d
	}
	return 7 * 24 * time.Hour
}

// ingestLogs hands a batch from an agent to the writer; a full queue drops it rather than slow
// the agent connection down.
func (s *Server) ingestLogs(lines []protocol.ShippedLog) {
	select {
	case s.logQueue <- lines:
	default:
		s.log.Warn("log store busy: dropped a batch", "lines", len(lines))
	}
}

// runLogWriter stores shipped lines with COPY, parsing each on the way in, and deletes what
// is past retention once an hour.
func (s *Server) runLogWriter(ctx context.Context) {
	cleanup := time.NewTicker(time.Hour)
	defer cleanup.Stop()
	flushEvery := s.logFlush
	if flushEvery <= 0 {
		flushEvery = runtimeLogFlushInterval
	}
	flush := time.NewTicker(flushEvery)
	defer flush.Stop()
	var pending [][]any
	dirty := make(map[logKey]struct{})
	write := func() {
		if len(pending) == 0 {
			return
		}
		_, err := s.store.db.CopyFrom(ctx, pgx.Identifier{"service_logs"},
			[]string{"ts", "environment_id", "service_id", "deployment_id", "replica", "stream", "level", "message", "attributes"},
			pgx.CopyFromRows(pending))
		if err != nil {
			if ctx.Err() == nil {
				s.log.Error("store logs", "lines", len(pending), "err", err)
			}
		} else {
			sig := s.logsSignal()
			for k := range dirty {
				sig.notify(k)
			}
		}
		pending = pending[:0]
		clear(dirty)
	}
	var pruning atomic.Bool
	var pruneWG sync.WaitGroup
	defer pruneWG.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case lines := <-s.logQueue:
			for _, l := range lines {
				env, err1 := uuid.Parse(l.EnvironmentID)
				svc, err2 := uuid.Parse(l.ServiceID)
				if err1 != nil || err2 != nil {
					continue
				}
				var dep *uuid.UUID
				if id, err := uuid.Parse(l.DeploymentID); err == nil {
					dep = &id
				}
				level, msg, attrs := parseLogLine(l.Line)
				var raw []byte
				if attrs != nil {
					raw, _ = json.Marshal(attrs)
					raw = storableJSON(raw)
				}
				pending = append(pending, []any{l.TS, env, svc, dep, l.Replica, l.Stream, level, storable(msg), raw})
				dirty[logKey{serviceID: svc, environmentID: env}] = struct{}{}
			}
			if len(pending) >= 2000 {
				write()
			}
		case <-flush.C:
			write()
		case <-cleanup.C:
			if pruning.CompareAndSwap(false, true) {
				pruneWG.Add(1)
				go func() {
					defer pruneWG.Done()
					defer pruning.Store(false)
					s.pruneLogs(ctx)
				}()
			}
		}
	}
}

const logLevelsReadKey = "log_levels_read"

// rereadLogLevels takes back, once, the errors of lines stored while writing to stderr was enough
// to be one. Structured lines keep theirs: what they said about it is no longer stored.
func (s *Server) rereadLogLevels(ctx context.Context) {
	var done bool
	if err := s.store.GetSetting(ctx, logLevelsReadKey, &done); !errors.Is(err, ErrNotFound) {
		return
	}
	type stored struct {
		id   int64
		line string
	}
	for last := int64(0); ; {
		rows, err := s.store.db.Query(ctx, `SELECT id, message FROM service_logs
			WHERE id > $1 AND stream = 'stderr' AND level = 'error' AND attributes IS NULL ORDER BY id LIMIT 5000`, last)
		if err != nil {
			return
		}
		lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stored, error) {
			var l stored
			return l, r.Scan(&l.id, &l.line)
		})
		if err != nil {
			return
		}
		if len(lines) == 0 {
			break
		}
		last = lines[len(lines)-1].id
		ids := map[string][]int64{}
		for _, l := range lines {
			if level := levelOf(l.line); level != LevelError {
				ids[level] = append(ids[level], l.id)
			}
		}
		for level, ids := range ids {
			if _, err := s.store.db.Exec(ctx, `UPDATE service_logs SET level = $1 WHERE id = ANY($2)`, level, ids); err != nil {
				return
			}
		}
	}
	if err := s.store.SetSetting(ctx, logLevelsReadKey, true); err != nil {
		s.log.Warn("remember that log levels were read again", "err", err)
	}
}

func (s *Server) pruneLogs(ctx context.Context) {
	cutoff := time.Now().Add(-logRetention())
	for {
		tag, err := s.store.db.Exec(ctx, `DELETE FROM service_logs WHERE id IN (SELECT id FROM service_logs WHERE ts < $1 LIMIT 20000)`, cutoff)
		if err != nil || tag.RowsAffected() == 0 {
			return
		}
	}
}

// ---- queries ---------------------------------------------------------------------------------

// logRecordAttributes holds the original JSON object for a structured log line.
type logRecordAttributes json.RawMessage

func (a logRecordAttributes) MarshalJSON() ([]byte, error) {
	return json.RawMessage(a).MarshalJSON()
}

// LogRecord is one stored line as the API returns it.
type LogRecord struct {
	ID           int64               `json:"id"`
	TS           time.Time           `json:"ts"`
	ServiceID    uuid.UUID           `json:"serviceId"`
	Service      string              `json:"service"`
	DeploymentID *uuid.UUID          `json:"deploymentId"`
	Replica      string              `json:"replica"`
	Stream       string              `json:"stream"`
	Level        string              `json:"level" enum:"debug,info,warn,error"`
	Message      string              `json:"message"`
	Attributes   logRecordAttributes `json:"attributes,omitempty"`
}

const logCols = `id, ts, service_id, deployment_id, replica, stream, level, message, attributes`

func scanLog(r pgx.CollectableRow) (LogRecord, error) {
	var l LogRecord
	var attrs []byte
	err := r.Scan(&l.ID, &l.TS, &l.ServiceID, &l.DeploymentID, &l.Replica, &l.Stream, &l.Level, &l.Message, &attrs)
	if len(attrs) > 0 {
		l.Attributes = logRecordAttributes(attrs)
	}
	return l, err
}

// logScope is what every log query shares: the environment, the range and the filter.
type logScope struct {
	project Project
	envID   uuid.UUID
	from    time.Time
	until   time.Time
	where   string
	args    []any
	names   map[uuid.UUID]string
}

func (s *Server) logScope(r *http.Request, min string) (logScope, error) {
	var sc logScope
	p, envID, err := s.obsContext(r, min)
	if err != nil {
		return sc, err
	}
	sc.project, sc.envID = p, envID
	q := r.URL.Query()
	if sc.from, err = parseSince(q.Get("from"), 15*time.Minute); err != nil {
		return sc, validationError{err}
	}
	sc.until = time.Now()
	if v := q.Get("until"); v != "" {
		if sc.until, err = parseSince(v, 0); err != nil {
			return sc, validationError{err}
		}
	}
	if !sc.until.After(sc.from) {
		return sc, validationError{errors.New("until must be after from")}
	}
	// Postgres keeps microseconds and no monotonic clock: bucket times read back must equal
	// the ones computed here.
	sc.from = sc.from.Round(0).UTC().Truncate(time.Microsecond)
	sc.until = sc.until.Round(0).UTC().Truncate(time.Microsecond)
	svcs, err := s.store.ListServices(r.Context(), p.ID)
	if err != nil {
		return sc, err
	}
	sc.names = map[uuid.UUID]string{}
	for _, sv := range svcs {
		sc.names[sv.ID] = sv.Name
	}
	byName := func(name string) []string {
		var ids []string
		pat := strings.ToLower(name)
		for _, sv := range svcs {
			n := strings.ToLower(sv.Name)
			if n == pat || strings.ToLower(sv.Slug) == pat || (strings.HasSuffix(pat, "*") && strings.HasPrefix(n, strings.TrimSuffix(pat, "*"))) {
				ids = append(ids, sv.ID.String())
			}
		}
		return ids
	}
	sc.args = []any{envID, sc.from, sc.until}
	filter, args, err := sqlFilter(parseLogQuery(q.Get("q")), sc.args, byName)
	if err != nil {
		return sc, err
	}
	sc.args = args
	sc.where = "environment_id = $1 AND ts >= $2 AND ts < $3 AND " + filter
	// ?services=id,id narrows to some services by id (the dashboard's Logs block).
	var ids []uuid.UUID
	for _, raw := range strings.Split(q.Get("services"), ",") {
		if id, err := uuid.Parse(strings.TrimSpace(raw)); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		sc.args = append(sc.args, ids)
		sc.where += fmt.Sprintf(" AND service_id = ANY($%d)", len(sc.args))
	}
	return sc, nil
}

func (sc logScope) name(recs []LogRecord) []LogRecord {
	for i := range recs {
		recs[i].Service = sc.names[recs[i].ServiceID]
	}
	return recs
}

// cursor is a position in the stream: a line's time and id.
func parseCursor(v string) (time.Time, int64, bool) {
	ts, id, ok := strings.Cut(v, "_")
	if !ok {
		return time.Time{}, 0, false
	}
	t, err1 := time.Parse(time.RFC3339Nano, ts)
	n, err2 := strconv.ParseInt(id, 10, 64)
	return t, n, err1 == nil && err2 == nil
}

func cursorOf(l LogRecord) string {
	return l.TS.UTC().Format(time.RFC3339Nano) + "_" + strconv.FormatInt(l.ID, 10)
}

type logFilterParams struct {
	observabilityScopeParams
	Query string `query:"q" json:"-" description:"Search text and filters such as @level:error."`
	From  string `query:"from" json:"-" default:"15m" description:"An RFC 3339 timestamp or a duration ago, like 30m. Inclusive."`
	Until string `query:"until" json:"-" description:"An RFC 3339 timestamp or a duration ago, like 5m. Exclusive; defaults to now."`
}

type listLogsRequest struct {
	logFilterParams
	Limit  int    `query:"limit" json:"-" minimum:"1" maximum:"1000" default:"200" description:"More than 1000 gives 1000, and 0 or less the default."`
	Before string `query:"before" json:"-" description:"Return older lines using the oldest cursor from a previous page."`
	After  string `query:"after" json:"-" description:"Return newer lines using the newest cursor from a previous page. Takes precedence over before."`
}

type logPage struct {
	Entries []LogRecord `json:"entries" nullable:"false"`
	HasMore bool        `json:"hasMore"`
	Oldest  string      `json:"oldest,omitempty"`
	Newest  string      `json:"newest,omitempty"`
}

// GET /projects/{id}/logs?environment=&q=&from=15m&until=&limit=200&before=<cursor>&after=<cursor>
//
// Lines come oldest first. Without a cursor: the newest lines of the range. before= pages to
// older lines ("load more"); after= returns newer ones (live tail).
func (s *Server) listLogs(w http.ResponseWriter, r *http.Request) {
	sc, err := s.logScope(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	limit = listLimit(limit, 200, 1000)
	args := sc.args
	where := sc.where
	order := "ts DESC, id DESC"
	asc := false
	if t, id, ok := parseCursor(r.URL.Query().Get("after")); ok {
		args = append(args, t, id)
		where += fmt.Sprintf(" AND (ts, id) > ($%d, $%d)", len(args)-1, len(args))
		order, asc = "ts ASC, id ASC", true
	} else if t, id, ok := parseCursor(r.URL.Query().Get("before")); ok {
		args = append(args, t, id)
		where += fmt.Sprintf(" AND (ts, id) < ($%d, $%d)", len(args)-1, len(args))
	}
	rows, err := s.store.db.Query(r.Context(), `SELECT `+logCols+` FROM service_logs WHERE `+where+` ORDER BY `+order+fmt.Sprintf(" LIMIT %d", limit+1), args...)
	if err != nil {
		s.fail(w, err)
		return
	}
	recs, err := pgx.CollectRows(rows, scanLog)
	if err != nil {
		s.fail(w, err)
		return
	}
	more := len(recs) > limit
	if more {
		recs = recs[:limit]
	}
	if !asc {
		for i, j := 0, len(recs)-1; i < j; i, j = i+1, j-1 {
			recs[i], recs[j] = recs[j], recs[i]
		}
	}
	out := logPage{Entries: sc.name(recs), HasMore: more}
	if len(recs) > 0 {
		out.Oldest = cursorOf(recs[0])
		out.Newest = cursorOf(recs[len(recs)-1])
	}
	writeJSON(w, http.StatusOK, out)
}

type logHistogramRequest struct {
	logFilterParams
	Steps int `query:"steps" json:"-" minimum:"10" maximum:"240" default:"60" description:"About how many steps the range is cut into; each has a round length. A value below 10 gives the default, one above 240 gives 240."`
}

type logHistogramBucket struct {
	TS    time.Time `json:"ts"`
	Error int       `json:"error"`
	Warn  int       `json:"warn"`
	Info  int       `json:"info"`
	Debug int       `json:"debug"`
}

type logHistogramResponse struct {
	Step    string               `json:"step"`
	Buckets []logHistogramBucket `json:"buckets" nullable:"false"`
}

// GET /projects/{id}/logs/histogram?environment=&q=&from=&until=&steps=60 — line counts by level
// over about that many steps of the range. The steps stand on round times (each minute, each
// quarter), the first one whole, so a range that moves with now does not count its lines anew
// every time.
func (s *Server) logHistogram(w http.ResponseWriter, r *http.Request) {
	sc, err := s.logScope(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	steps, _ := strconv.Atoi(r.URL.Query().Get("steps"))
	if steps = listLimit(steps, 60, 240); steps < 10 {
		steps = 60
	}
	step := sc.until.Sub(sc.from) / time.Duration(steps)
	for _, d := range []time.Duration{5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute,
		2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour,
		3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour} {
		if d >= step {
			step = d
			break
		}
	}
	from := sc.from.Truncate(step)
	sc.args[1] = from // $2 of the scope: where the lines begin
	args := append(sc.args, fmt.Sprintf("%d seconds", int(step.Seconds())))
	rows, err := s.store.db.Query(r.Context(), fmt.Sprintf(`SELECT date_bin($%d::interval, ts, $2) AS bucket, level, count(*)
		FROM service_logs WHERE %s GROUP BY bucket, level ORDER BY bucket`, len(args), sc.where), args...)
	if err != nil {
		s.fail(w, err)
		return
	}
	counts := map[int64]*logHistogramBucket{} // by Unix microseconds
	for rows.Next() {
		var t time.Time
		var level string
		var n int
		if err := rows.Scan(&t, &level, &n); err != nil {
			rows.Close()
			s.fail(w, err)
			return
		}
		b := counts[t.UnixMicro()]
		if b == nil {
			b = &logHistogramBucket{TS: t}
			counts[t.UnixMicro()] = b
		}
		switch level {
		case LevelError:
			b.Error += n
		case LevelWarn:
			b.Warn += n
		case LevelDebug:
			b.Debug += n
		default:
			b.Info += n
		}
	}
	rows.Close()
	out := []logHistogramBucket{}
	for t := from; t.Before(sc.until); t = t.Add(step) {
		if b, ok := counts[t.UnixMicro()]; ok {
			out = append(out, *b)
		} else {
			out = append(out, logHistogramBucket{TS: t})
		}
	}
	writeJSON(w, http.StatusOK, logHistogramResponse{Step: step.String(), Buckets: out})
}

type logAttributesResponse struct {
	Attributes []string `json:"attributes" nullable:"false"`
}

// GET /projects/{id}/logs/attributes?environment= — the field names of recent structured
// lines, for the search box's suggestions.
func (s *Server) logAttributes(w http.ResponseWriter, r *http.Request) {
	_, envID, err := s.obsContext(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	rows, err := s.store.db.Query(r.Context(), `SELECT DISTINCT k FROM (
		SELECT jsonb_object_keys(attributes) AS k FROM (
			SELECT attributes FROM service_logs WHERE environment_id=$1 AND attributes IS NOT NULL AND ts > now() - interval '24 hours'
			ORDER BY ts DESC LIMIT 5000) recent) keys ORDER BY k LIMIT 300`, envID)
	if err != nil {
		s.fail(w, err)
		return
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, logAttributesResponse{Attributes: keys})
}

type logContextRequest struct {
	projectEnvParams
	LogID int64 `path:"logID" json:"-"`
	N     int   `query:"n" json:"-" minimum:"1" maximum:"200" default:"50" description:"Lines to return on either side of the selected line. A value above 200 gives 200."`
}

type logContextResponse struct {
	Entries []LogRecord `json:"entries" nullable:"false"`
	Focus   int64       `json:"focus"`
}

// GET /projects/{id}/logs/{logID}/context?environment=&n=50 — a line with the lines its
// service wrote just before and after it, whatever the search was.
func (s *Server) logContext(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "logID"), 10, 64)
	if err != nil {
		s.fail(w, ErrNotFound)
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	n = listLimit(n, 50, 200)
	var svc uuid.UUID
	var ts time.Time
	if err := s.store.db.QueryRow(r.Context(), `SELECT service_id, ts FROM service_logs WHERE id=$1 AND environment_id=$2`, id, envID).Scan(&svc, &ts); err != nil {
		s.fail(w, mapErr(err))
		return
	}
	before, err := s.store.db.Query(r.Context(), `SELECT `+logCols+` FROM service_logs WHERE service_id=$1 AND environment_id=$2 AND (ts, id) <= ($3, $4)
		ORDER BY ts DESC, id DESC LIMIT $5`, svc, envID, ts, id, n+1)
	if err != nil {
		s.fail(w, err)
		return
	}
	older, err := pgx.CollectRows(before, scanLog)
	if err != nil {
		s.fail(w, err)
		return
	}
	after, err := s.store.db.Query(r.Context(), `SELECT `+logCols+` FROM service_logs WHERE service_id=$1 AND environment_id=$2 AND (ts, id) > ($3, $4)
		ORDER BY ts ASC, id ASC LIMIT $5`, svc, envID, ts, id, n)
	if err != nil {
		s.fail(w, err)
		return
	}
	newer, err := pgx.CollectRows(after, scanLog)
	if err != nil {
		s.fail(w, err)
		return
	}
	for i, j := 0, len(older)-1; i < j; i, j = i+1, j-1 {
		older[i], older[j] = older[j], older[i]
	}
	names := map[uuid.UUID]string{}
	if svcs, err := s.store.ListServices(r.Context(), p.ID); err == nil {
		for _, sv := range svcs {
			names[sv.ID] = sv.Name
		}
	}
	all := append(older, newer...)
	for i := range all {
		all[i].Service = names[all[i].ServiceID]
	}
	writeJSON(w, http.StatusOK, logContextResponse{Entries: all, Focus: id})
}

// ---- one service's lines: the inspector's Logs tab, `servera logs`, the MCP get-logs tool ------

// storedLine is a stored line in the shape the service log endpoint has always answered with.
type storedLine struct {
	ID           int64      `json:"-"`
	TS           time.Time  `json:"ts"`
	Stream       string     `json:"stream"`
	Level        string     `json:"level"`
	Line         string     `json:"line"`
	Source       string     `json:"source,omitempty"`
	DeploymentID *uuid.UUID `json:"deploymentId,omitempty"`
}

// lineText gives a structured line back its fields, so a terminal shows what the app wrote.
func lineText(msg string, attrs []byte) string {
	if len(attrs) == 0 {
		return msg
	}
	var m map[string]any
	if json.Unmarshal(attrs, &m) != nil || len(m) == 0 {
		return msg
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(msg)
	for _, k := range keys {
		v, _ := json.Marshal(m[k])
		if s, ok := m[k].(string); ok && !strings.ContainsAny(s, " \t\"") {
			v = []byte(s)
		}
		b.WriteString(" " + k + "=" + string(v))
	}
	return b.String()
}

func (s *Server) serviceLines(ctx context.Context, svc, env uuid.UUID, afterTS time.Time, afterID int64, limit int, newest bool) ([]storedLine, error) {
	q := `SELECT id, ts, stream, level, message, attributes, replica, deployment_id FROM service_logs
		WHERE service_id=$1 AND environment_id=$2`
	args := []any{svc, env}
	if newest {
		q += ` ORDER BY ts DESC, id DESC LIMIT $3`
		args = append(args, limit)
	} else {
		q += ` AND (ts, id) > ($3, $4) ORDER BY ts ASC, id ASC LIMIT $5`
		args = append(args, afterTS, afterID, limit)
	}
	rows, err := s.store.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (storedLine, error) {
		var l storedLine
		var msg string
		var attrs []byte
		err := r.Scan(&l.ID, &l.TS, &l.Stream, &l.Level, &msg, &attrs, &l.Source, &l.DeploymentID)
		l.Line = lineText(msg, attrs)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	if newest {
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
	}
	return lines, nil
}

type serviceLinesFunc func(ctx context.Context, svc, env uuid.UUID, afterTS time.Time, afterID int64, limit int, newest bool) ([]storedLine, error)

func (s *Server) fetchServiceLines(ctx context.Context, svc, env uuid.UUID, afterTS time.Time, afterID int64, limit int, newest bool) ([]storedLine, error) {
	if s.serviceLinesFn != nil {
		return s.serviceLinesFn(ctx, svc, env, afterTS, afterID, limit, newest)
	}
	return s.serviceLines(ctx, svc, env, afterTS, afterID, limit, newest)
}

// GET /services/{id}/logs?environment=&tail=200[&follow=false]
//
// A service's runtime output from the log store (ADR 0020): the last tail lines, then, unless
// follow=false, new lines as they arrive (server-sent "logs" events). Lines from earlier
// deployments are included: a redeploy does not wipe the history.
func (s *Server) runtimeLogs(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, "viewer", true)
	if err != nil {
		s.fail(w, err)
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail <= 0 || tail > 5000 {
		tail = 200
	}
	if r.URL.Query().Get("follow") == "false" {
		lines, err := s.fetchServiceLines(r.Context(), sv.ID, env.ID, time.Time{}, 0, tail, true)
		if err != nil {
			s.fail(w, err)
			return
		}
		var dep *uuid.UUID
		if d, err := s.store.ActiveDeployment(r.Context(), sv.ID, env.ID); err == nil {
			dep = &d.ID
		}
		writeJSON(w, http.StatusOK, map[string]any{"deploymentId": dep, "lines": lines})
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	r, stop := s.whileAllowed(r, &sv.ProjectID, "viewer")
	defer stop()
	s.streamRuntimeLogs(w, r, fl, sv.ID, env.ID, tail)
}

func (s *Server) streamRuntimeLogs(w http.ResponseWriter, r *http.Request, fl http.Flusher, svID, envID uuid.UUID, tail int) {
	// Subscribe before reading the initial tail so lines stored in between are not missed.
	wake, unsub := s.logsSignal().subscribe(logKey{serviceID: svID, environmentID: envID})
	defer unsub()

	lines, err := s.fetchServiceLines(r.Context(), svID, envID, time.Time{}, 0, tail, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(ls []storedLine) {
		raw, _ := json.Marshal(ls)
		fmt.Fprintf(w, "event: logs\ndata: %s\n\n", raw)
		fl.Flush()
	}
	send(lines) // an empty batch too: the client knows the stream is open
	var lastTS time.Time
	var lastID int64
	if n := len(lines); n > 0 {
		lastTS, lastID = lines[n-1].TS, lines[n-1].ID
	} else {
		lastTS = time.Now().Add(-time.Minute)
	}
	fallbackEvery := s.logFallback
	if fallbackEvery <= 0 {
		fallbackEvery = runtimeLogFallbackInterval
	}
	fallback := time.NewTicker(fallbackEvery)
	defer fallback.Stop()
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()

	const pageLimit = 1000
	drain := func() {
		for r.Context().Err() == nil {
			next, err := s.fetchServiceLines(r.Context(), svID, envID, lastTS, lastID, pageLimit, false)
			if err != nil || len(next) == 0 {
				return
			}
			lastTS, lastID = next[len(next)-1].TS, next[len(next)-1].ID
			send(next)
			if len(next) < pageLimit {
				return
			}
		}
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			fmt.Fprint(w, ": keep-alive\n\n")
			fl.Flush()
		case <-wake:
			drain()
			fallback.Reset(fallbackEvery)
		case <-fallback.C:
			drain()
		}
	}
}
