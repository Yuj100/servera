package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/extui"
	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/words"
)

// How the dashboard and the apps read an extension's pages, and what becomes of a press (ADR 0129).

// ---- how an extension is -----------------------------------------------------------------------

func (s *Server) listExtensions(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.Extensions(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]Extension, 0, len(all))
	for i := range all {
		v, err := s.extensionView(r.Context(), &all[i])
		if err != nil {
			s.fail(w, err)
			return
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) extensionFromURL(r *http.Request) (extension, error) {
	id, err := uuidParam(r, "extensionID")
	if err != nil {
		return extension{}, err
	}
	return s.store.Extension(r.Context(), id)
}

func (s *Server) getExtension(w http.ResponseWriter, r *http.Request) {
	e, err := s.extensionFromURL(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.extensionView(r.Context(), &e)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// extensionView is an extension as people are shown it.
func (s *Server) extensionView(ctx context.Context, e *extension) (Extension, error) {
	v := Extension{ID: e.ID, Name: e.Name, About: e.About, Version: e.Version, State: e.State, HeardAt: e.HeardAt, Permissions: extensionGrants(e.Permissions),
		Standing: ExtensionStanding{Reviewed: e.Reviewed, From: extensionFrom(e.Source)}, Source: e.Source, Development: e.Development,
		ProjectID: e.ProjectID, EnvironmentID: e.EnvironmentID, ServiceID: e.ServiceID, BuildServers: buildServersOf(e.Permissions, e.BuildServers), PublicURL: s.extensionPublicURL(ctx, e)}
	if l := s.extensions.known(e.ID); l != nil { // newer than what was written down
		if at := l.lastHeard(); !at.IsZero() {
			v.HeardAt = &at
		}
	}
	runs, err := s.store.extensionRuns(ctx, e)
	if err != nil {
		return v, err
	}
	v.Answers = v.HeardAt != nil && time.Since(*v.HeardAt) < extensionSilent
	v.Tone, v.Busy, v.Label = extensionState(e, v.HeardAt, v.Answers, runs, time.Now())
	if v.Projects, err = s.store.extensionProjects(ctx, e.Projects); err != nil {
		return v, err
	}
	return v, s.extensionLife(ctx, e, &v)
}

func extensionGrants(permissions []string) []ExtensionGrant {
	out := []ExtensionGrant{}
	for _, p := range permissionOrder {
		if slices.Contains(permissions, p) {
			out = append(out, ExtensionGrant{Permission: p, Title: extensionPermissions[p].Title, Note: extensionPermissions[p].Note, Projects: extensionPermissions[p].Projects})
		}
	}
	return out
}

// extensionFrom is an address without what every address has: "github.com/someone/night-lamp".
func extensionFrom(source string) string {
	_, rest, ok := strings.Cut(source, "://")
	if !ok {
		rest = source
	}
	rest, _, _ = strings.Cut(rest, "?")
	return strings.TrimSuffix(rest, "/")
}

// extensionRunning is how the deployments of an extension are.
type extensionRunning struct {
	liveAt *time.Time // since when one is live; nil when none is
	coming bool       // one is on its way
	failed bool       // the newest version did not start: what is live or coming is the one before
}

func (s *Store) extensionRuns(ctx context.Context, e *extension) (out extensionRunning, err error) {
	if e.ServiceID == nil || e.EnvironmentID == nil {
		return out, nil
	}
	// Where an update failed the version before is deployed again (restore), and a move that failed leaves the
	// same version where it was: neither says that the newest version started.
	err = s.db.QueryRow(ctx, `SELECT max(coalesce(live_at, updated_at)) FILTER (WHERE status = $3), coalesce(bool_or(status = ANY($4)), false),
			coalesce((array_agg(status ORDER BY created_at DESC, id DESC) FILTER (WHERE trigger NOT IN ('move', 'restore')))[1] = $5, false)
		FROM deployments WHERE service_id=$1 AND environment_id=$2`, *e.ServiceID, *e.EnvironmentID, StatusActive,
		[]DeploymentStatus{StatusWaiting, StatusMoving, StatusQueued, StatusBuilding, StatusDeploying}, StatusFailed).Scan(&out.liveAt, &out.coming, &out.failed)
	return out, err
}

func extensionState(e *extension, heard *time.Time, answers bool, runs extensionRunning, now time.Time) (tone string, busy bool, label string) {
	switch {
	case e.State == "leaving":
		return "warning", true, "Leaving"
	case !e.Development && runs.failed && (runs.liveAt != nil || runs.coming):
		return "warning", false, e.Version + " did not start"
	case answers:
		return "success", false, "Running"
	case !e.Development && (runs.coming || runs.liveAt != nil && now.Sub(*runs.liveAt) < extensionSilent):
		return "warning", true, "Starting"
	case !e.Development && runs.liveAt == nil:
		return "danger", false, "Down"
	}
	tone = "warning"
	if e.Development { // somebody's computer is off, which is nothing to look into
		tone = "neutral"
	}
	if heard == nil {
		return tone, false, "Not heard from yet"
	}
	return tone, false, "Last heard from " + words.Ago(*heard, now)
}

// ---- pages -------------------------------------------------------------------------------------

func (s *Store) extensionPage(ctx context.Context, id uuid.UUID, page string) (*extui.Page, error) {
	var document string
	if err := s.db.QueryRow(ctx, `SELECT document FROM extension_pages WHERE extension_id=$1 AND place='extension' AND page=$2`, id, page).Scan(&document); err != nil {
		return nil, mapErr(err)
	}
	p := &extui.Page{}
	return p, json.Unmarshal([]byte(document), p) // it was checked when it was stored
}

func (s *Server) getExtensionPage(w http.ResponseWriter, r *http.Request) {
	e, err := s.extensionFromURL(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	id := chiParam(r, "page")
	p, err := s.store.extensionPage(r.Context(), e.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	names, err := s.store.extensionNames(r.Context(), &e, p)
	if err != nil {
		s.fail(w, err)
		return
	}
	level, _ := strconv.Atoi(r.URL.Query().Get("level"))
	body, err := json.Marshal(extui.Compile(id, e.Name, p, names, level))
	if err != nil {
		s.fail(w, err)
		return
	}
	// Of what is shown, not of what was sent: a service that is renamed changes the page too.
	sum := sha256.Sum256(body)
	tag := base64.RawURLEncoding.EncodeToString(sum[:12])
	w.Header().Set("ETag", `"`+tag+`"`)
	w.Header().Set("Cache-Control", "private, no-cache")
	// A proxy that compresses adds to the tag.
	if strings.Contains(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// extensionNames knows what a page points to, of the projects the extension was given. Anything else is
// not there for it, and so not on its pages.
type extensionNames struct {
	services, projects, deployments map[uuid.UUID]extensionNamed
}

type extensionNamed struct {
	name string
	at   extui.ViewPlace
}

func (n *extensionNames) Service(id uuid.UUID) (string, extui.ViewPlace, bool) {
	found, ok := n.services[id]
	return found.name, found.at, ok
}

func (n *extensionNames) Project(id uuid.UUID) (string, extui.ViewPlace, bool) {
	found, ok := n.projects[id]
	return found.name, found.at, ok
}

func (n *extensionNames) Deployment(id uuid.UUID) (extui.ViewPlace, bool) {
	found, ok := n.deployments[id]
	return found.at, ok
}

func (s *Store) extensionNames(ctx context.Context, e *extension, p *extui.Page) (*extensionNames, error) {
	var services, projects, deployments []uuid.UUID
	note := func(to *[]uuid.UUID, id *uuid.UUID) {
		if id != nil {
			*to = append(*to, *id)
		}
	}
	text := func(t extui.Text) { note(&services, t.Service); note(&projects, t.Project) }
	for _, b := range p.Blocks {
		for _, f := range b.Items {
			text(f.Value.Text)
		}
		for _, r := range b.Rows {
			text(r.Title)
			if r.Value != nil {
				text(r.Value.Text)
			}
			if r.Opens != nil {
				note(&services, r.Opens.Service)
				note(&projects, r.Opens.Project)
				note(&deployments, r.Opens.Deployment)
			}
		}
	}
	n := &extensionNames{}
	for _, q := range []struct {
		into *map[uuid.UUID]extensionNamed
		ids  []uuid.UUID
		sql  string
	}{
		// A service opens where it runs, and in its first environment before a preview's.
		{&n.services, services, `SELECT DISTINCT ON (sv.id) sv.id, sv.name, sv.project_id, en.id, sv.id, NULL::uuid FROM services sv JOIN projects p ON p.id = sv.project_id
			JOIN service_instances i ON i.service_id = sv.id JOIN environments en ON en.id = i.environment_id AND en.deleted_at IS NULL
			WHERE sv.id = ANY($1) AND sv.project_id = ANY($2) AND sv.deleted_at IS NULL AND p.deleted_at IS NULL
			ORDER BY sv.id, EXISTS (SELECT 1 FROM deployments d WHERE d.service_id = sv.id AND d.environment_id = en.id AND d.status IN ('active', 'crashed')) DESC, en.created_at`},
		{&n.projects, projects, `SELECT p.id, p.name, p.id, NULL::uuid, NULL::uuid, NULL::uuid FROM projects p WHERE p.id = ANY($1) AND p.id = ANY($2) AND p.deleted_at IS NULL`},
		{&n.deployments, deployments, `SELECT d.id, sv.name, sv.project_id, en.id, sv.id, d.id FROM deployments d JOIN services sv ON sv.id = d.service_id
			JOIN projects p ON p.id = sv.project_id JOIN environments en ON en.id = d.environment_id AND en.deleted_at IS NULL
			WHERE d.id = ANY($1) AND sv.project_id = ANY($2) AND sv.deleted_at IS NULL AND p.deleted_at IS NULL`},
	} {
		*q.into = map[uuid.UUID]extensionNamed{}
		if len(q.ids) == 0 {
			continue
		}
		rows, err := s.db.Query(ctx, q.sql, q.ids, e.Projects)
		if err != nil {
			return nil, err
		}
		var id uuid.UUID
		var found extensionNamed
		_, err = pgx.ForEachRow(rows, []any{&id, &found.name, &found.at.ProjectID, &found.at.EnvironmentID, &found.at.ServiceID, &found.at.DeploymentID}, func() error {
			(*q.into)[id] = found
			found = extensionNamed{} // its ids are pointers, which the next row would write over
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return n, nil
}

// ---- presses -----------------------------------------------------------------------------------

const (
	pressWaiting  = "waiting"
	pressTaken    = "taken"
	pressDone     = "done"
	pressFailed   = "failed"
	pressNotTaken = "not-taken"
	pressUnknown  = "unknown"

	pressTakenWithin = 30 * time.Second // or it is withdrawn, and nothing was done
	pressEndsWithin  = 10 * time.Minute // or nobody knows

	extensionPressChanged = "extension.press"
	codeChanged           = "changed" // a button is no longer what the person saw
)

var errPressPerson = forbiddenError{errors.New("only a person can do this, in the dashboard or a paired app")}

// POST /extensions/{extensionID}/presses. A press is an order: it is taken from a person, for exactly what
// they saw, and once.
func (s *Server) pressExtension(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Kind != "session" && !p.device() {
		s.fail(w, errPressPerson)
		return
	}
	var in pressExtensionRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Key == "" || len(in.Key) > 80 {
		s.fail(w, validationError{errors.New("key is what tells this press from another, at most 80 letters")})
		return
	}
	e, err := s.extensionFromURL(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The same press sent again, because its answer was lost. This comes before the page is looked at, which
	// the press may have changed by now.
	if was, err := s.store.pressByKey(r.Context(), e.ID, p.UserID, in.Key); !errors.Is(err, ErrNotFound) {
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, was.view())
		return
	}
	if e.State == "leaving" {
		s.fail(w, conflictError{fmt.Errorf("%s is being removed", e.Name)})
		return
	}
	page, err := s.store.extensionPage(r.Context(), e.ID, in.Page)
	if err != nil && !errors.Is(err, ErrNotFound) {
		s.fail(w, err)
		return
	}
	if page == nil || in.Seen == "" || extui.Seen(page, in.Action, in.Block, in.Row) != in.Seen {
		writeJSON(w, http.StatusConflict, pressRefused{apiError: apiError{Error: "This page has changed. Look at it again.", Code: codeChanged}})
		return
	}
	action := page.Actions[in.Action]
	input, wrong := action.Input(in.Input)
	if len(wrong) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, pressRefused{apiError: apiError{Error: "An answer does not fit"}, Fields: wrong})
		return
	}
	made, fresh, err := s.store.createPress(r.Context(), &e, p.UserID, &in, action.Label)
	if err != nil {
		s.fail(w, err)
		return
	}
	if fresh {
		l := s.extensions.line(e.ID)
		l.press(made.ID, input)
		time.AfterFunc(pressTakenWithin, func() { s.withdrawPress(e.ID, made.ID, l) })
		// What was pressed, and by whom. Never what was answered: it may be anything.
		data := map[string]string{"name": e.Name, "button": action.Label}
		if on := s.pressedRow(r.Context(), &e, page, &in); on != "" {
			data["row"] = on
		}
		s.store.Audit(context.WithoutCancel(r.Context()), nil, &p.UserID, p.actorKind(), "extension.press", "extension", &e.ID, data)
		s.publishExtension(e.ID, extensionPressChanged)
	}
	writeJSON(w, http.StatusOK, made.view())
}

// pressedRow is the title of the row whose button was pressed, as the person read it.
func (s *Server) pressedRow(ctx context.Context, e *extension, page *extui.Page, in *pressExtensionRequest) string {
	for _, b := range page.Blocks {
		for _, row := range b.Rows {
			if b.ID != in.Block || row.ID != in.Row {
				continue
			}
			if row.Title.Service == nil && row.Title.Project == nil {
				return row.Title.Plain
			}
			names, err := s.store.extensionNames(ctx, e, page)
			if err != nil {
				return ""
			}
			var name string
			if row.Title.Service != nil {
				name, _, _ = names.Service(*row.Title.Service)
			} else {
				name, _, _ = names.Project(*row.Title.Project)
			}
			return name
		}
	}
	return ""
}

// withdrawPress forgets what nobody took in time.
func (s *Server) withdrawPress(extension, press uuid.UUID, l *extensionLine) {
	l.withdraw(press)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.settlePresses(ctx, extension)
}

// settlePresses ends the presses of an extension that have waited too long.
func (s *Server) settlePresses(ctx context.Context, extension uuid.UUID) {
	tag, err := s.store.db.Exec(ctx, `UPDATE extension_presses SET state = CASE state WHEN 'waiting' THEN 'not-taken' ELSE 'unknown' END, ended_at = now()
		WHERE extension_id = $1 AND ended_at IS NULL AND `+pressOver, extension, pressTakenWithin.Seconds(), pressEndsWithin.Seconds())
	if err != nil {
		s.log.Warn("end the presses of an extension", "err", err)
	} else if tag.RowsAffected() > 0 {
		s.publishExtension(extension, extensionPressChanged)
	}
}

// pressOver: a press has waited too long, to be taken ($2) or for its end ($3).
const pressOver = `(state = 'waiting' AND created_at <= now() - make_interval(secs => $2) OR state = 'taken' AND taken_at <= now() - make_interval(secs => $3))`

func (s *Server) getExtensionPress(w http.ResponseWriter, r *http.Request) {
	extension, err := uuidParam(r, "extensionID")
	if err != nil {
		s.fail(w, err)
		return
	}
	id, err := uuidParam(r, "pressID")
	if err != nil {
		s.fail(w, err)
		return
	}
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	p, err := s.awaitPress(r.Context(), extension, id, time.Duration(min(max(wait, 0), 30))*time.Second)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p.view())
}

// awaitPress returns a press when it has ended, or as it is after d.
func (s *Server) awaitPress(ctx context.Context, extension, id uuid.UUID, d time.Duration) (pressRow, error) {
	changes := s.live.subscribe()
	defer s.live.unsubscribe(changes)
	end := time.NewTimer(d)
	defer end.Stop()
	look := time.NewTicker(2 * time.Second) // a change that was missed, and a press whose time is over
	defer look.Stop()
	for {
		// Read after subscribing: an end in between is seen either way.
		p, err := s.store.press(ctx, extension, id)
		if err == nil && p.over {
			s.settlePresses(ctx, extension)
			p, err = s.store.press(ctx, extension, id)
		}
		if err != nil || p.State != pressWaiting && p.State != pressTaken || d <= 0 {
			return p, err
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return p, ctx.Err()
			case <-end.C:
				d = 0 // read once more
				break wait
			case <-look.C:
				break wait
			case c := <-changes:
				if c.Kind == "extension" && c.Action == extensionPressChanged && c.Target != nil && *c.Target == extension {
					break wait
				}
			}
		}
	}
}

// pressRow is a row of extension_presses.
type pressRow struct {
	ID     uuid.UUID
	State  string
	Say    string
	Opens  string
	Errors map[string]string
	over   bool
}

func (p pressRow) view() ExtensionPress {
	out := ExtensionPress{ID: p.ID, State: p.State, Say: p.Say, Open: p.Opens, Fields: p.Errors}
	switch p.State {
	case pressNotTaken:
		out.Say = "It is not answering. Nothing was done."
	case pressUnknown:
		out.Say = "It did not say whether it finished."
	}
	return out
}

func (s *Store) readPress(ctx context.Context, where string, args ...any) (pressRow, error) {
	var p pressRow
	args = append([]any{args[0], pressTakenWithin.Seconds(), pressEndsWithin.Seconds()}, args[1:]...)
	err := s.db.QueryRow(ctx, `SELECT id, state, say, opens, errors, `+pressOver+` FROM extension_presses WHERE extension_id=$1 AND `+where, args...).
		Scan(&p.ID, &p.State, &p.Say, &p.Opens, &p.Errors, &p.over)
	return p, mapErr(err)
}

func (s *Store) press(ctx context.Context, extension, id uuid.UUID) (pressRow, error) {
	return s.readPress(ctx, `id=$4`, extension, id)
}

func (s *Store) pressByKey(ctx context.Context, extension, user uuid.UUID, key string) (pressRow, error) {
	return s.readPress(ctx, `user_id=$4 AND key=$5`, extension, user, key)
}

// createPress writes a press down. fresh is false when the same one was there already.
func (s *Store) createPress(ctx context.Context, e *extension, user uuid.UUID, in *pressExtensionRequest, label string) (p pressRow, fresh bool, err error) {
	// What was pressed long ago is in the activity log.
	if _, err := s.db.Exec(ctx, `DELETE FROM extension_presses WHERE extension_id=$1 AND created_at < now() - interval '30 days'`, e.ID); err != nil {
		return p, false, err
	}
	p = pressRow{ID: ids.New(), State: pressWaiting}
	tag, err := s.db.Exec(ctx, `INSERT INTO extension_presses (id, extension_id, user_id, key, page, block, "row", action, label) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (extension_id, user_id, key) DO NOTHING`, p.ID, e.ID, user, in.Key, in.Page, in.Block, in.Row, in.Action, label)
	if err != nil || tag.RowsAffected() == 1 {
		return p, err == nil, err
	}
	p, err = s.pressByKey(ctx, e.ID, user, in.Key)
	return p, false, err
}

// takePresses hands the presses that wait to the extension, each once: whatever becomes of the answer,
// none is ever handed out again, since it may have cost money.
func (s *Server) takePresses(ctx context.Context, e *extension, l *extensionLine, t *extensionTurn) ([]extensionPress, error) {
	out := []extensionPress{}
	if ctx.Err() != nil { // it hung up: they wait for its next call
		return nil, ctx.Err()
	}
	waiting, inputs := l.take(t)
	if len(waiting) == 0 {
		return out, nil
	}
	rows, err := s.store.db.Query(ctx, `WITH took AS (UPDATE extension_presses SET state='taken', taken_at=now()
			WHERE extension_id=$1 AND id = ANY($2) AND state='waiting' AND created_at > now() - make_interval(secs => $3) RETURNING *)
		SELECT t.id, t.page, t.action, t.block, t."row", coalesce(t.user_id, '00000000-0000-0000-0000-000000000000'), coalesce(u.name, ''), t.created_at
		FROM took t LEFT JOIN users u ON u.id = t.user_id ORDER BY t.created_at, t.id`, e.ID, waiting, pressTakenWithin.Seconds())
	if err != nil {
		return nil, err
	}
	var press extensionPress
	var user uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&press.ID, &press.Page, &press.Action, &press.Block, &press.Row, &user, &press.By.Name, &press.At}, func() error {
		press.Input, press.By.ID = inputs[press.ID], extensionPersonID(e.ID, user)
		if press.By.Name == "" { // never their address
			press.By.Name = "An administrator"
		}
		out = append(out, press)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		s.publishExtension(e.ID, extensionPressChanged)
	}
	return out, nil
}

// extensionPersonID is a person's id for one extension: two cannot find out that they know the same one.
func extensionPersonID(extension, user uuid.UUID) string {
	sum := sha256.Sum256(append(extension[:], user[:]...))
	return "u_" + base64.RawURLEncoding.EncodeToString(sum[:12])
}

// endPress writes down how a press ended. One that nobody expected an answer for any more takes it too:
// it is better to know.
func (s *Store) endPress(ctx context.Context, extension, id uuid.UUID, in *endPressRequest) error {
	var wrong any
	if len(in.Errors) > 0 {
		wrong = in.Errors
	}
	tag, err := s.db.Exec(ctx, `UPDATE extension_presses SET state=$3, say=$4, opens=$5, errors=$6, ended_at=now()
		WHERE extension_id=$1 AND id=$2 AND state IN ('taken', 'unknown')`, extension, id, in.Result, in.Say, in.Open, wrong)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	p, err := s.press(ctx, extension, id)
	if err != nil {
		return err
	}
	if p.State == pressDone || p.State == pressFailed {
		return &extensionError{Status: http.StatusConflict, Code: "ended", Message: "How this press ended was said already"}
	}
	return &extensionError{Status: http.StatusConflict, Code: "not-taken", Message: "This press was not handed out"}
}

// startPresses withdraws what was pressed before this control plane started and not handed out: its
// answers were in memory. What was handed out may still be answered.
func (s *Store) startPresses(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `UPDATE extension_presses SET state='not-taken', ended_at=now() WHERE state='waiting'`)
	return err
}

// ---- development -------------------------------------------------------------------------------

const developmentFor = 30 * 24 * time.Hour

// POST /extensions/development: an extension that runs on its author's computer.
func (s *Server) developExtension(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Kind != "session" && !p.device() {
		s.fail(w, errPressPerson)
		return
	}
	var in developExtensionRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	e, err := readExtensionFile(in.Compose)
	if err != nil {
		s.fail(w, err)
		return
	}
	if e.Contract > extensionContract || e.Level > extui.Level {
		s.fail(w, validationError{errors.New("this extension needs a newer Servera")})
		return
	}
	if err = s.takesBuildServers(e.Permissions); err == nil {
		e.Projects, err = s.projectsToGive(r, e.Permissions, in.Projects)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	expires := time.Now().Add(developmentFor).UTC().Truncate(time.Second)
	var token string
	err = s.store.atomically(r.Context(), func(ctx context.Context) error {
		if e.ID, err = s.store.saveDevelopment(ctx, &e, p.UserID); err != nil {
			return err
		}
		token, err = s.store.newExtensionToken(ctx, e.ID, nil, &expires)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(context.WithoutCancel(r.Context()), nil, &p.UserID, p.actorKind(), "extension.development", "extension", &e.ID,
		map[string]any{"name": e.Name, "permissions": e.Permissions, "projects": e.Projects})
	s.extensionChanged(r.Context(), e.ID, topicSettings)
	s.publishExtension(e.ID, "extension.development")
	if e, err = s.store.Extension(r.Context(), e.ID); err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.extensionView(r.Context(), &e)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, developExtensionResponse{Extension: v, URL: s.requestURL(r) + extensionDoor, Token: token, ExpiresAt: expires})
}

// projectsToGive checks the projects a person chose for an extension: they can only give what they may
// use themselves, and only to a permission that holds for projects.
func (s *Server) projectsToGive(r *http.Request, permissions []string, chosen []uuid.UUID) ([]uuid.UUID, error) {
	if len(chosen) > 0 && !slices.ContainsFunc(permissions, func(p string) bool { return extensionPermissions[p].Projects }) {
		return nil, validationError{errors.New("it asks for nothing in your projects, so none can be given to it")}
	}
	out := []uuid.UUID{}
	for _, id := range chosen {
		if err := s.authorizeProject(r, id, "member"); err != nil {
			return nil, err
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// saveDevelopment writes a development installation, in a transaction of the caller. One of the same name is
// replaced, and its token ends: its author changed the file.
func (s *Store) saveDevelopment(ctx context.Context, e *extension, by uuid.UUID) (uuid.UUID, error) {
	id := ids.New()
	texts := func(list []string) []string { return append([]string{}, list...) } // never NULL
	err := s.db.QueryRow(ctx, `INSERT INTO extensions (id, name, about, version, contract, level, permissions, links, variable_names, public_port, compose, installed_by, development)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,true)
		ON CONFLICT (lower(name)) DO UPDATE SET name=EXCLUDED.name, about=EXCLUDED.about, version=EXCLUDED.version, contract=EXCLUDED.contract, level=EXCLUDED.level,
			permissions=EXCLUDED.permissions, links=EXCLUDED.links, variable_names=EXCLUDED.variable_names, public_port=EXCLUDED.public_port, compose=EXCLUDED.compose,
			installed_by=EXCLUDED.installed_by, state='installed', leaving_at=NULL
			WHERE extensions.development
		RETURNING id`, id, e.Name, e.About, e.Version, e.Contract, e.Level, texts(e.Permissions), texts(e.Links), texts(e.VariableNames), e.PublicPort, e.Compose, by).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, conflictError{fmt.Errorf("%s is installed here: remove it first, or give yours another name", e.Name)}
	}
	if err != nil {
		return id, err
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM extension_tokens WHERE extension_id=$1`, id); err != nil {
		return id, err
	}
	if err := s.dropUnasked(ctx, id, e.VariableNames, e.Permissions); err != nil {
		return id, err
	}
	return id, s.setExtensionProjects(ctx, id, e.Projects)
}
