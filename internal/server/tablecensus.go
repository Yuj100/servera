package server

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// The table census (ADR 0107): once a minute each running database that can be recovered to
// a point in time is asked which tables it has. It reads the catalog and the statistics, never a
// table, so it waits for nothing and nothing waits for it. What two rounds in a row miss is a loss
// (tablelosses.go). This file asks Postgres; tablecensus_mysql.go asks MySQL and MariaDB.

const (
	censusAtOnce   = 8                  // databases asked at a time
	censusTimeout  = 2 * time.Minute    // a cluster can have hundreds of databases, each with its own connection
	censusBlindFor = 30 * time.Minute   // without an answer for this long, the list of what needs somebody says so
	censusMaxBytes = 16 << 20           // some hundred thousand tables
	censusSettle   = 2 * time.Minute    // while more tables go, the next round is waited for, but no longer than this
	fillingFor     = time.Hour          // … and this long for a table that is being filled again
	passingFor     = time.Hour          // a table that lived shorter than this beside older ones was passing
	emptiedFrom    = 10                 // fewer rows than this in a table that stays are not "many rows"
	rebuiltOften   = 3                  // a table that was built anew this often, …
	rebuiltWithin  = 8 * 24 * time.Hour // … the last time within this, may be empty today
)

// tableCensus is what one round saw.
type tableCensus struct {
	At      time.Time  `json:"at"`      // the database's own clock, before anything was read
	Cluster string     `json:"cluster"` // the system identifier: numbers mean nothing in another cluster
	LSN     string     `json:"lsn"`     // where its write-ahead log stood, and in which file
	Segment string     `json:"segment"`
	Bytes   int64      `json:"bytes"` // of all databases
	DBs     []censusDB `json:"dbs"`
}

type censusDB struct {
	OID    int64         `json:"oid"`
	Name   string        `json:"name"`
	Tables []censusTable `json:"tables"`
	// Children are the partitions of its tables, by number. Their rows count for the table; the
	// numbers tell a partition that was detached from a table of its own.
	Children []int64 `json:"children,omitempty"`
}

type censusTable struct {
	OID     int64   `json:"o"`
	Schema  string  `json:"s"`
	Name    string  `json:"n"`
	Files   []int64 `json:"f,omitempty"` // file numbers; of a partitioned table, its newest partitions'
	Bytes   int64   `json:"b,omitempty"`
	Rows    int64   `json:"r"`           // about; -1 when the statistics do not say
	Deleted int64   `json:"x,omitempty"` // rows ever deleted from it
	Hyper   bool    `json:"h,omitempty"` // TimescaleDB empties a chunk when it compresses it

	// What earlier rounds knew of it.
	Since int64 `json:"t,omitempty"` // first seen, Unix seconds
	Twice bool  `json:"w,omitempty"` // seen by at least two rounds
	Child bool  `json:"c,omitempty"` // it was a partition once
	Built int   `json:"m,omitempty"` // how often another table took its name and its rows …
	Last  int64 `json:"l,omitempty"` // … and when it last did
}

func (t censusTable) hasRows() bool { return t.Rows > 0 || t.Rows < 0 && t.Bytes > 0 }

// rebuilt: it is built anew over and over, as dbt does with its tables.
func (t censusTable) rebuilt(at time.Time) bool {
	return t.Built >= rebuiltOften && at.Unix()-t.Last < int64(rebuiltWithin.Seconds())
}

// anew: none of its files is the one from before. The table was dropped and made again, truncated, or
// written anew as a whole.
func (t censusTable) anew(was censusTable, same bool) bool {
	return !same || !slices.ContainsFunc(t.Files, func(f int64) bool { return slices.Contains(was.Files, f) })
}

// filling: a load goes on in its new file, and nobody has committed it yet. A few rows that failed leave
// some bytes behind too.
func (t censusTable) filling(was censusTable, same bool) bool {
	return t.Rows <= 0 && t.Bytes >= 1<<20 && t.Bytes*20 >= was.Bytes && t.anew(was, same)
}

// fewer rows than it had; the counts are estimates.
func (t censusTable) fewer(was censusTable) bool {
	return was.Rows > 0 && t.Rows >= 0 && t.Rows*10 < was.Rows*9
}

// censusHeadSQL is the state of the whole cluster, one line of JSON.
const censusHeadSQL = `select jsonb_build_object('recovering', pg_is_in_recovery(), 'at', to_char(clock_timestamp() at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
  'cluster', (select system_identifier::text from pg_control_system()),
  'lsn', case when pg_is_in_recovery() then '' else pg_current_wal_lsn()::text end,
  'segment', case when pg_is_in_recovery() then '' else pg_walfile_name(pg_current_wal_lsn()) end,
  'bytes', (select sum(pg_database_size(oid)) from pg_database where datconnlimit <> -2)::bigint)`

// censusTablesSQL is one database's tables, one line of JSON. Partitions and inheritance children
// (which is what TimescaleDB's chunks are) count for the table at the top. The size is the file's, not
// pg_relation_size, which would open the table. The row count is the statistics' own; after a crash,
// which forgets them, it is the planner's estimate with what was written since.
const censusTablesSQL = `with recursive up(oid, root) as (
    select c.oid, c.oid from pg_class c join pg_namespace n on n.oid = c.relnamespace
     where c.relkind in ('r', 'p') and n.nspname <> 'information_schema' and n.nspname !~ '^pg_'
       and not exists (select 1 from pg_inherits i where i.inhrelid = c.oid)
  union
    select i.inhrelid, up.root from up join pg_inherits i on i.inhparent = up.oid
), part as (
  select distinct on (c.oid) c.oid, up.root, c.relfilenode::bigint as file, c.relkind, n.nspname ~ '^_timescaledb' as hyper,
    case when c.relkind = 'p' then 0 else (pg_stat_file(pg_relation_filepath(c.oid), true)).size end as onfile,
    c.relpages, c.reltuples, pg_stat_get_live_tuples(c.oid) as live, pg_stat_get_tuples_inserted(c.oid) as ins, pg_stat_get_tuples_deleted(c.oid) as del,
    coalesce(pg_stat_get_last_vacuum_time(c.oid), pg_stat_get_last_autovacuum_time(c.oid), pg_stat_get_last_analyze_time(c.oid), pg_stat_get_last_autoanalyze_time(c.oid)) is not null as counted
  from up join pg_class c on c.oid = up.oid join pg_namespace n on n.oid = c.relnamespace
), sized as (
  select *, case when onfile = 0 then 0 else greatest(coalesce(onfile, 0), relpages::bigint * 8192) end as size from part
), said as (
  select *, case when size = 0 then 0
    when counted then live
    when reltuples > 0 or reltuples = 0 and relpages > 0 then greatest(reltuples::bigint + ins - del, live, 0)
    when ins = 0 and live = 0 then -1
    else live end as rows
  from sized
), tables as (
  select root, case when bool_or(rows > 0) then sum(greatest(rows, 0)) else min(rows) end::bigint as rows, sum(size)::bigint as size,
    sum(del)::bigint as del, bool_or(hyper) as hyper, (array_agg(file order by oid desc) filter (where file <> 0))[1:32] as files
  from said group by root
)
select jsonb_build_object('oid', (select oid::bigint from pg_database where datname = current_database()), 'name', current_database(),
  'tables', coalesce((select jsonb_agg(jsonb_strip_nulls(jsonb_build_object('o', c.oid::bigint, 's', n.nspname, 'n', c.relname, 'f', t.files, 'b', t.size, 'r', t.rows,
      'x', nullif(t.del, 0), 'h', nullif(t.hyper, false))) order by n.nspname, c.relname)
    from tables t join pg_class c on c.oid = t.root join pg_namespace n on n.oid = c.relnamespace
    where c.relpersistence = 'p' and n.nspname !~ '^_timescaledb' and n.nspname <> 'repack'
      and not exists (select 1 from pg_depend d where d.classid = 'pg_class'::regclass and d.objid = c.oid and d.refclassid = 'pg_extension'::regclass and d.deptype = 'e')), '[]'),
  'children', coalesce((select jsonb_agg(oid::bigint) from part where oid <> root), '[]'))`

// censusScript asks the cluster, then every database in it. A database that was just dropped, or one
// the server cannot open, ends the round without its last line: such a round says nothing.
const censusScript = `export PGPASSWORD="$POSTGRES_PASSWORD" PGCONNECT_TIMEOUT=10 PGAPPNAME=servera-census PGCLIENTENCODING=UTF8
export PGOPTIONS="-c statement_timeout=20000 -c lock_timeout=2000 -c default_transaction_read_only=on -c jit=off"
q() { PGDATABASE="$1" psql -h 127.0.0.1 -U "$POSTGRES_USER" -X -q -A -t -v ON_ERROR_STOP=1 -c "$2"; }
at=
for d in postgres "$POSTGRES_DB" template1; do
  names=$(q "$d" "select datname from pg_database where datallowconn and not datistemplate and datconnlimit <> -2 and datname !~ '[\\n\\r]' and datname !~ '^servera_back_' order by datname" 2>/dev/null) && { at=$d; break; }
done
[ -n "$at" ] || { echo "the database does not take connections" >&2; exit 1; }
q "$at" "$CENSUS_HEAD" || exit 1
printf '%s\n' "$names" | while IFS= read -r d; do
  [ -z "$d" ] || q "$d" "$CENSUS_TABLES" || exit 1
done || exit 1
echo '@@end'`

// takeCensus asks a running database. An error means that nothing is known, never that something is
// missing.
func (s *Server) takeCensus(ctx context.Context, t *dbTarget) (tableCensus, error) {
	if t.engine == "mysql" {
		return s.takeMySQLCensus(ctx, t, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, censusTimeout)
	defer cancel()
	res := &protocol.ExecCaptureResult{}
	if err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestExecCapture, protocol.ExecCaptureRequest{
		Container: workloadName(t.sv.Slug, t.dep.ID, 0), Cmd: []string{"sh", "-c", censusScript},
		Env: map[string]string{"CENSUS_HEAD": censusHeadSQL, "CENSUS_TABLES": censusTablesSQL}, MaxBytes: censusMaxBytes,
	}, nil, res); err != nil {
		return tableCensus{}, err
	}
	if res.ExitCode != 0 {
		return tableCensus{}, errors.New(psqlError(res.Stderr))
	}
	return parseCensus(res.Stdout, res.Truncated)
}

func parseCensus(out string, cut bool) (tableCensus, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if cut || len(lines) < 2 || lines[len(lines)-1] != "@@end" {
		return tableCensus{}, errors.New("the list of tables is not complete")
	}
	var head struct {
		tableCensus
		Recovering bool `json:"recovering"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &head); err != nil {
		return tableCensus{}, err
	}
	if head.Recovering {
		return tableCensus{}, errors.New("the database is recovering")
	}
	c := head.tableCensus
	for _, l := range lines[1 : len(lines)-1] {
		var db censusDB
		if err := json.Unmarshal([]byte(l), &db); err != nil {
			return tableCensus{}, err
		}
		c.DBs = append(c.DBs, db)
	}
	return c, nil
}

// ---- comparing two rounds -------------------------------------------------------------------------

// lostTable is a table whose rows are gone: with it, or out of it.
type lostTable struct {
	Database   string  `json:"database"`
	Schema     string  `json:"schema"`
	Name       string  `json:"name"`
	Rows       int64   `json:"rows"` // about; -1 when nobody counted
	Bytes      int64   `json:"bytes,omitempty"`
	Emptied    bool    `json:"emptied,omitempty"`
	DatabaseID int64   `json:"databaseId"`
	NoDatabase bool    `json:"noDatabase,omitempty"` // the whole database is gone
	Renewed    bool    `json:"renewed,omitempty"`    // … and another of its name is there
	Files      []int64 `json:"files,omitempty"`
	Since      int64   `json:"since,omitempty"` // when it was first seen
	// Went is when the log says it went, where that is known.
	Went time.Time `json:"went,omitzero"`
	// Unsure: it is the same table, only without its rows. The write-ahead log has to show that one
	// transaction took them.
	Unsure bool `json:"unsure,omitempty"`
	// Together: it has rows, but fewer, and so has every table beside it. They are lost when the log shows
	// one transaction that took them all: a reset that seeds.
	Together bool `json:"together,omitempty"`
	// Empty: it never had rows, and went with those that did. It is no loss, and comes back with them.
	Empty bool `json:"empty,omitempty"`

	filling   bool // there are rows in its new file that nobody has committed yet
	uncounted bool // … or committed, but not counted
}

func (l lostTable) key() string {
	return strconv.FormatInt(l.DatabaseID, 10) + "\x00" + l.Schema + "\x00" + l.Name
}

// db finds the same database in another round: by number, or by name when it was dropped and created
// again.
func (c tableCensus) db(want censusDB) *censusDB {
	for i := range c.DBs {
		if c.DBs[i].OID == want.OID {
			return &c.DBs[i]
		}
	}
	for i := range c.DBs {
		if c.DBs[i].Name == want.Name {
			return &c.DBs[i]
		}
	}
	return nil
}

// tableIndex finds a table of an earlier round: by number, so that a renamed one is found, or by name.
type tableIndex struct {
	sameDB bool
	byOID  map[int64]*censusTable
	byName map[[2]string]*censusTable
}

func (d *censusDB) index(was censusDB) tableIndex {
	ix := tableIndex{byOID: map[int64]*censusTable{}, byName: map[[2]string]*censusTable{}}
	if d == nil {
		return ix
	}
	ix.sameDB = d.OID == was.OID
	for i := range d.Tables {
		ix.byOID[d.Tables[i].OID] = &d.Tables[i]
		ix.byName[[2]string{d.Tables[i].Schema, d.Tables[i].Name}] = &d.Tables[i]
	}
	return ix
}

func (ix tableIndex) find(want censusTable) (t *censusTable, same bool) {
	if ix.sameDB {
		if t := ix.byOID[want.OID]; t != nil {
			return t, true
		}
	}
	return ix.byName[[2]string{want.Schema, want.Name}], false
}

// emptied: the table is there and the rows it had are not. A few new ones can be: whoever writes to it
// goes on writing.
func emptied(was, now censusTable, same bool) bool {
	switch {
	case was.Hyper || !was.Twice || now.Rows > 0 && now.Rows*10 >= was.Rows:
		return false
	case now.Rows < 0 && now.Bytes > 0:
		return now.anew(was, same) // it is being filled, or a crash took the counts
	case !same:
		return true
	case was.Rows >= 0 && was.Rows < emptiedFrom:
		return false
	}
	// With its own file it was not truncated: rows were deleted. Where more were deleted before than are
	// there now, rows come and go, and that says nothing.
	return !slices.Equal(was.Files, now.Files) || was.Rows < 0 || was.Deleted < was.Rows
}

// migrationLog are the tables a migration tool keeps for itself. That one of them stayed does not mean
// that anything stayed.
var migrationLog = regexp.MustCompile(`(?i)migration|^(databasechangelog(lock)?|flyway_schema_history|alembic_version|goose_db_version|ar_internal_metadata|sequelizemeta|atlas_schema_revisions|refinery_schema_history|phinxlog)$`)

// missingTables are the tables that had rows in was and do not have them in now. everything: no table
// with rows stayed, in any database.
func missingTables(was, now tableCensus) (lost []lostTable, everything bool) {
	stayed := false
	for _, db := range was.DBs {
		cur := now.db(db)
		ix := cur.index(db)
		children := map[int64]bool{}
		if ix.sameDB {
			for _, c := range cur.Children {
				children[c] = true
			}
		}
		type candidate struct {
			was   censusTable
			lost  lostTable
			same  bool
			alone bool // it is lost whatever became of the others
		}
		// What became of a schema: its tables, how many of them are new, and the rows of all.
		type schema struct {
			lost      bool
			all, anew int
			had, has  int64
		}
		var found []candidate
		var gone, stays []censusTable
		schemas := map[string]*schema{}
		for _, t := range db.Tables {
			if !t.hasRows() {
				continue
			}
			l := lostTable{Database: db.Name, Schema: t.Schema, Name: t.Name, Rows: t.Rows, Bytes: t.Bytes, DatabaseID: db.OID,
				NoDatabase: cur == nil, Renewed: cur != nil && !ix.sameDB, Files: t.Files, Since: t.Since}
			c, same := ix.find(t)
			if c == nil && (t.Child || !t.Twice || children[t.OID]) {
				continue // a partition that was let go, a table that came and went, one attached to another
			}
			sc := schemas[t.Schema]
			if sc == nil {
				sc = &schema{}
				schemas[t.Schema] = sc
			}
			sc.all++
			alone := true
			switch {
			case c == nil:
				gone = append(gone, t)
			case emptied(t, *c, same):
				l.Emptied, l.Unsure = true, same
				l.uncounted = c.Rows < 0
				l.filling = c.filling(t, same)
				alone = same || !t.rebuilt(now.At)
			case t.Twice && c.anew(t, same) && c.fewer(t):
				l.Emptied, alone = true, false
			case c.hasRows():
				stays = append(stays, t)
				stayed = stayed || !migrationLog.MatchString(t.Name)
			}
			if c == nil || c.anew(t, same) {
				sc.anew++
			}
			sc.had += max(t.Rows, 0)
			switch {
			case l.uncounted:
				sc.has += t.Rows
			case c != nil:
				sc.has += max(c.Rows, 0)
			}
			if c == nil || l.Emptied {
				found = append(found, candidate{t, l, same, alone})
			}
		}
		family := datedFamilies(stays, gone)
		passed := func(c candidate) bool {
			return shortLived(c.was, stays, was.At) || !c.lost.Emptied && family.rotated(c.was)
		}
		for _, c := range found {
			if c.alone && !c.lost.uncounted && !passed(c) {
				schemas[c.lost.Schema].lost = true
			}
		}
		for _, c := range found {
			switch sc := schemas[c.lost.Schema]; {
			case passed(c):
			case c.alone, sc.lost && !c.same && !c.was.rebuilt(now.At):
				// Beside tables that went, one with fewer rows is one of them: whoever writes to it has begun again.
				lost = append(lost, c.lost)
			case !sc.lost && sc.all > 1 && sc.anew == sc.all && sc.has*10 < sc.had*9 && !c.was.rebuilt(now.At):
				c.lost.Together = sc.has*10 >= sc.had // with next to nothing left, the log need not prove it
				lost = append(lost, c.lost)
			default:
				stayed = true
			}
		}
	}
	return lost, len(lost) > 0 && !stayed
}

// shortLived: a table that lived for less than an hour beside older ones was made to be thrown away: a
// nightly job's staging table. In a new database everything is young, and nothing is passing.
func shortLived(t censusTable, stays []censusTable, at time.Time) bool {
	hour := int64(passingFor.Seconds())
	return at.Unix()-t.Since < hour && slices.ContainsFunc(stays, func(o censusTable) bool { return t.Since-o.Since >= hour })
}

// emptyOnes are the tables without rows that went from the same databases: whoever wants the others back
// wants these too.
func emptyOnes(was, now tableCensus, lost []lostTable) (out []lostTable) {
	for _, db := range was.DBs {
		if !slices.ContainsFunc(lost, func(l lostTable) bool { return l.DatabaseID == db.OID }) {
			continue
		}
		cur := now.db(db)
		ix := cur.index(db)
		for _, t := range db.Tables {
			if t.hasRows() || t.Child {
				continue
			}
			if c, _ := ix.find(t); c == nil && (cur == nil || !ix.sameDB || !slices.Contains(cur.Children, t.OID)) {
				out = append(out, lostTable{Database: db.Name, Schema: t.Schema, Name: t.Name, DatabaseID: db.OID, NoDatabase: cur == nil, Renewed: cur != nil && !ix.sameDB, Files: t.Files, Since: t.Since, Empty: true})
			}
		}
	}
	return out
}

var digitRuns = regexp.MustCompile(`\d+`)

// datedName splits a name with a date or a running number in it (at least four digits) into what
// stays the same and the numbers.
func datedName(name string) (stem string, at []int64) {
	digits := 0
	stem = digitRuns.ReplaceAllStringFunc(name, func(run string) string {
		digits += len(run)
		n, _ := strconv.ParseInt(run, 10, 64)
		at = append(at, n)
		return "#"
	})
	if digits < 4 {
		return "", nil
	}
	return stem, at
}

// datedTables are tables rotated by date without partitions: events_2026_10 goes while events_2026_11
// stays. Of such a family the oldest go; when a newer one went with them, somebody dropped them.
type datedTables map[[2]string]*struct{ oldestStaying, newestGone []int64 }

func datedFamilies(stays, gone []censusTable) datedTables {
	out := datedTables{}
	for _, t := range stays {
		stem, at := datedName(t.Name)
		if stem == "" {
			continue
		}
		f := out[[2]string{t.Schema, stem}]
		if f == nil {
			f = &struct{ oldestStaying, newestGone []int64 }{}
			out[[2]string{t.Schema, stem}] = f
		}
		if f.oldestStaying == nil || slices.Compare(at, f.oldestStaying) < 0 {
			f.oldestStaying = at
		}
	}
	for _, t := range gone {
		if stem, at := datedName(t.Name); stem != "" {
			if f := out[[2]string{t.Schema, stem}]; f != nil && slices.Compare(at, f.newestGone) > 0 {
				f.newestGone = at
			}
		}
	}
	return out
}

func (d datedTables) rotated(t censusTable) bool {
	stem, _ := datedName(t.Name)
	f := d[[2]string{t.Schema, stem}]
	return stem != "" && f != nil && slices.Compare(f.newestGone, f.oldestStaying) < 0
}

// carry gives now what the rounds before it knew of its tables. Those in lost start over.
func (now *tableCensus) carry(was tableCensus, lost []lostTable) {
	start := map[string]bool{}
	for _, l := range lost {
		start[l.key()] = true
	}
	for i := range now.DBs {
		db := &now.DBs[i]
		old := was.db(*db)
		ix := old.index(*db)
		children := map[int64]bool{}
		if ix.sameDB {
			for _, c := range old.Children {
				children[c] = true
			}
		}
		for j := range db.Tables {
			t := &db.Tables[j]
			t.Since, t.Child = now.At.Unix(), children[t.OID]
			b, same := ix.find(*t)
			if b == nil {
				continue
			}
			if start[(lostTable{DatabaseID: old.OID, Schema: b.Schema, Name: b.Name}).key()] {
				t.Since, t.Twice = b.Since, same
				continue
			}
			t.Since, t.Twice, t.Child = b.Since, true, t.Child || b.Child
			if t.Built, t.Last = b.Built, b.Last; !same && b.hasRows() {
				t.Built, t.Last = b.Built+1, now.At.Unix()
			}
		}
	}
}

// begin marks the first list of a cluster: nothing is known from before it.
func (now *tableCensus) begin() {
	for i := range now.DBs {
		for j := range now.DBs[i].Tables {
			now.DBs[i].Tables[j].Since = now.At.Unix()
		}
	}
}

// recall gives tables that are there again since this round the age they had before they were lost.
// Otherwise those that were brought back would be taken for passing ones when they go once more.
func (now *tableCensus) recall(before []lostTable) {
	since := map[[3]string]int64{}
	for _, l := range before {
		if at, ok := since[[3]string{l.Database, l.Schema, l.Name}]; l.Since > 0 && (!ok || l.Since < at) {
			since[[3]string{l.Database, l.Schema, l.Name}] = l.Since
		}
	}
	for i := range now.DBs {
		for j := range now.DBs[i].Tables {
			t := &now.DBs[i].Tables[j]
			if at, ok := since[[3]string{now.DBs[i].Name, t.Schema, t.Name}]; ok {
				t.Since = min(t.Since, at)
			}
		}
	}
}

// hasNew: some table was not there before this round.
func (now *tableCensus) hasNew() bool {
	return slices.ContainsFunc(now.DBs, func(d censusDB) bool {
		return slices.ContainsFunc(d.Tables, func(t censusTable) bool { return t.Since == now.At.Unix() })
	})
}

// verdict is what a round changes.
type verdict struct {
	keep       *tableCensus // the list the next round is compared with; nil: the one before
	doubt      *tableCensus // tables are missing from this round: the next one decides
	doubtSince time.Time    // when something was first missing
	lost       []lostTable
	lostSince  time.Time // when they were first missing
	everything bool
}

// weigh compares a round with the last list that was complete and with the doubtful round after it.
// A table is lost when both rounds miss it. While more go missing, one more round is waited for: what a
// migration drops one after the other belongs together. A table that is being filled is waited for longer.
func weigh(was tableCensus, doubt *tableCensus, doubtSince time.Time, now tableCensus) verdict {
	missing, everything := missingTables(was, now)
	if len(missing) == 0 {
		now.carry(was, nil)
		return verdict{keep: &now}
	}
	if doubt == nil {
		return verdict{doubt: &now, doubtSince: now.At}
	}
	before, _ := missingTables(was, *doubt)
	had := map[string]bool{}
	for _, l := range before {
		had[l.key()] = true
	}
	var both []lostTable
	for _, l := range missing {
		if had[l.key()] {
			both = append(both, l)
		}
	}
	waited := now.At.Sub(doubtSince)
	switch {
	case len(both) == 0:
		return verdict{doubt: &now, doubtSince: now.At}
	case len(both) < len(missing) && waited < censusSettle,
		waited < fillingFor && !slices.ContainsFunc(both, func(l lostTable) bool { return !l.filling }):
		return verdict{doubt: &now, doubtSince: doubtSince}
	}
	v := verdict{keep: &now, lostSince: doubtSince, everything: everything}
	if len(both) < len(missing) { // the others are for the next round to decide
		v.keep, v.doubt, v.doubtSince = doubt, &now, now.At
	}
	v.lost = slices.DeleteFunc(both, func(l lostTable) bool { return l.uncounted })
	if len(v.lost) == 0 {
		v.keep.carry(was, nil)
	}
	return v
}

// ---- keeping the lists -------------------------------------------------------------------------------

type censusRow struct {
	since  time.Time // a doubtful one: when something was first missing, by the database's clock
	stored time.Time // by Servera's own
	list   tableCensus
}

// lastCensus is the last complete list of a database and the doubtful round after it, if there is one.
func (s *Store) lastCensus(ctx context.Context, service, env uuid.UUID) (good, doubt *censusRow, err error) {
	rows, err := s.db.Query(ctx, `SELECT doubtful, since, stored_at, head, tables FROM table_census WHERE service_id=$1 AND environment_id=$2`, service, env)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r censusRow
		var doubtful bool
		var head, tables []byte
		if err := rows.Scan(&doubtful, &r.since, &r.stored, &head, &tables); err != nil {
			return nil, nil, err
		}
		if err := errors.Join(json.Unmarshal(head, &r.list), json.Unmarshal(tables, &r.list.DBs)); err != nil {
			return nil, nil, err
		}
		if doubtful {
			doubt = &r
		} else {
			good = &r
		}
	}
	return good, doubt, rows.Err()
}

// keepCensus stores what a round changed; was is the last complete list.
func (s *Store) keepCensus(ctx context.Context, tx pgx.Tx, service, env uuid.UUID, was *censusRow, v verdict) error {
	put := func(list *tableCensus, since time.Time, doubtful bool) error {
		if list == nil {
			return nil
		}
		head := *list
		head.DBs = nil
		h, err := json.Marshal(head)
		if err != nil {
			return err
		}
		if !doubtful && was != nil && reflect.DeepEqual(was.list.DBs, list.DBs) {
			_, err := tx.Exec(ctx, `UPDATE table_census SET since=$3, stored_at=now(), head=$4 WHERE service_id=$1 AND environment_id=$2 AND NOT doubtful`, service, env, since, h)
			return err
		}
		tables, err := json.Marshal(list.DBs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO table_census (service_id, environment_id, doubtful, since, head, tables) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (service_id, environment_id, doubtful) DO UPDATE SET since=excluded.since, stored_at=now(), head=excluded.head, tables=excluded.tables`,
			service, env, doubtful, since, h, tables)
		return err
	}
	if v.doubt == nil {
		if _, err := tx.Exec(ctx, `DELETE FROM table_census WHERE service_id=$1 AND environment_id=$2 AND doubtful`, service, env); err != nil {
			return err
		}
	}
	if v.keep != nil {
		if err := put(v.keep, v.keep.At, false); err != nil {
			return err
		}
	}
	return put(v.doubt, v.doubtSince, true)
}

// censusHeld says whether Servera itself is writing the database anew, and whether it did since the
// given time.
func (s *Store) censusHeld(ctx context.Context, service, env uuid.UUID, since time.Time) (now, been bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT until > now(), until > $3 FROM table_census_holds WHERE service_id=$1 AND environment_id=$2`, service, env, since).Scan(&now, &been)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return now, been, err
}

// holdCensus keeps a database from being compared while Servera writes it anew: a restore, an import,
// a rebuild. What is there afterwards is where the next comparison starts. Call the function it returns
// when that is done; after a server that stopped in the middle, recoverLosses lets go.
func (s *Server) holdCensus(ctx context.Context, service, env uuid.UUID) (release func()) {
	set := func(ctx context.Context, d time.Duration) {
		if _, err := s.store.db.Exec(ctx, `INSERT INTO table_census_holds (service_id, environment_id, until) VALUES ($1, $2, now() + make_interval(secs => $3))
			ON CONFLICT (service_id, environment_id) DO UPDATE SET since=now(), until=excluded.until`, service, env, d.Seconds()); err != nil {
			s.log.Warn("table census: hold", "err", err)
		}
	}
	key := [2]uuid.UUID{service, env}
	censusHolds.Lock()
	defer censusHolds.Unlock()
	censusHolds.n[key]++
	set(ctx, 12*time.Hour)
	return func() {
		censusHolds.Lock()
		defer censusHolds.Unlock()
		if censusHolds.n[key]--; censusHolds.n[key] <= 0 { // the last of those that write to it
			delete(censusHolds.n, key)
			set(context.WithoutCancel(ctx), 0)
		}
	}
}

var censusHolds = struct {
	sync.Mutex
	n map[[2]uuid.UUID]int
}{n: map[[2]uuid.UUID]int{}}
