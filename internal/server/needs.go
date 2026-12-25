package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/words"
)

// The one list of what needs a person (ADR 0101). The server keeps it in the background from what it
// sees anyway; the dashboard, the apps, `servera status` and AI agents read it from GET /needs. A row
// is a condition, not a message: it is there while it is true. needsources.go says what is a row.

const (
	needBroken  = "broken"  // visitors or data are affected now
	needWaiting = "waiting" // not broken yet, but it will be, or something waits for a person
	needIdea    = "idea"    // worth doing; never counted
)

const (
	needsFine    = "fine"
	needsNeeds   = "needs"
	needsUnknown = "unknown"

	needsEvery       = 30 * time.Second // how often the list is worked out without anything changing
	needsStale       = 3 * time.Minute  // older than this, the list proves nothing
	attentionEvery   = 10 * time.Minute // how often a project's settings are read again without a change
	needsSettle      = 1500 * time.Millisecond
	needSnoozeFor    = 30 * 24 * time.Hour
	addressCheckFor  = 25 * time.Minute // addresses are checked every ten minutes
	forecastEvery    = 10 * time.Minute
	forecastAfter    = 3 * 24 * time.Hour // how long a disk is measured before it is judged
	forecastRowUnder = 14                 // days left at which a disk becomes a row
)

// NeedAction is where a row ends, and what its button says.
type NeedAction struct {
	Label string `json:"label"`
	Place string `json:"place" enum:"deployment,service,project,previews,health,server,servers,settings,approval,extension" description:"The screen the button opens."`
	// Tab, Section and Target name the part of that screen: a service's tab and the item in it, or a
	// section of Settings.
	Tab           string     `json:"tab,omitempty"`
	Section       string     `json:"section,omitempty"`
	Target        string     `json:"target,omitempty"`
	ProjectID     *uuid.UUID `json:"projectId,omitempty"`
	EnvironmentID *uuid.UUID `json:"environmentId,omitempty"`
	ServiceID     *uuid.UUID `json:"serviceId,omitempty"`
	DeploymentID  *uuid.UUID `json:"deploymentId,omitempty"`
	NodeID        *uuid.UUID `json:"nodeId,omitempty"`
	// ExtensionID and Page: place extension (ADR 0129). An app that does not know it opens url.
	ExtensionID *uuid.UUID `json:"extensionId,omitempty"`
	Page        string     `json:"page,omitempty" description:"The page of the extension."`
	URL         string     `json:"url" description:"The same place in the dashboard."`
}

// Need is one row: one sentence, since when, and the button that leads to where it ends.
type Need struct {
	ID         string     `json:"id" description:"Stays the same while the condition lasts."`
	Rank       string     `json:"rank" enum:"broken,waiting,idea" description:"broken: visitors or data are affected now. waiting: nothing is broken yet, but it will be, or something waits for a person. idea: worth doing, never counted."`
	Title      string     `json:"title"`
	Detail     string     `json:"detail,omitempty"`
	Where      string     `json:"where,omitempty" description:"The project, and the environment when the project has more than one, or the extension that says it."`
	Since      time.Time  `json:"since"`
	At         *time.Time `json:"at,omitempty" description:"When it happened, for a row that tells of one event: \"at 14:02\" belongs after its title, in the reader's own time."`
	AtAbout    bool       `json:"atAbout,omitempty" description:"at is not known to the second: \"around 14:02\"."`
	Action     NeedAction `json:"action"`
	Snoozable  bool       `json:"snoozable" description:"It can be hidden for 30 days (POST /needs/snooze)."`
	ProjectID  *uuid.UUID `json:"projectId,omitempty"`
	projectAdm bool       // only who may administer the project can end it
	adminOnly  bool       // about the installation: its administrators
	notAdmin   bool       // administrators see a better row for the same thing
	user       *uuid.UUID // about this person's own account

	answers *approvalAnswerer // a question: who may answer it (ADR 0108)
}

// NeedFact is one thing the server has checked: together they are why it may say that all is fine.
type NeedFact struct {
	ID   string `json:"id" enum:"services,addresses,requests,backups,disks"`
	Text string `json:"text"`
	// At is when it was checked, Fresh whether that is recent enough to prove anything.
	At    time.Time `json:"at"`
	Fresh bool      `json:"fresh"`
}

type NeedsList struct {
	State     string     `json:"state" enum:"fine,needs,unknown" description:"fine: nothing needs a person, and every fact was checked recently. needs: Count rows do. unknown: Servera cannot tell now."`
	Count     int        `json:"count" description:"Rows that are broken or waiting."`
	Rows      []Need     `json:"rows" nullable:"false"`
	Facts     []NeedFact `json:"facts" nullable:"false"`
	CheckedAt *time.Time `json:"checkedAt"`
}

// needsSnapshot is what the server last saw, for everyone; GET /needs picks what the person asking
// may see.
type needsSnapshot struct {
	at        time.Time
	rows      []Need
	services  map[uuid.UUID][2]int // project: services that serve, services deployed
	addresses []addressSeen
	traffic   map[uuid.UUID]protocol.HTTPSummary
	trafficAt time.Time // the oldest count in traffic
	// trafficUnread: a connected server has not said how its requests go.
	trafficUnread bool
	backups       map[uuid.UUID]projectBackups
	disks         []diskForecast
	disksAt       time.Time
	unread        []uuid.UUID // projects whose settings could not be read for longer than they are kept
}

type addressSeen struct {
	project uuid.UUID
	live    bool
	unseen  bool // its lookup failed: it counts for nothing, unless every one did
	at      time.Time
}

type projectBackups struct {
	databases int
	newest    *time.Time
	drill     *time.Time // the newest restore test that passed
}

type needsKeeper struct {
	mu        sync.Mutex
	run       sync.Mutex // one collection at a time
	last      *needsSnapshot
	said      string // what was published last
	attention map[uuid.UUID]projectAttention
	dirty     map[uuid.UUID]bool
	traffic   map[uuid.UUID]nodeTraffic // by server; only the collection under way touches it
	disks     []diskForecast
	disksAt   time.Time
}

type projectAttention struct {
	at   time.Time
	rows []Need
}

// runNeeds keeps the list: every half minute, and shortly after anything changes.
func (s *Server) runNeeds(ctx context.Context) {
	changes := s.live.subscribe()
	defer s.live.unsubscribe(changes)
	next := time.NewTimer(5 * time.Second) // the agents connect first
	defer next.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-changes:
			// A page of an extension may change every second, which would put this off without end.
			if c.Kind == "needs" || c.Kind == "extension" && c.Action == extensionPageChanged {
				continue
			}
			if c.Project != nil {
				s.needs.touch(*c.Project)
			}
			next.Reset(needsWait(time.Since(last)))
			continue
		case <-next.C:
		}
		if err := s.collectNeeds(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("needs", "err", err)
		}
		last = time.Now()
		next.Reset(needsEvery)
	}
}

// needsWait is how long after a change the list is worked out. What changes without a pause does not put it
// off past its time.
func needsWait(since time.Duration) time.Duration {
	return min(needsSettle, max(0, needsEvery-since))
}

func (k *needsKeeper) touch(project uuid.UUID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dirty == nil {
		k.dirty = map[uuid.UUID]bool{}
	}
	k.dirty[project] = true
}

// collectNeeds works the list out, keeps since when each row has been true, and tells open screens
// when it changed.
func (s *Server) collectNeeds(ctx context.Context) error {
	s.needs.run.Lock()
	defer s.needs.run.Unlock()
	snap, err := s.lookForNeeds(ctx)
	if err != nil {
		return err
	}
	if err := s.store.rememberNeeds(ctx, snap.rows); err != nil {
		return err
	}
	sortNeeds(snap.rows)
	var said strings.Builder
	for _, r := range snap.rows {
		fmt.Fprintf(&said, "%s|%s|%s|%s\n", r.ID, r.Rank, r.Title, r.Action.Label)
	}
	s.needs.mu.Lock()
	changed := s.needs.last == nil || s.needs.said != said.String()
	s.needs.last, s.needs.said = snap, said.String()
	s.needs.mu.Unlock()
	if changed {
		s.live.publish(liveChange{Kind: "needs", Action: "changed"})
	}
	return nil
}

// rememberNeeds gives each row the time it was first true, unless its source knows better, and
// forgets the rows that ended.
func (s *Store) rememberNeeds(ctx context.Context, rows []Need) error {
	ids := make([]string, 0, len(rows))
	since := make([]*time.Time, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ID)
		if rows[i].Since.IsZero() {
			since = append(since, nil)
		} else {
			since = append(since, &rows[i].Since)
		}
	}
	// A row that comes back within the hour is the same one: a server that comes and goes.
	if _, err := s.db.Exec(ctx, `DELETE FROM needs WHERE NOT id = ANY($1) AND last_seen < now() - interval '1 hour'`, ids); err != nil {
		return err
	}
	got, err := s.db.Query(ctx, `INSERT INTO needs (id, first_seen) SELECT i, coalesce(t, now()) FROM unnest($1::text[], $2::timestamptz[]) AS n(i, t)
		ON CONFLICT (id) DO UPDATE SET last_seen = now() RETURNING id, first_seen`, ids, since)
	if err != nil {
		return err
	}
	first := map[string]time.Time{}
	var id string
	var at time.Time
	if _, err := pgx.ForEachRow(got, []any{&id, &at}, func() error { first[id] = at; return nil }); err != nil {
		return err
	}
	for i := range rows {
		if rows[i].Since.IsZero() {
			rows[i].Since = first[rows[i].ID]
		}
	}
	return nil
}

// needsViewer is who asks.
type needsViewer struct {
	user     uuid.UUID
	admin    bool                 // administers the installation
	projects map[uuid.UUID]string // the projects they see, with their role
	snoozed  map[string]bool
}

func (v needsViewer) sees(n Need) bool {
	switch {
	case v.snoozed[n.ID] && n.Snoozable:
		return false
	case n.user != nil:
		return *n.user == v.user
	case n.answers != nil:
		return n.answers.sees(v)
	case n.adminOnly:
		return v.admin
	case n.notAdmin && v.admin:
		return false
	case n.ProjectID == nil:
		return false
	}
	role, ok := v.projects[*n.ProjectID]
	return ok && (!n.projectAdm || role == "owner" || role == "admin")
}

// listFor is the list as one person sees it.
func (snap *needsSnapshot) listFor(v needsViewer, now time.Time) NeedsList {
	at := snap.at
	out := NeedsList{Rows: []Need{}, Facts: snap.factsFor(v, now), CheckedAt: &at}
	for _, n := range snap.rows {
		if v.sees(n) {
			out.Rows = append(out.Rows, n)
			if n.Rank != needIdea {
				out.Count++
			}
		}
	}
	proven := now.Sub(snap.at) < needsStale
	for _, f := range out.Facts {
		proven = proven && f.Fresh
	}
	switch {
	case out.Count > 0:
		out.State = needsNeeds
	case proven:
		out.State = needsFine
	default:
		out.State = needsUnknown
	}
	return out
}

func (snap *needsSnapshot) factsFor(v needsViewer, now time.Time) []NeedFact {
	out := []NeedFact{}
	add := func(id string, at time.Time, fresh time.Duration, format string, args ...any) {
		out = append(out, NeedFact{ID: id, Text: fmt.Sprintf(format, args...), At: at, Fresh: now.Sub(at) < fresh})
	}
	var up, all int
	for p := range v.projects {
		up, all = up+snap.services[p][0], all+snap.services[p][1]
	}
	if all > 0 {
		add("services", snap.at, needsStale, "%s online", ofAll(up, all, "service", "services"))
	}

	var live, addresses, unseen int
	var oldest time.Time
	for _, a := range snap.addresses {
		if _, ok := v.projects[a.project]; !ok {
			continue
		}
		if a.unseen {
			unseen++
			continue
		}
		addresses++
		if a.live {
			live++
		}
		if oldest.IsZero() || a.at.Before(oldest) {
			oldest = a.at
		}
	}
	if addresses == 0 && unseen > 0 { // no DNS server answers: nobody knows
		add("addresses", snap.at, 0, "No address could be looked up")
	}
	if addresses > 0 {
		verb := "answer"
		if addresses == 1 {
			verb = "answers"
		}
		add("addresses", oldest, addressCheckFor, "%s %s", ofAll(live, addresses, "address", "addresses"), verb)
	}

	if snap.trafficUnread {
		if addresses > 0 {
			add("requests", snap.at, 0, "Not every server says how its requests go")
		}
	} else if !snap.trafficAt.IsZero() {
		var t protocol.HTTPSummary
		for p := range v.projects {
			t.Requests += snap.traffic[p].Requests
			t.Failed += snap.traffic[p].Failed
		}
		switch {
		case t.Requests == 0:
			if addresses > 0 {
				add("requests", snap.trafficAt, needsStale, "No requests in the last hour")
			}
		case t.Failed == 0:
			add("requests", snap.trafficAt, needsStale, "None of %s in the last hour failed", words.Plural(t.Requests, "request", "requests"))
		default:
			add("requests", snap.trafficAt, needsStale, "%s of %s in the last hour failed", words.Count(t.Failed), words.Plural(t.Requests, "request", "requests"))
		}
	}

	if slices.ContainsFunc(snap.unread, func(p uuid.UUID) bool { _, ok := v.projects[p]; return ok }) {
		add("settings", snap.at, 0, "Not every project's settings can be read")
	}

	var dbs int
	var newest, drill *time.Time
	for p := range v.projects {
		b := snap.backups[p]
		dbs += b.databases
		if b.newest != nil && (newest == nil || b.newest.After(*newest)) {
			newest = b.newest
		}
		if b.drill != nil && (drill == nil || b.drill.After(*drill)) {
			drill = b.drill
		}
	}
	if dbs > 0 && newest != nil {
		text := "Newest backup " + words.Ago(*newest, now)
		if drill != nil {
			text += "; last test restore passed " + words.Ago(*drill, now)
		}
		add("backups", snap.at, needsStale, "%s", text)
	}

	if v.admin && len(snap.disks) > 0 {
		var soonest *diskForecast
		for i, d := range snap.disks {
			if d.days != nil && (soonest == nil || *d.days < *soonest.days) {
				soonest = &snap.disks[i]
			}
		}
		if soonest == nil || *soonest.days >= 30 {
			// Of a server that is new, nobody knows it yet.
			if !slices.ContainsFunc(snap.disks, func(d diskForecast) bool { return d.early }) {
				add("disks", snap.disksAt, 3*forecastEvery, "No disk fills up within a month")
			}
		} else {
			add("disks", snap.disksAt, 3*forecastEvery, "The disk of %s fills up in about %s", soonest.name, words.Plural(int(*soonest.days+0.5), "day", "days"))
		}
	}
	return out
}

func ofAll(n, all int, one, many string) string {
	if n == all {
		if all == 1 {
			return "Your " + one
		}
		return "All " + words.Plural(all, one, many)
	}
	return words.Count(n) + " of " + words.Plural(all, one, many)
}

// ---- API ---------------------------------------------------------------------------------------

type snoozeNeedRequest struct {
	ID string `json:"id" description:"The row's id."`
}

var needsRoutes = []route{
	{Method: http.MethodGet, Path: "/needs", Access: accessSignedIn,
		Description: "Everything that needs a person, for the one asking: their projects, and the installation for administrators. A row leaves by itself when it is no longer true. The facts say what was checked, and when.",
		Response:    NeedsList{}, Handler: (*Server).getNeeds},
	{Method: http.MethodPost, Path: "/needs/snooze", Access: accessSignedIn, NoAsk: changesNone,
		Description: "Hides a row for 30 days, for you. Returns 409 for a row about something broken or waiting on you.",
		Request:     snoozeNeedRequest{}, Response: NeedsList{}, Handler: (*Server).snoozeNeed},
}

// needsFor is the list for the person asking; the first time after a start, it is worked out now.
func (s *Server) needsFor(r *http.Request) (NeedsList, error) {
	ctx := r.Context()
	snap := s.needs.latest()
	if snap == nil {
		if err := s.collectNeeds(ctx); err != nil {
			return NeedsList{}, err
		}
		snap = s.needs.latest()
	}
	v, err := s.needsViewer(r)
	if err != nil {
		return NeedsList{}, err
	}
	return snap.listFor(v, time.Now()), nil
}

func (k *needsKeeper) latest() *needsSnapshot {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.last
}

func (s *Server) needsViewer(r *http.Request) (needsViewer, error) {
	ctx, p := r.Context(), principal(r.Context())
	v := needsViewer{user: p.UserID, admin: s.isInstanceAdmin(r), projects: map[uuid.UUID]string{}, snoozed: map[string]bool{}}
	rows, err := s.store.db.Query(ctx, `SELECT p.id, m.role FROM projects p JOIN workspace_members m ON m.workspace_id = p.workspace_id AND m.user_id = $1
		WHERE p.deleted_at IS NULL`, p.UserID)
	if err != nil {
		return v, err
	}
	var id uuid.UUID
	var role string
	if _, err := pgx.ForEachRow(rows, []any{&id, &role}, func() error {
		if p.Scope.allowsProject(id) {
			v.projects[id] = role
		}
		return nil
	}); err != nil {
		return v, err
	}
	rows, err = s.store.db.Query(ctx, `SELECT need_id FROM need_snoozes WHERE user_id = $1 AND until > now()`, p.UserID)
	if err != nil {
		return v, err
	}
	var need string
	_, err = pgx.ForEachRow(rows, []any{&need}, func() error { v.snoozed[need] = true; return nil })
	return v, err
}

func (s *Server) getNeeds(w http.ResponseWriter, r *http.Request) {
	list, err := s.needsFor(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) snoozeNeed(w http.ResponseWriter, r *http.Request) {
	var in snoozeNeedRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	list, err := s.needsFor(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := slices.IndexFunc(list.Rows, func(n Need) bool { return n.ID == in.ID })
	if i < 0 {
		s.fail(w, ErrNotFound)
		return
	}
	if !list.Rows[i].Snoozable {
		writeError(w, http.StatusConflict, "this stays until it is dealt with")
		return
	}
	if _, err := s.store.db.Exec(r.Context(), `INSERT INTO need_snoozes (user_id, need_id, until) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, need_id) DO UPDATE SET until = excluded.until`, principal(r.Context()).UserID, in.ID, time.Now().Add(needSnoozeFor)); err != nil {
		s.fail(w, err)
		return
	}
	s.getNeeds(w, r)
}

// needURL is a row's place in the dashboard.
func (s *Server) needURL(a NeedAction) string {
	base := s.publicURL()
	switch a.Place {
	case "server":
		if a.NodeID != nil {
			return base + "/servers/" + a.NodeID.String()
		}
		return base + "/servers"
	case "servers":
		return base + "/servers"
	case "settings":
		return base + "/settings/" + a.Section
	case "approval":
		return base + "/approve/" + a.Target
	case "extension":
		return s.extensionURL(*a.ExtensionID, a.Page)
	}
	if a.ProjectID == nil {
		return base + "/"
	}
	q := url.Values{}
	if a.EnvironmentID != nil {
		q.Set("env", a.EnvironmentID.String())
	}
	path := "/projects/" + a.ProjectID.String()
	switch a.Place {
	case "previews":
		path += "/settings/environments"
	case "health":
		path += "/health"
	case "project":
		if a.Section != "" {
			path += "/settings/" + a.Section
		}
	}
	for _, kv := range [][2]string{{"tab", a.Tab}, {"section", a.Section}, {"target", a.Target}} {
		if kv[1] != "" && (a.Place == "service" || a.Place == "deployment") {
			q.Set(kv[0], kv[1])
		}
	}
	if a.ServiceID != nil {
		q.Set("service", a.ServiceID.String())
	}
	if a.DeploymentID != nil {
		q.Set("deployment", a.DeploymentID.String())
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return base + path
}

// sortNeeds puts what is broken first, then what waits, then ideas; the newest of each first.
func sortNeeds(rows []Need) {
	rank := map[string]int{needBroken: 0, needWaiting: 1, needIdea: 2}
	slices.SortStableFunc(rows, func(a, b Need) int {
		return cmp.Or(cmp.Compare(rank[a.Rank], rank[b.Rank]), b.Since.Compare(a.Since), cmp.Compare(a.ID, b.ID))
	})
}
