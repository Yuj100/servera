package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// printed is an answer of an agent that prints these lines before it is done.
type printed []protocol.LogLine

// fakeAgent puts an agent on a server that answers every request with what the test says.
func fakeAgent(t *testing.T, s *Server, node uuid.UUID, answer func(kind string, payload json.RawMessage) (any, error)) {
	t.Helper()
	bg := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		for c := wire.New(ws); ; {
			env, err := c.Recv(bg)
			if err != nil {
				return
			}
			var req protocol.Request
			if env.Type != protocol.TypeRequest || json.Unmarshal(env.Data, &req) != nil {
				continue
			}
			go func() {
				res := protocol.Result{}
				if out, err := answer(req.Kind, req.Payload); err != nil {
					res.Error = err.Error()
				} else {
					if lines, ok := out.(printed); ok {
						_ = c.Send(bg, protocol.TypeProgress, env.ID, lines)
						out = struct{}{}
					}
					res.OK = true
					res.Data, _ = json.Marshal(out)
				}
				_ = c.Send(bg, protocol.TypeResult, env.ID, res)
			}()
		}
	}))
	ws, _, err := websocket.Dial(bg, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ac := &agentConn{nodeID: node, connected: time.Now().Add(-time.Hour), features: []string{protocol.FeatureVolumeGC}, pending: map[string]*pendingRequest{}, conn: wire.New(ws)}
	go func() {
		for {
			env, err := ac.conn.Recv(bg)
			if err != nil {
				return
			}
			var lines []protocol.LogLine
			if env.Type == protocol.TypeProgress && json.Unmarshal(env.Data, &lines) == nil {
				if p := ac.get(env.ID); p != nil && p.progress != nil {
					p.progress(lines)
				}
			}
			var res protocol.Result
			if env.Type == protocol.TypeResult && json.Unmarshal(env.Data, &res) == nil {
				if p := ac.take(env.ID); p != nil {
					p.done <- res
				}
			}
		}
	}()
	s.hub.mu.Lock()
	s.hub.agents[node] = ac
	s.hub.status[node] = protocol.NodeStatus{Capacity: protocol.Capacity{MemoryBytes: 8 << 30, MemoryUsed: 2 << 30, DiskBytes: 100 << 30, DiskFree: 50 << 30}}
	s.hub.mu.Unlock()
	t.Cleanup(func() { ac.conn.Close("done"); srv.Close() })
}

// lossFixture is a running Postgres that archives its log, whose tables are what the test says.
type lossFixture struct {
	*keptFixture
	t *dbTarget

	mu    sync.Mutex
	now   tableCensus
	log   string // what the search in its log finds
	asked int    // rounds
	other []string
}

func (f *lossFixture) answer(kind string, payload json.RawMessage) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if kind != protocol.RequestExecCapture {
		f.other = append(f.other, kind)
		return struct{}{}, nil
	}
	var req protocol.ExecCaptureRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, err
	}
	switch {
	case req.Env["CENSUS_HEAD"] != "":
		f.asked++
		if len(f.now.DBs) == 0 {
			return protocol.ExecCaptureResult{ExitCode: 1, Stderr: "psql: error: the database system is starting up"}, nil
		}
		dbs := f.now.DBs
		f.now.DBs = nil
		var b strings.Builder
		_ = json.NewEncoder(&b).Encode(f.now)
		f.now.DBs = dbs
		for _, db := range dbs {
			_ = json.NewEncoder(&b).Encode(db)
		}
		return protocol.ExecCaptureResult{Stdout: b.String() + "@@end\n"}, nil
	case req.Env["SEGMENTS"] != "":
		return protocol.ExecCaptureResult{Stdout: f.log}, nil
	}
	return protocol.ExecCaptureResult{Stdout: "2026-12-22T13:01:59.5Z\n"}, nil
}

func newLossFixture(t *testing.T) *lossFixture {
	t.Helper()
	f := &lossFixture{keptFixture: newKeptFixture(t)}
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "postgres:18-alpine"}}
	cfg.Deploy.StartCommand = "postgres -c archive_mode=on"
	doc, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET config=$2 WHERE id=$1`, f.deployment.ID, doc)
	f.exec(t, `UPDATE service_instances SET config=$2, node_id=$3 WHERE service_id=$1`, f.service.ID, doc, f.deployment.NodeID)
	f.exec(t, `UPDATE services SET name='postgres' WHERE id=$1`, f.service.ID)
	fakeAgent(t, f.s, *f.deployment.NodeID, f.answer)
	watched, err := f.s.watchedDatabases(t.Context())
	if err != nil || len(watched) != 1 {
		t.Fatalf("watched: %v %v", watched, err)
	}
	f.t = watched[0]
	return f
}

// see is one round after another, a minute apart; the last is what the database goes on to say.
func (f *lossFixture) see(t *testing.T, minute int, rounds ...[]string) int {
	t.Helper()
	for i, tables := range rounds {
		c := round(minute+i, tables...)
		c.Bytes, c.LSN = 1<<30, fmt.Sprintf("0/%X", 0x1000000+(minute+i)*0x100)
		f.mu.Lock()
		f.now = c
		f.mu.Unlock()
		if err := f.s.censusRound(t.Context(), f.t); err != nil {
			t.Fatalf("round %d: %v", minute+i, err)
		}
	}
	return minute + len(rounds)
}

func (f *lossFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	f.one(t, &n, sql, args...)
	return n
}

func (f *lossFixture) all(t *testing.T) []DataLoss {
	t.Helper()
	all, err := f.store.losses(t.Context(), "l.service_id=$1", f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func (f *lossFixture) rows(t *testing.T) []Need {
	t.Helper()
	snap, err := f.s.lookForNeeds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(snap.rows, func(n Need) bool { return !strings.HasPrefix(n.ID, "tables") })
}

var shop = []string{"users 14310", "orders 90000", "carts 12", "drafts 0"}

// A table emptied by a DELETE looks like a queue that ran empty, unless the binary log is read. When it cannot
// be read this minute, the next one looks again, and only after some minutes is it left at that.
func TestABinaryLogIsReadAgain(t *testing.T) {
	for _, c := range []struct{ fails, losses int }{{0, 1}, {2, 1}, {100, 0}} {
		t.Run(fmt.Sprint(c.fails), func(t *testing.T) {
			f := newLossFixture(t)
			f.exec(t, `UPDATE services SET template='mysql' WHERE id=$1`, f.service.ID)
			f.exec(t, `INSERT INTO binlog_files (service_id, environment_id, name, node_id, location, size_bytes, sha256) VALUES ($1,$2,'binlog.000007',$3,'x',1,'')`, f.service.ID, f.deployment.EnvironmentID, *f.deployment.NodeID)
			f.t.engine, f.t.sv.Template = "mysql", "mysql"
			start := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)
			minute, rows, failed := 0, 90000, 0
			set := func(columns string, values ...any) string {
				var b strings.Builder
				b.WriteString("<resultset><row>")
				for i, name := range strings.Fields(columns) {
					fmt.Fprintf(&b, `<field name="%s">%v</field>`, name, values[i])
				}
				return b.String() + "</row></resultset>"
			}
			fakeAgent(t, f.s, *f.deployment.NodeID, func(kind string, payload json.RawMessage) (any, error) {
				switch kind {
				case protocol.RequestBinlogShip:
					if failed < c.fails {
						failed++
						return nil, errors.New("the disk is busy")
					}
					return protocol.BinlogShipResult{Enabled: true}, nil
				case protocol.RequestBinlogSearch:
					return protocol.BinlogSearchResult{Tables: []protocol.BinlogWent{{File: "binlog.000007", Pos: 500, At: start.Unix(), Share: 1}}}, nil
				}
				var req protocol.ExecCaptureRequest
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				out := ""
				switch q := req.Stdin; {
				case strings.Contains(q, "select version();"):
					out = set("v", "8.4.13") + set("File Position", "binlog.000007", 100+minute)
				case strings.Contains(q, "tablestats"):
					out = set("at cluster version bytes", start.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339Nano), "one", "8.4.13", 1<<20) +
						set("d", "shop") + set("i n c r b", 11, "shop/orders", 1, rows, 1<<20)
				case strings.Contains(q, "count(*)"):
					out = set("i n", 0, rows)
				}
				return protocol.ExecCaptureResult{Stdout: `<?xml version="1.0"?>` + out + set("servera_end", "servera_end")}, nil
			})
			for ; minute < 12; minute++ {
				if minute == 3 {
					rows = 0
				}
				if err := f.s.censusRound(t.Context(), f.t); err != nil && c.fails == 0 {
					t.Fatal(err)
				}
			}
			all := f.all(t)
			if len(all) != c.losses || c.losses > 0 && !all[0].Exact {
				t.Fatalf("%d losses, want %d: %+v", len(all), c.losses, all)
			}
			if c.fails == 100 && (failed < 4 || failed > 6) {
				t.Fatalf("the log was tried %d times", failed)
			}
		})
	}
}

// The card on the map says that the tables are gone, in red, for as long as the list of needs does, which
// says it once.
func TestTheCardSaysThatTablesAreGone(t *testing.T) {
	f := newLossFixture(t)
	card := func() []Attention {
		t.Helper()
		list, _, _, err := f.s.environmentServices(t.Context(), f.project, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(n canvasService) bool { return n.Service.ID == f.service.ID })
		return slices.DeleteFunc(list[i].Attention, func(a Attention) bool { return a.Kind != "tables" })
	}
	next := f.see(t, 0, shop, shop)
	if got := card(); len(got) != 0 {
		t.Fatalf("before: %+v", got)
	}
	f.see(t, next, []string{"drafts 0"}, []string{"drafts 0"})
	if got := card(); len(got) != 1 || got[0].Title != "3 tables disappeared" || !got[0].Broken || got[0].Idea {
		t.Errorf("gone: %+v", got)
	}
	snap, err := f.s.lookForNeeds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, n := range snap.rows {
		if strings.Contains(n.Title, "disappeared") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the list says it %d times: %+v", said, snap.rows)
	}
	f.exec(t, `UPDATE data_losses SET state='dismissed', ended_why='meant', ended_at=now()`)
	if got := card(); len(got) != 0 {
		t.Errorf("after: %+v", got)
	}
}

func TestCensusStoresWhatChanged(t *testing.T) {
	f := newLossFixture(t)
	lists := func() string {
		good, doubt, err := f.store.lastCensus(t.Context(), f.service.ID, f.env.ID)
		if err != nil || good == nil {
			t.Fatal(good, err)
		}
		s := fmt.Sprintf("%d tables at %s", len(good.list.DBs[0].Tables), good.list.At.Format("15:04"))
		if doubt != nil {
			s += fmt.Sprintf(", in doubt since %s", doubt.since.UTC().Format("15:04"))
		}
		return s
	}
	written := func() string {
		var xmin string
		if err := f.store.db.QueryRow(t.Context(), `SELECT md5(tables::text) FROM table_census WHERE NOT doubtful`).Scan(&xmin); err != nil {
			t.Fatal(err)
		}
		return xmin
	}
	m := f.see(t, 0, shop, shop, shop)
	before := written()
	m = f.see(t, m, shop)
	if got := lists(); got != "4 tables at 13:03" || written() != before {
		t.Errorf("after four rounds with the same tables: %s", got)
	}
	m = f.see(t, m, append(slices.Clone(shop), "invoices 5"))
	if got := lists(); got != "5 tables at 13:04" {
		t.Errorf("after a new table: %s", got)
	}
	// Gone once is no loss.
	m = f.see(t, m, []string{"orders 90100"})
	if got := lists(); got != "5 tables at 13:04, in doubt since 13:05" {
		t.Errorf("gone in one round: %s", got)
	}
	m = f.see(t, m, append(slices.Clone(shop), "invoices 5"))
	if got := lists(); got != "5 tables at 13:06" || len(f.all(t)) != 0 {
		t.Errorf("there again: %s, %d losses", got, len(f.all(t)))
	}
	// Another cluster has other numbers: a rebuilt database starts anew.
	c := round(m, "other 5")
	c.Cluster = "c2"
	f.now = c
	if err := f.s.censusRound(t.Context(), f.t); err != nil || len(f.all(t)) != 0 {
		t.Errorf("a rebuilt database: %v, %d losses", err, len(f.all(t)))
	}
	// What Servera itself writes anew is not looked at, and then it is where the next round starts.
	release, second := f.s.holdCensus(t.Context(), f.service.ID, f.env.ID), f.s.holdCensus(t.Context(), f.service.ID, f.env.ID)
	asked := f.asked
	m = f.see(t, m+1, []string{}, []string{})
	release()
	m = f.see(t, m, []string{})
	if f.asked != asked {
		t.Error("a database that is being restored was asked")
	}
	second()
	m = f.see(t, m, []string{"fresh 7"}, []string{"fresh 7"}, []string{"fresh 7"})
	if len(f.all(t)) != 0 {
		t.Errorf("a restored database: %+v", f.all(t))
	}
	f.see(t, m, []string{}, []string{})
	if len(f.all(t)) != 1 {
		t.Error("after it, it is watched again")
	}
	// One that does not answer says nothing.
	f.now = tableCensus{}
	if err := f.s.censusRound(t.Context(), f.t); err == nil {
		t.Error("no answer is not an empty list")
	}
}

func TestALossIsToldOnce(t *testing.T) {
	f := newLossFixture(t)
	f.log = "files\t0/1000150\t2026-12-22 13:01:59.216551\t5/" + fmt.Sprint(round(0, shop[0]).DBs[0].Tables[0].OID) + "\nend\n"
	m := f.see(t, 0, shop, shop, shop[1:])
	if len(f.all(t)) != 0 || len(f.rows(t)) != 0 {
		t.Fatal("one round is not enough")
	}
	m = f.see(t, m, shop[1:])
	all := f.all(t)
	if len(all) != 1 {
		t.Fatalf("%d losses, want 1", len(all))
	}
	l := all[0]
	if l.Title != "The table users disappeared from postgres" || l.Detail != "About 14,300 rows." || l.State != lossOpen || l.Quiet || !l.Exact || l.targetLSN != "0/1000150" ||
		!l.HappenedAt.Equal(time.Date(2026, 12, 22, 13, 1, 59, 216551000, time.UTC)) {
		t.Errorf("%+v", l)
	}
	rows := f.rows(t)
	if len(rows) != 1 || rows[0].Rank != needBroken || rows[0].Title != l.Title || rows[0].At == nil || !rows[0].At.Equal(l.HappenedAt) || rows[0].Snoozable ||
		rows[0].Action.Label != "See Why" || rows[0].Detail != "About 14,300 rows. It cannot be opened again: postgres had no base backup yet." || rows[0].AtAbout || rows[0].Action.ServiceID == nil || *rows[0].Action.ServiceID != l.ServiceID {
		t.Errorf("the row: %+v", rows)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action='database.tables_gone' AND target_id=$1 AND actor_kind='system'`, f.service.ID); n != 1 {
		t.Errorf("%d lines in the activity", n)
	}
	// Another one a few minutes later is another loss, with its own moment: its rows were written until then.
	f.log = "files\t0/1000900\t2026-12-22 13:03:59.5\t5/" + fmt.Sprint(round(0, shop[1]).DBs[0].Tables[0].OID) + "\nend\n"
	f.see(t, m, shop[2:], shop[2:])
	if all = f.all(t); len(all) != 2 || all[0].Title != "The table orders disappeared from postgres" || all[0].targetLSN != "0/1000900" || all[1].targetLSN != "0/1000150" || len(all[1].lost) != 1 || len(f.rows(t)) != 2 {
		t.Fatalf("the second one: %+v", all)
	}
}

// Two tables that go in one minute, with work in between, are two losses; a script that drops them one
// after the other is one.
func TestLossesBySecond(t *testing.T) {
	f := newLossFixture(t)
	file := func(table string) string { return "5/" + fmt.Sprint(round(0, table).DBs[0].Tables[0].OID) }
	went := func(second int, table string) string {
		return fmt.Sprintf("files\t0/%X\t2026-12-22 13:01:%02d\t%s\n", 0x1000000+second*256, second, file(table))
	}
	f.log = went(5, shop[0]) + went(7, shop[1]) + went(40, shop[2]) + "end\n"
	f.see(t, 0, shop, shop, shop[3:], shop[3:])
	all := f.all(t)
	if len(all) != 2 || lostNames(all[0].lost) != "carts" || lostNames(all[1].lost) != "orders, users" || all[1].HappenedAt.Second() != 5 || len(all[0].empty) != 0 {
		t.Fatalf("%+v", all)
	}
	if u := all[1].lost[1]; !u.Went.After(all[1].HappenedAt) {
		t.Errorf("the copy is from before the first, so the second's time is needed: %+v", u)
	}
}

func TestLossWhileADeployRuns(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	api, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	sv, err := f.store.GetService(ctx, f.service.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpsertVariables(ctx, f.project.ID, f.env.ID, &api.ID, map[string]string{"DATABASE_URL": "${{" + sv.Slug + ".DATABASE_URL}}"}, nil); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, status, trigger, config, source, created_at, build_finished_at, live_at) VALUES (gen_random_uuid(), $1, $2, 'active', 'push', '{}', '{}', $3, $4, $5)`,
		api.ID, f.env.ID, censusStart, censusStart.Add(time.Minute), censusStart.Add(2*time.Minute))
	other, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "site", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, status, trigger, config, source, created_at) VALUES (gen_random_uuid(), $1, $2, 'building', 'push', '{}', '{}', $3)`, other.ID, f.env.ID, censusStart)
	went := func(clock, table string) string {
		return "files\t0/1000150\t2026-12-22 " + clock + "\t5/" + fmt.Sprint(round(0, table).DBs[0].Tables[0].OID) + "\nend\n"
	}
	f.log = went("13:01:30", shop[0])
	m := f.see(t, 0, shop, shop, shop[1:], shop[1:])
	l := f.all(t)[0]
	if !l.Quiet || len(l.During) != 1 || l.During[0].Text != "A deploy of api was running" || l.Detail != "About 14,300 rows. A deploy of api was running." {
		t.Errorf("one table that a deploy dropped: %+v", l)
	}
	if len(f.rows(t)) != 0 {
		t.Error("it is a line in the Activity Log, not an alarm")
	}
	// Somebody drops one by hand, a minute after it went live.
	f.log = went("13:03:00", shop[2])
	m = f.see(t, m, []string{shop[1], shop[3]}, []string{shop[1], shop[3]})
	if l = f.all(t)[0]; l.Quiet || len(l.During) != 1 || l.During[0].Text != "A deploy of api had just finished" {
		t.Errorf("one that went after the deploy: %+v", l)
	}
	// Anything else that was going on, or anything that is not certain, is an alarm.
	deploy := LossContext{Kind: "deployment", running: true}
	quiet := newLoss{tables: censusLost("orders 90000"), exact: true, during: []LossContext{deploy}}
	for what, c := range map[string]struct {
		change     func(*newLoss)
		all        int
		everything bool
		want       bool
	}{
		"a deploy":             {func(*newLoss) {}, 2, false, true},
		"a query too":          {func(l *newLoss) { l.during = []LossContext{{Kind: "query"}, deploy} }, 1, false, false},
		"a shell too":          {func(l *newLoss) { l.during = []LossContext{deploy, {Kind: "shell"}} }, 1, false, false},
		"no exact time":        {func(l *newLoss) { l.exact = false }, 1, false, false},
		"many tables":          {func(*newLoss) {}, 3, false, false},
		"everything":           {func(*newLoss) {}, 1, true, false},
		"rows, not the tables": {func(l *newLoss) { l.tables[0].Emptied = true }, 1, false, false},
	} {
		l := quiet
		l.tables = slices.Clone(quiet.tables)
		c.change(&l)
		if got, err := f.s.lossIsQuiet(ctx, f.t, l, c.all, c.everything); err != nil || got != c.want {
			t.Errorf("%s: quiet %v %v", what, got, err)
		}
	}
	// The next deploy takes everything.
	f.exec(t, `UPDATE deployments SET live_at=$2 WHERE service_id=$1`, api.ID, censusStart.Add(time.Hour))
	f.log = went("13:05:30", shop[1])
	f.see(t, m, []string{}, []string{})
	if l = f.all(t)[0]; l.Quiet || l.During[0].Text != "A deploy of api was running" || len(l.empty) != 1 {
		t.Errorf("all of them is always an alarm: %+v", l)
	}
}

func TestLossDuring(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	token, err := f.store.CreateAPIToken(ctx, f.owner.ID, "deploy bot", []byte("hash"), "srv_x")
	if err != nil {
		t.Fatal(err)
	}
	ws := f.store.projectWorkspace(ctx, f.project.ID)
	asToken := context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "token", Scope: &TokenScope{TokenID: token, Name: "deploy bot"}})
	asPerson := context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "session"})
	f.store.Audit(asPerson, ws, &f.owner.ID, "session", "service.exec", "service", &f.service.ID, nil)
	f.store.Audit(asToken, ws, &f.owner.ID, "token", "database.query.write", "service", &f.service.ID, nil)
	f.store.Audit(asToken, ws, &f.owner.ID, "token", "database.query.write", "service", &f.service.ID, nil)
	f.store.Audit(asPerson, ws, &f.owner.ID, "session", "service.update", "service", &f.service.ID, nil)
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE token_id=$1`, token); n != 2 {
		t.Errorf("%d lines say which token did it, want 2", n)
	}
	during, err := f.s.lossDuring(ctx, f.t, time.Now(), true)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, c := range during {
		said = append(said, c.Text)
	}
	if want := []string{"The token deploy bot ran a query that writes", "Owner had opened a shell in postgres"}; !slices.Equal(said, want) {
		t.Errorf("%q, want %q", said, want)
	}
	if during, err = f.s.lossDuring(ctx, f.t, time.Now().Add(-10*time.Minute), true); err != nil || len(during) != 0 {
		t.Errorf("what came after has nothing to do with it: %v %v", during, err)
	}
	if during, err = f.s.lossDuring(ctx, f.t, time.Now().Add(20*time.Minute), true); err != nil || len(during) != 1 || during[0].Kind != "shell" {
		t.Errorf("twenty minutes later only the shell can still be open: %+v %v", during, err)
	}
}

// add stores a loss of these tables.
func (f *lossFixture) add(t *testing.T, tables ...string) DataLoss {
	t.Helper()
	n := newLoss{id: uuid.New(), tables: censusLost(tables...), happened: time.Now(), targetAt: time.Now().Add(-time.Minute), targetLSN: "0/1000100", exact: true, bytes: 3 << 30}
	tx, err := f.store.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.recordLoss(t.Context(), tx, f.service.ID, f.env.ID, n); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	l, err := f.store.loss(t.Context(), n.id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func censusLost(tables ...string) (out []lostTable) {
	for _, t := range round(0, tables...).DBs[0].Tables {
		out = append(out, lostTable{Database: "app", DatabaseID: 5, Schema: t.Schema, Name: t.Name, Rows: t.Rows, Files: t.Files})
	}
	return out
}

func TestLossEndsByItself(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	end := func(l DataLoss, now ...string) string {
		t.Helper()
		f.s.endReturned(ctx, f.t, round(9, now...))
		l, err := f.store.loss(ctx, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		return l.State + " " + l.EndedWhy
	}
	l := f.add(t, "users 14310", "orders 90000")
	if got := end(l, "users 14000"); got != "open " {
		t.Errorf("one of two is back: %s", got)
	}
	if got := end(l, "users 14000", "orders 12"); got != "open " {
		t.Errorf("a few rows are not the rows it had: %s", got)
	}
	if got := end(l, "users 14000", "orders 89000"); got != "dismissed back" {
		t.Errorf("both are back: %s", got)
	}
	l = f.add(t, "users 14310")
	if got := end(l, "users 9000"); got != "open " {
		t.Errorf("a reset with seeds: %s", got)
	}
	f.exec(t, `UPDATE data_losses SET noticed_at = now() - interval '2 days' WHERE id=$1`, l.ID)
	if got := end(l, "users 14310"); got != "open " {
		t.Errorf("days later they are other rows: %s", got)
	}
	f.exec(t, `UPDATE data_losses SET target_at = now() - interval '8 days' WHERE id=$1`, l.ID)
	if got := end(l); got != "dismissed expired" {
		t.Errorf("after the recovery window: %s", got)
	}
	// A service connects to the copy.
	l = f.add(t, "users 14310")
	cp, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "postgres (restored)", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE data_losses SET copy_state='ready', copy_service_id=$2, copy_started_at=now(), copy_ready_at=now() WHERE id=$1`, l.ID, cp.ID)
	if got := end(l); got != "open " {
		t.Errorf("a copy nobody has looked at: %s", got)
	}
	// An earlier copy of the same name was deleted. Its variables are kept, and name themselves.
	old, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "old", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpsertVariables(ctx, f.project.ID, f.env.ID, &old.ID, map[string]string{"DATABASE_URL": "${{" + cp.Slug + ".DATABASE_URL}}"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SoftDeleteService(ctx, old.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := end(l); got != "open " {
		t.Errorf("a deleted service uses nothing: %s", got)
	}
	api, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpsertVariables(ctx, f.project.ID, f.env.ID, &api.ID, map[string]string{"DATABASE_URL": "${{" + cp.Slug + ".DATABASE_URL}}"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := end(l); got != "copied connected" {
		t.Errorf("a service uses the copy: %s", got)
	}
}

func TestLookingAtTheCopyEndsTheAlarm(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	l := f.add(t, "users 14310")
	cp, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "postgres (restored)", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE data_losses SET copy_state='preparing', copy_service_id=$2, copy_started_at=now() WHERE id=$1`, l.ID, cp.ID)
	person := context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "session"})
	agent := context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "token", Scope: &TokenScope{TokenID: uuid.New()}})
	phone := context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "token", Scope: &TokenScope{TokenID: uuid.New(), Device: true}})
	look := func(as context.Context, service uuid.UUID) string {
		t.Helper()
		f.s.lookedAt(as, service)
		l, err := f.store.loss(ctx, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		return l.State + " " + l.EndedWhy + " " + l.EndedBy
	}
	if got := look(person, cp.ID); got != "open  " {
		t.Errorf("before it is ready: %s", got)
	}
	f.exec(t, `UPDATE data_losses SET copy_state='ready' WHERE id=$1`, l.ID)
	if got := look(agent, cp.ID); got != "open  " {
		t.Errorf("an agent looked: %s", got)
	}
	if got := look(person, f.service.ID); got != "open  " {
		t.Errorf("somebody looked at the live database: %s", got)
	}
	if got := look(phone, cp.ID); got != "copied looked Owner" {
		t.Errorf("somebody looked at the copy: %s", got)
	}
	if len(f.rows(t)) != 0 {
		t.Error("its row stays")
	}
}

func TestMeantTwiceIsQuiet(t *testing.T) {
	f := newLossFixture(t)
	quiet := func() bool {
		t.Helper()
		q, err := f.s.lossIsQuiet(t.Context(), f.t, newLoss{tables: censusLost("report 510")}, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	ended := func(why string) {
		l := f.add(t, "report 500")
		if ok, err := f.store.endLoss(t.Context(), l.ID, lossDismissed, why, &f.owner.ID); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	// That they were brought back, or came back, says nothing about the next time.
	ended(lossBack)
	ended(lossBack)
	ended(lossMeant)
	if quiet() {
		t.Error("said once, it is an alarm")
	}
	ended(lossMeant)
	if !quiet() {
		t.Error("a database that is made anew over and over")
	}
	f.exec(t, `UPDATE data_losses SET ended_at = now() - interval '31 days'`)
	if quiet() {
		t.Error("after a month it is forgotten")
	}
}

// A database that runs and does not answer: nobody would notice its tables go.
func TestADatabaseThatCannotBeAsked(t *testing.T) {
	f := newLossFixture(t)
	t.Cleanup(func() { censusBlind.Delete(f.t.dep.ID) })
	f.s.censusAnswered(f.t, errors.New("too many clients already"))
	if n := len(f.rows(t)); n != 0 {
		t.Errorf("%d rows after a minute", n)
	}
	censusBlind.Store(f.t.dep.ID, blindDatabase{service: f.service.ID, env: f.env.ID, since: time.Now().Add(-censusBlindFor)})
	f.s.censusAnswered(f.t, errors.New("too many clients already"))
	rows := f.rows(t)
	if len(rows) != 1 || rows[0].Rank != needWaiting || rows[0].Title != "Servera cannot see the tables of postgres" || rows[0].Detail != "It would not notice if they disappeared: too many clients already." {
		t.Errorf("%+v", rows)
	}
	f.s.censusAnswered(f.t, nil)
	if n := len(f.rows(t)); n != 0 {
		t.Errorf("%d rows once it answers", n)
	}
}

func TestLossAPI(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	sessions := map[string]string{}
	signIn := func(name string, user uuid.UUID) {
		sess, _ := newToken("")
		if err := f.store.CreateSession(ctx, hashToken(sess), user, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		sessions[name] = sess
	}
	signIn("owner", f.owner.ID)
	for _, role := range []string{"viewer", "member", "admin", ""} {
		id := uuid.New()
		f.exec(t, `INSERT INTO users (id, email, name, password_hash) VALUES ($1, $2, $3, 'x')`, id, role+"@example.com", role)
		if role != "" {
			f.exec(t, `INSERT INTO workspace_members (workspace_id, user_id, role) SELECT workspace_id, $2, $3 FROM projects WHERE id=$1`, f.project.ID, id, role)
		}
		signIn(role, id)
	}
	call := func(as, method, path string, body ...string) (int, DataLoss, string) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(strings.Join(body, "")))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sessions[as]})
		req.Header.Set("Origin", "http://"+req.Host)
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		var l DataLoss
		_ = json.Unmarshal(rec.Body.Bytes(), &l)
		return rec.Code, l, rec.Body.String()
	}
	l := f.add(t, "users 14310")
	path := "/losses/" + l.ID.String()
	for _, c := range []struct {
		as, method, path string
		want             int
	}{
		{"viewer", "GET", path, 200}, {"", "GET", path, 404}, {"viewer", "GET", "/losses/" + uuid.NewString(), 404},
		{"viewer", "GET", "/projects/" + f.project.ID.String() + "/losses", 200}, {"", "GET", "/projects/" + f.project.ID.String() + "/losses", 404},
		{"viewer", "POST", path + "/dismiss", 403}, {"viewer", "POST", path + "/reopen", 403}, {"member", "POST", path + "/reopen", 403},
		{"member", "GET", path + "/bring-back", 403}, {"member", "POST", path + "/bring-back", 403}, {"", "POST", path + "/reopen", 404},
		{"admin", "POST", path + "/bring-back", 409},
	} {
		if code, _, body := call(c.as, c.method, c.path); code != c.want {
			t.Errorf("%q %s %s: %d, want %d: %s", c.as, c.method, c.path, code, c.want, body)
		}
	}
	// An API token does not say that a loss was meant.
	req := httptest.NewRequestWithContext(context.WithValue(ctx, userKey, &Principal{UserID: f.owner.ID, Kind: "token"}), "POST", "/api/v1"+path+"/dismiss", nil)
	rec := httptest.NewRecorder()
	f.s.dismissLoss(rec, req)
	if rec.Code != 403 {
		t.Errorf("dismissed with a token: %d", rec.Code)
	}
	// What is in the way is said before anything is started.
	reopen := func(want int, sentence string) DataLoss {
		t.Helper()
		code, l, body := call("admin", "POST", path+"/reopen")
		if code != want || !strings.Contains(body, sentence) {
			t.Errorf("reopen: %d %s, want %d with %q", code, body, want, sentence)
		}
		return l
	}
	reopen(409, "It cannot be opened again: postgres had no base backup yet.")
	f.exec(t, `INSERT INTO backups (id, service_id, environment_id, kind, status, location, size_bytes, node_id, created_at, finished_at) VALUES (gen_random_uuid(), $1, $2, 'base', 'succeeded', '/x', 1000, $3, now() - interval '1 hour', now() - interval '50 minutes')`,
		f.service.ID, f.env.ID, f.deployment.NodeID)
	set := func(change func(*protocol.NodeStatus)) {
		f.s.hub.mu.Lock()
		defer f.s.hub.mu.Unlock()
		st := protocol.NodeStatus{Capacity: protocol.Capacity{MemoryBytes: 8 << 30, MemoryUsed: 2 << 30, DiskBytes: 100 << 30, DiskFree: 50 << 30}}
		change(&st)
		f.s.hub.status[*f.deployment.NodeID] = st
	}
	set(func(st *protocol.NodeStatus) { st.Capacity.DiskFree = 2 << 30 })
	reopen(409, "The copy needs about 4 GB on the disk of test-node, which has 2 GB left.")
	set(func(st *protocol.NodeStatus) { st.Capacity.MemoryUsed = 8<<30 - 100<<20 })
	reopen(409, "The copy needs about 256 MB of memory on test-node, which has 100 MB left.")
	set(func(*protocol.NodeStatus) {})
	if _, got, _ := call("viewer", "GET", path); got.Problem != "" || got.Until.IsZero() {
		t.Errorf("nothing is in the way, until a time: %+v", got)
	}

	// Two press at once: one copy, called what the first of them calls it.
	if code, _, body := call("admin", "POST", path+"/reopen", `{"nam":"x"}`); code != 422 {
		t.Errorf("a field that is none: %d %s", code, body)
	}
	if _, got, _ := call("admin", "POST", path+"/reopen", `{"name":" 15:02 postgres "}`); got.Copy == nil || got.Copy.State != "preparing" {
		t.Fatalf("%+v", got.Copy)
	}
	reopen(202, "")
	var cp uuid.UUID
	eventually(t, "the copy to be started", func() bool {
		all, err := f.store.losses(ctx, "l.id=$1", l.ID)
		if err != nil || all[0].Copy == nil || all[0].Copy.ServiceID == nil {
			return false
		}
		cp = *all[0].Copy.ServiceID
		return f.s.wasDeployed(ctx, cp, f.env.ID)
	})
	if n := f.count(t, `SELECT count(*) FROM services WHERE restored_from IS NOT NULL AND name='15:02 postgres'`); n != 1 {
		t.Errorf("%d copies", n)
	}
	if rows := f.rows(t); len(rows) != 1 || rows[0].Action.Label != "See Progress" {
		t.Errorf("while it is made: %+v", rows)
	}
	if code, _, body := call("admin", "POST", path+"/bring-back"); code != 409 {
		t.Errorf("bringing back before the copy is ready: %d %s", code, body)
	}
	// It runs, and has the table.
	f.mu.Lock()
	f.now = round(9, "users 14310")
	f.mu.Unlock()
	f.exec(t, `UPDATE deployments SET status='active', node_id=$2, live_at=now() WHERE service_id=$1`, cp, f.deployment.NodeID)
	eventually(t, "the copy to be ready", func() bool {
		_, got, _ := call("viewer", "GET", path)
		return got.Copy.State == "ready" && got.Copy.UpTo != nil && got.Copy.UpTo.Equal(time.Date(2026, 12, 22, 13, 1, 59, 500_000_000, time.UTC))
	})
	if rows := f.rows(t); len(rows) != 1 || rows[0].Action.Label != "Open the Copy" || rows[0].Action.ServiceID == nil || *rows[0].Action.ServiceID != cp {
		t.Errorf("when it is ready: %+v", rows)
	}
	if watched, err := f.s.watchedDatabases(ctx); err != nil || len(watched) > 2 {
		t.Errorf("%v %v", watched, err)
	}

	// Not a Loss.
	if code, got, _ := call("member", "POST", path+"/dismiss"); code != 200 || got.State != "dismissed" || got.EndedWhy != "meant" || got.EndedBy != "member" {
		t.Errorf("dismissed: %d %+v", code, got)
	}
	if code, got, _ := call("admin", "POST", path+"/dismiss"); code != 200 || got.EndedBy != "member" {
		t.Errorf("twice is once: %d %+v", code, got)
	}
	if len(f.rows(t)) != 0 {
		t.Error("its row stays")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('database.reopen', 'database.loss_dismissed')`); n != 2 {
		t.Errorf("%d lines in the activity, want 2", n)
	}
	// Long after, the copy that is still there says what it was made for; without it nobody asks any more.
	listed := func() int {
		t.Helper()
		_, _, body := call("viewer", "GET", "/projects/"+f.project.ID.String()+"/losses")
		var all []DataLoss
		if err := json.Unmarshal([]byte(body), &all); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		return len(all)
	}
	f.exec(t, `UPDATE data_losses SET noticed_at = now() - interval '40 days' WHERE id=$1`, l.ID)
	if n := listed(); n != 1 {
		t.Errorf("with its copy: %d losses", n)
	}
	f.exec(t, `UPDATE services SET deleted_at=now() WHERE id=$1`, cp)
	if n := listed(); n != 0 {
		t.Errorf("without its copy: %d losses", n)
	}
	// The database is deleted: with it its losses.
	f.exec(t, `UPDATE services SET deleted_at=now() WHERE id=$1`, f.service.ID)
	if code, _, _ := call("viewer", "GET", path); code != 404 {
		t.Errorf("of a deleted database: %d", code)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("waited 30 seconds for %s", what)
}

// A copy that could not be made is said, and removed; what a stopped server had begun goes on.
func TestACopyThatFails(t *testing.T) {
	f := newLossFixture(t)
	ctx := t.Context()
	l := f.add(t, "users 14310")
	f.exec(t, `INSERT INTO backups (id, service_id, environment_id, kind, status, location, node_id, created_at, finished_at) VALUES (gen_random_uuid(), $1, $2, 'base', 'succeeded', '/x', $3, now() - interval '1 hour', now() - interval '50 minutes')`,
		f.service.ID, f.env.ID, f.deployment.NodeID)
	fakeAgent(t, f.s, *f.deployment.NodeID, func(kind string, payload json.RawMessage) (any, error) {
		switch kind {
		case protocol.RequestPITR:
			return nil, errors.New("base backup checksum mismatch")
		case protocol.RequestVolumeGC:
			var req protocol.VolumeGCRequest
			err := json.Unmarshal(payload, &req)
			return protocol.VolumeGCResult{Removed: req.Remove}, err
		}
		return f.answer(kind, payload)
	})
	moment := time.Now().Add(-time.Minute)
	half, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "postgres (restored before)", Kind: "database", Template: "postgres",
		VolumeMount: "/var/lib/postgresql", RestoredFrom: &f.service.ID, RestoringTo: &moment, RestoringIn: &f.env.ID})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE data_losses SET copy_state='preparing', copy_started_at=now() - interval '1 minute', copy_service_id=$2 WHERE id=$1`, l.ID, half.ID)
	f.s.recoverMomentRestores(ctx)
	if _, err := f.store.GetService(ctx, half.ID); err != nil || f.s.restores.of(f.service.ID, f.env.ID) != nil {
		t.Errorf("the copy was ended as a restore of its own: %v, %+v", err, f.s.restores.of(f.service.ID, f.env.ID))
	}
	f.s.recoverLosses(ctx, time.Now())
	eventually(t, "the copy to fail", func() bool { got, _ := f.store.loss(ctx, l.ID); return got.Copy != nil && got.Copy.State == "failed" })
	got, err := f.store.loss(ctx, l.ID)
	if err != nil || got.Copy.Detail != "base backup checksum mismatch." || got.State != lossOpen {
		t.Errorf("%+v %v", got.Copy, err)
	}
	if n := f.count(t, `SELECT count(*) FROM services WHERE restored_from IS NOT NULL AND deleted_at IS NULL`); n != 0 {
		t.Error("half a copy is left")
	}
	if made, left := f.count(t, `SELECT count(*) FROM volumes WHERE service_id <> $1`, f.service.ID), f.count(t, `SELECT count(*) FROM volumes WHERE service_id <> $1 AND purged_at IS NULL AND node_id IS NOT NULL`, f.service.ID); made != 2 || left != 0 {
		t.Errorf("%d of %d volumes of half a copy keep their data: the next one needs the room", left, made)
	}
	if rows := f.rows(t); len(rows) != 1 || rows[0].Action.Label != "Open It Again" || rows[0].Detail != "The copy could not be made: base backup checksum mismatch." {
		t.Errorf("the row: %+v", rows)
	}
}
