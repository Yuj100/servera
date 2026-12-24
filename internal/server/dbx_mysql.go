package server

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/servera-build/servera/internal/dbengine"
)

// MySQL and MariaDB for the database browser (ADR 0026): every request is one script for the
// server's own client, fed on stdin inside the database's container. Results come back as the
// client's XML (it tells NULL from the text "NULL"); --binary-mode turns off the client's own
// commands (system, source), so only SQL runs.

// mysqlCmd runs the image's client (mysql or mariadb) as root on the default database.
func mysqlCmd(template string) []string { return mysqlCmdAs(template, "root", "$MYSQL_ROOT_PASSWORD") }

func mysqlCmdAs(template, user, password string) []string {
	return []string{"sh", "-c", `MYSQL_PWD="` + password + `" exec "` + dbengine.Of(template).Client + `" -h 127.0.0.1 -u ` + user + ` --binary-mode --xml --default-character-set=utf8mb4 "$MYSQL_DATABASE"`}
}

// mysqlMark separates Servera's statements from the person's in a query's output.
const (
	mysqlMark     = "servera_mark"
	mysqlAffected = "servera_affected"
)

func myIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

// myLit is a string literal that needs no escaping in any SQL mode: the text's UTF-8 bytes in hex.
func myLit(s string) string {
	if s == "" {
		return "''"
	}
	return "_utf8mb4 X'" + hex.EncodeToString([]byte(s)) + "'"
}

func (t *dbTarget) mariadb() bool { return t.sv.Template == "mariadb" }

// mysqlTimeout limits every statement of the session (MariaDB) or every SELECT (MySQL, which has
// no limit for other statements; the request's own timeout ends those).
func (t *dbTarget) mysqlTimeout(d time.Duration) string {
	if t.mariadb() {
		return fmt.Sprintf("SET SESSION max_statement_time = %d;\n", int(d.Seconds()))
	}
	return fmt.Sprintf("SET SESSION max_execution_time = %d;\n", d.Milliseconds())
}

// myRun runs a script and returns the result sets it printed; a failure carries the server's words.
func (s *Server) myRun(ctx context.Context, t *dbTarget, script string, timeout time.Duration) ([]myResult, bool, error) {
	cmd, env := mysqlCmd(t.sv.Template), map[string]string(nil)
	if t.reader != "" {
		cmd, env = mysqlCmdAs(t.sv.Template, dbengine.Reader, "$SERVERA_READER"), map[string]string{"SERVERA_READER": t.reader}
	}
	res, err := s.dbExec(ctx, t, cmd, env, script, timeout+15*time.Second)
	if err != nil {
		return nil, false, err
	}
	sets, perr := parseMySQLXML(res.Stdout)
	if res.ExitCode != 0 {
		return sets, res.Truncated, mysqlError(res.Stderr)
	}
	if perr != nil && !res.Truncated {
		return nil, false, fmt.Errorf("read the result: %w", perr)
	}
	return sets, res.Truncated, nil
}

// myError is the server's error, with its number and the script line it happened on.
type myError struct {
	Code    int
	Line    int
	Message string
}

func (e *myError) Error() string { return e.Message }

// asMyError finds the server's error inside the validation error myRun returns.
func asMyError(err error) (*myError, bool) {
	var ve validationError
	if errors.As(err, &ve) {
		me, ok := ve.error.(*myError)
		return me, ok
	}
	return nil, false
}

var mysqlErrLine = regexp.MustCompile(`(?m)^ERROR (\d+) \([0-9A-Z]+\)(?: at line (\d+))?: (.*)$`)

// mysqlError keeps the server's own message, without the client's "ERROR 1064 (42000) at line 3"
// (the line counts Servera's script) and MariaDB's echo of the statement.
func mysqlError(stderr string) error {
	if m := mysqlErrLine.FindStringSubmatch(stderr); m != nil {
		code, _ := strconv.Atoi(m[1])
		line, _ := strconv.Atoi(m[2])
		return validationError{&myError{Code: code, Line: line, Message: strings.TrimSpace(m[3])}}
	}
	var keep []string
	for _, l := range strings.Split(stderr, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "-----") || strings.Contains(l, "Using a password") || strings.HasPrefix(l, "WARNING") {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) == 0 {
		return validationError{errors.New("the query failed")}
	}
	return validationError{errors.New(strings.Join(keep, "\n"))}
}

// myResult is one result set the client printed: the statement and its rows.
type myResult struct {
	Statement string
	Columns   []string
	Rows      [][]*string
}

// parseMySQLXML reads the client's --xml output: one <resultset> per statement that returned rows.
// Bytes that XML cannot hold (binary values) are replaced first, so one value cannot spoil the rest.
func parseMySQLXML(out string) ([]myResult, error) {
	dec := xml.NewDecoder(strings.NewReader(xmlSafe(out)))
	dec.Strict = false
	var sets []myResult
	var cur *myResult
	var row []*string
	var inField, isNil bool
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return sets, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "resultset":
				sets = append(sets, myResult{Columns: []string{}, Rows: [][]*string{}})
				cur = &sets[len(sets)-1]
				for _, a := range el.Attr {
					if a.Name.Local == "statement" {
						cur.Statement = a.Value
					}
				}
			case "row":
				row = []*string{}
			case "field":
				inField, isNil = true, false
				b.Reset()
				name := ""
				for _, a := range el.Attr {
					switch a.Name.Local {
					case "name":
						name = a.Value
					case "nil":
						isNil = a.Value == "true"
					}
				}
				if cur != nil && len(cur.Rows) == 0 && len(row) == len(cur.Columns) {
					cur.Columns = append(cur.Columns, name)
				}
			}
		case xml.CharData:
			if inField {
				b.Write(el)
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "field":
				inField = false
				if isNil {
					row = append(row, nil)
				} else {
					v := b.String()
					row = append(row, &v)
				}
			case "row":
				if cur != nil {
					cur.Rows = append(cur.Rows, row)
				}
			case "resultset":
				cur = nil
			}
		}
	}
	return sets, nil
}

// xmlSafe makes text parseable XML: invalid UTF-8 and control characters other than tab and
// newlines become U+FFFD.
func xmlSafe(s string) string {
	ok := utf8.ValidString(s)
	if ok {
		for i := 0; i < len(s); i++ {
			if c := s[i]; c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
				ok = false
				break
			}
		}
	}
	if ok {
		return s
	}
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "�") {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			r = '�'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// myJSON reads a script whose one result is a JSON document in one field.
func (s *Server) myJSON(ctx context.Context, t *dbTarget, script string, out any) error {
	sets, _, err := s.myRun(ctx, t, script, 15*time.Second)
	if err != nil {
		return err
	}
	for i := len(sets) - 1; i >= 0; i-- {
		if len(sets[i].Rows) == 1 && len(sets[i].Rows[0]) == 1 && sets[i].Rows[0][0] != nil {
			return json.Unmarshal([]byte(*sets[i].Rows[0][0]), out)
		}
	}
	return errors.New("the database returned nothing")
}

// mySystemSchemas are the server's own; the browser lists the others.
const mySystemSchemas = `('mysql', 'information_schema', 'performance_schema', 'sys')`

// ---- tables ---------------------------------------------------------------------------------------

func (s *Server) myTables(ctx context.Context, t *dbTarget) ([]pgTable, error) {
	var rows []struct {
		Schema   string `json:"schema"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Estimate *int64 `json:"estimate"`
		Bytes    *int64 `json:"bytes"`
		HasPK    int    `json:"hasPk"`
		Current  int    `json:"current"`
	}
	err := s.myJSON(ctx, t, `SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(
  'schema', t.TABLE_SCHEMA, 'name', t.TABLE_NAME, 'type', t.TABLE_TYPE, 'estimate', t.TABLE_ROWS,
  'bytes', t.DATA_LENGTH + t.INDEX_LENGTH, 'current', IF(t.TABLE_SCHEMA = DATABASE(), 1, 0),
  'hasPk', IF(EXISTS(SELECT 1 FROM information_schema.TABLE_CONSTRAINTS c WHERE c.TABLE_SCHEMA = t.TABLE_SCHEMA
    AND c.TABLE_NAME = t.TABLE_NAME AND c.CONSTRAINT_TYPE = 'PRIMARY KEY'), 1, 0))), JSON_ARRAY())
FROM information_schema.TABLES t WHERE t.TABLE_SCHEMA NOT IN `+mySystemSchemas+`;
`, &rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Current != b.Current {
			return a.Current > b.Current
		}
		if a.Schema != b.Schema {
			return a.Schema < b.Schema
		}
		return a.Name < b.Name
	})
	out := make([]pgTable, 0, len(rows))
	for _, r := range rows {
		tb := pgTable{Schema: r.Schema, Name: r.Name, Kind: "table", Estimate: -1, HasPK: r.HasPK == 1}
		if r.Type == "VIEW" || r.Type == "SYSTEM VIEW" {
			tb.Kind = "view"
		}
		if r.Estimate != nil && tb.Kind == "table" {
			tb.Estimate = *r.Estimate
		}
		if r.Bytes != nil {
			tb.Bytes = *r.Bytes
		}
		out = append(out, tb)
	}
	return out, nil
}

// myColumn is a column with what reading and writing it needs: binary values travel as hex and,
// like bit and spatial values, are not edited in the grid.
type myColumn struct {
	pgColumn
	DataType string `json:"-"`
}

func (c myColumn) binary() bool {
	switch c.DataType {
	case "binary", "varbinary", "tinyblob", "blob", "mediumblob", "longblob":
		return true
	}
	return false
}

func (c myColumn) spatial() bool {
	switch c.DataType {
	case "geometry", "point", "linestring", "polygon", "multipoint", "multilinestring", "multipolygon", "geometrycollection", "geomcollection":
		return true
	}
	return false
}

// selectExpr reads the column as text the grid can show.
func (c myColumn) selectExpr() string {
	id := myIdent(c.Name)
	if e := c.shown(); e != id {
		return e + " AS " + id
	}
	return id
}

func (c myColumn) shown() string {
	id := myIdent(c.Name)
	switch {
	case c.binary():
		return "CONCAT('0x', HEX(" + id + "))"
	case c.DataType == "bit":
		return "CAST(" + id + " AS UNSIGNED)"
	case c.spatial():
		return "ST_AsText(" + id + ")"
	}
	return id
}

// is is the condition that the column holds a value as the grid shows it, letter for letter: the
// column's own collation takes "a" for "A". Numbers and times are the same in more than one spelling.
func (c myColumn) is(v *string) string {
	id := myIdent(c.Name)
	if v == nil {
		return id + " IS NULL"
	}
	cond := "CAST(CAST(" + c.shown() + " AS CHAR) AS BINARY) = CAST(" + myLit(*v) + " AS BINARY)"
	switch c.DataType {
	case "tinyint", "smallint", "mediumint", "int", "bigint", "decimal", "float", "double", "date", "time", "datetime", "timestamp", "year":
		cond = "(" + cond + " OR " + id + " = " + myLit(*v) + ")"
	}
	return cond
}

// match compares the column with a value as the grid shows it.
func (c myColumn) match(v string) string {
	if c.binary() {
		return "CONCAT('0x', HEX(" + myIdent(c.Name) + ")) = " + myLit(v)
	}
	return myIdent(c.Name) + " = " + myLit(v)
}

func (s *Server) myColumns(ctx context.Context, t *dbTarget, schema, name string) ([]myColumn, error) {
	var rows []struct {
		Name     string  `json:"name"`
		Type     string  `json:"type"`
		DataType string  `json:"dataType"`
		Nullable string  `json:"nullable"`
		Default  *string `json:"default"`
		Key      string  `json:"key"`
		Extra    string  `json:"extra"`
		Position int     `json:"position"`
	}
	err := s.myJSON(ctx, t, fmt.Sprintf(`SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT('name', COLUMN_NAME, 'type', COLUMN_TYPE,
  'dataType', DATA_TYPE, 'nullable', IS_NULLABLE, 'default', COLUMN_DEFAULT, 'key', COLUMN_KEY, 'extra', EXTRA,
  'position', ORDINAL_POSITION)), JSON_ARRAY())
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = %s AND TABLE_NAME = %s;
`, myLit(schema), myLit(name)), &rows)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, validationError{fmt.Errorf("no table %s.%s", schema, name)}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Position < rows[j].Position })
	cols := make([]myColumn, 0, len(rows))
	for _, r := range rows {
		c := myColumn{pgColumn: pgColumn{Name: r.Name, Type: r.Type, Nullable: r.Nullable == "YES", PK: r.Key == "PRI"}, DataType: strings.ToLower(r.DataType)}
		extra := strings.ToLower(r.Extra)
		c.Default = r.Default
		if strings.Contains(extra, "auto_increment") {
			d := "auto_increment"
			c.Default = &d
		}
		// MariaDB writes a missing default as the text NULL.
		if c.Default != nil && *c.Default == "NULL" {
			c.Default = nil
		}
		c.Generated = (strings.Contains(extra, "generated") && !strings.Contains(extra, "default_generated")) ||
			c.binary() || c.spatial() || c.DataType == "bit"
		cols = append(cols, c)
	}
	return cols, nil
}

func myWhere(cols []myColumn, filters []rowFilter) (string, error) {
	known := map[string]myColumn{}
	for _, c := range cols {
		known[c.Name] = c
	}
	var conds []string
	for _, f := range filters {
		c, ok := known[f.Column]
		if !ok {
			return "", validationError{fmt.Errorf("no column %q", f.Column)}
		}
		id := myIdent(f.Column)
		text := "CAST(" + id + " AS CHAR)"
		if c.binary() {
			text = "CONCAT('0x', HEX(" + id + "))"
		}
		switch f.Op {
		case "eq":
			conds = append(conds, text+" = "+myLit(f.Value))
		case "neq":
			conds = append(conds, "NOT ("+text+" <=> "+myLit(f.Value)+")")
		case "contains":
			esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Value)
			conds = append(conds, text+" LIKE "+myLit("%"+esc+"%"))
		case "gt":
			conds = append(conds, id+" > "+myLit(f.Value))
		case "lt":
			conds = append(conds, id+" < "+myLit(f.Value))
		case "null":
			conds = append(conds, id+" IS NULL")
		case "notnull":
			conds = append(conds, id+" IS NOT NULL")
		default:
			return "", validationError{fmt.Errorf("unknown filter %q", f.Op)}
		}
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), nil
}

func (s *Server) myRows(ctx context.Context, t *dbTarget, q rowsQuery) (*RowsPage, error) {
	cols, err := s.myColumns(ctx, t, q.Schema, q.Name)
	if err != nil {
		return nil, err
	}
	where, err := myWhere(cols, q.Filters)
	if err != nil {
		return nil, err
	}
	table := myIdent(q.Schema) + "." + myIdent(q.Name)
	var names, pk []string
	for _, c := range cols {
		names = append(names, c.Name)
		if c.PK {
			pk = append(pk, c.Name)
		}
	}
	order, err := q.order(names, pk, myIdent, " DESC")
	if err != nil {
		return nil, err
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	exprs := make([]string, len(cols))
	for i, c := range cols {
		exprs[i] = c.selectExpr()
	}
	script := t.mysqlTimeout(20*time.Second) + "SET SESSION TRANSACTION READ ONLY;\nSTART TRANSACTION READ ONLY;\n" +
		fmt.Sprintf("SELECT %s FROM %s%s%s LIMIT %d OFFSET %d;\nROLLBACK;\n", strings.Join(exprs, ", "), table, where, order, q.Limit, q.Offset)
	sets, truncated, err := s.myRun(ctx, t, script, 20*time.Second)
	if err != nil {
		return nil, err
	}
	page := &RowsPage{resultRows: resultRows{Rows: [][]*string{}, Cut: [][2]int{}, Truncated: truncated}, Total: -1}
	if len(sets) > 0 {
		page.Rows = sets[len(sets)-1].Rows
	}
	if !q.Full {
		cutCells(&page.resultRows, cellLimit)
	}
	for _, c := range cols {
		page.Columns = append(page.Columns, c.pgColumn)
	}
	if q.NoCount {
		return page, nil
	}
	// Counting a large InnoDB table walks it: three seconds, then the table's estimate.
	count := "SELECT COUNT(*) AS n FROM " + table + where + ";\n"
	if t.mariadb() {
		count = "SET STATEMENT max_statement_time = 3 FOR " + count
	} else {
		count = strings.Replace(count, "SELECT ", "SELECT /*+ MAX_EXECUTION_TIME(3000) */ ", 1)
	}
	if cs, _, err := s.myRun(ctx, t, count, 10*time.Second); err == nil && len(cs) > 0 && len(cs[0].Rows) == 1 && cs[0].Rows[0][0] != nil {
		if n, err := strconv.ParseInt(*cs[0].Rows[0][0], 10, 64); err == nil {
			page.Total, page.Exact = n, true
		}
	}
	if !page.Exact {
		if ts, err := s.myTables(ctx, t); err == nil {
			for _, x := range ts {
				if x.Schema == q.Schema && x.Name == q.Name {
					page.Total = x.Estimate
				}
			}
		}
	}
	return page, nil
}

// cutCells shortens long values on a page; the row's detail reads them whole.
func cutCells(rs *resultRows, limit int) {
	for i, row := range rs.Rows {
		for j, v := range row {
			if v != nil && utf8.RuneCountInString(*v) > limit {
				short := string([]rune(*v)[:limit])
				row[j] = &short
				rs.Cut = append(rs.Cut, [2]int{i, j})
			}
		}
	}
}

// ---- query ----------------------------------------------------------------------------------------

// skipMySQL is the index just past the quote or comment that begins at i, or i when none does, and
// whether it is closed. Strings take backslash escapes; `#` and `-- ` start comments.
func skipMySQL(sql string, i int) (int, bool) {
	c, rest := sql[i], sql[i+1:]
	switch {
	case c == '\'' || c == '"' || c == '`':
		for i++; i < len(sql); i++ {
			if c != '`' && sql[i] == '\\' {
				i++
				continue
			}
			if sql[i] == c {
				if i+1 < len(sql) && sql[i+1] == c {
					i++
					continue
				}
				return i + 1, true
			}
		}
		return len(sql), false
	case c == '#' || c == '-' && strings.HasPrefix(rest, "-") && (len(rest) == 1 || rest[1] <= ' '):
		if end := strings.IndexByte(rest, '\n'); end >= 0 {
			return i + 1 + end, true
		}
		return len(sql), true
	case c == '/' && strings.HasPrefix(rest, "*"):
		if end := strings.Index(rest[1:], "*/"); end >= 0 {
			return i + 2 + end + 2, true
		}
		return len(sql), false
	}
	return i, true
}

// splitMySQL splits a script into statements at semicolons outside quotes and comments. exec is
// true when a comment holds SQL the server runs (/*! … */, and MariaDB's own /*M! … */), and open is
// where a quote or comment begins that is never closed, or -1.
func splitMySQL(sql string) (out []string, exec bool, open int) {
	start, open := 0, -1
	flush := func(end int) {
		if st := strings.TrimSpace(sql[start:end]); st != "" && strings.TrimSpace(stripMySQLComments(st)) != "" {
			out = append(out, st)
		}
		start = end + 1
	}
	for i := 0; i < len(sql); i++ {
		end, closed := skipMySQL(sql, i)
		if end > i {
			exec = exec || strings.HasPrefix(sql[i:], "/*!") || strings.HasPrefix(sql[i:], "/*M!")
			if !closed {
				open = i
			}
			i = end - 1
		} else if sql[i] == ';' {
			flush(i)
		}
	}
	if start < len(sql) {
		flush(len(sql))
	}
	return out, exec, open
}

// myWords are the words of a statement in lower case, and each sign that stands outside of them;
// strings and comments are left out, and a name in backticks keeps them.
func myWords(st string) (words []string) {
	for i := 0; i < len(st); {
		if end, _ := skipMySQL(st, i); end > i {
			if st[i] == '`' {
				words = append(words, strings.ToLower(st[i:end]))
			}
			i = end
			continue
		}
		from := i
		for i < len(st) && isIdentChar(st[i]) {
			i++
		}
		if i == from {
			i++
			if st[from] <= ' ' {
				continue
			}
		}
		words = append(words, strings.ToLower(st[from:i]))
	}
	return words
}

func stripMySQLComments(st string) string {
	for {
		st = strings.TrimSpace(st)
		if st == "" || strings.HasPrefix(st, "/*!") || strings.HasPrefix(st, "/*M!") || strings.IndexByte("'\"`", st[0]) >= 0 {
			return st
		}
		end, _ := skipMySQL(st, 0)
		if end == 0 {
			return st
		}
		st = st[end:]
	}
}

// myReadOnly says what of a query cannot run read-only: only statements that read are let through,
// and of those not the ones the login they run as (asReader) would refuse without saying why.
func myReadOnly(stmts []string) string {
	for _, st := range stmts {
		w := myWords(st)
		for len(w) > 0 && w[0] == "(" {
			w = w[1:]
		}
		if len(w) == 0 {
			continue
		}
		switch w[0] {
		case "select", "with", "show", "table", "values", "help":
		case "describe", "desc", "explain":
			if kw := explainsWrite(w); kw != "" {
				return kw
			}
		default:
			return strings.ToUpper(w[0])
		}
		for i := range w[1:] {
			switch two := strings.Trim(w[i], "`") + " " + w[i+1]; two {
			case "into outfile", "into dumpfile":
				return "SELECT … " + strings.ToUpper(two)
			case "load_file (": // it reads a file of the server, and is NULL for who may not
				return "the function LOAD_FILE"
			}
		}
		if w[0] == "show" && len(w) > 1 && (w[1] == "triggers" || w[1] == "events") {
			// Only who may change them sees them; for others the list of triggers is empty.
			return "SHOW " + strings.ToUpper(w[1])
		}
	}
	return ""
}

// myUnseen is a view of information_schema that is empty for who may not change what it lists.
func myUnseen(words []string) string {
	for i := 0; i+2 < len(words); i++ {
		if view := strings.Trim(words[i+2], "`"); strings.Trim(words[i], "`") == "information_schema" && words[i+1] == "." && (view == "triggers" || view == "events") {
			return view
		}
	}
	return ""
}

// myWhole sends a statement of a read-only query. Where one ends is the client's decision and the
// server's, by settings of their own (what a backslash is in a string). A text with nothing in it that
// could end it is sent as it is; any other as a value, from which the server prepares a single
// statement or none.
func myWhole(st string) string {
	if !strings.ContainsAny(st, ";\\") && !strings.Contains(strings.ToLower(st), "delimiter") {
		return ended(st)
	}
	return "SET @servera_query = " + myLit(st) + ";\nPREPARE servera_query FROM @servera_query;\nEXECUTE servera_query;\n"
}

// myQuery runs the person's SQL in one transaction, read-only unless write is set, and returns
// the result of its last statement, or how many rows it changed.
func (s *Server) myQuery(ctx context.Context, t *dbTarget, sql string, write bool) (*ResultSet, error) {
	stmts, exec, open := splitMySQL(sql)
	if open >= 0 {
		return nil, neverClosed(sql, open)
	}
	if len(stmts) == 0 {
		return nil, validationError{errors.New("there is no statement to run")}
	}
	for _, st := range stmts {
		if f := strings.Fields(strings.ToLower(stripMySQLComments(st))); len(f) > 0 && f[0] == "delimiter" {
			return nil, validationError{errors.New("DELIMITER is the client's command and cannot run here; send one statement at a time, or use the terminal (servera connect)")}
		}
	}
	if !write {
		if exec {
			return nil, validationError{errors.New("/*! … */ comments run SQL: turn on Allow Writes to run them")}
		}
		if kw := myReadOnly(stmts); kw != "" {
			return nil, validationError{fmt.Errorf("%s cannot run read-only: turn on Allow Writes to run it", kw)}
		}
		for _, st := range stmts {
			if view := myUnseen(myWords(st)); view != "" {
				return nil, validationError{fmt.Errorf("a read-only query does not see what is in information_schema.%s: turn on Allow Writes to run it", view)}
			}
		}
	}
	var b strings.Builder
	b.WriteString(t.mysqlTimeout(30 * time.Second))
	if write {
		b.WriteString("START TRANSACTION;\n")
	} else {
		b.WriteString("SET SESSION TRANSACTION READ ONLY;\nSTART TRANSACTION READ ONLY;\n")
	}
	statement := ended
	if !write {
		statement = myWhole
	}
	for _, st := range stmts[:len(stmts)-1] {
		b.WriteString(statement(st))
	}
	fmt.Fprintf(&b, "SELECT 1 AS %s;\n%sSELECT ROW_COUNT() AS %s;\n", mysqlMark, statement(stmts[len(stmts)-1]), mysqlAffected)
	if write {
		b.WriteString("COMMIT;\n")
	} else {
		b.WriteString("ROLLBACK;\n")
	}
	var sets []myResult
	var truncated bool
	run := func(t *dbTarget) (err error) {
		sets, truncated, err = s.myRun(ctx, t, b.String(), 30*time.Second)
		return err
	}
	var err error
	if write {
		err = run(t)
	} else {
		err = s.asReader(ctx, t, run)
	}
	if err != nil {
		if me, ok := asMyError(err); !write && ok && me.Code == 1792 {
			return nil, validationError{errors.New(me.Message + "\nThis query changes data: turn on Allow Writes to run it.")}
		}
		if !write {
			err = readerRefused(err)
		}
		return nil, err
	}
	rs := &ResultSet{Columns: []string{}, resultRows: resultRows{Rows: [][]*string{}, Cut: [][2]int{}, Truncated: truncated}}
	mark := -1
	for i, set := range sets {
		if len(set.Columns) == 1 && set.Columns[0] == mysqlMark {
			mark = i
		}
	}
	var affected *string
	for _, set := range sets[mark+1:] {
		if len(set.Columns) == 1 && set.Columns[0] == mysqlAffected && len(set.Rows) == 1 {
			affected = set.Rows[0][0]
			continue
		}
		rs.Columns, rs.Rows = set.Columns, set.Rows
	}
	if len(rs.Columns) == 0 && affected != nil {
		if n, err := strconv.Atoi(*affected); err == nil && n >= 0 {
			rs.Status = plural(n, "row") + " affected"
		} else {
			rs.Status = "OK"
		}
	}
	cutCells(&rs.resultRows, cellLimit)
	return rs, nil
}

// ---- changes ------------------------------------------------------------------------------------

// myHeld reads rows for refusedChange.
func (s *Server) myHeld(ctx context.Context, t *dbTarget, table string, known map[string]myColumn, changes []RowChange, where map[int]string, at []int) (map[int][]*string, error) {
	var b strings.Builder
	for _, i := range at {
		var held, same []string
		for _, c := range sortedKeys(changes[i].Was) {
			held = append(held, "CAST("+known[c].shown()+" AS CHAR)")
			same = append(same, "IF("+known[c].is(changes[i].Was[c])+", 'y', 'n')")
		}
		fmt.Fprintf(&b, "SELECT (SELECT JSON_ARRAY(%s) FROM %s WHERE %s) AS held;\n", strings.Join(append(held, same...), ", "), table, where[i])
	}
	sets, truncated, err := s.myRun(ctx, t, b.String(), 30*time.Second)
	if err != nil {
		return nil, err
	}
	if truncated || len(sets) != len(at) {
		return nil, errors.New("the rows could not be read")
	}
	rows := map[int][]*string{}
	for n, i := range at {
		if len(sets[n].Rows) != 1 || sets[n].Rows[0][0] == nil {
			continue
		}
		var held []*string
		if err := json.Unmarshal([]byte(*sets[n].Rows[0][0]), &held); err != nil {
			return nil, err
		}
		rows[i] = held
	}
	return rows, nil
}

// myApply applies edits in one transaction; each update and delete must touch exactly one row that
// still holds what was read, or nothing is changed. A temporary table with a CHECK is the guard: a count other than 1 fails it,
// the client stops, and the connection's end rolls the transaction back.
func (s *Server) myApply(ctx context.Context, t *dbTarget, schema, name string, changes []RowChange) (int, error) {
	cols, err := s.myColumns(ctx, t, schema, name)
	if err != nil {
		return 0, err
	}
	known, pk := map[string]myColumn{}, []myColumn{}
	for _, c := range cols {
		known[c.Name] = c
		if c.PK {
			pk = append(pk, c)
		}
	}
	table := myIdent(schema) + "." + myIdent(name)
	lit := func(v *string) string {
		if v == nil {
			return "NULL"
		}
		return myLit(*v)
	}
	lines := []string{"START TRANSACTION;", "CREATE TEMPORARY TABLE servera_guard (ok INT NOT NULL, CHECK (ok = 1));"}
	guardFor := map[int]int{} // script line → change
	guard := func(i int, stmt string) {
		lines = append(lines, stmt)
		guardFor[len(lines)] = i + 1
	}
	rowOf := map[int]string{}
	for i, ch := range changes {
		for c := range ch.Was {
			if _, ok := known[c]; !ok {
				return 0, validationError{fmt.Errorf("no column %q", c)}
			}
		}
		for c := range ch.Values {
			col, ok := known[c]
			if !ok {
				return 0, validationError{fmt.Errorf("no column %q", c)}
			}
			if col.Generated {
				return 0, validationError{fmt.Errorf("%s cannot be edited here", c)}
			}
		}
		var where []string
		if ch.Op == "update" || ch.Op == "delete" {
			if len(pk) == 0 {
				return 0, validationError{errors.New("rows can be edited only in tables with a primary key")}
			}
			for _, c := range pk {
				v, ok := ch.Key[c.Name]
				if !ok {
					return 0, validationError{fmt.Errorf("change %d does not say which row (%s)", i+1, c.Name)}
				}
				where = append(where, c.match(v))
			}
		}
		cond := strings.Join(where, " AND ")
		rowOf[i] = cond
		switch ch.Op {
		case "update":
			if len(ch.Values) == 0 {
				continue
			}
			var sets []string
			for _, c := range sortedKeys(ch.Values) {
				sets = append(sets, myIdent(c)+" = "+lit(ch.Values[c]))
			}
			held := cond
			for _, c := range sortedKeys(ch.Was) {
				held += " AND " + known[c].is(ch.Was[c])
			}
			// An update that changes nothing reports 0 rows: count the row it is meant for first, and hold
			// it, so that nobody changes it in between.
			guard(i, fmt.Sprintf("INSERT INTO servera_guard SELECT COUNT(*) FROM %s WHERE %s FOR UPDATE;", table, held))
			lines = append(lines, fmt.Sprintf("UPDATE %s SET %s WHERE %s;", table, strings.Join(sets, ", "), cond))
		case "delete":
			lines = append(lines, fmt.Sprintf("DELETE FROM %s WHERE %s;", table, cond))
			guard(i, "INSERT INTO servera_guard VALUES (ROW_COUNT());")
		case "insert":
			if len(ch.Values) == 0 {
				lines = append(lines, fmt.Sprintf("INSERT INTO %s () VALUES ();", table))
			} else {
				var names, vals []string
				for _, c := range sortedKeys(ch.Values) {
					names = append(names, myIdent(c))
					vals = append(vals, lit(ch.Values[c]))
				}
				lines = append(lines, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);", table, strings.Join(names, ", "), strings.Join(vals, ", ")))
			}
			guard(i, "INSERT INTO servera_guard VALUES (ROW_COUNT());")
		default:
			return 0, validationError{fmt.Errorf("unknown change %q", ch.Op)}
		}
	}
	lines = append(lines, "COMMIT;", "SELECT 'ok' AS servera_ok;")
	// Each statement is on its own line: the client names the line that failed.
	sets, _, err := s.myRun(ctx, t, strings.Join(lines, "\n")+"\n", 30*time.Second)
	if err != nil {
		if me, ok := asMyError(err); ok && (me.Code == 3819 || me.Code == 4025) {
			return 0, refusedChange(changes, guardFor[me.Line], func(at []int) (map[int][]*string, error) {
				return s.myHeld(ctx, t, table, known, changes, rowOf, at)
			})
		}
		return 0, err
	}
	if len(sets) == 0 || len(sets[len(sets)-1].Columns) != 1 || sets[len(sets)-1].Columns[0] != "servera_ok" {
		return 0, errors.New("the changes did not finish")
	}
	return len(changes), nil
}
