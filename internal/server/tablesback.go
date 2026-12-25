package server

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// Bringing lost tables back into the live database (ADR 0107). The copy is the same files as the live
// database was, so what is missing is found by number: whatever the copy has and the live one does not,
// as far as it has to do with the tables that went. pg_dump writes it, one transaction takes it, and the
// rows are counted on both sides before that commits.

//go:embed tablesback.sh
var backScript string

const (
	backCreate = "create"
	backFill   = "fill"
	backSkip   = "skip"
	backDone   = "done" // only in what is stored while MySQL is at work: its database is done

	backLimit    = 6 * time.Hour
	backPiece    = 96 << 10 // what one environment variable carries; Linux takes 128 KB
	backMaxBytes = 32 << 20 // the description of a database with some ten thousand tables
)

// BackPlan is what bringing the tables back would do.
type BackPlan struct {
	Tables []BackTable  `json:"tables" nullable:"false"`
	Others []BackObject `json:"others" nullable:"false" description:"What went with the tables or is needed by them and comes back too: views, types, functions, keys and triggers of tables that stayed."`
	Bytes  int64        `json:"bytes" description:"How much is copied, indexes included."`
	// Problem is why it cannot be done now, a sentence; missing when it can.
	Problem string `json:"problem,omitempty"`

	steps []backStep
}

// BackTable is one table of the plan.
type BackTable struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Action   string `json:"action" enum:"create,fill,skip" description:"create: it is not there. fill: it is there and empty. skip: it is left alone, see why."`
	Why      string `json:"why,omitempty"`
	Bytes    int64  `json:"bytes"`
}

// BackObject is something else that comes back.
type BackObject struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// backStep is the work in one database: what the script is told.
type backStep struct {
	database string
	whole    bool              // the database itself is gone
	values   map[string]string // packed
	contents string
	tables   []string // created or filled, to look for afterwards
}

// ---- reading a dump's table of contents ----------------------------------------------------------

// tocEntry is one entry of a dump, as pg_restore -l -v lists it.
type tocEntry struct {
	id         int
	class, oid int64 // the object it makes; zero for what belongs to other entries (rights, comments)
	text       string
	deps       []int
}

var tocLine = regexp.MustCompile(`^(\d+); (\d+) (\d+) (.*)$`)

func parseTOC(listing string) (entries []tocEntry) {
	for _, line := range strings.Split(listing, "\n") {
		if deps, ok := strings.CutPrefix(line, ";\tdepends on: "); ok && len(entries) > 0 {
			for _, d := range strings.Fields(deps) {
				n, _ := strconv.Atoi(d)
				if e := &entries[len(entries)-1]; !slices.Contains(e.deps, n) {
					e.deps = append(e.deps, n)
				}
			}
			continue
		}
		if m := tocLine.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			class, _ := strconv.ParseInt(m[2], 10, 64)
			oid, _ := strconv.ParseInt(m[3], 10, 64)
			if class == 0 {
				oid = 0
			}
			entries = append(entries, tocEntry{id: id, class: class, oid: oid, text: m[4]})
		}
	}
	return entries
}

// tocSum identifies a table of contents: the script checks that it works with the one planned from.
func tocSum(listing string) string {
	h := sha256.New()
	for _, line := range strings.Split(strings.TrimSuffix(listing, "\n"), "\n") {
		if !strings.HasPrefix(line, ";") {
			h.Write([]byte(line + "\n"))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// notTheirs are entries that are not the tables' own business.
var notTheirs = regexp.MustCompile(`^(DATABASE|ENCODING|STDSTRINGS|SEARCHPATH|EVENT TRIGGER|SUBSCRIPTION|PUBLICATION|PROCEDURAL LANGUAGE)\b`)

// ---- what a database has ---------------------------------------------------------------------------

type backSide struct {
	OID       int64         `json:"oid"` // the database's number
	Objects   []backObject  `json:"objects"`
	Tables    []backTableAt `json:"tables"`
	Schemas   []backSchema  `json:"schemas"`
	Keys      []backKey     `json:"keys"`
	Sequences []backSeq     `json:"sequences"`
	Views     []backView    `json:"views"` // materialized ones that have rows
}

// backObject is a database object, found by number in one database and by identity across two.
type backObject struct {
	Class    int64  `json:"c"`
	OID      int64  `json:"o"`
	Kind     string `json:"k"`
	Schema   string `json:"s"`
	Identity string `json:"i"`
}

type backTableAt struct {
	OID    int64  `json:"o"`
	Root   int64  `json:"r"` // the table it is a partition of, or itself
	Schema string `json:"s"`
	Name   string `json:"n"`
	Data   bool   `json:"d"` // it holds rows itself: not the top of a partitioned table
	Bytes  int64  `json:"b"`
	Hyper  bool   `json:"h"`
	Ext    bool   `json:"x"` // an extension's own
}

type backSchema struct {
	Name   string   `json:"n"`
	OID    int64    `json:"o"`
	Owner  string   `json:"w"` // quoted
	Grants []string `json:"g"`
}

type backKey struct { // a foreign key
	OID   int64  `json:"o"`
	From  int64  `json:"a"`
	To    int64  `json:"b"`
	Table string `json:"t"` // quoted
	Name  string `json:"n"`
	Def   string `json:"d"`
}

type backSeq struct {
	OID    int64  `json:"o"`
	Table  int64  `json:"t"` // the table whose column takes its numbers from it
	Schema string `json:"s"`
	Name   string `json:"n"`
}

type backView struct {
	OID    int64  `json:"o"`
	Schema string `json:"s"`
	Name   string `json:"n"`
}

func (b backSide) table(schema, name string) *backTableAt {
	i := slices.IndexFunc(b.Tables, func(t backTableAt) bool { return t.Schema == schema && t.Name == name })
	if i < 0 {
		return nil
	}
	return &b.Tables[i]
}

// backSideSQL lists what a dump can write, by the numbers its table of contents uses.
const backSideSQL = `with recursive ns as (select oid, nspname, nspowner, nspacl from pg_namespace where nspname !~ '^pg_' and nspname <> 'information_schema'),
rel as (select c.* from pg_class c join ns on ns.oid = c.relnamespace where c.relpersistence <> 't'),
o(classid, objid, home) as (
  select 'pg_namespace'::regclass::oid, oid, nspname from ns
  union all select 'pg_class'::regclass, oid, null from rel
  union all select 'pg_type'::regclass, t.oid, null from pg_type t join ns on ns.oid = t.typnamespace where t.typtype in ('e', 'd', 'r', 'm')
    or t.typtype = 'c' and exists (select 1 from rel where rel.oid = t.typrelid and rel.relkind = 'c') or t.typtype = 'b' and t.typcategory <> 'A'
  union all select 'pg_proc'::regclass, p.oid, null from pg_proc p join ns on ns.oid = p.pronamespace
  union all select 'pg_constraint'::regclass, c.oid, null from pg_constraint c join ns on ns.oid = c.connamespace
  union all select 'pg_trigger'::regclass, t.oid, null from pg_trigger t join rel on rel.oid = t.tgrelid where not t.tgisinternal
  union all select 'pg_rewrite'::regclass, r.oid, null from pg_rewrite r join rel on rel.oid = r.ev_class where r.rulename <> '_RETURN'
  union all select 'pg_policy'::regclass, p.oid, null from pg_policy p join rel on rel.oid = p.polrelid
  union all select 'pg_attrdef'::regclass, d.oid, null from pg_attrdef d join rel on rel.oid = d.adrelid
  union all select 'pg_statistic_ext'::regclass, s.oid, null from pg_statistic_ext s join ns on ns.oid = s.stxnamespace
  union all select 'pg_extension'::regclass, e.oid, ns.nspname from pg_extension e left join ns on ns.oid = e.extnamespace
  union all select 'pg_default_acl'::regclass, d.oid, ns.nspname from pg_default_acl d left join ns on ns.oid = d.defaclnamespace
  union all select 'pg_operator'::regclass, x.oid, null from pg_operator x join ns on ns.oid = x.oprnamespace
  union all select 'pg_opclass'::regclass, x.oid, null from pg_opclass x join ns on ns.oid = x.opcnamespace
  union all select 'pg_opfamily'::regclass, x.oid, null from pg_opfamily x join ns on ns.oid = x.opfnamespace
  union all select 'pg_collation'::regclass, x.oid, null from pg_collation x join ns on ns.oid = x.collnamespace
  union all select 'pg_ts_config'::regclass, x.oid, null from pg_ts_config x join ns on ns.oid = x.cfgnamespace
  union all select 'pg_ts_dict'::regclass, x.oid, null from pg_ts_dict x join ns on ns.oid = x.dictnamespace
  union all select 'pg_publication'::regclass, x.oid, null from pg_publication x
  union all select 'pg_publication_rel'::regclass, x.oid, null from pg_publication_rel x
  union all select 'pg_publication_namespace'::regclass, x.oid, ns.nspname from pg_publication_namespace x join ns on ns.oid = x.pnnspid
  union all select 'pg_cast'::regclass, x.oid, null from pg_cast x where x.oid >= 16384
  union all select 'pg_foreign_server'::regclass, x.oid, null from pg_foreign_server x
  union all select 'pg_user_mapping'::regclass, x.oid, null from pg_user_mapping x
), up(oid, root) as (
  select oid, oid from rel where relkind in ('r', 'p') and not exists (select 1 from pg_inherits i where i.inhrelid = rel.oid)
  union select i.inhrelid, up.root from up join pg_inherits i on i.inhparent = up.oid
), seq as (
  select distinct s.oid, coalesce(own.refobjid, def.adrelid) as tab, s.relnamespace, s.relname from rel s
    left join pg_depend own on own.classid = 'pg_class'::regclass and own.objid = s.oid and own.refclassid = 'pg_class'::regclass and own.refobjsubid > 0 and own.deptype in ('a', 'i')
    left join pg_depend used on used.refclassid = 'pg_class'::regclass and used.refobjid = s.oid and used.classid = 'pg_attrdef'::regclass
    left join pg_attrdef def on def.oid = used.objid
  where s.relkind = 'S' and coalesce(own.refobjid, def.adrelid) is not null
)
select jsonb_build_object('oid', (select oid::bigint from pg_database where datname = current_database()),
  'objects', (select coalesce(jsonb_agg(jsonb_build_object('c', o.classid::bigint, 'o', o.objid::bigint, 'k', i.type, 's', coalesce(o.home, i.schema, ''), 'i', i.identity)), '[]')
    from o, lateral pg_identify_object(o.classid, o.objid, 0) i where i.identity is not null),
  'tables', (select coalesce(jsonb_agg(jsonb_build_object('o', c.oid::bigint, 'r', up.root::bigint, 's', n.nspname, 'n', c.relname, 'd', c.relkind = 'r', 'b', pg_total_relation_size(c.oid),
      'h', n.nspname ~ '^_timescaledb', 'x', exists (select 1 from pg_depend d where d.classid = 'pg_class'::regclass and d.objid = c.oid and d.deptype = 'e'))), '[]')
    from up join pg_class c on c.oid = up.oid join pg_namespace n on n.oid = c.relnamespace),
  'schemas', (select coalesce(jsonb_agg(jsonb_build_object('n', nspname, 'o', oid::bigint, 'w', quote_ident(pg_get_userbyid(nspowner)), 'g', (
      select coalesce(jsonb_agg(format('GRANT %s ON SCHEMA %I TO %s', a.privilege_type, nspname, case when a.grantee = 0 then 'PUBLIC' else quote_ident(pg_get_userbyid(a.grantee)) end)), '[]')
      from aclexplode(nspacl) a where a.grantee <> nspowner))), '[]') from ns),
  'keys', (select coalesce(jsonb_agg(jsonb_build_object('o', c.oid::bigint, 'a', c.conrelid::bigint, 'b', c.confrelid::bigint, 't', c.conrelid::regclass::text, 'n', c.conname, 'd', pg_get_constraintdef(c.oid))), '[]')
    from pg_constraint c join rel on rel.oid = c.conrelid where c.contype = 'f' and c.conparentid = 0),
  'sequences', (select coalesce(jsonb_agg(jsonb_build_object('o', seq.oid::bigint, 't', seq.tab::bigint, 's', n.nspname, 'n', seq.relname)), '[]') from seq join pg_namespace n on n.oid = seq.relnamespace),
  'views', (select coalesce(jsonb_agg(jsonb_build_object('o', c.oid::bigint, 's', n.nspname, 'n', c.relname)), '[]') from rel c join pg_namespace n on n.oid = c.relnamespace where c.relkind = 'm' and c.relispopulated))`

// backSideScript prints that, and for the copy the table of contents of its dump after it.
const backSideScript = `export PGPASSWORD="$POSTGRES_PASSWORD" PGHOST=127.0.0.1 PGUSER="$POSTGRES_USER" PGDATABASE="$BACK_DATABASE" PGCONNECT_TIMEOUT=10 PGCLIENTENCODING=UTF8 PGAPPNAME=servera-bring-back
export PGOPTIONS="-c search_path= -c statement_timeout=120000 -c lock_timeout=5000 -c jit=off -c default_transaction_read_only=on"
psql -X -q -A -t -v ON_ERROR_STOP=1 -c "$BACK_SQL" || exit 1
[ -z "$BACK_LIST" ] || pg_dump -Fc -s --lock-wait-timeout=5000 | pg_restore -l -v`

func (s *Server) backRead(ctx context.Context, t *dbTarget, database, sql string, list bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	env := map[string]string{"BACK_DATABASE": database, "BACK_SQL": sql, "BACK_LIST": ""}
	if list {
		env["BACK_LIST"] = "1"
	}
	res := &protocol.ExecCaptureResult{}
	if err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestExecCapture, protocol.ExecCaptureRequest{
		Container: workloadName(t.sv.Slug, t.dep.ID, 0), Cmd: []string{"sh", "-c", backSideScript}, Env: env, MaxBytes: backMaxBytes,
	}, nil, res); err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errors.New(psqlError(res.Stderr))
	}
	if res.Truncated {
		return "", errors.New("it has too many tables")
	}
	return res.Stdout, nil
}

func (s *Server) readBackSide(ctx context.Context, t *dbTarget, database string, list bool) (side backSide, listing string, err error) {
	out, err := s.backRead(ctx, t, database, backSideSQL, list)
	if err != nil {
		return side, "", err
	}
	first, rest, _ := strings.Cut(out, "\n")
	return side, rest, json.Unmarshal([]byte(first), &side)
}

// ---- choosing -----------------------------------------------------------------------------------------

type objectNumber struct{ class, oid int64 }

// chooseEntries picks the entries of the copy's dump that bring the wanted tables back, in the dump's
// own order: the tables, what they need and does not exist now, and what went with them. lostSchemas
// are the schemas that were dropped as a whole: of those, everything that is missing. A table that is
// missing for another reason is not brought back only because a view reads it.
func chooseEntries(entries []tocEntry, copied, live backSide, wanted map[int64]bool, lostSchemas map[string]bool) []tocEntry {
	inCopy := copied.numbers()
	byName := map[string]bool{}
	for _, o := range live.Objects {
		byName[o.Kind+"\x00"+o.Identity] = true
	}
	byNumber := map[objectNumber]bool{}
	if live.OID == copied.OID {
		for _, o := range live.Objects {
			byNumber[objectNumber{o.Class, o.OID}] = true
		}
	}
	byID, usedBy := map[int]int{}, map[int][]int{}
	for i, e := range entries {
		byID[e.id] = i
		for _, d := range e.deps {
			usedBy[d] = append(usedBy[d], e.id)
		}
	}
	// there: the live database has it, under any name, or another of its name. blocked: it does not, and
	// it is not ours to make. A table that is missing and not wanted is blocked for those that use it.
	const there, blocked, missing = 0, 1, 2
	state := func(e tocEntry) int {
		o, known := inCopy[objectNumber{e.class, e.oid}]
		switch {
		case e.class == 0:
			if notTheirs.MatchString(e.text) && !strings.HasPrefix(e.text, "PUBLICATION TABLE") {
				return there
			}
			return missing // it comes with what it belongs to
		case !known || o.Kind == "schema" || byName[o.Kind+"\x00"+o.Identity] || byNumber[objectNumber{e.class, e.oid}]:
			return there
		case notTheirs.MatchString(e.text) && !strings.HasPrefix(e.text, "PUBLICATION TABLE"):
			return blocked
		}
		return missing
	}
	isTable := func(e tocEntry) bool {
		switch inCopy[objectNumber{e.class, e.oid}].Kind {
		case "table", "partitioned table", "foreign table":
			return true
		}
		return false
	}
	chosen := map[int]bool{}
	// closure is an entry with everything missing that it needs; ok is false when something of that
	// cannot be had. tables: whether it may bring tables that nobody asked for.
	closure := func(id int, tables bool) (all []int, ok bool) {
		seen, queue := map[int]bool{id: true}, []int{id}
		for len(queue) > 0 {
			at := queue[0]
			queue = queue[1:]
			i, known := byID[at]
			if !known || chosen[at] {
				continue
			}
			switch e := entries[i]; state(e) {
			case there:
				continue
			case blocked:
				return nil, false
			case missing:
				if at != id && !tables && isTable(e) && !wanted[e.oid] {
					return nil, false
				}
				all = append(all, at)
				for _, d := range e.deps {
					if !seen[d] {
						seen[d] = true
						queue = append(queue, d)
					}
				}
			}
		}
		return all, true
	}
	var grown []int
	take := func(id int, tables bool) {
		if all, ok := closure(id, tables); ok {
			for _, n := range all {
				chosen[n] = true
			}
			grown = append(grown, all...)
		}
	}
	for _, e := range entries {
		if o, ok := inCopy[objectNumber{e.class, e.oid}]; ok && e.class != 0 && (wanted[e.oid] && isTable(e) || lostSchemas[o.Schema]) {
			take(e.id, true)
		}
	}
	for len(grown) > 0 {
		id := grown[0]
		grown = grown[1:]
		for _, u := range usedBy[id] {
			if !chosen[u] {
				take(u, false)
			}
		}
	}
	var out []tocEntry
	for _, e := range entries {
		if chosen[e.id] {
			out = append(out, e)
		}
	}
	return out
}

func (b backSide) numbers() map[objectNumber]backObject {
	m := make(map[objectNumber]backObject, len(b.Objects))
	for _, o := range b.Objects {
		m[objectNumber{o.Class, o.OID}] = o
	}
	return m
}

// backInput is all that is known of one database before anything is decided.
type backInput struct {
	name        string
	tables      []lostTable // that went from it, the empty ones too
	there, here backSide    // the copy's, the live one's
	listing     string
	full        map[[2]string]bool   // the live database's tables of these names: whether they have rows
	unfit       map[[2]string]string // … and why the rows do not fit into one, when they do not
}

// decide works out what is made, what is filled and what is left alone, and the SQL around the dump.
func (in backInput) decide() (tables []BackTable, others []BackObject, step *backStep) {
	created, filled := map[int64]bool{}, map[int64]bool{} // by the copy's numbers
	var work []backTableAt
	seen := map[int64]bool{}
	consider := func(schema, name string, quiet bool) {
		c := in.there.table(schema, name)
		if c != nil && seen[c.OID] {
			return
		}
		add := func(action, why string, bytes int64) {
			if action == backSkip && quiet {
				return
			}
			tables = append(tables, BackTable{Database: in.name, Schema: schema, Name: name, Action: action, Why: why, Bytes: bytes})
		}
		if c == nil {
			add(backSkip, "It is not in the copy.", 0)
			return
		}
		seen[c.OID] = true
		if c.Ext {
			return
		}
		var bytes int64
		hyper := false
		for _, p := range in.there.Tables {
			if p.Root == c.OID {
				bytes, hyper = bytes+p.Bytes, hyper || p.Hyper
			}
		}
		full, exists := in.full[[2]string{schema, name}]
		renamed := ""
		if !exists && in.here.OID == in.there.OID {
			if i := slices.IndexFunc(in.here.Tables, func(t backTableAt) bool { return t.OID == c.OID }); i >= 0 {
				renamed = in.here.Tables[i].Name
			}
		}
		switch why := in.unfit[[2]string{schema, name}]; {
		case hyper:
			add(backSkip, "It is a TimescaleDB table and cannot be copied on its own: connect the service to the copy instead.", bytes)
		case strings.ContainsAny(schema+name, "\n\r"):
			add(backSkip, "Its name has a line break.", bytes)
		case exists && full:
			add(backSkip, "It has rows now, and is left alone.", bytes)
		case renamed != "":
			add(backSkip, "It is called "+renamed+" now, and is left alone.", bytes)
		case exists && why != "":
			add(backSkip, why, bytes)
		case exists && quiet: // it is there, and it never had rows
		case exists:
			add(backFill, "", bytes)
			filled[c.OID] = true
			work = append(work, *c)
		default:
			add(backCreate, "", bytes)
			for _, p := range in.there.Tables {
				if p.Root == c.OID {
					created[p.OID] = true
				}
			}
			work = append(work, *c)
		}
	}
	for _, t := range in.tables {
		consider(t.Schema, t.Name, t.Empty)
	}
	if len(work) == 0 {
		return tables, nil, nil
	}
	before, lostSchemas := in.schemas(len(created) > 0)
	for _, t := range in.there.Tables { // whatever else such a schema had
		if lostSchemas[t.Schema] && t.Root == t.OID && in.here.table(t.Schema, t.Name) == nil {
			consider(t.Schema, t.Name, true)
		}
	}
	entries := chooseEntries(parseTOC(in.listing), in.there, in.here, created, lostSchemas)
	step = &backStep{database: in.name, contents: tocSum(in.listing)}
	names := in.there.numbers()
	keys := map[int64]backKey{}
	for _, k := range in.there.Keys {
		keys[k.OID] = k
	}
	own := map[int64]bool{} // what is part of a created table, not worth a word
	for _, e := range entries {
		switch o := names[objectNumber{e.class, e.oid}]; o.Kind {
		case "table", "partitioned table":
			created[e.oid] = true
		case "sequence":
			own[e.oid] = slices.ContainsFunc(in.there.Sequences, func(q backSeq) bool { return q.OID == e.oid && created[q.Table] })
		}
	}
	var ids, last []string
	var moved []int
	var outside []backKey // foreign keys that touch a table that stayed: rows were written since
	for _, e := range entries {
		o := names[objectNumber{e.class, e.oid}]
		if k, ok := keys[e.oid]; ok && o.Kind == "table constraint" && !(created[k.From] && created[k.To]) {
			outside, moved = append(outside, k), append(moved, e.id)
			others = append(others, BackObject{Kind: "foreign key", Name: o.Identity})
			continue
		}
		if e.class == 0 && slices.ContainsFunc(e.deps, func(d int) bool { return slices.Contains(moved, d) }) {
			last = append(last, strconv.Itoa(e.id))
			continue
		}
		ids = append(ids, strconv.Itoa(e.id))
		switch o.Kind {
		case "view", "materialized view", "type", "function", "procedure", "aggregate", "extension", "publication relation", "publication namespace":
			others = append(others, BackObject{Kind: o.Kind, Name: o.Identity})
		case "sequence":
			if !own[e.oid] {
				others = append(others, BackObject{Kind: o.Kind, Name: o.Identity})
			}
		case "trigger":
			if i := slices.IndexFunc(entries, func(t tocEntry) bool { return slices.Contains(e.deps, t.id) && created[t.oid] }); i < 0 {
				others = append(others, BackObject{Kind: o.Kind, Name: o.Identity})
			}
		}
	}
	step.values = in.sql(work, filled, created, outside, before, names, entries)
	step.values["ENTRIES"], step.values["LAST"] = strings.Join(ids, "\n"), strings.Join(last, "\n")
	for _, t := range work {
		step.tables = append(step.tables, exactName(t.Schema, t.Name))
	}
	return tables, others, step
}

// schemas finds the ones that were dropped, by number: whoever made one again made it bare. before
// makes the missing ones and gives those who could use them their rights back.
func (in backInput) schemas(creating bool) (before []string, lost map[string]bool) {
	lost = map[string]bool{}
	if !creating {
		return nil, lost
	}
	for _, sc := range in.there.Schemas {
		if !slices.ContainsFunc(in.tables, func(t lostTable) bool { return t.Schema == sc.Name }) {
			continue
		}
		i := slices.IndexFunc(in.here.Schemas, func(h backSchema) bool { return h.Name == sc.Name })
		if i >= 0 && (in.here.OID != in.there.OID || in.here.Schemas[i].OID == sc.OID) {
			continue
		}
		lost[sc.Name] = true
		if i < 0 {
			before = append(before, "CREATE SCHEMA "+pgIdent(sc.Name)+" AUTHORIZATION "+sc.Owner+";")
		}
		for _, g := range sc.Grants {
			if i < 0 || !slices.Contains(in.here.Schemas[i].Grants, g) {
				before = append(before, g+";")
			}
		}
	}
	return before, lost
}

// exactName is a table as pg_dump's -t takes it, and SQL too: quoted, nothing in it is a pattern.
func exactName(schema, name string) string { return pgIdent(schema) + "." + pgIdent(name) }

// pgDo is an anonymous block. Its body is a string, not dollar quoted: it has names in it.
func pgDo(body string) string { return "DO " + pgLit(body) + ";" }

// pgNames is a list of numbered names to select from.
func pgNames(names []string) string {
	rows := make([]string, len(names))
	for i, n := range names {
		rows[i] = fmt.Sprintf("(%d, %s)", i, pgLit(n))
	}
	return "(VALUES " + strings.Join(rows, ", ") + ") v(i, name)"
}

// sql is what the script says around the dump: checks before, counts and keys after it.
func (in backInput) sql(work []backTableAt, filled, created map[int64]bool, outside []backKey, before []string, names map[objectNumber]backObject, entries []tocEntry) map[string]string {
	var all, fill, data, sequences, counts, after, analyze []string
	for _, t := range work {
		name := exactName(t.Schema, t.Name)
		counts = append(counts, fmt.Sprintf("SELECT format('(''t'', %d, %%s)', count(*)) FROM %s;", len(all), name))
		all = append(all, name)
		analyze = append(analyze, "ANALYZE "+name+";")
		if filled[t.OID] {
			fill = append(fill, name)
		}
		for _, p := range in.there.Tables {
			if p.Root == t.OID && p.Data {
				data = append(data, exactName(p.Schema, p.Name))
			}
			if p.Root != t.OID {
				continue
			}
			for _, q := range in.there.Sequences {
				if q.Table == p.OID && !slices.Contains(sequences, exactName(q.Schema, q.Name)) {
					sequences = append(sequences, exactName(q.Schema, q.Name))
				}
			}
		}
	}
	for i, q := range sequences {
		counts = append(counts, fmt.Sprintf("SELECT format('(''s'', %d, %%s)', n) FROM pg_sequence_last_value(%s) n WHERE n IS NOT NULL;", i, pgLit(q)))
	}
	if len(fill) > 0 {
		// Nobody writes to them until this is done, everybody can read.
		before = append(before, "LOCK TABLE "+strings.Join(fill, ", ")+" IN SHARE ROW EXCLUSIVE MODE;", pgDo(`DECLARE t record; n boolean; BEGIN
FOR t IN SELECT name FROM `+pgNames(fill)+` LOOP
  EXECUTE 'SELECT EXISTS (SELECT 1 FROM ' || t.name || ')' INTO n;
  IF n THEN RAISE EXCEPTION 'servera-error: % has rows now', t.name; END IF;
END LOOP; END`))
	}
	if len(sequences) > 0 {
		// Never backwards: numbers given out since stay given out.
		after = append(after, pgDo(`DECLARE q record; at bigint; step bigint; BEGIN
FOR q IN SELECT v.name, c.n FROM `+pgNames(sequences)+` JOIN pg_temp.servera_counted c ON c.k = 's' AND c.i = v.i WHERE to_regclass(v.name) IS NOT NULL LOOP
  SELECT pg_sequence_last_value(seqrelid), seqincrement INTO at, step FROM pg_catalog.pg_sequence WHERE seqrelid = q.name::regclass;
  IF at IS NULL OR step > 0 AND at < q.n OR step < 0 AND at > q.n THEN PERFORM setval(q.name::regclass, q.n); END IF;
END LOOP; END`))
	}
	populated := map[int64]string{}
	for _, v := range in.there.Views {
		populated[v.OID] = exactName(v.Schema, v.Name)
	}
	for _, e := range entries {
		if v := populated[e.oid]; v != "" && names[objectNumber{e.class, e.oid}].Kind == "materialized view" {
			after = append(after, pgDo(`BEGIN REFRESH MATERIALIZED VIEW `+v+`;
EXCEPTION WHEN OTHERS THEN RAISE WARNING '%', `+pgLit("servera-note: the materialized view "+v+" is back but empty, refresh it yourself: ")+` || SQLERRM;
END`))
			analyze = append(analyze, "ANALYZE "+v+";")
		}
	}
	after = append(after, pgDo(`DECLARE t record; n bigint; BEGIN
FOR t IN SELECT v.name, c.n FROM `+pgNames(all)+` LEFT JOIN pg_temp.servera_counted c ON c.k = 't' AND c.i = v.i LOOP
  EXECUTE 'SELECT count(*) FROM ' || t.name INTO n;
  IF n IS DISTINCT FROM t.n THEN RAISE EXCEPTION 'servera-error: the rows of % do not add up: % instead of %', t.name, n, t.n; END IF;
END LOOP; END`))
	if len(fill) > 0 {
		// Keys that were there while the rows came in without being checked. One that does not hold
		// (the row it points to was deleted since) stays for what is written from now on.
		after = append(after, pgDo(`DECLARE k record; wrong boolean; same text; given text; BEGIN
FOR k IN SELECT c.*, c.conrelid::regclass AS a, c.confrelid::regclass AS b, pg_get_constraintdef(c.oid) AS def FROM pg_catalog.pg_constraint c
    WHERE c.contype = 'f' AND c.conparentid = 0 AND c.convalidated AND EXISTS (SELECT 1 FROM `+pgNames(fill)+` WHERE v.name::regclass IN (c.conrelid, c.confrelid)) LOOP
  SELECT string_agg(format('a.%I = b.%I', x.attname, y.attname), ' AND '), string_agg(format('a.%I IS NOT NULL', x.attname), ' AND ') INTO same, given
    FROM unnest(k.conkey, k.confkey) u(f, t) JOIN pg_catalog.pg_attribute x ON x.attrelid = k.conrelid AND x.attnum = u.f JOIN pg_catalog.pg_attribute y ON y.attrelid = k.confrelid AND y.attnum = u.t;
  EXECUTE format('SELECT EXISTS (SELECT 1 FROM %s a WHERE %s AND NOT EXISTS (SELECT 1 FROM %s b WHERE %s))', k.a, given, k.b, same) INTO wrong;
  IF wrong THEN
    BEGIN
      EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', k.a, k.conname);
      EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I %s NOT VALID', k.a, k.conname, k.def);
    EXCEPTION WHEN feature_not_supported OR wrong_object_type THEN NULL;
    END;
    RAISE WARNING 'servera-note: some rows of % point to rows of % that do not exist any more', k.a, k.b;
  END IF;
END LOOP; END`))
	}
	for _, k := range outside {
		add := "ALTER TABLE " + k.Table + " ADD CONSTRAINT " + pgIdent(k.Name) + " " + k.Def
		note := pgLit(fmt.Sprintf("servera-note: some rows of %s point to rows that do not exist any more, so its key %s holds for new rows only", k.Table, k.Name))
		after = append(after, pgDo(`BEGIN EXECUTE `+pgLit(add)+`;
EXCEPTION WHEN foreign_key_violation THEN
  RAISE WARNING '%', `+note+`;
  BEGIN EXECUTE `+pgLit(add+" NOT VALID")+`; EXCEPTION WHEN feature_not_supported OR wrong_object_type THEN NULL; END;
END`))
	}
	return map[string]string{"DATA": strings.Join(data, "\n"), "SEQUENCES": strings.Join(sequences, "\n"), "COUNTS": strings.Join(counts, "\n"),
		"BEFORE": strings.Join(before, "\n") + "\n", "AFTER": strings.Join(after, "\n") + "\n", "ANALYZE": strings.Join(analyze, "\n")}
}

// wholeDatabase is the plan for a database that is not there any more: all of it.
func (in backInput) wholeDatabase() (tables []BackTable, step *backStep) {
	step = &backStep{database: in.name, whole: true}
	var counts []string
	for _, t := range in.there.Tables {
		if t.Ext || t.Root != t.OID || strings.ContainsAny(t.Schema+t.Name, "\n\r") {
			continue
		}
		var bytes int64
		for _, p := range in.there.Tables {
			if p.Root == t.OID {
				bytes += p.Bytes
			}
		}
		tables = append(tables, BackTable{Database: in.name, Schema: t.Schema, Name: t.Name, Action: backCreate, Bytes: bytes})
		counts = append(counts, fmt.Sprintf("SELECT %d, count(*) FROM %s;", len(counts), exactName(t.Schema, t.Name)))
		step.tables = append(step.tables, exactName(t.Schema, t.Name))
	}
	step.values = map[string]string{"COUNTS": strings.Join(counts, "\n")}
	return tables, step
}

// ---- planning -----------------------------------------------------------------------------------------

// backTargets are the live database and the copy, both running.
func (s *Server) backTargets(ctx context.Context, l DataLoss) (live, copied *dbTarget, err error) {
	if l.Copy == nil || l.Copy.State != "ready" || l.Copy.ServiceID == nil {
		return nil, nil, conflictError{errors.New("the tables are not open in a copy yet: open them again first")}
	}
	at := func(service uuid.UUID, what string) (*dbTarget, error) {
		sv, err := s.store.GetService(ctx, service)
		if err != nil {
			return nil, err
		}
		dep, err := s.store.ActiveDeployment(ctx, service, l.EnvironmentID)
		if err != nil || dep.NodeID == nil {
			return nil, conflictError{fmt.Errorf("%s is not running: start it first", what)}
		}
		if !s.hub.Online(*dep.NodeID) {
			return nil, conflictError{fmt.Errorf("the server of %s does not answer at the moment", what)}
		}
		return &dbTarget{sv: sv, env: Environment{ID: l.EnvironmentID, ProjectID: l.ProjectID}, dep: dep, engine: engineOf(sv.Template)}, nil
	}
	if live, err = at(l.ServiceID, l.Service); err != nil {
		return nil, nil, err
	}
	copied, err = at(*l.Copy.ServiceID, "the copy")
	return live, copied, err
}

// planBack reads both databases and works out what bringing the tables back takes.
func (s *Server) planBack(ctx context.Context, l DataLoss, live, copied *dbTarget) (*BackPlan, error) {
	now, err := s.takeCensus(ctx, live)
	if err != nil {
		return nil, conflictError{fmt.Errorf("%s does not answer: %w", l.Service, err)}
	}
	plan := &BackPlan{Tables: []BackTable{}, Others: []BackObject{}}
	var names []string
	for _, t := range l.lost {
		if !slices.Contains(names, t.Database) {
			names = append(names, t.Database)
		}
	}
	for _, name := range names {
		if live.engine == "mysql" {
			in, err := s.readMySQLBack(ctx, l, live, copied, name, !slices.ContainsFunc(now.DBs, func(d censusDB) bool { return d.Name == name }))
			if err != nil {
				return nil, err
			}
			tables, others, step := in.decide()
			plan.Tables, plan.Others = append(plan.Tables, tables...), append(plan.Others, others...)
			if step != nil {
				plan.steps = append(plan.steps, *step)
			}
			continue
		}
		in := backInput{name: name, full: map[[2]string]bool{}, unfit: map[[2]string]string{}}
		for _, t := range slices.Concat(l.lost, l.empty) {
			if t.Database == name {
				in.tables = append(in.tables, t)
			}
		}
		if in.there, in.listing, err = s.readBackSide(ctx, copied, name, true); err != nil {
			return nil, conflictError{fmt.Errorf("the copy could not be read: %w", err)}
		}
		var tables []BackTable
		var step *backStep
		if !slices.ContainsFunc(now.DBs, func(d censusDB) bool { return d.Name == name }) {
			if slices.ContainsFunc(in.there.Tables, func(t backTableAt) bool { return t.Hyper }) {
				return nil, conflictError{fmt.Errorf("%s uses TimescaleDB and cannot be copied this way: connect the service to the copy instead", name)}
			}
			tables, step = in.wholeDatabase()
			plan.Others = append(plan.Others, BackObject{Kind: "database", Name: name})
		} else {
			if err := s.readLive(ctx, live, copied, &in); err != nil {
				return nil, conflictError{fmt.Errorf("%s could not be read: %w", l.Service, err)}
			}
			var others []BackObject
			tables, others, step = in.decide()
			plan.Others = append(plan.Others, others...)
		}
		plan.Tables = append(plan.Tables, tables...)
		if step != nil {
			plan.steps = append(plan.steps, *step)
		}
	}
	for _, t := range plan.Tables {
		if t.Action != backSkip {
			plan.Bytes += t.Bytes
		}
	}
	slices.SortStableFunc(plan.Tables, func(a, b BackTable) int { return cmp.Compare(a.Action, b.Action) })
	if len(plan.steps) == 0 {
		plan.Problem = "There is nothing to bring back: what is there has rows, and is left alone."
		return plan, nil
	}
	if s.restores.busy(l.ServiceID, l.EnvironmentID) {
		plan.Problem = "Another restore of " + l.Service + " is running. Try again when it has finished."
		return plan, nil
	}
	node, server := *live.dep.NodeID, "its server"
	if n, err := s.store.GetNode(ctx, node); err == nil {
		server = n.Name
	}
	plan.Problem = s.noRoom(node, server, "Bringing them back", backRoom(plan.Tables, live.engine)+copySpare, 64<<20)
	return plan, nil
}

// backRoom is what bringing tables back writes, and a tenth more. On Postgres that is the rows with their
// indexes, and the log. The binary log of MySQL is copied beside it too, and a table that is filled is
// written twice, first beside the live one.
func backRoom(tables []BackTable, engine string) (bytes int64) {
	for _, t := range tables {
		times := int64(2)
		if engine == "mysql" {
			times = 3
		}
		switch t.Action {
		case backSkip:
			continue
		case backFill:
			if engine == "mysql" {
				times *= 2
			}
		}
		bytes += t.Bytes * times * 11 / 10
	}
	return bytes
}

// readLive reads what the live database has, and whether the tables of the lost ones' names are empty
// and fit.
func (s *Server) readLive(ctx context.Context, live, copied *dbTarget, in *backInput) error {
	var err error
	if in.here, _, err = s.readBackSide(ctx, live, in.name, false); err != nil {
		return err
	}
	var there []lostTable
	for _, t := range in.tables {
		if in.here.table(t.Schema, t.Name) != nil {
			there = append(there, t)
		}
	}
	if len(there) == 0 {
		return nil
	}
	asks := make([]string, len(there))
	for i, t := range there {
		asks[i] = fmt.Sprintf("select %d as i, exists (select 1 from %s) as f", i, exactName(t.Schema, t.Name))
	}
	out, err := s.backRead(ctx, live, in.name, "select jsonb_agg(f order by i) from ("+strings.Join(asks, " union all ")+") x", false)
	if err != nil {
		return err
	}
	var full []bool
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &full); err != nil || len(full) != len(there) {
		return errors.Join(errors.New("its answer makes no sense"), err)
	}
	type column struct {
		Name      string `json:"n"`
		Generated bool   `json:"g"`
		Needed    bool   `json:"r"` // it takes no row without a value
	}
	rows := make([]string, len(there))
	for i, t := range there {
		rows[i] = fmt.Sprintf("(%d, %s, %s)", i, pgLit(t.Schema), pgLit(t.Name))
	}
	columnsSQL := `select jsonb_agg(coalesce((select jsonb_agg(jsonb_build_object('n', a.attname, 'g', a.attgenerated <> '', 'r', a.attnotnull and not a.atthasdef and a.attidentity = '') order by a.attnum)
  from pg_attribute a join pg_class c on c.oid = a.attrelid join pg_namespace n on n.oid = c.relnamespace
  where n.nspname = v.s and c.relname = v.t and a.attnum > 0 and not a.attisdropped), '[]') order by v.i) from (values ` + strings.Join(rows, ", ") + `) v(i, s, t)`
	var has, had [][]column
	for _, side := range []struct {
		t   *dbTarget
		out *[][]column
	}{{live, &has}, {copied, &had}} {
		out, err := s.backRead(ctx, side.t, in.name, columnsSQL, false)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), side.out); err != nil || len(*side.out) != len(there) {
			return errors.Join(errors.New("its answer makes no sense"), err)
		}
	}
	for i, t := range there {
		key := [2]string{t.Schema, t.Name}
		in.full[key] = full[i]
		find := func(in []column, name string) *column {
			if j := slices.IndexFunc(in, func(c column) bool { return c.Name == name }); j >= 0 {
				return &in[j]
			}
			return nil
		}
		for _, c := range had[i] {
			if now := find(has[i], c.Name); !c.Generated && (now == nil || now.Generated) {
				in.unfit[key] = "Its column " + c.Name + " is gone, so its rows do not fit."
				break
			}
		}
		for _, c := range has[i] {
			if c.Needed && find(had[i], c.Name) == nil && in.unfit[key] == "" {
				in.unfit[key] = "Its new column " + c.Name + " needs a value that the rows do not have."
			}
		}
	}
	return nil
}

// ---- doing it --------------------------------------------------------------------------------------------

func (s *Server) planBringBack(w http.ResponseWriter, r *http.Request) {
	l, err := s.lossFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	live, copied, err := s.backTargets(r.Context(), l)
	if err != nil {
		s.fail(w, err)
		return
	}
	plan, err := s.planBack(r.Context(), l, live, copied)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) bringBackLoss(w http.ResponseWriter, r *http.Request) {
	l, err := s.lossFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	if l.BringBack == nil || l.BringBack.State != "running" {
		live, copied, err := s.backTargets(r.Context(), l)
		if err != nil {
			s.fail(w, err)
			return
		}
		plan, err := s.planBack(r.Context(), l, live, copied)
		if err != nil {
			s.fail(w, err)
			return
		}
		if plan.Problem != "" {
			s.fail(w, conflictError{errors.New(plan.Problem)})
			return
		}
		uid := principal(r.Context()).UserID
		l.backTables = slices.DeleteFunc(slices.Clone(plan.Tables), func(t BackTable) bool { return t.Action == backSkip })
		doing, err := json.Marshal(l.backTables)
		if err != nil {
			s.fail(w, err)
			return
		}
		// One at a time for a database: two would wait for each other's locks.
		tag, err := s.store.db.Exec(r.Context(), `UPDATE data_losses l SET back_state='running', back_tables=$3, back_detail='', back_by=$2, back_started_at=now(), back_done_at=NULL
			WHERE id=$1 AND back_state <> 'running' AND copy_state='ready' AND NOT EXISTS (SELECT 1 FROM data_losses o WHERE o.service_id=l.service_id AND o.environment_id=l.environment_id AND o.back_state='running')`, l.ID, uid, doing)
		if err != nil {
			s.fail(w, err)
			return
		}
		if tag.RowsAffected() == 0 {
			s.fail(w, conflictError{errors.New("another set of tables is being brought back already: try again when it is done")})
			return
		}
		s.audit(r, &l.ProjectID, "database.bring_back", "service", &l.ServiceID, map[string]any{"lossId": l.ID, "title": l.Title, "from": l.Copy.Name})
		go s.bringBack(l, plan, live, copied)
	}
	s.answerLoss(w, r, http.StatusAccepted, l.ID)
}

// bringBack does what was planned, one database after the other. Without a plan it only finds out what
// became of what a stopped server had begun. "Running" ends when it is certain how it ended.
func (s *Server) bringBack(l DataLoss, plan *BackPlan, live, copied *dbTarget) {
	ctx, cancel := context.WithTimeout(context.Background(), backLimit)
	defer cancel()
	// It is the only thing that writes to the database anew: no restore and no import beside it.
	finish, err := s.restores.begin(l.ServiceID, l.EnvironmentID, &RestoreState{Kind: "restore", loss: true})
	if err != nil {
		s.endBringBack(ctx, l, "failed", reason(err))
		return
	}
	var notes []string
	cutOff := func() { // what comes after the tables may not have been done
		if s.lossEngine(ctx, l) == "mysql" {
			notes = append(notes, "It was cut off after the tables were back: look whether their triggers and views are there.")
		}
	}
	err = finish(ctx, func(context.Context) error {
		if plan == nil {
			if err := s.settleBack(ctx, l, errors.New("Servera was restarted in the middle")); err != nil {
				return err
			}
			cutOff()
			return nil
		}
		for _, step := range plan.steps {
			said, err := s.runBack(ctx, l, step, live, copied)
			for _, n := range said {
				notes = append(notes, upperFirst(n)+".")
			}
			if err != nil {
				s.log.Warn("lost tables could not be brought back", "service", l.Service, "database", step.database, "err", err)
				if err := s.settleBack(ctx, l, err); err != nil {
					return err
				}
				cutOff()
				return nil
			}
			if live.engine == "mysql" {
				if err := s.stepDone(ctx, &l, step.database); err != nil {
					return s.settleBack(ctx, l, err)
				}
			}
		}
		if live.engine == "mysql" {
			s.cleanBack(ctx, l)
		}
		return nil
	})
	if err != nil {
		s.endBringBack(ctx, l, "failed", reason(err))
		return
	}
	s.endBringBack(ctx, l, "done", strings.Join(notes, " "))
}

const (
	backAsksAgain = 15 * time.Second
	backAsksMost  = 20 // times that something else than a server that is away is in the way
)

// settleBack finds out what is so after an attempt that did not end well. Its container may still be at
// work, and may have committed: it is ended, what it left is removed, and the database is asked whether it
// has the tables now. No error: it has them all.
func (s *Server) settleBack(ctx context.Context, l DataLoss, cause error) error {
	var there, here tableCensus
	var said []string
	mysql := s.lossEngine(ctx, l) == "mysql"
	err := s.askBack(ctx, l, func(live, copied *dbTarget) (err error) {
		if mysql { // the script wrote down how far it came
			said, err = s.backRun(ctx, l, live, nil, map[string]string{"REPORT": "1"})
			return err
		}
		if _, err = s.backRun(ctx, l, live, nil, map[string]string{"CLEAN": "1"}); err == nil {
			there, err = s.takeCensus(ctx, copied)
		}
		if err == nil {
			here, err = s.takeCensus(ctx, live)
		}
		return err
	})
	switch {
	case err != nil:
		return fmt.Errorf("%w, and what became of it could not be read: %w", cause, err)
	case mysql:
		s.cleanBack(ctx, l)
		return whatIsBackMySQL(l.backTables, said, cause)
	}
	return whatIsBack(l.backTables, there, here, cause)
}

// askBack asks both databases until they answer.
func (s *Server) askBack(ctx context.Context, l DataLoss, ask func(live, copied *dbTarget) error) error {
	var last error
	for asked := 0; asked < backAsksMost; {
		live, copied, err := s.backTargets(ctx, l)
		if err == nil {
			err = ask(live, copied)
		}
		if err == nil {
			return nil
		}
		last = err
		if dep, err := s.store.ActiveDeployment(ctx, l.ServiceID, l.EnvironmentID); err != nil || dep.NodeID == nil || s.hub.Online(*dep.NodeID) {
			asked++
		}
		select {
		case <-ctx.Done():
			asked = backAsksMost
		case <-time.After(backAsksAgain):
		}
	}
	return last
}

// cleanBack removes the schema in which MySQL's tables were made. The next attempt does so too.
func (s *Server) cleanBack(ctx context.Context, l DataLoss) {
	if err := s.askBack(ctx, l, func(live, _ *dbTarget) error {
		_, err := s.backRun(ctx, l, live, nil, map[string]string{"CLEAN": "1"})
		return err
	}); err != nil {
		s.log.Warn("lost tables: "+backBeside+" is left in the database", "service", l.Service, "err", err)
	}
}

// stepDone stores that a database of MySQL is done, before the next one begins and the script forgets it.
func (s *Server) stepDone(ctx context.Context, l *DataLoss, database string) error {
	for i := range l.backTables {
		if l.backTables[i].Database == database {
			l.backTables[i].Action = backDone
		}
	}
	doing, err := json.Marshal(l.backTables)
	if err != nil {
		return err
	}
	_, err = s.store.db.Exec(ctx, `UPDATE data_losses SET back_tables=$2 WHERE id=$1`, l.ID, doing)
	return err
}

// whatIsBack says in which databases an attempt had committed, all of its tables or none; nil when in each.
func whatIsBack(tables []BackTable, there, here tableCensus, cause error) error {
	var names []string
	missing := map[string]bool{}
	for _, t := range tables {
		if !slices.Contains(names, t.Database) {
			names = append(names, t.Database)
		}
		find := func(c tableCensus) *censusTable {
			db := c.db(censusDB{Name: t.Database})
			if db == nil {
				return nil
			}
			i := slices.IndexFunc(db.Tables, func(o censusTable) bool { return o.Schema == t.Schema && o.Name == t.Name })
			if i < 0 {
				return nil
			}
			return &db.Tables[i]
		}
		is, was := find(here), find(there)
		// Somebody may have written to an empty one meanwhile: a few rows are not those of the copy.
		if is == nil || was != nil && was.hasRows() && (!is.hasRows() || is.fewer(*was)) {
			missing[t.Database] = true
		}
	}
	var back, left []string
	for _, n := range names {
		if missing[n] {
			left = append(left, n)
		} else {
			back = append(back, n)
		}
	}
	switch {
	case len(left) == 0:
		return nil
	case len(back) == 0:
		return fmt.Errorf("%w. Nothing was changed", cause)
	}
	return fmt.Errorf("%w. The tables of %s are back, those of %s are not, and nothing was changed there", cause, strings.Join(back, " and "), strings.Join(left, " and "))
}

func (s *Server) endBringBack(ctx context.Context, l DataLoss, state, detail string) {
	ctx = context.WithoutCancel(ctx)
	q := `UPDATE data_losses SET back_state=$2, back_detail=$3, back_done_at=now()`
	if state == "done" {
		q += `, state='copied', ended_at=coalesce(ended_at, now()), ended_why='back', ended_by=back_by`
	}
	if _, err := s.store.db.Exec(ctx, q+` WHERE id=$1`, l.ID, state, detail); err != nil {
		s.log.Error("lost tables: bring back", "err", err)
	}
	s.publishChange(ctx, &l.ProjectID, nil, "service", "database.bring_back_"+state, &l.ServiceID)
}

// runBack copies into one database.
func (s *Server) runBack(ctx context.Context, l DataLoss, step backStep, live, copied *dbTarget) (notes []string, err error) {
	env := map[string]string{"DATABASE": step.database, "CONTENTS": step.contents}
	if step.whole {
		env["WHOLE"], env["ROUTINES"] = "1", "1"
	}
	total := 0
	for name, v := range step.values {
		for i, piece := range packValue(v) {
			env[name+"_"+strconv.Itoa(i)] = piece
			total += len(piece)
		}
	}
	if total > 1500<<10 {
		return nil, errors.New("there are too many tables to bring back at once: connect the service to the copy instead")
	}
	return s.backRun(ctx, l, live, copied, env)
}

// backRun runs the script in a container of the live database's image, beside both databases (to clean up,
// the copy is not needed). One that is left from before, of the same loss, is ended by it.
func (s *Server) backRun(ctx context.Context, l DataLoss, live, copied *dbTarget, env map[string]string) (notes []string, err error) {
	for side, t := range map[string]*dbTarget{"LIVE": live, "COPY": copied} {
		if t == nil {
			continue
		}
		vars, err := s.store.DeploymentEnv(ctx, t.dep.ID)
		if err != nil {
			return nil, err
		}
		env[side+"_HOST"], env[side+"_USER"], env[side+"_PASSWORD"] = t.sv.Slug+".servera.internal", cmp.Or(vars["POSTGRES_USER"], "postgres"), vars["POSTGRES_PASSWORD"]
		if t.engine == "mysql" {
			env[side+"_USER"], env[side+"_PASSWORD"] = "root", vars["MYSQL_ROOT_PASSWORD"]
		}
	}
	env["BACK_SCRIPT"] = backScript
	if live.engine == "mysql" {
		env["BACK_SCRIPT"], env["SIDE"] = backScriptMySQL, backBeside
	}
	node := *live.dep.NodeID
	auth, _ := s.pullAuthFor(ctx, s.workspaceOfService(ctx, live.sv.ID), live.dep.Image)
	out := newTailBuffer(64 << 10)
	finished := false
	var res protocol.ExecResult
	err = s.hub.RequestOK(ctx, node, protocol.RequestExec, protocol.ExecRequest{
		Name: backContainer(l.ID), Image: live.dep.Image, ServiceID: live.sv.ID.String(), PullAuth: auth, Command: []string{`exec bash -c "$BACK_SCRIPT"`}, Env: env,
		Network: networkName(l.EnvironmentID), Subnet: s.envSubnet(ctx, node, l.EnvironmentID), Timeout: int(backLimit.Seconds()), EndRunning: true,
	}, func(lines []protocol.LogLine) {
		for _, line := range lines {
			switch _, note, noted := strings.Cut(line.Line, "servera-note: "); {
			case noted:
				notes = append(notes, note)
			case line.Line == "servera-done":
				finished = true
			case strings.HasPrefix(line.Line, "pg_dump: warning") || strings.HasPrefix(line.Line, "pg_dump: detail") || strings.HasPrefix(line.Line, "pg_dump: hint"):
			default:
				out.WriteLine(line.Line)
			}
		}
	}, &res)
	switch {
	case errors.Is(err, ErrNodeOffline), err != nil && slices.Contains([]string{protocol.AgentGone, protocol.AgentRestarted}, err.Error()):
		return notes, errors.New("the connection to the server was lost in the middle")
	case err != nil:
		return notes, err
	case res.ExitCode != 0 || !finished:
		return notes, errors.New(backError(out.String()))
	}
	return notes, nil
}

func backContainer(loss uuid.UUID) string { return "srv-bring-back-" + compactID(loss) }

// packValue makes the pieces of a value that the script puts together again.
func packValue(v string) (pieces []string) {
	if v == "" {
		return nil
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write([]byte(v))
	_ = z.Close()
	all := base64.StdEncoding.EncodeToString(b.Bytes())
	for len(all) > backPiece {
		pieces, all = append(pieces, all[:backPiece]), all[backPiece:]
	}
	return append(pieces, all)
}

var backProblem = regexp.MustCompile(`(?m)(?:servera-error: |(?:ERROR|FATAL): +|ERROR \d+ \(\w+\)(?: at line \d+)?: )(.+)$`)

// backError is what went wrong, from the output: the first error, without where in the script it was.
func backError(out string) string {
	if m := backProblem.FindStringSubmatch(out); m != nil {
		msg := strings.TrimPrefix(m[1], "servera-error: ")
		if strings.Contains(msg, "lock timeout") || strings.HasPrefix(msg, "Lock wait timeout") {
			msg = "a table was in use for longer than 20 seconds"
		}
		return msg
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); lines[len(lines)-1] != "" {
		return lines[len(lines)-1]
	}
	return "it was cut off"
}
