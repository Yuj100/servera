package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/plan"
)

// planFixture is an installation with an owner and a member, and their tokens.
type planFixture struct {
	store *Store
	s     *Server
	mux   http.Handler
	owner string // tokens
	ws    uuid.UUID
}

func newPlanFixture(t *testing.T) *planFixture {
	t.Helper()
	store := newTestStore(t)
	ctx := t.Context()
	user, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v-test", PanelDomain: "servera.test", BaseDomain: "apps.test", DataDir: t.TempDir()}}
	s.hub, s.deployer = newHub(s), newDeployer(s)
	s.registry = newRegistryClient(&http.Client{Transport: noNetwork{}})
	f := &planFixture{store: store, s: s, mux: s.routes(), ws: ws.ID}
	f.owner = f.token(t, user.ID)
	return f
}

// noNetwork answers no request: what a registry would say is left open.
type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network in a test")
}

func (f *planFixture) token(t *testing.T, user uuid.UUID) string {
	t.Helper()
	tok := "srv_" + uuid.NewString()
	if _, err := f.store.CreateAPIToken(t.Context(), user, "test", hashToken(tok), "srv_"); err != nil {
		t.Fatal(err)
	}
	return tok
}

// member adds somebody to the workspace.
func (f *planFixture) member(t *testing.T, role string) string {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO users (id,email,name,password_hash) VALUES ($1,$2,'Somebody','unused')`, id, id.String()+"@example.com")
	f.exec(t, `INSERT INTO workspace_members (workspace_id,user_id,role) VALUES ($1,$2,$3)`, f.ws, id, role)
	return f.token(t, id)
}

func (f *planFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.store.db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *planFixture) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := f.store.db.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (f *planFixture) call(t *testing.T, tok, path string, body []byte, kind string, into any) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if into != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	return rec.Code
}

// plan sends a folder and expects a plan.
func (f *planFixture) plan(t *testing.T, tok, query string, folder []byte) planResponse {
	t.Helper()
	var out planResponse
	if code := f.call(t, tok, "/plans"+query, folder, "application/gzip", &out); code != http.StatusCreated {
		t.Fatalf("plan: %d %+v", code, out)
	}
	return out
}

func (f *planFixture) apply(t *testing.T, tok string, id uuid.UUID, in applyPlanRequest, into any) int {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return f.call(t, tok, "/plans/"+id.String()+"/apply", raw, "application/json", into)
}

// sampleFolder packs one of the planner's samples, as they lie in its testdata.
func sampleFolder(t *testing.T, name string, more ...string) []byte {
	t.Helper()
	files := map[string]string{}
	root := filepath.Join("..", "plan", "testdata", name)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		files[strings.ReplaceAll(filepath.ToSlash(rel), "dot-", ".")] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(more); i += 2 {
		files[more[i]] = more[i+1]
	}
	return packed(t, name, files)
}

func packed(t *testing.T, name string, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for p, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name + "/" + p, Mode: 0o644, Size: int64(len(body)), ModTime: time.Now()}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	if tw.Close() != nil || zw.Close() != nil {
		t.Fatal("pack")
	}
	return b.Bytes()
}

// rows counts everything an apply writes.
func (f *planFixture) rows(t *testing.T) (out map[string]int) {
	t.Helper()
	out = map[string]int{}
	for _, table := range []string{"projects", "environments", "services", "service_instances", "variables", "volumes", "domains", "tcp_proxies", "deployments", "audit_log"} {
		out[table] = f.count(t, "SELECT count(*) FROM "+table)
	}
	return out
}

func (f *planFixture) files(t *testing.T, dir string) (out []string) {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range list {
		out = append(out, e.Name())
	}
	return out
}

// values are an app's own variables, as they are stored.
func (f *planFixture) values(t *testing.T, env uuid.UUID, sv Service) map[string]string {
	t.Helper()
	vars, err := f.store.ListVariables(t.Context(), env, &sv.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, v := range vars {
		out[v.Key] = v.Value
	}
	return out
}

func TestADroppedFolderIsMadeWhole(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	ctx := t.Context()
	folder := packed(t, "shop", map[string]string{
		"package.json":                           `{"name":"x","scripts":{"start":"node index.js"},"dependencies":{"express":"5","@prisma/client":"6","prisma":"6"}}`,
		"index.js":                               "require('express')().listen(process.env.PORT)",
		"prisma/schema.prisma":                   "datasource db {\n provider = \"postgresql\"\n url = env(\"DATABASE_URL\")\n}\n",
		"prisma/migrations/1_init/migration.sql": "CREATE TABLE a (id int);",
		".env.example":                           "DATABASE_URL=postgresql://postgres:postgres@localhost:5432/shop\n# from the Stripe dashboard\nSTRIPE_SECRET_KEY=\nSESSION_SECRET=change-me\nSITE_URL=http://localhost:3000\n",
		".env":                                   "STRIPE_SECRET_KEY=sk_live_1\n",
	})
	pl := f.plan(t, f.owner, "?name=shop", folder)
	if pl.Plan.Kind != plan.KindApp || pl.Plan.Name != "shop" || pl.Update != nil || !pl.Address {
		t.Fatalf("plan: %+v", pl)
	}
	if !slices.ContainsFunc(pl.Plan.Left, func(l plan.Left) bool { return l.Path == ".env" && l.Why == plan.WhySecret }) {
		t.Errorf("the .env was not named: %+v", pl.Plan.Left)
	}
	if raw, _ := os.ReadFile(f.s.planFile(pl.ID)); len(raw) == 0 || bytes.Contains(unzip(t, raw), []byte("sk_live")) {
		t.Error("the kept folder is empty or has a secret in it")
	}
	var stored string
	if err := f.store.db.QueryRow(ctx, `SELECT plan::text||source::text FROM plans WHERE id=$1`, pl.ID).Scan(&stored); err != nil || strings.Contains(stored, "sk_live") {
		t.Errorf("the plan has a secret in it: %v", err)
	}

	before := f.rows(t)
	var miss missingValues
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{}, &miss); code != http.StatusUnprocessableEntity || miss.Code != codeMissing ||
		len(miss.Missing) != 1 || miss.Missing[0].Name != "STRIPE_SECRET_KEY" || miss.Error != `missing: STRIPE_SECRET_KEY (.env.example says "from the Stripe dashboard")` {
		t.Fatalf("without its key: %d %+v", code, miss)
	}
	if after := f.rows(t); !mapsEqual(before, after) {
		t.Fatalf("something was made: %v, was %v", after, before)
	}

	in := applyPlanRequest{Answers: map[string]string{"STRIPE_SECRET_KEY": "sk_live_1"}}
	// Two clicks at once make one of everything.
	var wg sync.WaitGroup
	got := make([]appliedPlan, 4)
	for i := range got {
		wg.Go(func() {
			if code := f.apply(t, f.owner, pl.ID, in, &got[i]); code != http.StatusCreated {
				t.Errorf("apply: %d", code)
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	for _, g := range got[1:] {
		if g.Project.ID != got[0].Project.ID || len(g.Services) != 2 || g.Services[0].ID != got[0].Services[0].ID || len(g.Deployments) != 2 {
			t.Fatalf("another click made something else: %+v", g)
		}
	}
	made := got[0]
	if made.Project.Name != "shop" || made.Updated || f.count(t, `SELECT count(*) FROM projects`) != 1 || f.count(t, `SELECT count(*) FROM deployments WHERE status='queued'`) != 2 {
		t.Fatalf("made %+v", made)
	}
	app, db := made.Services[0], made.Services[1]
	if app.Slug != "shop" || app.Kind != "app" || db.Template != "postgres" || db.Name != "Postgres" {
		t.Fatalf("services %+v", made.Services)
	}
	vars := f.values(t, made.Environment.ID, app)
	if len(vars["SESSION_SECRET"]) != 64 {
		t.Errorf("SESSION_SECRET is %q", vars["SESSION_SECRET"])
	}
	delete(vars, "SESSION_SECRET")
	want := map[string]string{"DATABASE_URL": "${{postgres.DATABASE_URL}}", "STRIPE_SECRET_KEY": "sk_live_1", "SITE_URL": "${{shop.SERVERA_PUBLIC_URL}}"}
	if !mapsEqual(vars, want) {
		t.Errorf("variables %v, want %v", vars, want)
	}
	env, warnings, err := f.s.ResolvedEnv(ctx, made.Project.ID, made.Environment.ID, app.ID, nil)
	if err != nil || len(warnings) > 0 || env["SITE_URL"] != "https://shop.apps.test" || !strings.HasPrefix(env["DATABASE_URL"], "postgresql://postgres:") {
		t.Errorf("the app would see %v (%v, %v)", env, warnings, err)
	}
	d := made.Deployments[slices.IndexFunc(made.Deployments, func(d Deployment) bool { return d.ServiceID == app.ID })]
	if d.Config.Deploy.PreDeployCommand == "" || d.Source.Upload != pl.ID.String() || d.Trigger != "cli" {
		t.Errorf("the app's deployment: %+v", d)
	}
	if raw, err := os.ReadFile(filepath.Join(f.s.uploadDir(), d.Source.Upload+".tar.gz")); err != nil || sha(raw) != d.Source.UploadSHA256 {
		t.Errorf("the folder is not among the uploads: %v", err)
	}
	if left := f.files(t, f.s.planDir()); len(left) != 0 {
		t.Errorf("left in the plans: %v", left)
	}

	// The same folder again, dropped where a new project would be made: a new version of it.
	next := f.plan(t, f.owner, "?name=shop", packed(t, "shop", map[string]string{
		"package.json": `{"name":"x","scripts":{"start":"node index.js"},"dependencies":{"express":"5","redis":"5"}}`,
		"index.js":     "require('express')().listen(process.env.PORT)",
		".env.example": "REDIS_URL=redis://localhost:6379\nSTRIPE_SECRET_KEY=\nRESEND_API_KEY=\nSESSION_SECRET=change-me\n",
	}))
	if next.Update == nil || next.Update.ProjectID != made.Project.ID || next.Update.Services["shop"] != app.ID || !slices.Equal(next.Update.Ask, []string{"RESEND_API_KEY"}) {
		t.Fatalf("update: %+v", next.Update)
	}
	if code := f.apply(t, f.owner, next.ID, applyPlanRequest{Update: true}, &miss); code != http.StatusUnprocessableEntity || len(miss.Missing) != 1 || miss.Missing[0].Name != "RESEND_API_KEY" {
		t.Fatalf("an update without the new key: %d %+v", code, miss)
	}
	secret := f.values(t, made.Environment.ID, app)["SESSION_SECRET"]
	var again appliedPlan
	if code := f.apply(t, f.owner, next.ID, applyPlanRequest{Update: true, Answers: map[string]string{"RESEND_API_KEY": "re_1"}}, &again); code != http.StatusCreated || !again.Updated || again.Project.ID != made.Project.ID || again.Services[0].ID != app.ID {
		t.Fatalf("update: %d %+v", code, again)
	}
	vars = f.values(t, made.Environment.ID, app)
	if vars["SESSION_SECRET"] != secret || vars["RESEND_API_KEY"] != "re_1" || vars["REDIS_URL"] != "${{redis.REDIS_URL}}" || vars["DATABASE_URL"] != "${{postgres.DATABASE_URL}}" {
		t.Errorf("after the update: %v", vars)
	}
	if n := f.count(t, `SELECT count(*) FROM services`); n != 3 {
		t.Errorf("%d services, want the app and two databases", n)
	}
}

func TestAFailedApplyLeavesNothing(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.exec(t, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'the disk is full'; END $$`)
	for _, name := range []string{"nextjs-prisma", "compose"} {
		for _, table := range []string{"services", "variables", "domains", "deployments"} {
			t.Run(name+"/"+table, func(t *testing.T) {
				pl := f.plan(t, f.owner, "", sampleFolder(t, name))
				before := f.rows(t)
				// The last row of a table fails, when everything before it is written.
				f.exec(t, `CREATE TRIGGER refuse AFTER INSERT ON `+table+` FOR EACH ROW EXECUTE FUNCTION refuse()`)
				in := applyPlanRequest{Without: names(pl.Plan.Variables)}
				if code := f.apply(t, f.owner, pl.ID, in, &struct{}{}); code != http.StatusInternalServerError {
					t.Errorf("apply: %d", code)
				}
				f.exec(t, `DROP TRIGGER refuse ON `+table)
				if after := f.rows(t); !mapsEqual(before, after) {
					t.Errorf("left behind: %v, was %v", after, before)
				}
				if left := f.files(t, f.s.uploadDir()); len(left) != 0 {
					t.Errorf("left among the uploads: %v", left)
				}
				if table != "deployments" {
					return
				}
				// The plan is still there: once the cause is gone, the same button works.
				var made appliedPlan
				if code := f.apply(t, f.owner, pl.ID, in, &made); code != http.StatusCreated || len(made.Deployments) != len(made.Services) {
					t.Errorf("the second try: %d %+v", code, made)
				}
				f.exec(t, `TRUNCATE projects CASCADE`)
				_ = os.RemoveAll(f.s.uploadDir())
			})
		}
	}
}

func names(vars []plan.Variable) (out []string) {
	for _, v := range vars {
		if v.From == plan.FromPerson {
			out = append(out, v.Name)
		}
	}
	return out
}

func TestEverySampleCanBeMade(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	samples, err := os.ReadDir(filepath.Join("..", "plan", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	for _, e := range samples {
		if !e.IsDir() {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			pl := f.plan(t, f.owner, "", sampleFolder(t, e.Name()))
			in := applyPlanRequest{Without: names(pl.Plan.Variables), Start: map[string]string{}}
			for _, a := range pl.Plan.Apps {
				if a.AskStart {
					in.Start[a.Name] = "sleep infinity"
				}
			}
			if pl.Plan.Kind == plan.KindUnclear {
				if code := f.apply(t, f.owner, pl.ID, in, &struct{}{}); code != http.StatusUnprocessableEntity {
					t.Errorf("an unclear folder was made: %d", code)
				}
				if left := f.files(t, f.s.planDir()); len(left) != 0 {
					t.Errorf("an unclear folder was kept: %v", left)
				}
				return
			}
			var out appliedPlan
			if code := f.apply(t, f.owner, pl.ID, in, &out); code != http.StatusCreated {
				t.Fatalf("apply: %d", code)
			}
			made++
			if len(out.Services) != len(pl.Plan.Apps)+len(pl.Plan.Databases) || len(out.Deployments) != len(out.Services) {
				t.Errorf("%d services and %d deployments for %+v", len(out.Services), len(out.Deployments), pl.Plan)
			}
			for _, sv := range out.Services {
				env, warnings, err := f.s.ResolvedEnv(t.Context(), out.Project.ID, out.Environment.ID, sv.ID, nil)
				if err != nil || len(warnings) > 0 {
					t.Errorf("%s: %v %v", sv.Name, warnings, err)
				}
				for k, v := range env {
					if strings.Contains(v, "${{") || strings.Contains(v, "[kept]") || strings.Contains(v, "{url}") {
						t.Errorf("%s gets %s=%s", sv.Name, k, v)
					}
				}
			}
			f.exec(t, `TRUNCATE projects CASCADE`)
		})
	}
	if made < 40 {
		t.Errorf("only %d samples were made", made)
	}
}

func TestWhoMayDrop(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	page := packed(t, "site", map[string]string{"index.html": "<h1>Hi</h1>"})
	project, env, err := f.store.CreateProject(t.Context(), f.ws, "Kept", "")
	if err != nil {
		t.Fatal(err)
	}
	viewer, member := f.member(t, "viewer"), f.member(t, "member")
	if code := f.call(t, viewer, "/plans", page, "application/gzip", nil); code != http.StatusForbidden {
		t.Errorf("a viewer got a plan: %d", code)
	}
	if code := f.call(t, viewer, "/plans?project="+project.ID.String(), page, "application/gzip", nil); code != http.StatusForbidden {
		t.Errorf("a viewer got a plan for a project: %d", code)
	}
	pl := f.plan(t, member, "", page)
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{}, nil); code != http.StatusNotFound {
		t.Errorf("somebody else applied a plan: %d", code)
	}
	var made appliedPlan
	if code := f.apply(t, member, pl.ID, applyPlanRequest{ProjectID: &project.ID}, &made); code != http.StatusCreated || made.Project.ID != project.ID || made.Environment.ID != env.ID {
		t.Errorf("a member: %d %+v", code, made)
	}
	// A token for one project plans for that one only, and never makes a project.
	other, _, err := f.store.CreateProject(t.Context(), f.ws, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE api_tokens SET project_ids=$2 WHERE token_hash=$1`, hashToken(member), []uuid.UUID{project.ID})
	if code := f.call(t, member, "/plans", page, "application/gzip", nil); code != http.StatusForbidden {
		t.Errorf("a restricted token would make a project: %d", code)
	}
	if code := f.call(t, member, "/plans?project="+other.ID.String(), page, "application/gzip", nil); code != http.StatusNotFound {
		t.Errorf("a restricted token saw another project: %d", code)
	}
	pl = f.plan(t, member, "?project="+project.ID.String(), page)
	if code := f.apply(t, member, pl.ID, applyPlanRequest{}, nil); code != http.StatusForbidden {
		t.Errorf("a restricted token made a project: %d", code)
	}
	if code := f.apply(t, member, pl.ID, applyPlanRequest{ProjectID: &other.ID}, nil); code != http.StatusNotFound {
		t.Errorf("a restricted token wrote to another project: %d", code)
	}
}

func TestAPlanLastsAnHour(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	page := packed(t, "site", map[string]string{"index.html": "<h1>Hi</h1>"})
	pl := f.plan(t, f.owner, "", page)
	if left := time.Until(pl.ExpiresAt); left < 55*time.Minute || left > time.Hour {
		t.Errorf("it lasts %s", left)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(f.s.planFile(pl.ID), old, old); err != nil {
		t.Fatal(err)
	}
	f.s.prunePlans(t.Context())
	if got := f.files(t, f.s.planDir()); len(got) != 1 {
		t.Errorf("a waiting folder was removed: %v", got)
	}
	f.exec(t, `UPDATE plans SET expires_at=now()`)
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{}, nil); code != http.StatusNotFound {
		t.Errorf("an old plan was applied: %d", code)
	}
	f.s.prunePlans(t.Context())
	if got := f.files(t, f.s.planDir()); len(got) != 0 || f.count(t, `SELECT count(*) FROM plans`) != 0 {
		t.Errorf("an old folder is still there: %v", got)
	}
	// Somebody who drops many keeps the last few.
	for range plansKept + 3 {
		f.plan(t, f.owner, "", page)
	}
	if got := f.files(t, f.s.planDir()); len(got) != plansKept || f.count(t, `SELECT count(*) FROM plans`) != plansKept {
		t.Errorf("%d folders are kept", len(got))
	}
}

func TestWhatIsNoFolderIsRefused(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	for name, c := range map[string]struct {
		body string
		says string
	}{
		"nothing":     {"", "send a folder as a .zip or a .tar.gz, or name a repository"},
		"a picture":   {"\x89PNG\r\n\x1a\n", "this archive cannot be used: send the folder as a .zip or a .tar.gz"},
		"cut off":     {string(packed(t, "a", map[string]string{"index.html": strings.Repeat("x", 9999)})[:40]), "this archive cannot be used: it is damaged or incomplete"},
		"leads out":   {string(packed(t, "..", map[string]string{"index.html": "x"})), "this archive cannot be used: ../index.html is not inside the folder"},
		"no such app": {string(packed(t, "a", nil)), ""},
	} {
		var out struct {
			Error string `json:"error"`
			Plan  plan.Plan
		}
		code := f.call(t, f.owner, "/plans", []byte(c.body), "application/gzip", &out)
		if c.says == "" {
			if code != http.StatusCreated || out.Plan.Problem != "The folder is empty." {
				t.Errorf("%s: %d %+v", name, code, out)
			}
			continue
		}
		if code != http.StatusUnprocessableEntity || out.Error != c.says {
			t.Errorf("%s: %d %q, should say %q", name, code, out.Error, c.says)
		}
	}
	if left := f.files(t, f.s.planDir()); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestAnAnswerIsUsedInsteadOfADatabase(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	folder := packed(t, "api", map[string]string{"package.json": `{"scripts":{"start":"node i.js"},"dependencies":{"pg":"8"}}`, "i.js": "process.env.DATABASE_URL", ".env.example": "DATABASE_URL=\n"})
	pl := f.plan(t, f.owner, "", folder)
	if len(pl.Plan.Databases) != 1 {
		t.Fatalf("plan %+v", pl.Plan)
	}
	var made appliedPlan
	answers := map[string]string{}
	for _, v := range pl.Plan.Variables {
		if v.From == plan.FromDatabase {
			answers[v.Name] = "elsewhere"
		}
	}
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{Answers: answers}, &made); code != http.StatusCreated || len(made.Services) != 1 {
		t.Fatalf("a database was made that nothing uses: %d %+v", code, made.Services)
	}
	// In a project that has one, that one can be chosen.
	var withDB appliedPlan
	if code := f.apply(t, f.owner, f.plan(t, f.owner, "?name=other", folder).ID, applyPlanRequest{Project: "Other"}, &withDB); code != http.StatusCreated || len(withDB.Services) != 2 {
		t.Fatalf("%d %+v", code, withDB)
	}
	pl = f.plan(t, f.owner, "?project="+withDB.Project.ID.String(), sampleFolder(t, "worker-procfile"))
	if len(pl.Databases) != 1 || pl.Databases[0].ServiceID != withDB.Services[1].ID {
		t.Fatalf("the project's database was not offered: %+v", pl.Databases)
	}
	var second appliedPlan
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{ProjectID: &withDB.Project.ID, Databases: map[string]string{"postgres": pl.Databases[0].ServiceID.String()}}, &second); code != http.StatusCreated || len(second.Services) != 2 {
		t.Fatalf("%d %+v", code, second.Services)
	}
	if got := f.values(t, second.Environment.ID, second.Services[1])["DATABASE_URL"]; got != "${{postgres.DATABASE_URL}}" {
		t.Errorf("the worker got %q", got)
	}
	if code := f.apply(t, f.owner, f.plan(t, f.owner, "?project="+withDB.Project.ID.String(), folder).ID, applyPlanRequest{ProjectID: &withDB.Project.ID, Databases: map[string]string{"postgres": made.Services[0].ID.String()}}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("an app of another project was taken for a database: %d", code)
	}
}

func TestWithoutADomainNothingIsAsked(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.s.cfg.BaseDomain = ""
	pl := f.plan(t, f.owner, "", packed(t, "site", map[string]string{"package.json": `{"scripts":{"start":"node i.js"}}`, "i.js": "1", ".env.example": "SITE_URL=http://localhost:3000\n"}))
	if pl.Address || len(pl.Plan.Variables) != 1 || pl.Plan.Variables[0].From != plan.FromPerson || !pl.Plan.Variables[0].Optional {
		t.Fatalf("plan %+v", pl)
	}
	var made appliedPlan
	if code := f.apply(t, f.owner, pl.ID, applyPlanRequest{}, &made); code != http.StatusCreated || f.count(t, `SELECT count(*) FROM domains`) != 0 {
		t.Fatalf("%d %+v", code, made)
	}
	if vars := f.values(t, made.Environment.ID, made.Services[0]); len(vars) != 0 {
		t.Errorf("it got %v", vars)
	}
}
