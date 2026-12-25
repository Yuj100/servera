package binlog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Event types a search reads the bodies of, and those whose bodies cannot be read.
const (
	queryEvent        = 2
	formatDescription = 15
	tableMap          = 19
	deleteRowsV1      = 25
	deleteRowsV2      = 32

	mysqlCompressed   = 40  // binlog_transaction_compression: a whole transaction in one event
	mariadbEncrypted  = 164 // what follows is not readable
	mariadbCompressed = 165 // … to 171, log_bin_compress: statements and rows
	mariadbLast       = 171

	longestStatement = 4 << 20 // a DROP TABLE that names some ten thousand tables
	longestFormat    = 4 << 10 // a format description has some hundred bytes: a version, and one for each type
)

// Table names a table, or with an empty Name a whole database.
type Table struct{ Database, Name string }

// fold is how names are compared: the log can have them as they were typed, on a server that keeps
// them in lower case.
func (t Table) fold() Table { return Table{strings.ToLower(t.Database), strings.ToLower(t.Name)} }

// Went is where in the log the rows of a table went: the transaction that took them.
type Went struct {
	File  string
	Start int64 // of the transaction: what is replayed up to here has the rows
	Time  uint32
}

// Search finds out when tables went (ADR 0126). Give it the files in order with File. A table that is
// renamed is followed: what happens to it under its new name counts from the renaming on, since only up
// to there it can be found under the name it is asked for by.
type Search struct {
	want    map[Table]bool
	names   map[Table]renamed // tables asked for that have another name now, by that name
	away    map[Table]bool    // … and by the one they had, which may be another table's now
	kept    map[Table]bool    // renamed or altered
	dropped map[Table]Went
	deleted map[Table]*deletes
	// Unreadable: a part of the log is compressed or encrypted, and what it holds is not known.
	Unreadable bool
}

type renamed struct {
	table Table // as it is asked for
	at    Went
}

type deletes struct {
	all, most int64 // bytes of deleted rows, of all transactions and of the one with the most
	at        Went
}

func NewSearch(tables []Table) *Search {
	s := &Search{want: map[Table]bool{}, names: map[Table]renamed{}, away: map[Table]bool{}, kept: map[Table]bool{}, dropped: map[Table]Went{}, deleted: map[Table]*deletes{}}
	for _, t := range tables {
		s.want[t.fold()] = true
	}
	return s
}

// Dropped is the first statement that took all rows of a table: it dropped, truncated or replaced it,
// deleted without a condition, or dropped its database.
func (s *Search) Dropped(t Table) (Went, bool) {
	w, ok := s.dropped[t.fold()]
	return w, ok
}

// Kept: the table was renamed or altered, and nothing dropped it.
func (s *Search) Kept(t Table) bool {
	_, dropped := s.dropped[t.fold()]
	return s.kept[t.fold()] && !dropped
}

// find is the table asked for that has this name now.
func (s *Search) find(t Table) (r renamed, ok bool) {
	t = t.fold()
	if r, ok = s.names[t]; ok {
		return r, true
	}
	return renamed{table: t}, s.want[t] && !s.away[t]
}

// in are the tables asked for that are in a database now.
func (s *Search) in(database string) (out []renamed) {
	database = strings.ToLower(database)
	for t := range s.want {
		if t.Database == database && !s.away[t] {
			out = append(out, renamed{table: t})
		}
	}
	for t, r := range s.names {
		if t.Database == database {
			out = append(out, r)
		}
	}
	return out
}

func (s *Search) rename(from, to Table, at Went) {
	r, ok := s.find(from)
	if !ok {
		return
	}
	if r.at.File == "" {
		r.at = at
	}
	s.kept[r.table] = true
	delete(s.names, from.fold())
	if to = to.fold(); to == r.table {
		delete(s.away, r.table)
		return
	}
	s.names[to], s.away[r.table] = r, true
}

// Deleted is the transaction that deleted the most of a table's rows, and its share of all that were
// deleted, from 0 to 1.
func (s *Search) Deleted(t Table) (w Went, share float64) {
	d := s.deleted[t.fold()]
	if d == nil {
		return Went{}, 0
	}
	return d.at, float64(d.most) / float64(d.all)
}

// File reads one file from position from on.
func (s *Search) File(name string, r io.Reader, from int64) error {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return fmt.Errorf("not a binary log: %w", err)
	}
	if !bytes.Equal(magic[:], Magic) {
		return errors.New("not a binary log")
	}
	// One transaction at a time: what it dropped, and how much it deleted from which table.
	at := Went{File: name}
	var drops []renamed
	rows := map[renamed]int64{}
	tables := map[uint64]renamed{}
	went := func(r renamed) Went {
		if r.at.File != "" {
			return r.at
		}
		return at
	}
	flush := func() {
		for _, r := range drops {
			if _, ok := s.dropped[r.table]; !ok {
				s.dropped[r.table] = went(r)
			}
		}
		for r, n := range rows {
			d := s.deleted[r.table]
			if d == nil {
				d = &deletes{}
				s.deleted[r.table] = d
			}
			if d.all += n; n > d.most {
				d.most, d.at = n, went(r)
			}
		}
		drops = nil
		clear(rows)
		clear(tables)
	}
	checksum := int64(0)
	var h [headerSize]byte
	for pos := int64(4); ; {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			flush()
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		kind, size := h[4], int64(binary.LittleEndian.Uint32(h[9:13]))
		if size < headerSize {
			return fmt.Errorf("event at %d has a size of %d", pos, size)
		}
		var keep int64
		switch {
		case kind == formatDescription:
			if keep = size - headerSize; keep > longestFormat {
				return fmt.Errorf("format description at %d has a size of %d", pos, size)
			}
		case pos < from:
		case kind == queryEvent:
			keep = min(size-headerSize, longestStatement)
		case kind == tableMap:
			keep = min(size-headerSize, 8+2*(1+256))
		case kind == deleteRowsV1, kind == deleteRowsV2:
			keep = 6
		}
		body := make([]byte, min(keep, size-headerSize))
		_, err := io.ReadFull(r, body)
		if err == nil {
			_, err = io.CopyN(io.Discard, r, size-headerSize-int64(len(body)))
		}
		if err != nil { // a file still being written may end inside an event
			flush()
			return nil
		}
		time, start := binary.LittleEndian.Uint32(h[0:4]), pos
		pos += size
		if kind == formatDescription {
			// Its last five bytes: whether events end with a checksum, and its own.
			if n := len(body); n >= 5 && body[n-5] == 1 {
				checksum = 4
			}
			continue
		}
		if start < from {
			continue
		}
		if startsTransaction(kind) {
			flush()
			at.Start, at.Time = start, time
			continue
		}
		if !outside[kind] && time > at.Time {
			at.Time = time
		}
		switch {
		case kind == queryEvent:
			if int64(len(body)) == size-headerSize {
				body = body[:max(0, int64(len(body))-checksum)]
			}
			did := read(statement(body))
			for _, t := range did.took {
				if t.Name == "" {
					drops = append(drops, s.in(t.Database)...)
				} else if r, ok := s.find(t); ok {
					drops = append(drops, r)
				}
			}
			for _, t := range did.deleted {
				if r, ok := s.find(t); ok {
					rows[r] += size - headerSize
				}
			}
			for _, t := range did.altered {
				if r, ok := s.find(t); ok {
					s.kept[r.table] = true
				}
			}
			for _, n := range did.renamed {
				s.rename(n[0], n[1], at)
			}
		case kind == tableMap:
			if id, t, ok := mapped(body); ok {
				delete(tables, id)
				if r, ok := s.find(t); ok {
					tables[id] = r
				}
			}
		case (kind == deleteRowsV1 || kind == deleteRowsV2) && len(body) == 6:
			if r, ok := tables[tableID(body)]; ok {
				rows[r] += size - headerSize
			}
		case kind == mysqlCompressed, kind >= mariadbEncrypted && kind <= mariadbLast:
			s.Unreadable = true
		}
	}
}

func startsTransaction(kind byte) bool {
	return kind == gtidLog || kind == anonymousGTIDLog || kind == taggedGTIDLog || kind == mariadbGTID
}

func tableID(b []byte) uint64 {
	return uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 | uint64(b[4])<<32 | uint64(b[5])<<40
}

// mapped reads a table map event: the number the row events after it use, and the table.
func mapped(b []byte) (id uint64, t Table, ok bool) {
	if len(b) < 9 {
		return 0, t, false
	}
	id, b = tableID(b), b[8:]
	for _, name := range []*string{&t.Database, &t.Name} {
		if len(b) < 1 || len(b) < int(b[0])+2 {
			return 0, t, false
		}
		*name, b = string(b[1:1+int(b[0])]), b[int(b[0])+2:] // a length, the name, a zero
	}
	return id, t, true
}

// statement reads a query event: the database it ran in, and its text.
func statement(b []byte) (database, sql string) {
	if len(b) < 13 {
		return "", ""
	}
	name, vars := int(b[8]), int(binary.LittleEndian.Uint16(b[11:13]))
	if b = b[13:]; len(b) < vars+name+1 {
		return "", ""
	}
	return string(b[vars : vars+name]), string(b[vars+name+1:])
}

// effect is what a statement does to whole tables.
type effect struct {
	took    []Table    // their rows are gone; without a name, a whole database is
	deleted []Table    // some of their rows are, how many is not known
	altered []Table    // they are what they were, in new files perhaps
	renamed [][2]Table // from, to
}

// read says what a statement does: DROP TABLE, TRUNCATE, DROP DATABASE and CREATE OR REPLACE take the
// rows, and so does DELETE, which the log has as a statement when it is not in ROW format.
func read(database, sql string) (did effect) {
	l := lexer{sql: sql}
	table := func(into *[]Table) bool {
		t, ok := l.table(database)
		if ok {
			*into = append(*into, t)
		}
		return ok
	}
	exists := func() { _ = l.word("IF") && l.word("EXISTS") }
	waits := func() { _ = l.word("NOWAIT") || l.word("WAIT") && l.token() } // MariaDB
	renames := func(from Table) bool {
		_ = l.word("TO") || l.word("AS") || l.symbol('=')
		to, ok := l.table(database)
		if ok {
			did.renamed = append(did.renamed, [2]Table{from, to})
		}
		return ok
	}
	switch {
	case l.word("DROP"):
		switch {
		case l.word("TABLE"), l.word("TABLES"):
			exists()
			for table(&did.took) && l.symbol(',') {
			}
		case l.word("DATABASE"), l.word("SCHEMA"):
			exists()
			if name, ok := l.name(); ok {
				did.took = append(did.took, Table{Database: name})
			}
		}
	case l.word("TRUNCATE"):
		_ = l.word("TABLE")
		table(&did.took)
	case l.word("CREATE"):
		if l.word("OR") && l.word("REPLACE") {
			switch {
			case l.word("TABLE"):
				table(&did.took)
			case l.word("DATABASE"), l.word("SCHEMA"):
				if name, ok := l.name(); ok {
					did.took = append(did.took, Table{Database: name})
				}
			}
		}
	case l.word("DELETE"):
		for l.word("LOW_PRIORITY") || l.word("QUICK") || l.word("IGNORE") {
		}
		if !l.word("FROM") {
			break
		}
		t, ok := l.table(database)
		if !ok {
			break
		}
		if l.symbol(';'); l.end() {
			did.took = append(did.took, t)
		} else {
			did.deleted = append(did.deleted, t)
		}
	case l.word("RENAME"):
		if !l.word("TABLE") && !l.word("TABLES") {
			break
		}
		exists()
		for {
			from, ok := l.table(database)
			if waits(); !ok || !renames(from) || !l.symbol(',') {
				break
			}
		}
	case l.word("ALTER"):
		for l.word("ONLINE") || l.word("IGNORE") {
		}
		if !l.word("TABLE") {
			break
		}
		exists()
		from, ok := l.table(database)
		if !ok {
			break
		}
		did.altered = append(did.altered, from)
		for !l.end() {
			if l.word("RENAME") && !l.word("COLUMN") && !l.word("INDEX") && !l.word("KEY") {
				renames(from)
				break
			}
			l.token()
		}
	}
	return did
}

// lexer reads the beginning of a statement, as far as its names go.
type lexer struct{ sql string }

// skip passes white space and comments. What a version comment holds is part of the statement.
func (l *lexer) skip() {
	for {
		l.sql = strings.TrimLeft(l.sql, " \t\r\n\f\v")
		end, after := "", 0
		switch {
		case strings.HasPrefix(l.sql, "/*!"), strings.HasPrefix(l.sql, "/*M!"):
			_, rest, _ := strings.Cut(l.sql, "!")
			l.sql = strings.TrimLeft(rest, "0123456789")
			continue
		case strings.HasPrefix(l.sql, "*/"):
			l.sql = l.sql[2:]
			continue
		case strings.HasPrefix(l.sql, "/*"):
			end, after = "*/", 2
		case strings.HasPrefix(l.sql, "#"), strings.HasPrefix(l.sql, "--") && (len(l.sql) == 2 || l.sql[2] <= ' '):
			end = "\n"
		default:
			return
		}
		_, l.sql, _ = strings.Cut(l.sql[after:], end)
	}
}

func plain(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (l *lexer) bare() string {
	l.skip()
	n := 0
	for n < len(l.sql) && plain(l.sql[n]) {
		n++
	}
	return l.sql[:n]
}

// word takes a keyword, if it is the next one.
func (l *lexer) word(w string) bool {
	if !strings.EqualFold(l.bare(), w) {
		return false
	}
	l.sql = l.sql[len(w):]
	return true
}

func (l *lexer) symbol(c byte) bool {
	l.skip()
	if l.sql == "" || l.sql[0] != c {
		return false
	}
	l.sql = l.sql[1:]
	return true
}

func (l *lexer) end() bool {
	l.skip()
	return l.sql == ""
}

// token passes a word, a quoted text or a single character.
func (l *lexer) token() bool {
	if l.end() {
		return false
	}
	if n := len(l.bare()); n > 0 {
		l.sql = l.sql[n:]
		return true
	}
	q, n := l.sql[0], 1
	if q == '\'' || q == '"' || q == '`' {
		for ; n < len(l.sql) && l.sql[n] != q; n++ { // a doubled quote is two texts, one after the other
			if l.sql[n] == '\\' && q != '`' {
				n++
			}
		}
		n++
	}
	l.sql = l.sql[min(n, len(l.sql)):]
	return true
}

// table takes a table's name, with its database or in the one the statement ran in.
func (l *lexer) table(database string) (t Table, ok bool) {
	t.Database = database
	if t.Name, ok = l.name(); ok && l.symbol('.') {
		t.Database = t.Name
		t.Name, ok = l.name()
	}
	return t, ok
}

func (l *lexer) name() (string, bool) {
	if w := l.bare(); w != "" {
		l.sql = l.sql[len(w):]
		return w, true
	}
	if l.sql == "" || l.sql[0] != '`' && l.sql[0] != '"' {
		return "", false
	}
	q := l.sql[:1]
	var b strings.Builder
	for rest := l.sql[1:]; ; {
		part, after, ok := strings.Cut(rest, q)
		if !ok {
			return "", false
		}
		b.WriteString(part)
		if !strings.HasPrefix(after, q) {
			l.sql = after
			return b.String(), true
		}
		b.WriteString(q)
		rest = after[1:]
	}
}
