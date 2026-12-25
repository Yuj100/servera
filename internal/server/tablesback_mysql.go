package server

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Bringing lost tables back into MySQL and MariaDB (ADR 0126). A statement that makes a table cannot be
// taken back there, so the tables are made, filled and counted in a schema beside the live one. Then one
// RENAME, which is all or nothing, puts them in their place.

//go:embed tablesback_mysql.sh
var backScriptMySQL string

const (
	backBeside = "servera_back_1" // one set of tables is brought back at a time
	backOdd    = "It is not an ordinary table and cannot be copied on its own: connect the service to the copy instead."
)

// myBackTable is a table or a view of one side.
type myBackTable struct {
	name, kind string
	bytes      int64
	columns    []myBackColumn
}

type myBackColumn struct {
	name      string
	float     bool
	generated bool
	needed    bool // it takes no row without a value
}

type myBackKey struct { // a foreign key
	name, table, schema, to string
	from, at                []string // columns
}

type myBackSide struct {
	tables   []myBackTable
	keys     []myBackKey
	triggers map[string][]string // by table: "INSERT" and so on
	create   map[string]string   // the statement that makes a table; of the copy
	database string              // … and the database
	full     map[string]bool     // whether a table has rows; of the live one
	routines bool
}

func (b myBackSide) table(name string) *myBackTable {
	if i := slices.IndexFunc(b.tables, func(t myBackTable) bool { return t.name == name }); i >= 0 {
		return &b.tables[i]
	}
	return nil
}

func myBackSQL(database string, mariadb bool) string {
	db, files := myLit(database), "information_schema.innodb_tablespaces"
	if mariadb {
		files = "information_schema.innodb_sys_tablespaces"
	}
	return `/*!80000 set session information_schema_stats_expiry = 0 */;
set session lock_wait_timeout = 5, time_zone = '+00:00', sql_mode = '';
select table_name as t, table_type as k, coalesce(data_length + index_length, 0) as b from information_schema.tables where table_schema = ` + db + ` order by table_name;
select table_name as t, column_name as c, data_type = 'float' as f, coalesce(generation_expression, '') <> '' as g, is_nullable = 'NO' and column_default is null and extra not like '%auto_increment%' and extra not like '%DEFAULT_GENERATED%' as n
  from information_schema.columns where table_schema = ` + db + ` order by table_name, ordinal_position;
select constraint_name as k, table_name as t, column_name as c, referenced_table_schema as s, referenced_table_name as r, referenced_column_name as rc
  from information_schema.key_column_usage where table_schema = ` + db + ` and referenced_table_name is not null order by table_name, constraint_name, ordinal_position;
select event_object_table as t, event_manipulation as e from information_schema.triggers where trigger_schema = ` + db + `;
select (select count(*) from information_schema.routines where routine_schema = ` + db + `) + (select count(*) from information_schema.events where event_schema = ` + db + `) as n;
select name as n, file_size as b from ` + files + ` where name like '%/%';`
}

// readMyBackSide reads one side; the results come in the order they are asked for.
func (s *Server) readMyBackSide(ctx context.Context, t *dbTarget, database string) (side myBackSide, err error) {
	sets, err := s.myAdmin(ctx, t, myBackSQL(database, t.mariadb()), false)
	if err != nil {
		return side, err
	}
	return parseMyBackSide(database, sets)
}

func parseMyBackSide(database string, sets []myResult) (side myBackSide, err error) {
	if len(sets) != 6 {
		return side, errors.New("its answer makes no sense")
	}
	side = myBackSide{triggers: map[string][]string{}, create: map[string]string{}, full: map[string]bool{}}
	at := map[string]int{}
	for i, r := 0, sets[0]; i < len(r.Rows); i++ {
		at[r.text(i, 0)] = i
		side.tables = append(side.tables, myBackTable{name: r.text(i, 0), kind: r.text(i, 1), bytes: r.number(i, 2)})
	}
	for i, r := 0, sets[1]; i < len(r.Rows); i++ {
		if j, ok := at[r.text(i, 0)]; ok {
			side.tables[j].columns = append(side.tables[j].columns, myBackColumn{r.text(i, 1), r.text(i, 2) == "1", r.text(i, 3) == "1", r.text(i, 4) == "1"})
		}
	}
	for i, r := 0, sets[2]; i < len(r.Rows); i++ {
		k := myBackKey{name: r.text(i, 0), table: r.text(i, 1), schema: r.text(i, 3), to: r.text(i, 4)}
		if n := len(side.keys); n == 0 || side.keys[n-1].name != k.name || side.keys[n-1].table != k.table {
			side.keys = append(side.keys, k)
		}
		last := &side.keys[len(side.keys)-1]
		last.from, last.at = append(last.from, r.text(i, 2)), append(last.at, r.text(i, 5))
	}
	for i, r := 0, sets[3]; i < len(r.Rows); i++ {
		side.triggers[r.text(i, 0)] = append(side.triggers[r.text(i, 0)], r.text(i, 1))
	}
	side.routines = sets[4].number(0, 0) > 0
	// The files say how large a table is; the statistics need a while after it was filled.
	files := map[string]int64{}
	for i, r := 0, sets[5]; i < len(r.Rows); i++ {
		schema, file, _ := strings.Cut(r.text(i, 0), "/")
		if file, _, _ = strings.Cut(file, "#"); mysqlName(schema) == database {
			files[mysqlName(file)] += r.number(i, 1)
		}
	}
	for i := range side.tables {
		side.tables[i].bytes = max(side.tables[i].bytes, files[side.tables[i].name])
	}
	return side, nil
}

// myBackInput is all that is known of one database before anything is decided.
type myBackInput struct {
	name        string
	gone        bool        // the database itself is
	tables      []lostTable // that went from it, the empty ones too
	there, here myBackSide  // the copy's, the live one's
}

// readMySQLBack reads both sides of one database.
func (s *Server) readMySQLBack(ctx context.Context, l DataLoss, live, copied *dbTarget, name string, gone bool) (in myBackInput, err error) {
	in = myBackInput{name: name, gone: gone}
	for _, t := range slices.Concat(l.lost, l.empty) {
		if t.Database == name {
			in.tables = append(in.tables, t)
		}
	}
	if in.there, err = s.readMyBackSide(ctx, copied, name); err != nil {
		return in, conflictError{fmt.Errorf("the copy could not be read: %w", err)}
	}
	if in.here, err = s.readMyBackSide(ctx, live, name); err != nil {
		return in, conflictError{fmt.Errorf("%s could not be read: %w", l.Service, err)}
	}
	var asked []string
	ask := "set session lock_wait_timeout = 5;\n"
	for _, t := range in.tables {
		if in.here.table(t.Name) != nil {
			asked = append(asked, t.Name)
			ask += "select exists (select 1 from " + myIdent(name) + "." + myIdent(t.Name) + ") as n;\n"
		}
	}
	if len(asked) > 0 {
		sets, err := s.myAdmin(ctx, live, ask, false)
		if err != nil || len(sets) != len(asked) {
			return in, conflictError{fmt.Errorf("%s could not be read: %w", l.Service, cmp.Or(err, errors.New("its answer makes no sense")))}
		}
		for i, n := range asked {
			in.here.full[n] = sets[i].text(0, 0) != "0"
		}
	}
	ask = "set session time_zone = '+00:00', sql_mode = '';\nshow create database " + myIdent(name) + ";\n"
	asked = nil
	for _, t := range in.there.tables {
		if t.kind == "BASE TABLE" && in.wanted(t.name) {
			asked = append(asked, t.name)
			ask += "show create table " + myIdent(name) + "." + myIdent(t.name) + ";\n"
		}
	}
	sets, err := s.myAdmin(ctx, copied, ask, false)
	if err != nil || len(sets) != len(asked)+1 {
		return in, conflictError{fmt.Errorf("the copy could not be read: %w", cmp.Or(err, errors.New("its answer makes no sense")))}
	}
	in.there.database = sets[0].text(0, 1)
	for i, n := range asked {
		in.there.create[n] = sets[i+1].text(0, 1)
	}
	return in, nil
}

// whole: nothing the copy has is left of the database, as after a DROP DATABASE. Then everything it had
// comes back, not only what is known to have gone.
func (in myBackInput) whole() bool {
	return in.gone || !slices.ContainsFunc(in.there.tables, func(t myBackTable) bool { return t.kind == "BASE TABLE" && in.here.table(t.name) != nil })
}

func (in myBackInput) wanted(name string) bool {
	return in.whole() || slices.ContainsFunc(in.tables, func(t lostTable) bool { return t.Name == name })
}

// myReference is a foreign key in a statement that makes a table, as the server itself writes it, a line
// of its own: a table in the same database is named without it.
var myReference = regexp.MustCompile("(?m)^  (CONSTRAINT `(?:[^`]|``)+` FOREIGN KEY \\((?:`(?:[^`]|``)+`(?:, ?)?)+\\) REFERENCES )((?:`(?:[^`]|``)+`\\.)?)(`(?:[^`]|``)+`)( \\(.*?)(,?)\n")

// withoutKeys takes the foreign keys out of a statement that makes a table, but for those to tables that
// are made with it. A key to a live table holds as soon as it is there, and would keep the app from
// deleting rows for as long as the tables are copied. They come back as what ALTER TABLE adds.
func withoutKeys(create, database string, made func(name string) bool) (without string, keys []string) {
	last := false
	without = myReference.ReplaceAllStringFunc(create, func(line string) string {
		m := myReference.FindStringSubmatch(line)
		if m[2] == "" {
			if made(strings.ReplaceAll(strings.Trim(m[3], "`"), "``", "`")) {
				return line
			}
			m[2] = myIdent(database) + "."
		}
		keys, last = append(keys, "add "+m[1]+m[2]+m[3]+m[4]), last || m[5] == ""
		return ""
	})
	if last { // the line before has a comma too many
		without = strings.Replace(without, ",\n)", "\n)", 1)
	}
	return without, keys
}

// decide works out what is made, what is filled and what is left alone, and the SQL for it.
func (in myBackInput) decide() (tables []BackTable, others []BackObject, step *backStep) {
	created := map[string]bool{}
	var work, filled []string
	add := func(name, action, why string, bytes int64) {
		tables = append(tables, BackTable{Database: in.name, Name: name, Action: action, Why: why, Bytes: bytes})
	}
	consider := func(name string, quiet bool) {
		skip := func(why string, bytes int64) {
			if !quiet {
				add(name, backSkip, why, bytes)
			}
		}
		c, now := in.there.table(name), in.here.table(name)
		switch {
		case c == nil:
			skip("It is not in the copy.", 0)
		case c.kind != "BASE TABLE" || in.there.create[name] == "":
			skip(backOdd, c.bytes)
		case strings.ContainsAny(name, "\n\r"):
			skip("Its name has a line break.", c.bytes)
		case now == nil:
			add(name, backCreate, "", c.bytes)
			created[name] = true
			work = append(work, name)
		case now.kind != "BASE TABLE":
			skip("Something else has its name now, and is left alone.", c.bytes)
		case in.here.full[name]:
			skip("It has rows now, and is left alone.", c.bytes)
		case unfit(c.columns, now.columns) != "":
			skip(unfit(c.columns, now.columns), c.bytes)
		case slices.Contains(in.here.triggers[name], "INSERT"):
			skip("It has a trigger that would run for every row that comes back.", c.bytes)
		case quiet: // it is there, and it never had rows
		default:
			add(name, backFill, "", c.bytes)
			filled = append(filled, name)
			work = append(work, name)
		}
	}
	seen := map[string]bool{}
	for _, t := range in.tables {
		if !seen[t.Name] {
			seen[t.Name] = true
			consider(t.Name, t.Empty)
		}
	}
	var views, triggers []string
	if in.whole() {
		for _, t := range in.there.tables {
			switch {
			case t.kind == "VIEW" && in.here.table(t.name) == nil && !strings.ContainsAny(t.name, "\n\r"):
				views = append(views, t.name)
				others = append(others, BackObject{Kind: "view", Name: t.name})
			case t.kind != "VIEW" && !seen[t.name]:
				consider(t.name, false)
			}
		}
	}
	if in.gone {
		others = append(others, BackObject{Kind: "database", Name: in.name})
	}
	if len(work) == 0 && len(views) == 0 && !in.gone {
		return tables, others, nil
	}

	db, side := myIdent(in.name), "`"+backBeside+"`"
	step = &backStep{database: in.name}
	made := []string{"create table servera_made (name varchar(64) character set utf8mb4 primary key, filled int not null) engine=InnoDB;", "insert into servera_made values (" + myLit(in.name) + ", 0);"}
	swap := []string{side + ".servera_made to " + side + ".servera_swapped"}
	var counts, keys, empty, after []string
	for i, name := range work {
		step.tables = append(step.tables, name)
		create, apart := withoutKeys(in.there.create[name], in.name, func(to string) bool { return created[name] && created[to] })
		made = append(made, create+";")
		counts = append(counts, fmt.Sprintf("select %d, count(*) from %s;", i, myIdent(name)))
		if created[name] {
			if len(apart) > 0 {
				keys = append(keys, "alter table "+side+"."+myIdent(name)+" "+strings.Join(apart, ", ")+";")
			}
			swap = append(swap, side+"."+myIdent(name)+" to "+db+"."+myIdent(name))
			if len(in.there.triggers[name]) > 0 {
				triggers = append(triggers, name)
			}
		}
	}
	var fill []string
	if len(filled) > 0 {
		locks := []string{side + ".servera_swapped write"}
		var copies []string
		for _, name := range filled {
			at, from := db+"."+myIdent(name), side+"."+myIdent(name)
			locks = append(locks, at+" write, "+from+" read")
			copies = append(copies, from)
			empty = append(empty, "select (select x.n from (select 1 as n union all select 2) x where exists (select 1 from "+at+"));")
			var columns []string
			for _, c := range in.there.table(name).columns {
				if !c.generated {
					columns = append(columns, myIdent(c.name))
				}
			}
			list := strings.Join(columns, ", ")
			fill = append(fill, "insert into "+at+" ("+list+") select "+list+" from "+from+";")
		}
		// Nobody else reads or writes them until this is committed.
		fill = slices.Concat([]string{"set session sql_mode = 'STRICT_ALL_TABLES,NO_AUTO_VALUE_ON_ZERO', autocommit = 0;", "lock tables " + strings.Join(locks, ", ") + ";"},
			empty, fill, []string{"update " + side + ".servera_swapped set filled = 1;", "commit;", "unlock tables;"})
		after = append(after, "drop table "+strings.Join(copies, ", ")+";")
	}
	put := keys
	if in.gone {
		put = append(put, in.there.database+";")
	}
	put = append(put, "rename table "+strings.Join(swap, ", ")+";")
	for _, k := range in.there.keys {
		if !slices.Contains(work, k.table) || created[k.table] && k.schema == in.name && created[k.to] {
			continue
		}
		var same, given []string
		for i := range k.from {
			same = append(same, "a."+myIdent(k.from[i])+" = b."+myIdent(k.at[i]))
			given = append(given, "a."+myIdent(k.from[i])+" is not null")
		}
		after = append(after, "select concat('servera-note: ', "+myLit(fmt.Sprintf("some rows of %s point to rows of %s that do not exist any more", k.table, k.to))+") from dual where exists (select 1 from "+
			db+"."+myIdent(k.table)+" a where "+strings.Join(given, " and ")+" and not exists (select 1 from "+myIdent(k.schema)+"."+myIdent(k.to)+" b where "+strings.Join(same, " and ")+"));")
	}
	for _, name := range work {
		if slices.ContainsFunc(in.there.table(name).columns, func(c myBackColumn) bool { return c.float && !c.generated }) {
			after = append(after, "select "+myLit("servera-note: the FLOAT values of "+name+" are rounded to six digits, as in every dump of MySQL. The copy can have more")+";")
		}
		after = append(after, "analyze table "+db+"."+myIdent(name)+";")
	}
	join := func(l []string) string { return strings.Join(l, "\n") }
	step.values = map[string]string{"TABLES": join(work), "MAKE": join(made), "COUNTS": join(counts), "EMPTY": join(empty), "SWAP": join(put), "FILL": join(fill),
		"TRIGGERS": join(triggers), "VIEWS": join(views), "AFTER": join(after)}
	step.whole = in.whole() && in.there.routines
	return tables, others, step
}

// unfit is why the rows of a table do not fit into the one that has its name now.
func unfit(had, has []myBackColumn) string {
	find := func(in []myBackColumn, name string) *myBackColumn {
		if i := slices.IndexFunc(in, func(c myBackColumn) bool { return strings.EqualFold(c.name, name) }); i >= 0 {
			return &in[i]
		}
		return nil
	}
	for _, c := range had {
		if now := find(has, c.name); !c.generated && (now == nil || now.generated) {
			return "Its column " + c.name + " is gone, so its rows do not fit."
		}
	}
	for _, c := range has {
		if c.needed && !c.generated && find(had, c.name) == nil {
			return "Its new column " + c.name + " needs a value that the rows do not have."
		}
	}
	return ""
}

// whatIsBackMySQL is whatIsBack for MySQL, where the tables that were made come first, at once, and the
// rows of those that were filled after them. said is what the script wrote down of the database it was at,
// and those before it are done.
func whatIsBackMySQL(tables []BackTable, said []string, cause error) error {
	var back, left []string
	for _, t := range tables {
		at := func(what string) bool {
			return slices.Contains(said, what+" "+strings.ToUpper(hex.EncodeToString([]byte(t.Database))))
		}
		if t.Action == backDone || at("filled") || t.Action == backCreate && at("swapped") {
			back = append(back, t.Name)
		} else {
			left = append(left, t.Name)
		}
	}
	switch {
	case len(back) == 0:
		return fmt.Errorf("%w. Nothing was changed", cause)
	case len(left) == 0:
		return nil
	}
	return fmt.Errorf("%w. Back are %s, not yet %s: try again for those", cause, strings.Join(back, ", "), strings.Join(left, ", "))
}
