package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/pagecheck"
)

// The permission "logs" (ADR 0129): what the services of an extension's projects print, one page after
// another, without the values of secrets.
//
// The place in the log is the id of a line, not its time. A server that was away sends its lines late, and
// many carry the same time: by time, a late line would land before a place that was passed already, and be
// lost. Ids follow the order in which lines arrive, and one writer commits them in that order
// (runLogWriter), so nothing appears behind a place.

var extensionLogsRoutes = []extensionRoute{
	{Method: http.MethodGet, Path: "/logs", Permission: mayLogs, Handler: (*Server).extensionLogs},
}

const (
	extensionLinesUsual = 500
	extensionLinesMost  = 1000
	extensionLinesBytes = 4 << 20 // a page is cut here, since one line may have 16 KB
	extensionLogsWait   = 50 * time.Second

	// How many ids one query looks through: the lines of all other projects are among them.
	extensionLogsWindow = 100_000
	extensionLogsBudget = 2 * time.Second
)

type extensionLogPage struct {
	Cursor string             `json:"cursor"`
	Lines  []extensionLogLine `json:"lines"`
	More   bool               `json:"more"` // to read at once: without it, the reader has caught up
}

type extensionLogLine struct {
	At          time.Time      `json:"at"`
	Service     uuid.UUID      `json:"service"`
	Environment uuid.UUID      `json:"environment"`
	Deployment  *uuid.UUID     `json:"deployment"`
	Replica     string         `json:"replica"`
	Stream      string         `json:"stream"`
	Level       string         `json:"level"`
	Text        string         `json:"text"`
	Fields      map[string]any `json:"fields"`

	id    int64
	attrs []byte
}

// GET /logs?after=&limit=&wait=
func (s *Server) extensionLogs(w http.ResponseWriter, r *http.Request, e *extension) {
	ctx, q := r.Context(), r.URL.Query()
	number := func(name string, usual, most int) (int, error) {
		v := q.Get(name)
		if v == "" {
			return usual, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, validationError{fmt.Errorf("%s is not a number", name)}
		}
		return min(n, most), nil
	}
	limit, err := number("limit", extensionLinesUsual, extensionLinesMost)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	wait, err := number("wait", 0, int(extensionLogsWait.Seconds()))
	if err != nil {
		s.failExtension(w, err)
		return
	}
	after, err := s.logPlace(ctx, q.Get("after"))
	if err != nil {
		s.failExtension(w, err)
		return
	}

	// Subscribed before the first look, or a line between the two would wait for the next one.
	wake, stop := s.logsSignal().subscribe(everyLog)
	defer stop()
	fallback := time.NewTicker(runtimeLogFallbackInterval)
	defer fallback.Stop()
	until := time.Now().Add(time.Duration(wait) * time.Second)
	over := time.NewTimer(time.Until(until))
	defer over.Stop()
	budget := time.Now().Add(max(extensionLogsBudget, time.Duration(wait)*time.Second))
	for {
		lines, place, more, err := s.readLogs(ctx, e.ID, after, max(limit, 1), budget)
		if err != nil {
			s.failExtension(w, err)
			return
		}
		after = place
		if len(lines) > 0 || more || !time.Now().Before(until) {
			if lines, err = s.hideInLines(ctx, lines); err != nil { // better no line than one with a secret in it
				s.failExtension(w, err)
				return
			}
			writeJSON(w, http.StatusOK, extensionLogPage{Cursor: s.logCursor(after), Lines: lines, More: more})
			return
		}
		select {
		case <-ctx.Done():
			s.failExtension(w, ctx.Err())
			return
		case <-over.C:
		case <-wake:
		case <-fallback.C:
		}
	}
}

// logLife is one life of the table of lines. A backup of the installation that is put back begins another one:
// its lines end earlier, and new ones take the numbers of those that are gone. A cursor names its life, so
// that it goes on where the two part.
type logLife struct {
	Life string `json:"life"`
	Base int64  `json:"base"` // the last number that was given out before
}

const (
	settingLogLives = "log_lives"
	logLivesKept    = 20
)

// beginLogLife finds out whether the table is still the one it was, before anything is written into it. No two
// have the same three numbers: a restore makes the table again, in this database or another.
func (s *Server) beginLogLife(ctx context.Context) error {
	now := logLife{}
	if err := s.store.db.QueryRow(ctx, `SELECT left(md5(concat_ws('/', (SELECT system_identifier FROM pg_control_system()),
			(SELECT oid FROM pg_database WHERE datname = current_database()), 'service_logs'::regclass::oid)), 8),
			CASE WHEN is_called THEN last_value ELSE 0 END FROM service_logs_id_seq`).Scan(&now.Life, &now.Base); err != nil {
		return err
	}
	var lives []logLife
	if err := s.store.GetSetting(ctx, settingLogLives, &lives); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if len(lives) == 0 || lives[len(lives)-1].Life != now.Life {
		lives = append(lives, now)
		lives = lives[max(0, len(lives)-logLivesKept):]
		if err := s.store.SetSetting(ctx, settingLogLives, lives); err != nil {
			return err
		}
	}
	s.logLives = lives
	return nil
}

func (s *Server) logCursor(at int64) string {
	c := strconv.FormatInt(at, 10)
	if n := len(s.logLives); n > 0 {
		c += "-" + s.logLives[n-1].Life
	}
	return c
}

// logPlace is the id after which a cursor goes on.
func (s *Server) logPlace(ctx context.Context, cursor string) (int64, error) {
	if cursor == "start" {
		return 0, nil
	}
	var last int64
	var used bool
	if err := s.store.db.QueryRow(ctx, `SELECT last_value, is_called FROM service_logs_id_seq`).Scan(&last, &used); err != nil {
		return 0, err
	}
	if cursor == "" {
		var newest int64 // not the sequence's: lines on their way have numbers already
		err := s.store.db.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM service_logs`).Scan(&newest)
		return newest, err
	}
	id, life, named := strings.Cut(cursor, "-")
	at, err := strconv.ParseInt(id, 10, 64)
	if err != nil || at < 0 || named && life == "" {
		return 0, validationError{errors.New("This is no cursor: take the one of the last answer, or start")}
	}
	for i := len(s.logLives) - 1; i >= 0 && s.logLives[i].Life != life; i-- {
		at = min(at, s.logLives[i].Base)
	}
	if at > last || !used {
		return 0, nil // of no life that is known
	}
	return at, nil
}

// readLogs reads up to limit lines after a place, and says where it came to. more is that there is another
// line to read right away, or that there may be: it stops looking when its budget is used up.
func (s *Server) readLogs(ctx context.Context, extension uuid.UUID, after int64, limit int, budget time.Time) (lines []extensionLogLine, place int64, more bool, err error) {
	lines, place = []extensionLogLine{}, after
	var oldest, newest *int64
	var services, envs []uuid.UUID
	if err := s.store.db.QueryRow(ctx, `WITH seen AS (SELECT sv.id AS service, en.id AS env FROM `+seenByExtension+`
			JOIN extensions x ON x.id = ep.extension_id AND '`+mayLogs+`' = ANY(x.permissions) WHERE sv.deleted_at IS NULL)
		SELECT (SELECT min(id) FROM service_logs), (SELECT max(id) FROM service_logs),
			ARRAY(SELECT DISTINCT service FROM seen), ARRAY(SELECT DISTINCT env FROM seen)`, extension).Scan(&oldest, &newest, &services, &envs); err != nil {
		return nil, after, false, err
	}
	if newest == nil || *newest <= after {
		return lines, after, false, nil
	}
	if len(services) == 0 {
		return lines, *newest, false, nil
	}
	place = max(after, *oldest-1)
	size := 0
	for place < *newest && !more {
		upTo := min(place+extensionLogsWindow, *newest)
		// One line beyond the page says whether there is more.
		rows, err := s.store.db.Query(ctx, `SELECT id, ts, service_id, environment_id, deployment_id, replica, stream, level, message, attributes FROM service_logs
			WHERE id > $1 AND id <= $2 AND service_id = ANY($3) AND environment_id = ANY($4) ORDER BY id LIMIT $5`, place, upTo, services, envs, limit-len(lines)+1)
		if err != nil {
			return nil, after, false, err
		}
		var l extensionLogLine
		_, err = pgx.ForEachRow(rows, []any{&l.id, &l.At, &l.Service, &l.Environment, &l.Deployment, &l.Replica, &l.Stream, &l.Level, &l.Text, &l.attrs}, func() error {
			if more = more || size >= extensionLinesBytes || len(lines) >= limit; more {
				return nil
			}
			line := l
			line.attrs, l.attrs, l.Deployment = bytes.Clone(l.attrs), nil, nil
			lines = append(lines, line)
			place, size = line.id, size+len(line.Text)+len(line.attrs)
			return nil
		})
		if err != nil {
			return nil, after, false, err
		}
		if !more {
			place = upTo
			more = place < *newest && time.Now().After(budget)
		}
	}
	// Within a page as people read them.
	slices.SortStableFunc(lines, func(a, b extensionLogLine) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.id, b.id)) })
	return lines, place, more, nil
}

// ---- secrets ------------------------------------------------------------------------

// logCovers keeps what hides the secrets of a deployment, until its variables change. Like envCache it
// holds secrets in memory, so that a hundred thousand lines an hour do not each read them.
type logCovers struct {
	mu    sync.Mutex
	known map[coverKey]logCover
}

type coverKey struct {
	logKey
	deployment uuid.UUID
}

type logCover struct {
	print string // of the variables it was made from
	*pagecheck.Cover
}

const logCoversMost = 500

func (c *logCovers) get(k coverKey, print string) *pagecheck.Cover {
	c.mu.Lock()
	defer c.mu.Unlock()
	if have, ok := c.known[k]; ok && have.print == print {
		return have.Cover
	}
	return nil
}

func (c *logCovers) set(k coverKey, print string, cover *pagecheck.Cover) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.known == nil {
		c.known = map[coverKey]logCover{}
	}
	if len(c.known) >= logCoversMost {
		for old := range c.known { // any one: to begin anew would read them all again
			delete(c.known, old)
			break
		}
	}
	c.known[k] = logCover{print, cover}
}

// hideInLines takes the secrets out of lines. Those of a service that was deleted since they were read are
// left out: nobody can say any more what was a secret of it.
func (s *Server) hideInLines(ctx context.Context, lines []extensionLogLine) ([]extensionLogLine, error) {
	if len(lines) == 0 {
		return lines, nil
	}
	envs := map[uuid.UUID]bool{}
	for _, l := range lines {
		envs[l.Environment] = true
	}
	// Read after the lines: what one of them was printed with is in here.
	type environment struct {
		project uuid.UUID
		print   string
		secrets *environmentSecrets // read when a cover has to be made
		gone    bool
	}
	of := map[uuid.UUID]*environment{}
	rows, err := s.store.db.Query(ctx, `SELECT e.id, e.project_id, md5(concat(
			(SELECT string_agg(v.id::text || v.xmin::text, ',' ORDER BY v.id) FROM variables v WHERE v.environment_id = e.id), '/',
			(SELECT string_agg(x.service_id::text || x.key || x.xmin::text, ',' ORDER BY x.service_id, x.key) FROM extension_variables x WHERE x.environment_id = e.id)))
		FROM environments e WHERE e.id = ANY($1)`, slices.Collect(maps.Keys(envs)))
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var in environment
	if _, err := pgx.ForEachRow(rows, []any{&id, &in.project, &in.print}, func() error { have := in; of[id] = &have; return nil }); err != nil {
		return nil, err
	}
	out := lines[:0]
	for _, l := range lines {
		env := of[l.Environment]
		if env == nil || env.gone {
			continue
		}
		k := coverKey{logKey: logKey{serviceID: l.Service, environmentID: l.Environment}}
		if l.Deployment != nil {
			k.deployment = *l.Deployment
		}
		cover := s.logCovers.get(k, env.print)
		if cover == nil {
			if env.secrets == nil {
				env.secrets, err = s.environmentSecrets(ctx, env.project, l.Environment)
				if env.gone = errors.Is(err, ErrNotFound); env.gone {
					continue
				}
				if err != nil {
					return nil, fmt.Errorf("hide the secrets of an environment's lines: %w", err)
				}
			}
			if !env.secrets.services[l.Service] {
				continue
			}
			if cover, err = s.coverFor(ctx, env.secrets, k); err != nil {
				return nil, fmt.Errorf("hide the secrets of a service's lines: %w", err)
			}
			s.logCovers.set(k, env.print, cover)
		}
		l.hide(cover)
		out = append(out, l)
	}
	return out, nil
}

// coverFor hides the values a deployment was given, and those its service has now.
func (s *Server) coverFor(ctx context.Context, secrets *environmentSecrets, k coverKey) (*pagecheck.Cover, error) {
	now, _, hidden := secrets.resolve(k.serviceID, nil)
	names := slices.Collect(maps.Keys(hidden))
	given := []map[string]string{now}
	if k.deployment != uuid.Nil {
		env, err := s.store.DeploymentEnv(ctx, k.deployment)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		given = append(given, env)
		snap, _, err := s.store.DeploymentVariables(ctx, k.deployment)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		names = slices.Concat(names, snap.Sealed, snap.Extensions)
	}
	covered := make([]pagecheck.Environment, 0, len(given))
	for _, env := range given {
		covered = append(covered, pagecheck.Environment{Vars: env, Sealed: slices.Concat(names, secrets.names(k.serviceID, env))})
	}
	return pagecheck.NewCover(covered...), nil
}

// hide takes the secrets out of a line, and gives it its fields.
func (l *extensionLogLine) hide(c *pagecheck.Cover) {
	if len(l.attrs) > 0 {
		d := json.NewDecoder(bytes.NewReader(l.attrs))
		d.UseNumber() // as it was printed
		if d.Decode(&l.Fields) != nil {
			l.Fields = nil
		}
	}
	whole := lineText(l.Text, l.attrs)
	l.Text = c.Hide(l.Text)
	if len(l.Fields) == 0 {
		l.Fields = nil
		return
	}
	l.Fields = hideIn(c, l.Fields).(map[string]any)
	// One that spans several fields is in none of them, and can still be put together.
	raw, _ := json.Marshal(l.Fields)
	if c.Holds(string(raw)) || c.Holds(lineText(l.Text, raw)) {
		l.Text, l.Fields = c.Hide(whole), nil
	}
}

func hideIn(c *pagecheck.Cover, v any) any {
	switch v := v.(type) {
	case string:
		return c.Hide(v)
	case json.Number:
		if hidden := c.Hide(v.String()); hidden != v.String() {
			return hidden
		}
	case []any:
		for i := range v {
			v[i] = hideIn(c, v[i])
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[c.Hide(k)] = hideIn(c, x)
		}
		return out
	}
	return v
}
