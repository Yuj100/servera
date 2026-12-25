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
		s.extensionFails(w, err)
		return
	}
	wait, err := number("wait", 0, int(extensionLogsWait.Seconds()))
	if err != nil {
		s.extensionFails(w, err)
		return
	}
	after, err := s.logPlace(ctx, q.Get("after"))
	if err != nil {
		s.extensionFails(w, err)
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
		lines, place, end, err := s.readLogs(ctx, e.ID, after, max(limit, 1), budget)
		if err != nil {
			s.extensionFails(w, err)
			return
		}
		after = place
		if len(lines) > 0 || !end || !time.Now().Before(until) {
			if err := s.hideInLines(ctx, lines); err != nil { // better no line than one with a secret in it
				s.extensionFails(w, err)
				return
			}
			writeJSON(w, http.StatusOK, extensionLogPage{Cursor: strconv.FormatInt(after, 10), Lines: lines})
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-over.C:
		case <-wake:
		case <-fallback.C:
		}
	}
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
	at, err := strconv.ParseInt(cursor, 10, 64)
	if err != nil || at < 0 {
		return 0, validationError{errors.New("This is no cursor: take the one of the last answer, or start")}
	}
	if at > last || !used {
		return 0, nil // of before a backup was put back: the lines count from the beginning again
	}
	return at, nil
}

// readLogs reads up to limit lines after a place, and says where it came to. end is false when there may
// be more right away.
func (s *Server) readLogs(ctx context.Context, extension uuid.UUID, after int64, limit int, budget time.Time) (lines []extensionLogLine, place int64, end bool, err error) {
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
		return lines, after, true, nil
	}
	if len(services) == 0 {
		return lines, *newest, true, nil
	}
	place = max(after, *oldest-1)
	size := 0
	for place < *newest {
		upTo := min(place+extensionLogsWindow, *newest)
		rows, err := s.store.db.Query(ctx, `SELECT id, ts, service_id, environment_id, deployment_id, replica, stream, level, message, attributes FROM service_logs
			WHERE id > $1 AND id <= $2 AND service_id = ANY($3) AND environment_id = ANY($4) ORDER BY id LIMIT $5`, place, upTo, services, envs, limit-len(lines))
		if err != nil {
			return nil, after, false, err
		}
		full := false
		var l extensionLogLine
		_, err = pgx.ForEachRow(rows, []any{&l.id, &l.At, &l.Service, &l.Environment, &l.Deployment, &l.Replica, &l.Stream, &l.Level, &l.Text, &l.attrs}, func() error {
			if full {
				return nil
			}
			line := l
			line.attrs, l.attrs, l.Deployment = bytes.Clone(l.attrs), nil, nil
			lines = append(lines, line)
			size += len(line.Text) + len(line.attrs)
			full = size >= extensionLinesBytes || len(lines) >= limit
			return nil
		})
		if err != nil {
			return nil, after, false, err
		}
		if full {
			place = lines[len(lines)-1].id
			break
		}
		if place = upTo; time.Now().After(budget) {
			break
		}
	}
	end = place >= *newest
	// Within a page as people read them.
	slices.SortStableFunc(lines, func(a, b extensionLogLine) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.id, b.id)) })
	return lines, place, end, nil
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
	if c.known == nil || len(c.known) >= logCoversMost {
		c.known = map[coverKey]logCover{}
	}
	c.known[k] = logCover{print, cover}
}

func (s *Server) hideInLines(ctx context.Context, lines []extensionLogLine) error {
	if len(lines) == 0 {
		return nil
	}
	envs := map[uuid.UUID]bool{}
	for _, l := range lines {
		envs[l.Environment] = true
	}
	// Read after the lines: what one of them was printed with is in here.
	prints := map[uuid.UUID]string{}
	rows, err := s.store.db.Query(ctx, `SELECT e, md5(concat(
			(SELECT string_agg(v.id::text || v.xmin::text, ',' ORDER BY v.id) FROM variables v WHERE v.environment_id = e), '/',
			(SELECT string_agg(x.service_id::text || x.key || x.xmin::text, ',' ORDER BY x.service_id, x.key) FROM extension_variables x WHERE x.environment_id = e)))
		FROM unnest($1::uuid[]) e`, slices.Collect(maps.Keys(envs)))
	if err != nil {
		return err
	}
	var env uuid.UUID
	var print string
	if _, err := pgx.ForEachRow(rows, []any{&env, &print}, func() error { prints[env] = print; return nil }); err != nil {
		return err
	}
	for i := range lines {
		l := &lines[i]
		k := coverKey{logKey: logKey{serviceID: l.Service, environmentID: l.Environment}}
		if l.Deployment != nil {
			k.deployment = *l.Deployment
		}
		cover := s.logCovers.get(k, prints[l.Environment])
		if cover == nil {
			if cover, err = s.coverFor(ctx, k); err != nil {
				return fmt.Errorf("hide the secrets of a service's lines: %w", err)
			}
			s.logCovers.set(k, prints[l.Environment], cover)
		}
		l.hide(cover)
	}
	return nil
}

// coverFor hides the values a deployment was given, and those its service has now.
func (s *Server) coverFor(ctx context.Context, k coverKey) (*pagecheck.Cover, error) {
	sv, err := s.store.GetService(ctx, k.serviceID)
	if err != nil {
		return nil, err
	}
	resolve, err := s.envResolverSealed(ctx, sv.ProjectID, k.environmentID)
	if err != nil {
		return nil, err
	}
	now, _, hidden := resolve(sv.ID, nil)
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
		more, err := s.secretNames(ctx, sv, k.environmentID, env)
		if err != nil {
			return nil, err
		}
		covered = append(covered, pagecheck.Environment{Vars: env, Sealed: slices.Concat(names, more)})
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
