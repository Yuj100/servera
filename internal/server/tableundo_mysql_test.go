package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/binlog"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// myPair is two real servers, the live one and the one its copy is made on, that a test talks to in the
// agent's place. SERVERA_TEST_MYSQL has their addresses, "127.0.0.1 127.0.0.2": root with MYSQL_PWD,
// the binary log on in ROW format, and the clients of that version (bash too) in the PATH, of which MySQL's
// own image lacks mysqlbinlog. The addresses have to differ: the scripts know no ports. The live one's data
// has to be readable here under its own path.
type myPair struct {
	*keptFixture
	template   string
	live, copy string
	base       []byte // the dump a recovery starts from
	said       string // by a script that failed
}

func newMyPair(t *testing.T) *myPair {
	hosts := strings.Fields(os.Getenv("SERVERA_TEST_MYSQL"))
	if len(hosts) != 2 {
		t.Skip("SERVERA_TEST_MYSQL is not set")
	}
	f := &myPair{keptFixture: newKeptFixture(t), template: "mysql", live: hosts[0], copy: hosts[1]}
	if strings.Contains(strings.ToLower(f.sql(t, f.live, "select version()")), "mariadb") {
		f.template = "mariadb"
	}
	for _, h := range hosts {
		for _, db := range f.databases(t, h) {
			f.sql(t, h, "drop database if exists "+myIdent(db))
		}
	}
	doc, _ := json.Marshal(model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: f.template}, Backup: model.BackupConfig{RetentionDays: 14}})
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.deployment.ID, doc)
	f.exec(t, `UPDATE service_instances SET config=$2, node_id=$3 WHERE service_id=$1`, f.service.ID, doc, f.deployment.NodeID)
	f.exec(t, `UPDATE services SET name='shopdb', template=$2 WHERE id=$1`, f.service.ID, f.template)
	fakeAgent(t, f.s, *f.deployment.NodeID, f.answer)
	return f
}

// client runs a command of the database's own clients.
func (f *myPair) client(stdin string, env map[string]string, cmd ...string) (string, string, int, error) {
	c := exec.Command(cmd[0], cmd[1:]...)
	c.Env = append(os.Environ(), "MYSQL_ROOT_PASSWORD="+os.Getenv("MYSQL_PWD"))
	for k, v := range env {
		c.Env = append(c.Env, k+"="+v)
	}
	var out, errs bytes.Buffer
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(stdin), &out, &errs
	err := c.Run()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return out.String(), errs.String(), exit.ExitCode(), nil
	}
	return out.String(), errs.String(), 0, err
}

func (f *myPair) sql(t *testing.T, host, sql string) string {
	t.Helper()
	out, errs, code, err := f.client(sql, nil, "bash", "-c", `exec "`+"$(command -v mysql || command -v mariadb)"+`" -h `+host+` -u root -N -B -r --default-character-set=utf8mb4`)
	if err != nil || code != 0 {
		t.Fatalf("%s\n%v %s", sql, err, errs)
	}
	return strings.TrimRight(strings.ReplaceAll(out, "\r", ""), "\n")
}

// databases are those that are not the server's own.
func (f *myPair) databases(t *testing.T, host string) []string {
	t.Helper()
	out := f.sql(t, host, "select schema_name from information_schema.schemata where schema_name not in ('mysql', 'sys', 'information_schema', 'performance_schema')")
	return strings.FieldsFunc(out, func(r rune) bool { return r == '\n' })
}

func (f *myPair) answer(kind string, payload json.RawMessage) (any, error) {
	at := func(container string) string {
		if container == workloadName(f.service.Slug, f.deployment.ID, 0) {
			return f.live
		}
		return f.copy
	}
	switch kind {
	case protocol.RequestExecCapture:
		var req protocol.ExecCaptureRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		for i := range req.Cmd {
			req.Cmd[i] = strings.ReplaceAll(req.Cmd[i], "127.0.0.1", at(req.Container))
		}
		out, errs, code, err := f.client(req.Stdin, req.Env, req.Cmd...)
		return protocol.ExecCaptureResult{Stdout: out, Stderr: errs, ExitCode: code}, err
	case protocol.RequestExec:
		var req protocol.ExecRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		req.Env["LIVE_HOST"], req.Env["COPY_HOST"] = f.live, f.copy
		script := filepath.ToSlash(filepath.Join(os.TempDir(), "servera-back-"+uuid.NewString()+".sh"))
		defer os.Remove(script)
		if err := os.WriteFile(script, []byte(req.Env["BACK_SCRIPT"]), 0o600); err != nil {
			return nil, err
		}
		delete(req.Env, "BACK_SCRIPT")
		out, errs, code, err := f.client("", req.Env, "bash", script)
		if err != nil {
			return nil, err
		}
		var lines printed
		for _, l := range strings.Split(strings.ReplaceAll(out+errs, "\r", ""), "\n") {
			lines = append(lines, protocol.LogLine{Line: l})
		}
		if code != 0 { // its exit code is told by the last line that is missing
			f.said = out + errs
		}
		return lines, nil
	case protocol.RequestBinlogShip:
		var req protocol.BinlogShipRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		res := protocol.BinlogShipResult{Enabled: true}
		script := `q() { "$(command -v mysql || command -v mariadb)" -h ` + at(req.Container) + ` -u root -N -B -e "$1"; }; q "flush binary logs; select @@log_bin_basename; show binary logs"`
		out, errs, code, err := f.client("", nil, "bash", "-c", script)
		if err != nil || code != 0 {
			return nil, fmt.Errorf("%w %s", err, errs)
		}
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), "\n")
		dir := filepath.Dir(strings.ReplaceAll(lines[0], `\\`, `\`))
		for _, l := range lines[1 : len(lines)-1] {
			name, _, _ := strings.Cut(l, "\t")
			if binlogNumber(name) > binlogNumber("x."+strings.TrimPrefix(filepath.Ext(req.LastFile), ".")) || req.LastFile == "" {
				res.Files = append(res.Files, protocol.BinlogFile{Name: name, Location: filepath.Join(dir, name), LastAt: time.Now().Unix()})
			}
		}
		return res, nil
	case protocol.RequestBinlogSearch: // as the agent does
		var req protocol.BinlogSearchRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		var tables []binlog.Table
		for _, x := range req.Tables {
			tables = append(tables, binlog.Table{Database: x.Database, Name: x.Name})
		}
		search := binlog.NewSearch(tables)
		for i, ref := range req.Files {
			from := int64(4)
			if i == 0 {
				from = req.StartPos
			}
			file, err := os.Open(ref.Location)
			if err != nil {
				return nil, err
			}
			err = search.File(ref.Name, bufio.NewReader(file), from)
			file.Close()
			if err != nil {
				return nil, err
			}
		}
		res := protocol.BinlogSearchResult{Unreadable: search.Unreadable}
		for _, x := range tables {
			w, dropped := search.Dropped(x)
			share := 0.0
			if !dropped {
				w, share = search.Deleted(x)
			}
			res.Tables = append(res.Tables, protocol.BinlogWent{File: w.File, Pos: w.Start, At: int64(w.Time), Share: share, Kept: search.Kept(x)})
		}
		return res, nil
	case protocol.RequestBinlogReplay:
		var req protocol.BinlogReplayRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if req.StopFile == "" || req.Files[len(req.Files)-1].Name != req.StopFile {
			return nil, fmt.Errorf("it stops at %q %d", req.StopFile, req.StopPos)
		}
		script := `set -e -o pipefail; m() { "$(command -v mysql || command -v mariadb)" -h ` + f.copy + ` -u root --binary-mode; }; m; `
		script += `"$(command -v mysqlbinlog || command -v mariadb-binlog)" --start-position=` + strconv.FormatInt(req.StartPos, 10) + ` --stop-position=` + strconv.FormatInt(req.StopPos, 10) + ` "$@" | m`
		args := []string{"bash", "-c", script, "bash"}
		for _, r := range req.Files {
			args = append(args, filepath.ToSlash(r.Location))
		}
		_, errs, code, err := f.client(string(f.base), nil, args...)
		if err == nil && code != 0 {
			err = errors.New(errs)
		}
		return protocol.BinlogReplayResult{}, err
	}
	return struct{}{}, nil
}

// backup takes the dump a recovery starts from.
func (f *myPair) backup(t *testing.T) {
	t.Helper()
	cmd := []string{"bash", "-c", `own=; "$(command -v mysql || command -v mariadb)" --version | grep -qi mariadb || own=--set-gtid-purged=OFF; "$(command -v mysqldump || command -v mariadb-dump)" -h ` + f.live + ` -u root $own --single-transaction --routines --triggers --events --databases -- "$@" || exit 1; "$(command -v mysql || command -v mariadb)" -h ` + f.live + ` -u root --force -N -B -e "show binary log status; show master status" 2>/dev/null >&2; true`, "bash"}
	out, errs, code, err := f.client("", nil, append(cmd, f.databases(t, f.live)...)...)
	if err != nil || code != 0 {
		t.Fatal(err, errs)
	}
	f.base = []byte(out)
	pos, _, _, err := f.client("show binary log status;\nshow master status;\n", nil, "bash", "-c", `"$(command -v mysql || command -v mariadb)" -h `+f.live+` -u root --force -N -B`)
	p := strings.Fields(pos)
	if err != nil || len(p) < 2 {
		t.Fatal(err, pos)
	}
	f.exec(t, `INSERT INTO backups (id, service_id, environment_id, kind, status, location, node_id, binlog_file, binlog_pos, created_at, finished_at) VALUES (gen_random_uuid(), $1, $2, 'logical', 'succeeded', '/x', $3, $4, $5::bigint, now() - interval '2 seconds', now() - interval '1 second')`,
		f.service.ID, f.env.ID, f.deployment.NodeID, p[0], p[1])
	if _, err := f.s.shipBinlogsOf(t.Context(), f.service.ID, f.env.ID, *f.deployment.NodeID, workloadName(f.service.Slug, f.deployment.ID, 0), nil, true); err != nil {
		t.Fatal(err)
	}
}

// shape is everything in a database, to compare.
func (f *myPair) shape(t *testing.T, host, db string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, l := range strings.Split(f.sql(t, host, "select table_name, table_type from information_schema.tables where table_schema = "+myLit(db)), "\n") {
		name, kind, _ := strings.Cut(l, "\t")
		if name == "" {
			continue
		}
		at := myIdent(db) + "." + myIdent(name)
		out[name] = f.sql(t, host, "show create table "+at)
		if kind == "BASE TABLE" {
			out[name] += "\n" + f.sql(t, host, "select * from "+at+" order by 1; select trigger_name, action_statement from information_schema.triggers where event_object_schema="+myLit(db)+" and event_object_table="+myLit(name))
		}
	}
	out[""] = f.sql(t, host, "select routine_name from information_schema.routines where routine_schema="+myLit(db))
	return out
}

func differ(was, is map[string]string) string {
	var b strings.Builder
	for k, v := range was {
		if is[k] != v {
			fmt.Fprintf(&b, "%s was\n%s\nand is\n%s\n", k, v, is[k])
		}
	}
	for k := range is {
		if _, ok := was[k]; !ok {
			fmt.Fprintf(&b, "%s is new\n", k)
		}
	}
	return b.String()
}

// myList is a name that is not ASCII. The clients on Windows take arguments in its own code page.
func myList() string {
	if runtime.GOOS == "windows" {
		return "a`b list"
	}
	return "müşteri-listesi"
}

const myShop = "create database shop default character set utf8mb4; create database `my-app`;\n" + "use shop;\n" + `
create table users (id int primary key auto_increment, name varchar(40) not null, up varchar(40) generated always as (upper(name)) stored, unique key (name)) comment 'who; REFERENCES x (id)';
create table accounts (id int primary key, note text);
create table orders (id int primary key auto_increment, user_id int not null, account_id int, parent int, blob_ blob, key (user_id), at timestamp not null default current_timestamp,
  constraint o_user foreign key (user_id) references users (id) on delete cascade, constraint o_account foreign key (account_id) references accounts (id), constraint o_parent foreign key (parent) references orders (id));
create table notes (id int primary key, order_id int, constraint n_order foreign key (order_id) references orders (id));
create table jobs (id int primary key, what varchar(20));
create table queue (id int primary key);
create table drafts (id int primary key);
create table parts (id int primary key) partition by range (id) (partition p0 values less than (100), partition p1 values less than maxvalue);
create table log (id int primary key auto_increment, what varchar(60));
` + "create table `müşteri-listesi` (id int primary key, `a``b` varchar(20));\ncreate table `my-app`.cities (id int primary key, name varchar(40) character set utf8mb4);\n" + `
` + "create table `ürün/#1` (id int primary key);\ninsert into `ürün/#1` values (1);\n" + `
create trigger o_log after insert on orders for each row insert into log (what) values (concat('order ', new.id));
create view big as select u.name, count(*) n from users u join orders o on o.user_id = u.id group by u.name;
create view ` + "`my-app`.names as select name from `my-app`.cities;\n" + `
create procedure ` + "`my-app`.hello() select 1;\n" + `
insert into users (name) select concat('user ', n) from (select a.d + 10*b.d + 100*c.d as n from (D) a, (D) b, (D) c) x;
insert into accounts values (1, 'one'), (2, 'two');
insert into orders (user_id, account_id, parent, blob_) select id, 1 + id % 2, null, unhex('00ff27') from users;
update orders set parent = 1 where id > 1;
insert into notes select id, id from orders where id <= 20;
insert into jobs select id, 'x;y' from users where id <= 200;
insert into queue select id from users where id <= 50;
insert into parts select id from users where id <= 300;
` + "insert into `müşteri-listesi` select id, 'ğüşiöç' from users where id <= 30;\ninsert into `my-app`.cities values (1, 'İzmir'), (2, 'Ağrı');\n"

func TestUndoOnMySQL(t *testing.T) {
	f := newMyPair(t)
	ctx := t.Context()
	digits := "select 0 as d union all select 1 union all select 2 union all select 3 union all select 4 union all select 5 union all select 6 union all select 7 union all select 8 union all select 9"
	f.sql(t, f.live, strings.NewReplacer("(D)", "("+digits+")", "`müşteri-listesi`", myIdent(myList())).Replace(myShop))
	f.backup(t)
	watched, err := f.s.watchedDatabases(ctx)
	if err != nil || len(watched) != 1 || watched[0].engine != "mysql" {
		t.Fatalf("watched: %v %v", watched, err)
	}
	live := watched[0]
	see := func() []DataLoss {
		t.Helper()
		for range 2 {
			if err := f.s.censusRound(ctx, live); err != nil {
				t.Fatal(err)
			}
		}
		all, err := f.store.losses(ctx, "l.service_id=$1", f.service.ID)
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	see()
	good, _, err := f.store.lastCensus(ctx, f.service.ID, f.env.ID)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int64{}
	for _, d := range good.list.DBs {
		for _, x := range d.Tables {
			rows[d.Name+"."+x.Name] = x.Rows
		}
	}
	want := map[string]int64{"shop.users": 1000, "shop.accounts": 2, "shop.orders": 1000, "shop.notes": 20, "shop.jobs": 200, "shop.queue": 50, "shop.drafts": 0, "shop.parts": 300, "shop.log": 1000,
		"shop." + myList(): 30, "shop.ürün/#1": 1, "my-app.cities": 2}
	if len(rows) != len(want) {
		t.Errorf("%v", rows)
	}
	for name, n := range want {
		if got := rows[name]; got < n*8/10 || got > n*12/10 {
			t.Errorf("%s has about %d rows, not %d", name, got, n)
		}
	}
	if good.list.LSN == "" || good.list.Cluster == "" {
		t.Errorf("%+v", good.list)
	}

	// What looks like a loss and is none.
	f.sql(t, f.live, `use shop; rename table accounts to accounts2; rename table accounts2 to accounts; alter table users engine=InnoDB; alter table jobs add column more int; alter table jobs drop column more;
		rename table drafts to `+"`my-app`.drafts; rename table notes to `my-app`.notes;"+` create table j2 like jobs; insert into j2 select * from jobs; rename table jobs to j1, j2 to jobs; drop table j1; alter table parts drop partition p0;`)
	for i := 1; i <= 50; i += 10 {
		f.sql(t, f.live, fmt.Sprintf("delete from shop.queue where id between %d and %d", i, i+9))
	}
	if all := see(); len(all) != 0 {
		t.Fatalf("no loss: %+v", all)
	}
	f.sql(t, f.live, "rename table `my-app`.drafts to shop.drafts, `my-app`.notes to shop.notes; insert into shop.accounts values (3, 'the last one')")
	see()

	// Rows of the same second as the statement that takes the tables.
	before, beside := f.shape(t, f.live, "shop"), f.shape(t, f.live, "my-app")
	f.sql(t, f.live, "use shop; set foreign_key_checks=0; drop table users, orders, drafts; truncate jobs; delete from "+myIdent(myList())+"; insert into accounts values (4, 'after');")
	all := see()
	if len(all) != 1 || !all[0].Exact || len(all[0].Tables) != 4 {
		t.Fatalf("%+v", all)
	}
	l := all[0]
	if l.Title != "4 tables in shopdb lost their rows" || l.Quiet {
		t.Errorf("%q", l.Title)
	}
	if l = f.reopen(t, l); l.Copy.State != "ready" {
		t.Fatalf("the copy: %+v", l.Copy)
	}
	if d := differ(before, f.shape(t, f.copy, "shop")); d != "" {
		t.Errorf("the copy:\n%s", d)
	}

	f.sql(t, f.live, "insert into shop.accounts values (5, 'later'); delete from shop.accounts where id = 1")
	// Somebody writes to one of them after the plan: it is left as it is, and so is everything.
	plan := f.bringBack(t, l, "insert into shop.jobs values (7, 'new')")
	if len(plan.Tables) != 5 {
		t.Errorf("the plan: %+v", plan.Tables)
	}
	if l, _ = f.store.loss(ctx, l.ID); l.BringBack.State != "failed" || l.BringBack.Detail != "a table has rows now. Nothing was changed." {
		t.Fatalf("%+v", l.BringBack)
	}
	if n := f.sql(t, f.live, "select count(*) from shop.jobs"); n != "1" {
		t.Errorf("%s rows where one was written", n)
	}
	f.sql(t, f.live, "delete from shop.jobs")
	f.bringBack(t, l, "")
	after := f.shape(t, f.live, "shop")
	delete(after, "accounts")
	expected := maps.Clone(before)
	delete(expected, "accounts")
	if d := differ(expected, after); d != "" {
		t.Errorf("not as it was:\n%s", d)
	}
	if l, _ = f.store.loss(ctx, l.ID); l.BringBack == nil || l.BringBack.State != "done" || !strings.Contains(l.BringBack.Detail, "Some rows of orders point to rows of accounts") {
		t.Errorf("%+v", l.BringBack)
	}
	// The keys work again, in both directions.
	if _, errs, code, _ := f.client("insert into shop.orders (user_id, account_id) values (1, 77);", nil, "bash", "-c", `"$(command -v mysql || command -v mariadb)" -h `+f.live+` -u root`); code == 0 || !strings.Contains(errs, "o_account") {
		t.Errorf("a key to a table that stayed: %s", errs)
	}
	if _, errs, code, _ := f.client("insert into shop.notes values (999, 9999);", nil, "bash", "-c", `"$(command -v mysql || command -v mariadb)" -h `+f.live+` -u root`); code == 0 || !strings.Contains(errs, "n_order") {
		t.Errorf("the key of a table that stayed: %s", errs)
	}
	if again, err := f.plan(t, l); err != nil || again.Problem == "" {
		t.Errorf("there is nothing more to bring back: %+v %v", again, err)
	}
	if n := f.sql(t, f.live, "select count(*) from information_schema.schemata where schema_name like 'servera%'"); n != "0" {
		t.Error("the schema beside it is left")
	}

	// The whole database, as an app makes its name again right after.
	see()
	f.exec(t, `UPDATE data_losses SET happened_at = happened_at - interval '1 minute'`) // what follows within ten seconds is one loss
	f.sql(t, f.live, "drop database `my-app`")
	all = see()
	if len(all) != 2 || all[0].Title != "The database my-app disappeared from shopdb" || !all[0].Exact {
		t.Fatalf("%+v", all)
	}
	f.sql(t, f.copy, "drop database shop; drop database `my-app`")
	if l = f.reopen(t, all[0]); l.Copy.State != "ready" {
		t.Fatalf("the copy: %+v", l.Copy)
	}
	f.bringBack(t, l, "")
	if d := differ(beside, f.shape(t, f.live, "my-app")); d != "" {
		t.Errorf("the database is not as it was:\n%s", d)
	}
}

// myUndo is one scenario of tables that go, on its own.
type myUndo struct {
	*myPair
	t      *testing.T
	target *dbTarget
}

// myRows makes numbers from 0 to 9999.
const myRows = "(select a.d+10*b.d+100*c.d+1000*e.d as n from (D) a, (D) b, (D) c, (D) e) x"

func newMyUndo(t *testing.T, schema string) *myUndo {
	t.Helper()
	f := newMyPair(t)
	digits := "(select 0 as d union all select 1 union all select 2 union all select 3 union all select 4 union all select 5 union all select 6 union all select 7 union all select 8 union all select 9)"
	users := "create table users (id int primary key, name varchar(40)); insert into users select n, concat('user ', n) from ROWS where n < 500; create table stays (id int primary key); insert into stays values (1), (2);"
	f.sql(t, f.live, "create database shop; create database `my-app`; use shop; "+strings.NewReplacer("(D)", digits).Replace(strings.ReplaceAll(users+schema, "ROWS", myRows)))
	f.sql(t, f.live, "do sleep(1)")
	f.backup(t)
	watched, err := f.s.watchedDatabases(t.Context())
	if err != nil || len(watched) != 1 {
		t.Fatal(watched, err)
	}
	u := &myUndo{f, t, watched[0]}
	if all := u.see(); len(all) != 0 {
		t.Fatalf("%+v", all)
	}
	return u
}

func (u *myUndo) see() []DataLoss {
	u.t.Helper()
	for range 2 {
		if err := u.s.censusRound(u.t.Context(), u.target); err != nil {
			u.t.Fatal(err)
		}
	}
	all, err := u.store.losses(u.t.Context(), "l.service_id=$1", u.service.ID)
	if err != nil {
		u.t.Fatal(err)
	}
	return all
}

// lost runs what takes these tables, and opens them again.
func (u *myUndo) lost(sql string, names ...string) DataLoss {
	u.t.Helper()
	u.sql(u.t, u.live, "use shop; "+sql)
	all := u.see()
	if len(all) != 1 || !all[0].Exact {
		u.t.Fatalf("%s: %+v", sql, all)
	}
	var got []string
	for _, x := range all[0].Tables {
		got = append(got, x.Name)
	}
	if slices.Sort(got); !slices.Equal(got, names) {
		u.t.Fatalf("%s: lost are %v, want %v", sql, got, names)
	}
	l := u.reopen(u.t, all[0])
	if l.Copy.State != "ready" {
		u.t.Fatalf("the copy: %+v", l.Copy)
	}
	return l
}

func (u *myUndo) count(table, want string) {
	u.t.Helper()
	if n := u.sql(u.t, u.live, "select count(*) from shop."+table); n != want {
		u.t.Errorf("%s has %s rows, want %s", table, n, want)
	}
}

func (u *myUndo) ended(l DataLoss, state, detail string) {
	u.t.Helper()
	got, err := u.store.loss(u.t.Context(), l.ID)
	if err != nil || got.BringBack.State != state || !strings.Contains(got.BringBack.Detail, detail) || (got.EndedWhy == lossBack) != (state == "done") {
		u.t.Errorf("%+v ended %q %v, want %s, %q", got.BringBack, got.EndedWhy, err, state, detail)
	}
	if n := u.sql(u.t, u.live, "select count(*) from information_schema.schemata where schema_name like 'servera%'"); n != "0" {
		u.t.Error("the schema beside it is left")
	}
}

// Somebody writes while the tables are on their way: what is said has to be what is so.
func TestUndoMeanwhileOnMySQL(t *testing.T) {
	u := newMyUndo(t, "create table settings (id int primary key, v varchar(20)); insert into settings select n, 'mine' from ROWS where n < 12;")
	l := u.lost("drop table users; truncate settings", "settings", "users")
	// The app makes the table again, as a migration does when it starts.
	u.bringBack(t, l, "create table shop.users (id int primary key, name varchar(40))")
	u.ended(l, "failed", "Nothing was changed")
	u.count("users", "0")
	// It writes to the one that is there: most of what it had, but none of the rows that went.
	u.sql(t, u.live, "drop table shop.users")
	u.bringBack(t, l, "insert into shop.settings select id + 100, 'default' from shop.stays")
	u.ended(l, "failed", "a table has rows now. Nothing was changed")
	u.count("settings", "2")
	u.sql(t, u.live, "delete from shop.settings")
	u.bringBack(t, l, "")
	u.ended(l, "done", "")
	u.count("users", "500")
	u.count("settings", "12")
}

// Servera stops in the middle and has to find out how far it came.
func TestUndoCutOffOnMySQL(t *testing.T) {
	u := newMyUndo(t, "create table jobs (id int primary key); insert into jobs select n from ROWS where n < 100;")
	l := u.lost("drop table users; truncate jobs", "jobs", "users")
	if err := u.store.SetDeploymentEnv(t.Context(), u.deployment.ID, map[string]string{"MYSQL_ROOT_PASSWORD": os.Getenv("MYSQL_PWD")}); err != nil {
		t.Fatal(err)
	}
	l.backTables = []BackTable{{Database: "shop", Name: "users", Action: backCreate}, {Database: "shop", Name: "jobs", Action: backFill}}
	state := func(name, filled string) string {
		return "create database servera_back_1; use servera_back_1; create table " + name + " (name varchar(64) character set utf8mb4 primary key, filled int not null); insert into " + name + " values ('shop', " + filled + ")"
	}
	for _, c := range []struct{ left, state, detail string }{
		{"", "failed", "Nothing was changed"},
		{"create database servera_back_1", "failed", "Nothing was changed"},
		{state("servera_made", "0"), "failed", "Nothing was changed"},
		{state("servera_swapped", "0"), "failed", "Back are users, not yet jobs"},
		{state("servera_swapped", "1"), "done", "cut off after the tables were back"},
	} {
		if c.left != "" {
			u.sql(t, u.live, c.left)
		}
		u.exec(t, `UPDATE data_losses SET back_state='running', back_started_at=now() WHERE id=$1`, l.ID)
		u.s.bringBack(l, nil, nil, nil)
		u.ended(l, c.state, c.detail)
	}
}

// A database of somebody else that has the name of the one the tables are made in stays as it is.
func TestUndoBesideAnotherOnMySQL(t *testing.T) {
	u := newMyUndo(t, "")
	l := u.lost("drop table users", "users")
	for _, theirs := range []struct{ made, count string }{
		{"create table servera_back_1.theirs (id int primary key)", "select count(*) from information_schema.tables where table_schema = 'servera_back_1' and table_name = 'theirs'"},
		{"create procedure servera_back_1.theirs() select 1", "select count(*) from information_schema.routines where routine_schema = 'servera_back_1' and routine_name = 'theirs'"},
	} {
		u.sql(t, u.live, "create database servera_back_1; "+theirs.made)
		u.bringBack(t, l, "do 1")
		got, err := u.store.loss(t.Context(), l.ID)
		if err != nil || got.BringBack.State != "failed" || !strings.Contains(got.BringBack.Detail, "a database named servera_back_1 is there that Servera did not make") || !strings.Contains(got.BringBack.Detail, "Nothing was changed") {
			t.Errorf("%+v %v", got.BringBack, err)
		}
		if n := u.sql(t, u.live, theirs.count); n != "1" {
			t.Errorf("%s: it is gone", theirs.made)
		}
		u.sql(t, u.live, "drop database servera_back_1")
	}
	u.bringBack(t, l, "")
	u.ended(l, "done", "")
	u.count("users", "500")
}

// Names that mean something to a shell, to SQL or to the clients are names like all others.
func TestUndoOddNamesOnMySQL(t *testing.T) {
	names := []string{"--all-databases", "-t", "--result-file=servera-odd", "it's", `a "b"`, "$(touch servera-odd)", "`touch servera-odd`", "x; drop table stays", `back\slash`, "100%_", " led", "*", "select"}
	base := "--x $(touch servera-odd)`" // mysqldump itself fails on a database with a quote in its name, and so does its backup
	if runtime.GOOS == "windows" {
		names, base = []string{"-t", "it's"}, "--x"
	}
	if err := os.Remove("servera-odd"); err == nil {
		t.Log("servera-odd was there")
	}
	var schema strings.Builder
	fill := func(db string) {
		for i, n := range names {
			at := myIdent(db) + "." + myIdent(n)
			fmt.Fprintf(&schema, "create table %s (id int primary key, %s varchar(40)); insert into %s select n, 'x' from ROWS where n < %d;\n", at, myIdent(n), at, 20+i)
			fmt.Fprintf(&schema, "create trigger %s.%s before insert on %s for each row set new.id = new.id;\n", myIdent(db), myIdent("t"+n), at)
			if strings.Contains(n, `\`) { // a view with one is what MariaDB 10.4's own dump fails on
				continue
			}
			fmt.Fprintf(&schema, "create view %s.%s as select * from %s;\n", myIdent(db), myIdent(n+" v"), at)
		}
	}
	fill("shop")
	fmt.Fprintf(&schema, "create database %s;\n", myIdent(base))
	fill(base)
	u := newMyUndo(t, schema.String())
	ctx := t.Context()

	before, whole := u.shape(t, u.live, "shop"), u.shape(t, u.live, base)
	var drop []string
	for _, n := range names {
		drop = append(drop, myIdent(n))
	}
	lost := slices.Sorted(slices.Values(names))
	l := u.lost("drop table "+strings.Join(drop, ", "), lost...)
	u.bringBack(t, l, "")
	u.ended(l, "done", "")
	if d := differ(before, u.shape(t, u.live, "shop")); d != "" {
		t.Errorf("not as it was:\n%s", d)
	}

	u.see()
	u.exec(t, `UPDATE data_losses SET happened_at = happened_at - interval '1 minute'`)
	u.sql(t, u.live, "drop database "+myIdent(base))
	all := u.see()
	if len(all) != 2 || !all[0].Exact {
		t.Fatalf("%+v", all)
	}
	for _, db := range u.databases(t, u.copy) {
		u.sql(t, u.copy, "drop database "+myIdent(db))
	}
	if l = u.reopen(t, all[0]); l.Copy.State != "ready" {
		t.Fatalf("the copy: %+v", l.Copy)
	}
	u.bringBack(t, l, "")
	if l, _ = u.store.loss(ctx, l.ID); l.BringBack.State != "done" {
		t.Errorf("%+v", l.BringBack)
	}
	if d := differ(whole, u.shape(t, u.live, base)); d != "" {
		t.Errorf("the database is not as it was:\n%s", d)
	}
	if _, err := os.Stat("servera-odd"); err == nil {
		t.Error("a name was run")
		_ = os.Remove("servera-odd")
	}
}

// Rows that go with those they point to are not in the log of every version.
func TestUndoCascadeOnMySQL(t *testing.T) {
	u := newMyUndo(t, `create table tenants (id int primary key); insert into tenants values (1);
		create table orders (id int primary key, u int, foreign key (u) references users (id) on delete cascade); insert into orders select n, n % 500 from ROWS where n < 5000;
		create table lines_ (id int primary key, o int, foreign key (o) references orders (id) on delete cascade); insert into lines_ select n, n from ROWS where n < 3000;
		create table bills (id int primary key, t int, foreign key (t) references tenants (id) on delete cascade); insert into bills select n, 1 from ROWS where n < 400;
		create table sessions (id int primary key, u int, foreign key (u) references stays (id) on delete cascade); insert into sessions select n, 1 + n % 2 from ROWS where n < 200;`)
	// A parent with a single row, and one whose rows go one by one, which is a queue's way.
	l := u.lost("delete from users; delete from tenants; delete from stays where id = 1; delete from stays where id = 2", "bills", "lines_", "orders", "users")
	u.bringBack(t, l, "")
	for name, n := range map[string]string{"users": "500", "orders": "5000", "lines_": "3000", "bills": "400", "sessions": "0"} {
		u.count(name, n)
	}
}

func TestNoLossOnMySQL(t *testing.T) {
	u := newMyUndo(t, "create table jobs (id int primary key, w varchar(20)); insert into jobs select n, 'x' from ROWS where n < 5000; create table notes (id int primary key); insert into notes select n from ROWS where n < 300;")
	little := ""
	for i := 0; i < 5000; i += 250 {
		little += fmt.Sprintf("delete from shop.jobs where id >= %d and id < %d; ", i, i+250)
	}
	if u.template == "mysql" { // a log that cannot be read says nothing
		little = "set session binlog_transaction_compression=ON; " + little
	}
	u.sql(t, u.live, "use shop; rename table users to members; alter table members modify name varchar(400) not null, algorithm=copy; alter table notes engine=MyISAM; "+little)
	if all := u.see(); len(all) != 0 {
		t.Errorf("%+v", all)
	}
	u.count("members", "500")
	u.count("jobs", "0")
}

func TestUndoRenamedOnMySQL(t *testing.T) {
	u := newMyUndo(t, "create table prices (id int primary key, f float); insert into prices select n, n / 3 from ROWS where n < 100;")
	l := u.lost("rename table users to members; drop table members; set session binlog_format='STATEMENT'; delete from prices", "prices", "users")
	u.bringBack(t, l, "")
	u.ended(l, "done", "FLOAT values of prices are rounded to six digits")
	u.count("users", "500")
	u.count("prices", "100")
}

func (f *myPair) reopen(t *testing.T, l DataLoss) DataLoss {
	t.Helper()
	ctx := t.Context()
	if problem := f.s.copyProblem(ctx, l); problem != "" {
		t.Fatal(problem)
	}
	f.exec(t, `UPDATE data_losses SET copy_state='preparing', copy_started_at=now() WHERE id=$1`, l.ID)
	done := make(chan struct{})
	go func() { f.s.makeCopy(l.ID, ""); close(done) }()
	for {
		select {
		case <-done:
			got, err := f.store.loss(ctx, l.ID)
			if err != nil {
				t.Fatal(err)
			}
			return got
		case <-time.After(200 * time.Millisecond): // the deployer's part
			var dep uuid.UUID
			if f.store.db.QueryRow(ctx, `SELECT d.id FROM deployments d JOIN data_losses l ON l.copy_service_id = d.service_id WHERE l.id=$1 AND d.status <> 'active'`, l.ID).Scan(&dep) == nil {
				if err := f.store.SetDeploymentEnv(ctx, dep, map[string]string{"MYSQL_ROOT_PASSWORD": os.Getenv("MYSQL_PWD")}); err != nil {
					t.Error(err)
				}
				f.exec(t, `UPDATE deployments SET status='active', node_id=$2, live_at=now() WHERE id=$1`, dep, f.deployment.NodeID)
			}
		}
	}
}

func (f *myPair) plan(t *testing.T, l DataLoss) (*BackPlan, error) {
	t.Helper()
	live, copied, err := f.s.backTargets(t.Context(), l)
	if err != nil {
		t.Fatal(err)
	}
	return f.s.planBack(t.Context(), l, live, copied)
}

func (f *myPair) bringBack(t *testing.T, l DataLoss, meanwhile string) *BackPlan {
	t.Helper()
	if err := f.store.SetDeploymentEnv(t.Context(), f.deployment.ID, map[string]string{"MYSQL_ROOT_PASSWORD": os.Getenv("MYSQL_PWD")}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.plan(t, l)
	if err != nil || plan.Problem != "" {
		t.Fatalf("%+v %v", plan, err)
	}
	live, copied, _ := f.s.backTargets(t.Context(), l)
	doing, _ := json.Marshal(plan.Tables)
	f.exec(t, `UPDATE data_losses SET back_state='running', back_tables=$2, back_started_at=now() WHERE id=$1`, l.ID, doing)
	l.backTables = slices.Clone(plan.Tables)
	if meanwhile != "" {
		f.sql(t, f.live, meanwhile)
		f.s.bringBack(l, plan, live, copied)
		return plan
	}
	f.s.bringBack(l, plan, live, copied)
	got, err := f.store.loss(t.Context(), l.ID)
	if err != nil || got.BringBack == nil || got.BringBack.State != "done" {
		t.Fatalf("%+v %v %s", got.BringBack, err, f.said)
	}
	return plan
}
