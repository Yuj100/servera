package server

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/servera-build/servera/internal/dbengine"
	"github.com/servera-build/servera/internal/protocol"
)

// The table census of MySQL and MariaDB (ADR 0126). InnoDB numbers its tables: a renamed one keeps its
// number, one that is truncated or written anew gets another. The numbers and the row counts come from
// its own lists, which wait for no table. What they cannot tell, whether a table that shows no rows is
// empty, is asked of the table: the counts start at zero when a server starts.

const (
	mysqlCounted = 1000 // rows of such a table that are counted; with more it only "has rows"
)

// myAdmin runs a script as root, without a default database: the one the service was made with may be
// gone. keepOn passes a statement that fails; its result is missing.
func (s *Server) myAdmin(ctx context.Context, t *dbTarget, script string, keepOn bool) ([]myResult, error) {
	force := ""
	if keepOn {
		force = " --force"
	}
	res := &protocol.ExecCaptureResult{}
	if err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestExecCapture, protocol.ExecCaptureRequest{
		Container: workloadName(t.sv.Slug, t.dep.ID, 0), Stdin: script + "\nselect 'servera_end';\n", MaxBytes: censusMaxBytes,
		Cmd: []string{"sh", "-c", `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec "` + dbengine.Of(t.sv.Template).Client + `" -h 127.0.0.1 -u root --connect-timeout=10 --binary-mode --xml --default-character-set=utf8mb4` + force},
	}, nil, res); err != nil {
		return nil, err
	}
	if res.ExitCode != 0 && !keepOn {
		return nil, mysqlError(res.Stderr)
	}
	sets, err := parseMySQLXML(res.Stdout)
	if err != nil || res.Truncated || len(sets) == 0 || sets[len(sets)-1].text(0, 0) != "servera_end" {
		if res.ExitCode != 0 {
			return nil, mysqlError(res.Stderr)
		}
		return nil, errors.New("its answer is not complete")
	}
	return sets[:len(sets)-1], nil
}

// text is a value of a result, empty for NULL and for what is not there.
func (r myResult) text(row, column int) string {
	if row >= len(r.Rows) || column >= len(r.Rows[row]) || r.Rows[row][column] == nil {
		return ""
	}
	return *r.Rows[row][column]
}

func (r myResult) number(row, column int) int64 {
	n, _ := strconv.ParseInt(r.text(row, column), 10, 64)
	return n
}

// mysqlOwn picks the schemas that are the user's: %[1]s is the name.
const (
	mysqlOwn     = `%[1]s not in ('mysql', 'sys', 'information_schema', 'performance_schema') and %[1]s not like 'servera\_back\_%%'`
	mysqlSession = "set session lock_wait_timeout = 1, innodb_lock_wait_timeout = 1;\n"
)

// mysqlCensusSQL lists the databases and their InnoDB tables. MariaDB has the lists under the names MySQL
// gave up in 8.0. Names in them are those of files (mysqlnames.go), and MySQL 8 has
// no statistics of partitions there.
func mysqlCensusSQL(mariadb bool) string {
	lists := "information_schema.innodb_"
	// What identifies the data: MariaDB has no number of its own, but its system tables are as old as it is.
	cluster := "@@server_uuid"
	if mariadb {
		lists = "information_schema.innodb_sys_"
		cluster = `(select date_format(min(create_time), '%Y%m%d%H%i%s') from information_schema.tables where table_schema = 'mysql' and engine = 'Aria')`
	}
	return mysqlSession + `select date_format(utc_timestamp(6), '%Y-%m-%dT%H:%i:%s.%fZ') as at, ` + cluster + ` as cluster, version() as version,
  (select sum(file_size) from ` + lists + `tablespaces) as bytes;
select schema_name as d from information_schema.schemata where ` + fmt.Sprintf(mysqlOwn, "schema_name") + `;
select t.table_id as i, t.name as n, coalesce(s.stats_initialized = 'Initialized', 0) as c, coalesce(s.num_rows, 0) as r, coalesce(s.clust_index_size + s.other_index_size, 0) * @@innodb_page_size as b
  from ` + lists + `tables t left join ` + lists + `tablestats s on s.table_id = t.table_id
  where t.name like '%/%' and t.name not like '%/#%' and ` + fmt.Sprintf(mysqlOwn, "substring_index(t.name, '/', 1)") + ` order by t.table_id;`
}

// ftsTable are the tables InnoDB keeps for a full-text index.
var ftsTable = regexp.MustCompile(`(?i)^fts_[0-9a-f]{16}_`)

func (s *Server) takeMySQLCensus(ctx context.Context, t *dbTarget, was *tableCensus) (tableCensus, error) {
	ctx, cancel := context.WithTimeout(ctx, censusTimeout)
	defer cancel()
	return readMySQLCensus(t.mariadb(), was, func(script string, keepOn bool) ([]myResult, error) { return s.myAdmin(ctx, t, script, keepOn) })
}

func readMySQLCensus(mariadb bool, was *tableCensus, run func(script string, keepOn bool) ([]myResult, error)) (c tableCensus, err error) {
	// Where the log stands comes first: what goes while the tables are listed is after it. MySQL 8.4 has
	// only the first of the two, and those before 8.2 and MariaDB only the second.
	at, err := run("show binary log status;\nshow master status;", true)
	if err != nil {
		return c, err
	}
	if len(at) > 0 && at[0].text(0, 0) != "" {
		file := at[0].text(0, 0)
		c.Segment, c.LSN = file, formatLSN(uint64(binlogNumber(file))<<32|uint64(at[0].number(0, 1)))
	}
	sets, err := run(mysqlCensusSQL(mariadb), false)
	if err != nil {
		return c, err
	}
	find := func(column string) (r myResult) {
		if i := slices.IndexFunc(sets, func(r myResult) bool {
			return slices.ContainsFunc(r.Columns, func(c string) bool { return strings.EqualFold(c, column) })
		}); i >= 0 {
			r = sets[i]
		}
		return r
	}
	head := find("cluster")
	if c.At, err = time.Parse(time.RFC3339Nano, head.text(0, 0)); err != nil {
		return c, errors.New("its answer makes no sense")
	}
	c.Cluster, c.Bytes = head.text(0, 1), head.number(0, 3)
	databases := map[string]*censusDB{}
	var order []string
	add := func(name string) *censusDB {
		if databases[name] == nil {
			databases[name] = &censusDB{OID: nameNumber(name), Name: name}
			order = append(order, name)
		}
		return databases[name]
	}
	for i, all := 0, find("d"); i < len(all.Rows); i++ {
		add(all.text(i, 0))
	}
	unsure := map[*censusDB]map[int]bool{}
	list := find("r")
	for i := range list.Rows {
		schema, file, _ := strings.Cut(list.text(i, 1), "/")
		file, _, _ = strings.Cut(file, "#") // a partition: shop/orders#p#p0
		if ftsTable.MatchString(file) {
			continue
		}
		db, name := add(mysqlName(schema)), mysqlName(file)
		id, rows, bytes := list.number(i, 0), list.number(i, 3), list.number(i, 4)
		if unsure[db] == nil {
			unsure[db] = map[int]bool{}
		}
		at := -1
		if strings.Contains(list.text(i, 1), "#") {
			at = slices.IndexFunc(db.Tables, func(t censusTable) bool { return t.Name == name })
		}
		if at < 0 {
			at = len(db.Tables)
			db.Tables = append(db.Tables, censusTable{OID: id, Name: name})
		}
		tab := &db.Tables[at]
		tab.Rows, tab.Bytes = tab.Rows+rows, tab.Bytes+bytes
		if tab.Files = append(tab.Files, id); len(tab.Files) > 32 {
			tab.Files = tab.Files[1:] // the newest say enough
		}
		unsure[db][at] = unsure[db][at] || list.text(i, 2) != "1"
	}
	slices.Sort(order)
	for _, n := range order {
		c.DBs = append(c.DBs, *databases[n])
	}
	if was != nil {
		c.follow(*was)
		defer func() { c.countDeleted(*was) }()
	}
	// Those that look empty, or nearly beside what they were, are looked into. That a table cannot be
	// read, because somebody has locked it, does not make it empty.
	type look struct {
		t *censusTable
		n int64
	}
	var looks []look
	var ask strings.Builder
	ask.WriteString(mysqlSession)
	for i := range c.DBs {
		db := &c.DBs[i]
		var before map[int64]*censusTable
		if was != nil {
			before = was.db(*db).index(*db).byOID
		}
		for j := range db.Tables {
			t := &db.Tables[j]
			b := before[t.OID]
			if t.Rows > 0 && !unsure[databases[db.Name]][j] && (b == nil || t.Rows*10 >= b.Rows) {
				continue
			}
			fmt.Fprintf(&ask, "select %d as i, count(*) as n from (select 1 from %s.%s limit %d) x;\n", len(looks), myIdent(db.Name), myIdent(t.Name), mysqlCounted+1)
			looks = append(looks, look{t, -1})
		}
	}
	if len(looks) == 0 {
		return c, nil
	}
	if sets, err = run(ask.String(), true); err != nil {
		return c, err
	}
	for _, r := range sets {
		if i := r.number(0, 0); len(r.Rows) == 1 && i < int64(len(looks)) {
			looks[i].n = r.number(0, 1)
		}
	}
	for _, l := range looks {
		switch {
		case l.n >= 0 && l.n <= mysqlCounted:
			l.t.Rows = l.n
		default:
			l.t.Rows, l.t.Bytes = -1, max(l.t.Bytes, 1)
		}
	}
	return c, nil
}

// nameNumber stands for a database, which has no number of its own.
func nameNumber(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	return int64(h.Sum64() >> 11) // what JSON holds exactly
}

// follow keeps the number a partitioned table went by. It has none itself: it is known by its
// partitions, of which the oldest go and new ones come.
func (now *tableCensus) follow(was tableCensus) {
	for i := range now.DBs {
		db := &now.DBs[i]
		old := was.db(*db)
		if old == nil {
			continue
		}
		here := map[string]bool{}
		for _, t := range db.Tables {
			here[t.Name] = true
		}
		byFile, byName := map[int64]*censusTable{}, map[string]*censusTable{}
		for j := range old.Tables {
			t := &old.Tables[j]
			byName[t.Name] = t
			for _, f := range t.Files {
				byFile[f] = t
			}
		}
		for j := range db.Tables {
			t := &db.Tables[j]
			if b := byName[t.Name]; b != nil && slices.ContainsFunc(t.Files, func(f int64) bool { return slices.Contains(b.Files, f) }) {
				t.OID = b.OID
				continue
			}
			for _, f := range t.Files {
				if b := byFile[f]; b != nil && !here[b.Name] { // it was renamed
					t.OID = b.OID
					break
				}
			}
		}
	}
}

// countDeleted remembers of a table that it ran empty before, which InnoDB does not count: a queue does.
func (now *tableCensus) countDeleted(was tableCensus) {
	for i := range now.DBs {
		db := &now.DBs[i]
		before := was.db(*db).index(*db).byOID
		for j := range db.Tables {
			t := &db.Tables[j]
			if b := before[t.OID]; b != nil {
				if t.Deleted = b.Deleted; b.Rows > 0 && t.Rows >= 0 && t.Rows*10 < b.Rows {
					t.Deleted += b.Rows
				}
			}
		}
	}
}

// ---- when they went ------------------------------------------------------------------------------------

// searchBinlog reads the binary log between two rounds for what became of the lost tables. A position in
// it is told like one in Postgres's log: the file's number, then where in the file.
func (s *Server) searchBinlog(ctx context.Context, t *dbTarget, was tableCensus, lost []lostTable) (walFindings, error) {
	f := walFindings{files: map[string]walEvent{}, deletes: map[string]map[uint64]walDelete{}, databases: map[int64]walEvent{}}
	from, ok := parseLSN(was.LSN)
	if !ok {
		return f, errors.New("the position in the log is not known")
	}
	target, _ := s.backupTarget(ctx)
	if _, err := s.shipBinlogsOf(ctx, t.sv.ID, t.env.ID, *t.dep.NodeID, workloadName(t.sv.Slug, t.dep.ID, 0), target, true); err != nil {
		return f, fmt.Errorf("copy the newest binary log: %w", err)
	}
	copies, err := s.binlogCopies(ctx, t.sv.ID, t.env.ID, int64(from>>32))
	if err != nil {
		return f, err
	}
	if len(copies) == 0 || binlogNumber(copies[0].name) != int64(from>>32) {
		return f, errors.New("a part of the log was not copied")
	}
	files, err := s.binlogRefs(ctx, copies, *t.dep.NodeID)
	if err != nil {
		return f, err
	}
	req := protocol.BinlogSearchRequest{Files: files, StartPos: int64(from & 0xFFFFFFFF)}
	for _, l := range lost {
		req.Tables = append(req.Tables, protocol.BinlogTable{Database: l.Database, Name: l.Name})
	}
	ctx, cancel := context.WithTimeout(ctx, walTimeout)
	defer cancel()
	var res protocol.BinlogSearchResult
	if err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestBinlogSearch, req, nil, &res); err != nil {
		return f, err
	}
	if len(res.Tables) != len(lost) {
		return f, errors.New("the answer makes no sense")
	}
	for i, w := range res.Tables {
		f.tookFrom(lost[i], w)
	}
	f.complete = !res.Unreadable
	return f, nil
}

// moved are tables that are in another database now: InnoDB numbers them across all.
func (now tableCensus) moved(l lostTable) bool {
	return !l.Emptied && slices.ContainsFunc(now.DBs, func(d censusDB) bool {
		return slices.ContainsFunc(d.Tables, func(t censusTable) bool {
			return slices.ContainsFunc(t.Files, func(f int64) bool { return slices.Contains(l.Files, f) })
		})
	})
}

// tookFrom notes what the log says of one table.
func (f *walFindings) tookFrom(l lostTable, w protocol.BinlogWent) {
	if w.File == "" {
		return
	}
	e := walEvent{lsn: uint64(binlogNumber(w.File))<<32 | uint64(w.Pos), at: time.Unix(w.At, 0).UTC()}
	switch {
	case l.NoDatabase:
		if w.Share > 0 {
			return
		}
		if was, ok := f.databases[l.DatabaseID]; !ok || e.lsn < was.lsn {
			f.databases[l.DatabaseID] = e
		}
	case w.Share == 0:
		for _, n := range l.Files {
			f.files[walFile(l.DatabaseID, n)] = e
		}
	case w.Share >= 0.8 && len(l.Files) > 0:
		// One transaction took them, or nearly all. How many rows that were is what the table had.
		f.deletes[walFile(l.DatabaseID, l.Files[0])] = map[uint64]walDelete{e.lsn: {e, max(l.Rows, emptiedFrom)}}
	}
}
