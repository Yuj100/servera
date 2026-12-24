package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/words"
)

// Tables that disappeared (ADR 0107). tablecensus.go sees that they did, tablemoment.go when; this
// file keeps what is known of it and says it once. tablecopies.go opens them again beside the live
// database, tablesback.go brings them back into it.

const (
	lossOpen      = "open"
	lossCopied    = "copied"
	lossDismissed = "dismissed"

	// Why a loss ended.
	lossLookedAt  = "looked"    // somebody opened the copy
	lossConnected = "connected" // a service uses the copy
	lossBack      = "back"      // the tables are there again
	lossMeant     = "meant"     // somebody said so: Not a Loss
	lossExpired   = "expired"   // the recovery window has passed it

	lossOneEvent   = 10 * time.Second // commits that follow each other this closely belong together
	lossReturns    = 24 * time.Hour   // rows that are there again within this ended it by themselves
	lossRemembered = 30 * 24 * time.Hour
	lossFew        = 2 // a deploy that drops this many and leaves others is a line, not an alarm
)

// LostTable is one table of a loss.
type LostTable struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Rows     *int64 `json:"rows" description:"About how many rows it had, from the database's own statistics; null when they did not say."`
	Emptied  bool   `json:"emptied" description:"The table is still there, or there again, without the rows it had."`
}

// LossContext is something else that happened then.
type LossContext struct {
	Kind         string     `json:"kind" enum:"query,shell,deployment,import,restore,change"`
	Text         string     `json:"text" description:"A sentence without its full stop: \"A deploy of api was running\"."`
	At           time.Time  `json:"at"`
	By           string     `json:"by,omitempty" description:"The person's name."`
	Token        string     `json:"token,omitempty" description:"The name of the API token it was done with."`
	ServiceID    *uuid.UUID `json:"serviceId,omitempty"`
	DeploymentID *uuid.UUID `json:"deploymentId,omitempty"`
	running      bool       // a deploy that was not over yet
}

// LossCopy is the database beside the live one in which the tables are open again.
type LossCopy struct {
	State     string     `json:"state" enum:"preparing,ready,failed"`
	ServiceID *uuid.UUID `json:"serviceId,omitempty" description:"The copy, a database service of its own; missing until it is made and after it is deleted."`
	Name      string     `json:"name,omitempty"`
	Detail    string     `json:"detail,omitempty" description:"Why it failed, or what is not in it."`
	StartedAt time.Time  `json:"startedAt"`
	ReadyAt   *time.Time `json:"readyAt,omitempty"`
	UpTo      *time.Time `json:"upTo,omitempty" description:"The last change that is in it."`
	UsedBy    []string   `json:"usedBy" nullable:"false" description:"The services that connect to it."`
}

// LossBack is bringing the tables back into the live database.
type LossBack struct {
	State     string     `json:"state" enum:"running,done,failed"`
	Detail    string     `json:"detail,omitempty"`
	StartedAt time.Time  `json:"startedAt"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`
}

// DataLoss is tables whose rows disappeared from a database.
type DataLoss struct {
	ID            uuid.UUID     `json:"id"`
	ProjectID     uuid.UUID     `json:"projectId"`
	EnvironmentID uuid.UUID     `json:"environmentId"`
	ServiceID     uuid.UUID     `json:"serviceId"`
	Service       string        `json:"service" description:"The database's name."`
	State         string        `json:"state" enum:"open,copied,dismissed" description:"open: nobody has dealt with it. copied: a copy was made and looked at, or the tables were brought back. dismissed: it was meant, or it ended by itself."`
	Quiet         bool          `json:"quiet" description:"A deploy dropped them, or it is known to happen: a line in the Activity Log, not an alarm."`
	Title         string        `json:"title" description:"The sentence, without the time."`
	Detail        string        `json:"detail" description:"About how many rows, and what else happened then."`
	Tables        []LostTable   `json:"tables" nullable:"false"`
	Rows          int64         `json:"rows" description:"About how many rows they had together."`
	HappenedAt    time.Time     `json:"happenedAt"`
	Exact         bool          `json:"exact" description:"Whether happenedAt is read from the database's own log. Otherwise it is the minute in which they were first missing."`
	NoticedAt     time.Time     `json:"noticedAt"`
	During        []LossContext `json:"during" nullable:"false" description:"What else happened then, the most likely cause first."`
	Until         time.Time     `json:"until" description:"Until when they can be opened again."`
	Problem       string        `json:"problem,omitempty" description:"Why they cannot be opened again right now: a sentence."`
	Copy          *LossCopy     `json:"copy,omitempty"`
	BringBack     *LossBack     `json:"bringBack,omitempty"`
	EndedAt       *time.Time    `json:"endedAt,omitempty"`
	EndedWhy      string        `json:"endedWhy,omitempty" enum:"looked,connected,back,meant,expired"`
	EndedBy       string        `json:"endedBy,omitempty" description:"The person's name."`

	lost, empty  []lostTable // the tables with rows, and those without that went with them
	targetAt     time.Time
	targetLSN    string
	clusterBytes int64
	copyBy       *uuid.UUID
	backTables   []BackTable // what bringing back creates or fills
	lookedAt     *time.Time
}

// ---- what it says ----------------------------------------------------------------------------------

// lossTitle is the one sentence, without the time. It leaves the database out where its name stands beside
// it, as on its card.
func lossTitle(tables []lostTable, database string) string {
	gone, databases, from, in := 0, []string{}, "", ""
	if database != "" {
		from, in = " from "+database, " in "+database
	}
	for _, t := range tables {
		if !t.Emptied {
			gone++
		}
		if t.NoDatabase && !slices.Contains(databases, t.Database) {
			databases = append(databases, t.Database)
		}
	}
	n := len(tables)
	switch {
	case len(databases) == 1 && !slices.ContainsFunc(tables, func(t lostTable) bool { return !t.NoDatabase }):
		return fmt.Sprintf("The database %s disappeared%s", databases[0], from)
	case n == 1 && gone == 1:
		return fmt.Sprintf("The table %s disappeared%s", tables[0].Name, from)
	case n == 1:
		return fmt.Sprintf("The table %s%s lost its rows", tables[0].Name, in)
	case gone == n:
		return fmt.Sprintf("%s tables disappeared%s", words.Count(n), from)
	}
	return fmt.Sprintf("%s tables%s lost their rows", words.Count(n), in)
}

// one: the sentence is about a single thing, a table or a database, and what follows says "it".
func (l DataLoss) one() bool { return strings.HasPrefix(l.Title, "The ") }

func (l DataLoss) they() string {
	if l.one() {
		return "it"
	}
	return "they"
}

func (l DataLoss) them() string {
	if l.one() {
		return "it"
	}
	return "them"
}

// lossRows is about how many rows the tables had; zero when the statistics did not say.
func lossRows(tables []lostTable) (n int64) {
	for _, t := range tables {
		n += max(t.Rows, 0)
	}
	return n
}

// lossDetail says how much, and what else happened then.
func lossDetail(tables []lostTable, during []LossContext) string {
	var names []string
	for _, t := range tables {
		names = append(names, t.Name)
	}
	out := ""
	if len(names) > 1 {
		if len(names) > 4 {
			names = append(names[:3], words.Count(len(names)-3)+" more")
		}
		out = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	if n := lossRows(tables); n > 0 {
		for unit := int64(10); n >= unit*100; unit *= 10 { // three digits are enough of an estimate
			n = (n + unit/2) / unit * unit
		}
		about := "about " + words.Plural(int(n), "row", "rows")
		if out == "" {
			out = upperFirst(about)
		} else {
			out += ", " + about
		}
	}
	if out != "" {
		out += "."
	}
	if len(during) > 0 {
		out = strings.TrimSpace(out + " " + during[0].Text + ".")
	}
	return out
}

// ---- storing ---------------------------------------------------------------------------------------

const lossSQL = `SELECT l.id, s.project_id, l.environment_id, l.service_id, s.name, l.state, l.quiet, l.tables, l.happened_at, l.exact, l.target_at, l.target_lsn,
	l.noticed_at, l.cluster_bytes, l.during, l.copy_state, c.id, coalesce(c.name, ''), l.copy_detail, l.copy_by, l.copy_started_at, l.copy_ready_at, l.copy_upto, l.looked_at,
	l.back_state, l.back_tables, l.back_detail, l.back_started_at, l.back_done_at, l.ended_at, l.ended_why, coalesce(u.name, '')
	FROM data_losses l JOIN services s ON s.id = l.service_id AND s.deleted_at IS NULL
	LEFT JOIN services c ON c.id = l.copy_service_id AND c.deleted_at IS NULL LEFT JOIN users u ON u.id = l.ended_by`

func scanLoss(r pgx.CollectableRow) (DataLoss, error) {
	var l DataLoss
	var tables, during, doing []byte
	var cp LossCopy
	var back LossBack
	var copyStarted, backStarted *time.Time
	if err := r.Scan(&l.ID, &l.ProjectID, &l.EnvironmentID, &l.ServiceID, &l.Service, &l.State, &l.Quiet, &tables, &l.HappenedAt, &l.Exact, &l.targetAt, &l.targetLSN,
		&l.NoticedAt, &l.clusterBytes, &during, &cp.State, &cp.ServiceID, &cp.Name, &cp.Detail, &l.copyBy, &copyStarted, &cp.ReadyAt, &cp.UpTo, &l.lookedAt,
		&back.State, &doing, &back.Detail, &backStarted, &back.DoneAt, &l.EndedAt, &l.EndedWhy, &l.EndedBy); err != nil {
		return l, err
	}
	var all []lostTable
	if err := errors.Join(json.Unmarshal(tables, &all), json.Unmarshal(during, &l.During), json.Unmarshal(doing, &l.backTables)); err != nil {
		return l, err
	}
	for _, t := range all {
		if t.Empty {
			l.empty = append(l.empty, t)
		} else {
			l.lost = append(l.lost, t)
		}
	}
	l.Tables = make([]LostTable, 0, len(l.lost))
	for _, t := range l.lost {
		out := LostTable{Database: t.Database, Schema: t.Schema, Name: t.Name, Emptied: t.Emptied}
		if t.Rows >= 0 {
			out.Rows = &t.Rows
		}
		l.Tables = append(l.Tables, out)
	}
	l.Rows, l.Title, l.Detail = lossRows(l.lost), lossTitle(l.lost, l.Service), lossDetail(l.lost, l.During)
	if l.During == nil {
		l.During = []LossContext{}
	}
	// A copy that was deleted is no copy, unless it is being made or could not be.
	if cp.State != "" && copyStarted != nil && (cp.State != "ready" || cp.ServiceID != nil) {
		cp.StartedAt, cp.UsedBy = *copyStarted, []string{}
		l.Copy = &cp
	}
	if back.State != "" && backStarted != nil {
		back.StartedAt = *backStarted
		l.BringBack = &back
	}
	return l, nil
}

func (s *Store) losses(ctx context.Context, where string, args ...any) ([]DataLoss, error) {
	rows, err := s.db.Query(ctx, lossSQL+" WHERE "+where+" ORDER BY l.happened_at DESC", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLoss)
}

func (s *Store) loss(ctx context.Context, id uuid.UUID) (DataLoss, error) {
	all, err := s.losses(ctx, "l.id = $1", id)
	if err != nil {
		return DataLoss{}, err
	}
	if len(all) == 0 {
		return DataLoss{}, ErrNotFound
	}
	return all[0], nil
}

// endLoss ends an open loss; it does nothing to one that has ended.
func (s *Store) endLoss(ctx context.Context, id uuid.UUID, state, why string, by *uuid.UUID) (ended bool, err error) {
	tag, err := s.db.Exec(ctx, `UPDATE data_losses SET state=$2, ended_why=$3, ended_by=$4, ended_at=now() WHERE id=$1 AND state='open'`, id, state, why, by)
	return err == nil && tag.RowsAffected() > 0, err
}

// ---- one round for one database ------------------------------------------------------------------

var (
	censusRunning sync.Map // the deployments being asked now
	censusBlind   sync.Map // the deployments that do not answer, as blindDatabase
	censusSlots   = make(chan struct{}, censusAtOnce)
)

// censusTick asks every database that is awake. A database that takes long is asked again when it is
// done, and keeps nobody waiting.
func (s *Server) censusTick(ctx context.Context) {
	watched, err := s.watchedDatabases(ctx)
	if err != nil {
		s.log.Error("table census", "err", err)
		return
	}
	censusBlind.Range(func(id, _ any) bool { // one that stopped is not blind
		if !slices.ContainsFunc(watched, func(t *dbTarget) bool { return t.dep.ID == id.(uuid.UUID) }) {
			censusBlind.Delete(id)
		}
		return true
	})
	for _, t := range watched {
		if _, busy := censusRunning.LoadOrStore(t.dep.ID, true); busy {
			continue
		}
		go func() {
			defer censusRunning.Delete(t.dep.ID)
			censusSlots <- struct{}{}
			defer func() { <-censusSlots }()
			ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			s.censusAnswered(t, s.censusRound(ctx, t))
		}()
	}
}

type blindDatabase struct {
	service, env uuid.UUID
	since        time.Time
	why          string
}

// censusAnswered remembers since when a database cannot be asked: nobody would notice its tables go, so
// before long that is on the list of what needs somebody.
func (s *Server) censusAnswered(t *dbTarget, err error) {
	if err == nil || errors.Is(err, errNoInnoLists) {
		censusBlind.Delete(t.dep.ID)
		return
	}
	s.log.Debug("table census: a round was missed", "service", t.sv.Name, "err", err)
	b := blindDatabase{service: t.sv.ID, env: t.env.ID, since: time.Now()}
	if was, ok := censusBlind.Load(t.dep.ID); ok {
		b.since = was.(blindDatabase).since
	}
	b.why = reason(err)
	censusBlind.Store(t.dep.ID, b)
}

// watchedDatabases are the running databases whose log is kept: without it nothing could be opened
// again. A standby shows what its database shows, and a pull request's preview is made to be
// thrown away.
func (s *Server) watchedDatabases(ctx context.Context) ([]*dbTarget, error) {
	deps, err := s.store.DeploymentsByStatus(ctx, string(StatusActive))
	if err != nil {
		return nil, err
	}
	rows, err := s.store.db.Query(ctx, `SELECT environment_id FROM previews WHERE environment_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	previews, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	rows, err = s.store.db.Query(ctx, `SELECT service_id::text || environment_id::text FROM binlog_shipping WHERE enabled`)
	if err != nil {
		return nil, err
	}
	shipped, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var out []*dbTarget
	for _, d := range deps {
		archives, ships := strings.Contains(d.Config.Deploy.StartCommand, "archive_mode=on"), slices.Contains(shipped, d.ServiceID.String()+d.EnvironmentID.String())
		if d.NodeID == nil || !s.hub.Online(*d.NodeID) || !archives && !ships || slices.Contains(previews, d.EnvironmentID) {
			continue
		}
		sv, err := s.store.GetService(ctx, d.ServiceID)
		if err != nil || sv.StandbyOf != nil {
			continue
		}
		engine := engineOf(sv.Template)
		// MySQL runs while a restore reads the log into it, with every DROP that is in there.
		if engine == "postgres" && !archives || engine == "mysql" && (!ships || sv.RestoringTo != nil) || engine != "postgres" && engine != "mysql" {
			continue
		}
		env, err := s.store.GetEnvironment(ctx, d.EnvironmentID)
		if err != nil {
			continue
		}
		out = append(out, &dbTarget{sv: sv, env: env, dep: d, engine: engine})
	}
	return out, nil
}

// censusRound asks one database which tables it has and compares with the rounds before. Everything it
// decides is stored at once, so a server that stops in the middle asks again and decides the same.
func (s *Server) censusRound(ctx context.Context, t *dbTarget) error {
	good, doubt, err := s.store.lastCensus(ctx, t.sv.ID, t.env.ID)
	if err != nil {
		return err
	}
	var since time.Time
	if good != nil {
		since = good.stored
	}
	held, been, err := s.store.censusHeld(ctx, t.sv.ID, t.env.ID, since)
	if err != nil || held {
		return err
	}
	var now tableCensus
	if t.engine == "mysql" && good != nil && !been {
		now, err = s.takeMySQLCensus(ctx, t, &good.list)
	} else {
		now, err = s.takeCensus(ctx, t)
	}
	if err != nil {
		return err
	}
	// It may have begun meanwhile: what this round saw is then a database half written.
	if held, _, err := s.store.censusHeld(ctx, t.sv.ID, t.env.ID, since); err != nil || held {
		return err
	}
	if good == nil || been || good.list.Cluster != now.Cluster {
		now.begin()
		return s.store.tx(ctx, func(tx pgx.Tx) error {
			return s.store.keepCensus(ctx, tx, t.sv.ID, t.env.ID, nil, verdict{keep: &now})
		})
	}
	var before *tableCensus
	var doubtSince time.Time
	if doubt != nil {
		before, doubtSince = &doubt.list, doubt.since
	}
	v := weigh(good.list, before, doubtSince, now)
	var losses []newLoss
	if len(v.lost) > 0 {
		if losses, err = s.judgeLosses(ctx, t, good.list, &v, now.At); err != nil {
			return err
		}
	}
	if v.keep != nil && v.keep.hasNew() {
		known, err := s.store.losses(ctx, "l.service_id=$1 AND l.environment_id=$2 AND l.noticed_at > now() - make_interval(secs => $3)", t.sv.ID, t.env.ID, lossRemembered.Seconds())
		if err != nil {
			return err
		}
		for _, l := range known {
			v.keep.recall(slices.Concat(l.lost, l.empty))
		}
	}
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		for _, l := range losses {
			if err := s.store.recordLoss(ctx, tx, t.sv.ID, t.env.ID, l); err != nil {
				return err
			}
		}
		return s.store.keepCensus(ctx, tx, t.sv.ID, t.env.ID, good, v)
	})
	if err != nil {
		return err
	}
	for _, l := range losses {
		s.tellLoss(ctx, t, l.id)
	}
	if v.keep != nil && v.doubt == nil && len(losses) == 0 {
		s.endReturned(ctx, t, *v.keep)
	}
	return nil
}

// newLoss is a loss before it is stored.
type newLoss struct {
	id        uuid.UUID
	tables    []lostTable
	empty     []lostTable // went with them, and had no rows
	quiet     bool
	happened  time.Time
	exact     bool
	targetAt  time.Time
	targetLSN string
	bytes     int64
	during    []LossContext
}

// judgeLosses looks up in the log when the tables went. What went at different times is a loss each: only
// so can every table be opened as it was right before it went.
func (s *Server) judgeLosses(ctx context.Context, t *dbTarget, was tableCensus, v *verdict, now time.Time) ([]newLoss, error) {
	var found walFindings
	var err error
	if t.engine == "mysql" {
		v.lost = slices.DeleteFunc(v.lost, v.keep.moved)
		same := map[string]bool{}
		for i := range v.lost {
			l := &v.lost[i]
			// A truncated table has a new number, and so has one that took its place: the log knows which.
			same[l.key()], l.Unsure = l.Unsure, l.Emptied
		}
		if found, err = s.searchBinlog(ctx, t, was, v.lost); err != nil && now.Sub(v.lostSince) < binlogRetried {
			return nil, fmt.Errorf("lost tables: %w", err) // nothing is stored, so the next round looks at the same again
		}
		v.lost = slices.DeleteFunc(v.lost, func(l lostTable) bool { return found.meant(l, same[l.key()]) })
	} else {
		found, err = s.searchWAL(ctx, t, was, *v.keep, v.lost)
	}
	if err != nil {
		s.log.Warn("lost tables: the exact time is not known", "service", t.sv.Name, "err", err)
	}
	lost := provenLosses(v.lost, &found)
	v.keep.carry(was, lost)
	if len(lost) == 0 {
		return nil, nil
	}
	out := lossesOf(lost, &found, was, v.lostSince)
	for _, e := range emptyOnes(was, *v.keep, lost) { // with those of its database that went last
		for i := len(out) - 1; i >= 0; i-- {
			if slices.ContainsFunc(out[i].tables, func(l lostTable) bool { return l.DatabaseID == e.DatabaseID }) {
				out[i].empty = append(out[i].empty, e)
				break
			}
		}
	}
	for i := range out {
		l := &out[i]
		if l.during, err = s.lossDuring(ctx, t, l.happened, l.exact); err != nil {
			return nil, err
		}
		if l.quiet, err = s.lossIsQuiet(ctx, t, *l, len(lost), v.everything); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// provenLosses keeps what is lost for certain. Rows that went bit by bit are a queue at work, and tables
// that were made anew one by one, with fewer rows, are somebody's job; when the log could not be read, only
// a large table counts as emptied.
func provenLosses(candidates []lostTable, found *walFindings) (lost []lostTable) {
	at := map[[2]string]uint64{}
	apart := map[[2]string]bool{} // schemas whose tables did not go together
	for _, l := range candidates {
		if !l.Together {
			continue
		}
		schema := [2]string{l.Database, l.Schema}
		e, ok := found.moment(l)
		if was, seen := at[schema]; !ok || seen && was != e.lsn {
			apart[schema] = true
		}
		at[schema] = e.lsn
	}
	for _, l := range candidates {
		switch {
		case l.Together:
			if apart[[2]string{l.Database, l.Schema}] {
				continue
			}
		case l.Unsure:
			if _, ok := found.moment(l); !ok && (found.complete || l.Rows < 1000) {
				continue
			}
		}
		lost = append(lost, l)
	}
	return lost
}

// lossesOf puts together what went together: commits that follow each other closely. When the log does not
// say it for each table, they stay one loss, and the last look that saw them all is the only safe thing to
// recover to.
func lossesOf(lost []lostTable, found *walFindings, was tableCensus, missingSince time.Time) (out []newLoss) {
	type moment struct {
		walEvent
		lost lostTable
	}
	all := make([]moment, 0, len(lost))
	for _, l := range lost {
		e, ok := found.moment(l)
		if !ok {
			return []newLoss{{id: ids.New(), tables: lost, happened: missingSince, targetAt: was.At, targetLSN: was.LSN, bytes: was.Bytes}}
		}
		l.Went = e.at
		all = append(all, moment{e, l})
	}
	slices.SortStableFunc(all, func(a, b moment) int { return cmp.Compare(a.lsn, b.lsn) })
	for i, m := range all {
		if i > 0 && m.at.Sub(all[i-1].at) < lossOneEvent {
			last := &out[len(out)-1]
			last.tables = append(last.tables, m.lost)
			continue
		}
		// To a time, recovery stops before the first commit after it: right before this one. A dropped
		// database is marked as gone before its commit, so the commit before that has to go too.
		target := m.at.Add(-time.Microsecond)
		if !m.before.IsZero() {
			target = m.before.Add(-time.Microsecond)
		}
		out = append(out, newLoss{id: ids.New(), tables: []lostTable{m.lost}, happened: m.at, exact: true, targetAt: target, targetLSN: formatLSN(m.lsn), bytes: was.Bytes})
	}
	return out
}

func (s *Store) recordLoss(ctx context.Context, tx pgx.Tx, service, env uuid.UUID, l newLoss) error {
	doc, err1 := json.Marshal(slices.Concat(l.tables, l.empty))
	during, err2 := json.Marshal(append([]LossContext{}, l.during...))
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO data_losses (id, service_id, environment_id, quiet, tables, happened_at, exact, target_at, target_lsn, cluster_bytes, during)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, l.id, service, env, l.quiet, doc, l.happened, l.exact, l.targetAt, l.targetLSN, l.bytes, during)
	return err
}

// tellLoss says it: a line in the Activity Log always, a notification when it is an alarm.
func (s *Server) tellLoss(ctx context.Context, t *dbTarget, id uuid.UUID) {
	l, err := s.store.loss(ctx, id)
	if err != nil {
		s.log.Error("lost tables: say it", "service", t.sv.Name, "err", err)
		return
	}
	data := map[string]any{"lossId": id, "title": l.Title, "tables": len(l.lost), "happenedAt": l.HappenedAt, "quiet": l.Quiet}
	if len(l.During) > 0 {
		data["during"] = l.During[0].Text
	}
	s.store.Audit(ctx, s.store.projectWorkspace(ctx, t.sv.ProjectID), nil, "system", "database.tables_gone", "service", &t.sv.ID, data)
	s.publishChange(ctx, &t.sv.ProjectID, nil, "service", "database.tables_gone", &t.sv.ID)
	if l.Quiet {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ev, err := s.newServiceEvent(ctx, EventTablesGone, t.sv.ID, t.env.ID)
		if err != nil {
			return
		}
		ev.Message = l.told(fmt.Sprintf("%s (%s/%s)", ev.Service.Name, ev.Project.Name, ev.Environment.Name), s.copyProblem(ctx, l))
		s.dispatch(ctx, ev)
	}()
}

// told is the notification: what went, from where and when, how much, and whether it can be opened again.
func (l DataLoss) told(database, problem string) string {
	at := " at "
	if !l.Exact {
		at = " around "
	}
	message := lossTitle(l.lost, database) + at + l.HappenedAt.UTC().Format("15:04") + " UTC."
	if l.Detail != "" {
		message += " " + l.Detail // it may begin with a table's name
	}
	if problem == "" {
		problem = "Servera can open " + l.them() + " again."
	}
	return message + " " + problem
}

// endReturned ends the open losses that no longer need anybody: the tables are there again, a service
// uses the copy, or the recovery window has passed.
func (s *Server) endReturned(ctx context.Context, t *dbTarget, now tableCensus) {
	open, err := s.store.losses(ctx, "l.service_id=$1 AND l.environment_id=$2 AND l.state='open' AND l.back_state <> 'running' AND l.copy_state <> 'preparing'", t.sv.ID, t.env.ID)
	if err != nil || len(open) == 0 {
		return
	}
	s.completeLosses(ctx, open)
	for _, l := range open {
		state, why := lossDismissed, ""
		switch {
		case time.Since(l.NoticedAt) < lossReturns && returned(l.lost, now):
			why = lossBack
		case l.Copy != nil && l.Copy.State == "ready" && len(l.Copy.UsedBy) > 0:
			state, why = lossCopied, lossConnected
		case time.Now().After(l.Until):
			why = lossExpired
		default:
			continue
		}
		if ended, err := s.store.endLoss(ctx, l.ID, state, why, nil); err == nil && ended {
			s.publishChange(ctx, &t.sv.ProjectID, nil, "service", "database.loss_ended", &t.sv.ID)
		}
	}
}

// returned: every table is there with about as many rows as it had. A new one with a few of them, after a
// reset that seeds, is not the old one.
func returned(lost []lostTable, now tableCensus) bool {
	for _, l := range lost {
		db := now.db(censusDB{OID: l.DatabaseID, Name: l.Database})
		if db == nil || !slices.ContainsFunc(db.Tables, func(t censusTable) bool {
			return t.Schema == l.Schema && t.Name == l.Name && t.hasRows() && (l.Rows < 0 || t.Rows*10 >= l.Rows*9)
		}) {
			return false
		}
	}
	return true
}

// ---- what else happened then ----------------------------------------------------------------------

// lossDuring is what Servera knows of the time the tables went: a query or a shell opened through it,
// an import or a restore, a deploy that ran. The most likely cause comes first.
func (s *Server) lossDuring(ctx context.Context, t *dbTarget, at time.Time, exact bool) ([]LossContext, error) {
	services, err := s.store.ListServices(ctx, t.sv.ProjectID)
	if err != nil {
		return nil, err
	}
	uses := s.usersOf(ctx, services, t.env.ID)[t.sv.ID]
	names := map[uuid.UUID]string{t.sv.ID: t.sv.Name}
	targets := []uuid.UUID{t.sv.ID}
	for _, u := range uses {
		names[u.ID] = u.Name
		targets = append(targets, u.ID)
	}
	slack, after := 10*time.Second, 2*time.Second // clocks of two machines, and the time a statement takes
	if !exact {
		slack, after = 2*time.Minute, 2*time.Minute
	}
	var out []LossContext
	rows, err := s.store.db.Query(ctx, `SELECT a.action, a.created_at, a.target_id, coalesce(u.name, ''), a.actor_kind = 'token', coalesce(a.token_name, '')
		FROM audit_log a LEFT JOIN users u ON u.id = a.actor_id
		WHERE a.target_id = ANY($1) AND a.created_at <= $2::timestamptz + make_interval(secs => $3) AND (
			a.action IN ('database.query.write', 'database.rows.change', 'database.action', 'database.extension') AND a.target_id = $4 AND a.created_at >= $2::timestamptz - make_interval(secs => $3 + 60)
			OR a.action = 'database.import' AND a.target_id = $4 AND a.created_at >= $2::timestamptz - interval '3 hours'
			OR a.action = 'service.exec' AND a.created_at >= $2::timestamptz - interval '1 hour')
		ORDER BY a.created_at DESC LIMIT 20`, targets, at, slack.Seconds(), t.sv.ID)
	if err != nil {
		return nil, err
	}
	var action, by, token string
	var when time.Time
	var target uuid.UUID
	var withToken bool
	said := map[string]bool{}
	if _, err := pgx.ForEachRow(rows, []any{&action, &when, &target, &by, &withToken, &token}, func() error {
		c := LossContext{At: when, By: by, ServiceID: new(uuid.UUID)}
		*c.ServiceID = target
		who := cmp.Or(by, "Somebody")
		if withToken {
			c.Token = token
			who = "The token " + token
			if token == "" {
				who = "An API token of " + cmp.Or(by, "somebody")
			}
		}
		switch action {
		case "service.exec":
			c.Kind, c.Text = "shell", who+" had opened a shell in "+names[target]
		case "database.import":
			c.Kind, c.Text = "import", who+" had started an import"
		case "database.query.write":
			c.Kind, c.Text = "query", who+" ran a query that writes"
		default:
			c.Kind, c.Text = "change", who+" changed the database in Servera"
		}
		if !said[c.Text] {
			said[c.Text] = true
			out = append(out, c)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// A deploy of a service that uses it: from the end of its build, which touches no database, to when it
	// was live or had failed.
	var users []uuid.UUID
	for _, u := range uses {
		users = append(users, u.ID)
	}
	rows, err = s.store.db.Query(ctx, `SELECT id, service_id, at, ended IS NULL OR ended >= $3::timestamptz - make_interval(secs => $5) FROM (
			SELECT id, service_id, coalesce(build_finished_at, started_at, created_at) AS at, coalesce(live_at, finished_at) AS ended FROM deployments WHERE environment_id=$1 AND service_id = ANY($2)) d
		WHERE at BETWEEN $3::timestamptz - interval '6 hours' AND $3::timestamptz + make_interval(secs => $4) AND (ended IS NULL OR ended >= $3::timestamptz - interval '2 minutes') ORDER BY at DESC LIMIT 20`,
		t.env.ID, users, at, slack.Seconds(), after.Seconds())
	if err != nil {
		return nil, err
	}
	var deployment, service uuid.UUID
	var running bool
	if _, err := pgx.ForEachRow(rows, []any{&deployment, &service, &when, &running}, func() error {
		d, sv := deployment, service
		c := LossContext{Kind: "deployment", Text: "A deploy of " + names[sv] + " was running", At: when, ServiceID: &sv, DeploymentID: &d, running: running}
		if !running {
			c.Text = "A deploy of " + names[sv] + " had just finished"
		}
		out = append(out, c)
		return nil
	}); err != nil {
		return nil, err
	}
	order := func(c LossContext) int {
		switch {
		case c.Kind == "query":
			return 0
		case c.running:
			return 1
		case c.Kind == "import" || c.Kind == "change":
			return 2
		case c.Kind == "shell":
			return 3
		}
		return 4
	}
	slices.SortStableFunc(out, func(a, b LossContext) int { return cmp.Compare(order(a), order(b)) })
	return out, nil
}

// usersOf says which services of an environment use which.
func (s *Server) usersOf(ctx context.Context, services []Service, env uuid.UUID) map[uuid.UUID][]Service {
	out := map[uuid.UUID][]Service{}
	byID := map[uuid.UUID]Service{}
	for _, sv := range services {
		byID[sv.ID] = sv
	}
	vars, err := s.store.ListVariables(ctx, env, nil, true)
	if err != nil {
		return out
	}
	for _, c := range serviceConnections(services, vars) {
		if sv, ok := byID[c.From]; ok { // the variables of a deleted service are kept with it
			out[c.To] = append(out[c.To], sv)
		}
	}
	return out
}

// lossIsQuiet: a table or two that a deploy dropped, for certain, while others stayed, and what people have
// called no loss before. all is how many tables went in this round, everything that none with rows stayed.
func (s *Server) lossIsQuiet(ctx context.Context, t *dbTarget, l newLoss, all int, everything bool) (bool, error) {
	if l.exact && !everything && all <= lossFew && !slices.ContainsFunc(l.tables, func(t lostTable) bool { return t.Emptied }) &&
		len(l.during) > 0 && l.during[0].running && !slices.ContainsFunc(l.during, func(c LossContext) bool { return c.Kind != "deployment" }) {
		return true, nil
	}
	meant, err := s.store.losses(ctx, "l.service_id=$1 AND l.environment_id=$2 AND l.ended_why='meant' AND l.ended_at > now() - make_interval(secs => $3)", t.sv.ID, t.env.ID, lossRemembered.Seconds())
	if err != nil {
		return false, err
	}
	return excused(l.tables, meant), nil
}

// excused: people have said twice that these tables are meant to go, and there is no more in them than
// there was then.
func excused(tables []lostTable, meant []DataLoss) bool {
	times := 0
	for _, b := range meant {
		if !slices.ContainsFunc(tables, func(t lostTable) bool {
			return !slices.ContainsFunc(b.lost, func(o lostTable) bool {
				return o.Database == t.Database && o.Schema == t.Schema && o.Name == t.Name && t.Rows >= 0 && t.Rows*2 <= o.Rows*3
			})
		}) {
			times++
		}
	}
	return times >= 2
}

// ---- the row in the list ---------------------------------------------------------------------------

// lossNeeds: tables that disappeared, until a copy was looked at, they are back, or it was meant.
func (s *Server) lossNeeds(ctx context.Context, sc *needScope, snap *needsSnapshot) error {
	open, err := s.store.losses(ctx, "l.state='open' AND NOT l.quiet")
	if err != nil {
		return err
	}
	for _, l := range open {
		them, theyAre, they := "Them", "They are", "They"
		if l.one() {
			them, theyAre, they = "It", "It is", "It"
		}
		if _, ok := sc.services[l.ServiceID]; !ok || !sc.counts(l.EnvironmentID) {
			continue
		}
		row := sc.service("tables", needBroken, l.Title, l.ServiceID, l.EnvironmentID, NeedAction{Label: "Open " + them + " Again"})
		row.ID, row.Since, row.At, row.AtAbout, row.Detail = "tables:"+l.ID.String(), l.HappenedAt, &l.HappenedAt, !l.Exact, l.Detail
		switch {
		case l.BringBack != nil && l.BringBack.State == "running":
			row.Action.Label, row.Detail = "See Progress", theyAre+" being brought back."
		case l.BringBack != nil && l.BringBack.State == "failed":
			row.Action.Label, row.Detail = "Open the Copy", they+" could not be brought back: "+l.BringBack.Detail
		case l.Copy == nil:
			if problem := s.copyProblem(ctx, l); problem != "" {
				row.Action.Label, row.Detail = "See Why", strings.TrimSpace(l.Detail+" "+problem)
			}
		case l.Copy.State == "preparing":
			row.Action.Label, row.Detail = "See Progress", theyAre+" being opened again in a copy beside the database."
		case l.Copy.State == "failed":
			row.Detail = "The copy could not be made: " + l.Copy.Detail
		case l.Copy.State == "ready":
			row.Action.Label, row.Detail = "Open the Copy", theyAre+" open again in a copy beside the database."
		}
		if l.Copy != nil && l.Copy.State == "ready" && (l.BringBack == nil || l.BringBack.State != "running") {
			row.Action.ServiceID = l.Copy.ServiceID // its page has the ways on: look, bring back, use it instead
		}
		snap.rows = append(snap.rows, row)
	}
	// A database that runs and cannot be asked: its tables could go unnoticed.
	censusBlind.Range(func(_, v any) bool {
		b := v.(blindDatabase)
		sv, ok := sc.services[b.service]
		if !ok || !sc.counts(b.env) || time.Since(b.since) < censusBlindFor {
			return true
		}
		row := sc.service("tables-unseen", needWaiting, "Servera cannot see the tables of "+sv.Name, b.service, b.env, NeedAction{Label: "Open Logs", Tab: "logs"})
		row.Since, row.Detail = b.since, "It would not notice if they disappeared: "+b.why
		snap.rows = append(snap.rows, row)
		return true
	})
	return nil
}

// ---- API ---------------------------------------------------------------------------------------------

type lossParams struct {
	ID uuid.UUID `path:"lossID" json:"-"`
}

type listLossesRequest struct {
	ID          uuid.UUID `path:"projectID" json:"-"`
	Environment string    `query:"environment" json:"-" description:"Only this environment's."`
	Service     string    `query:"service" json:"-" description:"Only this database's."`
}

var lossRoutes = []route{
	{Method: http.MethodGet, Path: "/projects/{projectID}/losses", Access: accessViewer,
		Description: "Tables that disappeared from the project's Postgres, MySQL and MariaDB databases, or were emptied, in the last 30 days, and before while a copy of them is kept, newest first (ADR 0107).",
		Request:     listLossesRequest{}, Response: []DataLoss{}, Handler: (*Server).listLosses},
	{Method: http.MethodGet, Path: "/losses/{lossID}", Access: accessSignedIn,
		Request: lossParams{}, Response: DataLoss{}, Handler: (*Server).getLoss},
	{Method: http.MethodPost, Path: "/losses/{lossID}/reopen", Access: accessSignedIn, NoAsk: onlyAdds,
		Description: "Opens the tables again in a copy beside the live database, as it was right before they went. Runs in the background: read copy.state. Asking again while a copy is being made or exists changes nothing. 409 with a sentence when it cannot be done, such as too little disk space. Takes the admin role.",
		Request:     reopenLossRequest{}, OptionalBody: true, Response: DataLoss{}, Status: http.StatusAccepted, Handler: (*Server).reopenLoss},
	{Method: http.MethodGet, Path: "/losses/{lossID}/bring-back", Access: accessSignedIn,
		Description: "What bringing the tables back would do: which are created, which are filled, which are left alone and why. Reads both databases, changes nothing. 409 until the copy is ready.",
		Request:     lossParams{}, Response: BackPlan{}, Handler: (*Server).planBringBack},
	{Method: http.MethodPost, Path: "/losses/{lossID}/bring-back", Access: accessSignedIn, NoAsk: onlyAdds, // no row that is there changes
		Description: "Copies the tables from the copy into the live database. A table that has rows there is never touched. On Postgres everything else happens in one transaction per database, counted before it commits; on MySQL and MariaDB the tables are made and counted beside the database and take their place at once, and those that are there and empty are filled after them. Runs in the background: read bringBack.state. Takes the admin role.",
		Request:     lossParams{}, Response: DataLoss{}, Status: http.StatusAccepted, Handler: (*Server).bringBackLoss},
	{Method: http.MethodPost, Path: "/losses/{lossID}/dismiss", Access: accessSignedIn, NoAsk: personOnly,
		Description: "Says that it was meant. Its row leaves the list; it can still be opened again. Said twice of the same tables, their next loss is a line in the Activity Log. Takes the member role; it refuses every API token.",
		Request:     lossParams{}, Response: DataLoss{}, Handler: (*Server).dismissLoss},
}

func (s *Server) listLosses(w http.ResponseWriter, r *http.Request) {
	project, err := uuidParam(r, "projectID")
	if err == nil {
		err = s.authorizeProject(r, project, routeAccess(r))
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	// A copy that is still there needs to say what it was made for: whether its tables are back.
	all, err := s.store.losses(r.Context(), "s.project_id=$1 AND (l.state='open' OR c.id IS NOT NULL OR l.noticed_at > now() - make_interval(secs => $2))", project, lossRemembered.Seconds())
	if err != nil {
		s.fail(w, err)
		return
	}
	env, service := r.URL.Query().Get("environment"), r.URL.Query().Get("service")
	out := []DataLoss{}
	for _, l := range all {
		if (env == "" || strings.EqualFold(l.EnvironmentID.String(), env)) && (service == "" || strings.EqualFold(l.ServiceID.String(), service)) {
			out = append(out, l)
		}
	}
	s.completeLosses(r.Context(), out)
	writeJSON(w, http.StatusOK, out)
}

// lossFromURL loads the loss the URL names and checks that the caller may do this with it.
func (s *Server) lossFromURL(r *http.Request, min string) (DataLoss, error) {
	id, err := uuidParam(r, "lossID")
	if err != nil {
		return DataLoss{}, err
	}
	l, err := s.store.loss(r.Context(), id)
	if err != nil {
		return l, err
	}
	return l, s.authorizeProject(r, l.ProjectID, min)
}

func (s *Server) getLoss(w http.ResponseWriter, r *http.Request) {
	l, err := s.lossFromURL(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	s.answerLoss(w, r, http.StatusOK, l.ID)
}

// answerLoss writes a loss as it is now.
func (s *Server) answerLoss(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	l, err := s.store.loss(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	one := []DataLoss{l}
	s.completeLosses(r.Context(), one)
	writeJSON(w, status, one[0])
}

// completeLosses adds what is not stored: until when, what is in the way, and who uses the copy.
func (s *Server) completeLosses(ctx context.Context, all []DataLoss) {
	users := map[uuid.UUID]map[uuid.UUID][]Service{}
	for i := range all {
		l := &all[i]
		l.Until = s.lossUntil(ctx, *l)
		if l.Copy == nil || l.Copy.State == "failed" {
			l.Problem = s.copyProblem(ctx, *l)
		}
		if l.Copy == nil || l.Copy.ServiceID == nil {
			continue
		}
		if users[l.EnvironmentID] == nil {
			services, err := s.store.ListServices(ctx, l.ProjectID)
			if err != nil {
				continue
			}
			users[l.EnvironmentID] = s.usersOf(ctx, services, l.EnvironmentID)
		}
		for _, u := range users[l.EnvironmentID][*l.Copy.ServiceID] {
			l.Copy.UsedBy = append(l.Copy.UsedBy, u.Name)
		}
	}
}

func (s *Server) dismissLoss(w http.ResponseWriter, r *http.Request) {
	if !s.personAnswers(w, r) {
		return
	}
	l, err := s.lossFromURL(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	uid := principal(r.Context()).UserID
	ended, err := s.store.endLoss(r.Context(), l.ID, lossDismissed, lossMeant, &uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	if ended {
		s.audit(r, &l.ProjectID, "database.loss_dismissed", "service", &l.ServiceID, map[string]any{"lossId": l.ID, "title": l.Title})
	}
	s.answerLoss(w, r, http.StatusOK, l.ID)
}
