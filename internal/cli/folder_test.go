package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	planner "github.com/servera-build/servera/internal/plan"
)

func writeFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func inArchive(t *testing.T, archive []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = string(raw) + h.Linkname
	}
}

func TestPackFolderKeepsSecretsHere(t *testing.T) {
	dir := writeFolder(t, map[string]string{
		"package.json":            `{"scripts":{"start":"node ."}}`,
		"index.js":                "process.env.STRIPE_KEY",
		".env":                    "STRIPE_KEY=sk_live_1\nPORT=3000\n",
		".env.local":              "STRIPE_KEY=sk_test_2\n",
		".env.development":        "ONLY_HERE=1\n",
		".gitignore":              "*.log\n",
		"debug.log":               "x",
		"id_rsa":                  "key",
		"certs/a.pem":             "-----BEGIN PRIVATE KEY-----\nx",
		"certs/b.pem":             "-----BEGIN CERTIFICATE-----\nx",
		"config/master.key":       "abc\n",
		"node_modules/x/index.js": "x",
		".git/config":             "x",
		"target/debug/app":        "x",
		"rust/Cargo.toml":         "[package]",
		"rust/target/debug/app":   "x",
		"env/pyvenv.cfg":          "x",
		"env/lib/python/site.py":  "x",
		"café/index.txt":         "x",
	})
	if err := os.Symlink("index.js", filepath.Join(dir, "link.js")); err != nil {
		t.Fatal(err)
	}
	f, err := packFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := inArchive(t, f.archive)
	want := map[string]string{"package.json": `{"scripts":{"start":"node ."}}`, "index.js": "process.env.STRIPE_KEY", ".env": "STRIPE_KEY=[kept]\nPORT=3000\n",
		".env.local": "STRIPE_KEY=[kept]\n", ".env.development": "ONLY_HERE=1\n", ".gitignore": "*.log\n", "certs/b.pem": "-----BEGIN CERTIFICATE-----\nx",
		"rust/Cargo.toml": "[package]", "target/debug/app": "x", "café/index.txt": "x", "link.js": "index.js"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("travels: %q\nwant %q", got, want)
	}
	var left []string
	for _, l := range f.left {
		left = append(left, l.Path+" "+l.Why)
	}
	slices.Sort(left)
	if want := []string{".env secret", ".env.development secret", ".env.local secret", ".git/ history", "certs/a.pem secret", "config/master.key secret",
		"debug.log ignored", "env/ installed", "id_rsa secret", "node_modules/ installed", "rust/target/ built"}; !slices.Equal(left, want) {
		t.Errorf("stays: %q\nwant %q", left, want)
	}
	if want := map[string]map[string]string{"": {"STRIPE_KEY": "sk_test_2", "PORT": "3000", "RAILS_MASTER_KEY": "abc"}}; !reflect.DeepEqual(f.env, want) {
		t.Errorf("values: %q, want %q", f.env, want)
	}
	if f.name != "shop" || bytes.Contains(f.archive, []byte("sk_")) {
		t.Errorf("name %q, or a secret in the archive", f.name)
	}
}

func TestPackFolderNamesWhatIsNoFolder(t *testing.T) {
	if _, err := packFolder(filepath.Join(t.TempDir(), "nothing")); err == nil {
		t.Error("a directory that is not there was packed")
	}
}

// plans is a server that plans with the real planner and remembers what it was sent.
type plans struct {
	*httptest.Server
	applied []map[string]any
	plan    func(*planned)
	old     bool
	sets    []map[string]any
	config  map[string]any
	uploads int
}

func planServer(t *testing.T, dir string) *plans {
	t.Helper()
	s := &plans{config: map[string]any{}}
	f, err := packFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	made := planner.Make(f.name, planner.NewTree(f.read), planner.Options{})
	answer := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	service := map[string]any{"id": "s1", "name": "shop", "kind": "app"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case s.old && strings.HasPrefix(p, "/plans"):
			answer(w, 404, map[string]any{"error": "not found"})
		case p == "/plans":
			out := planned{ID: "p1", Plan: *made, Address: true}
			if s.plan != nil {
				s.plan(&out)
			}
			answer(w, 201, out)
		case p == "/plans/p1/apply":
			var in struct {
				Answers map[string]string
				Without []string
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &in)
			all := map[string]any{}
			_ = json.Unmarshal(raw, &all)
			for _, v := range made.Variables {
				if v.From == planner.FromPerson && !v.Optional && in.Answers[v.Name] == "" && !slices.Contains(in.Without, v.Name) {
					answer(w, 422, map[string]any{"error": "missing: " + v.Name + ` (.env.example says "` + v.Hint + `")`, "code": "missing", "missing": []any{map[string]any{"name": v.Name}}})
					return
				}
			}
			s.applied = append(s.applied, all)
			answer(w, 201, map[string]any{"project": map[string]any{"id": "pr1", "name": "shop"}, "environment": map[string]any{"id": "e1", "name": "production"},
				"services": []any{service, map[string]any{"id": "db", "name": "postgres", "kind": "database"}}, "deployments": []any{map[string]any{"id": "d1", "serviceId": "s1", "status": "queued"}}})
		case strings.HasSuffix(p, "/canvas"):
			answer(w, 200, map[string]any{"services": []any{map[string]any{"service": service, "config": s.config, "domains": []any{map[string]any{"hostname": "shop.example.com"}}}}})
		case p == "/projects/pr1":
			answer(w, 200, map[string]any{"project": map[string]any{"id": "pr1", "name": "shop"}, "environments": []any{map[string]any{"id": "e1", "name": "production"}}})
		case p == "/services/s1/variables" && r.Method == http.MethodPatch:
			in := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&in)
			s.sets = append(s.sets, in)
			answer(w, 200, map[string]any{})
		case p == "/services/s1/variables":
			answer(w, 200, map[string]any{"resolved": map[string]string{"THERE": "1"}, "sealed": []string{"HIDDEN"}})
		case strings.HasPrefix(p, "/deployments/") && strings.Count(p, "/") == 2:
			answer(w, 200, map[string]any{"deployment": map[string]any{"id": path.Base(p), "serviceId": "s1", "status": "active"}})
		case p == "/services/s1/uploads":
			s.uploads++
			answer(w, 201, map[string]any{"id": "d2", "status": "queued"})
		default:
			answer(w, 404, map[string]any{"error": "not found: " + p})
		}
	}))
	t.Cleanup(s.Close)
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SERVERA_URL", s.URL)
	t.Setenv("SERVERA_TOKEN", "t")
	t.Chdir(dir)
	return s
}

var shopFiles = map[string]string{
	"package.json": `{"scripts":{"start":"node ."},"dependencies":{"express":"5","pg":"8"}}`,
	"index.js":     `require('express')().listen(process.env.PORT)`,
	".env.example": "# from the Stripe dashboard\nSTRIPE_SECRET_KEY=\nDATABASE_URL=postgres://localhost/shop\n",
}

func quietUp(t *testing.T, args ...string) error {
	t.Helper()
	c := upCmd()
	c.SetArgs(append([]string{"--json", "--detach"}, args...))
	c.SilenceErrors, c.SilenceUsage = true, true
	null, _ := os.Open(os.DevNull)
	was, out := os.Stdin, os.Stdout
	sink, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	os.Stdin, os.Stdout = null, sink
	defer func() { os.Stdin, os.Stdout = was, out }()
	return c.ExecuteContext(context.Background())
}

func TestUpAsksBeforeAnythingIsMade(t *testing.T) {
	s := planServer(t, writeFolder(t, shopFiles))
	var exit *exitError
	if err := quietUp(t); !errors.As(err, &exit) || exit.code != 1 || len(s.applied) != 0 {
		t.Fatalf("a value is missing, and: %v, %d made", err, len(s.applied))
	}
	if err := quietUp(t, "--variable", "STRIPE_SECRET_KEY=sk"); err != nil || len(s.applied) != 1 {
		t.Fatalf("with the value: %v, %d made", err, len(s.applied))
	}
	if got := s.applied[0]["answers"]; !reflect.DeepEqual(got, map[string]any{"STRIPE_SECRET_KEY": "sk"}) {
		t.Errorf("answers %v", got)
	}
	// It is linked now: the next one is a new version of the service.
	if err := quietUp(t); err != nil || s.uploads != 1 || len(s.applied) != 1 {
		t.Errorf("the next one: %v, %d uploads, %d made", err, s.uploads, len(s.applied))
	}
}

func TestUpUsesTheOwnEnv(t *testing.T) {
	files := map[string]string{".env": "STRIPE_SECRET_KEY=sk_mine\nDATABASE_URL=postgres://me:pw@db.example.com/shop\n"}
	for k, v := range shopFiles {
		files[k] = v
	}
	s := planServer(t, writeFolder(t, files))
	if err := quietUp(t); err != nil || len(s.applied) != 1 {
		t.Fatalf("%v, %d made", err, len(s.applied))
	}
	want := map[string]any{"STRIPE_SECRET_KEY": "sk_mine", "DATABASE_URL": "postgres://me:pw@db.example.com/shop"}
	if got := s.applied[0]["answers"]; !reflect.DeepEqual(got, want) {
		t.Errorf("answers %v, want %v", got, want)
	}
}

func TestUpNeverGuessesWhichProject(t *testing.T) {
	s := planServer(t, writeFolder(t, shopFiles))
	s.plan = func(p *planned) {
		_ = json.Unmarshal([]byte(`{"update":{"projectId":"pr1","project":"other","environmentId":"e1","environment":"production","services":{"shop":"s1"},"ask":[]}}`), p)
	}
	err := quietUp(t, "--without", "STRIPE_SECRET_KEY")
	if err == nil || !strings.Contains(err.Error(), "--project other") || len(s.applied) != 0 {
		t.Fatalf("%v, %d made", err, len(s.applied))
	}
	if err := quietUp(t, "--new", "--without", "STRIPE_SECRET_KEY"); err != nil || len(s.applied) != 1 || s.applied[0]["update"] != false {
		t.Fatalf("--new: %v, %v", err, s.applied)
	}
}

func TestUpOnAServerFromBeforePlans(t *testing.T) {
	s := planServer(t, writeFolder(t, shopFiles))
	s.old = true
	if err := quietUp(t); !errors.Is(err, errNotLinked) {
		t.Errorf("%v, want what it said before", err)
	}
}

func TestDeployDirectorySaysWhatIsMissingFirst(t *testing.T) {
	dir := writeFolder(t, shopFiles)
	s := planServer(t, dir)
	ctx := context.Background()

	// Not linked: it says what the directory is, and makes nothing.
	_, err := deployDirectory(ctx, deployDirIn{})
	if err == nil || !strings.Contains(err.Error(), "Express with Postgres") || len(s.applied) != 0 {
		t.Fatalf("%v", err)
	}
	_, err = deployDirectory(ctx, deployDirIn{New: true})
	if err == nil || !strings.HasPrefix(err.Error(), `missing: STRIPE_SECRET_KEY (.env.example says "`) || len(s.applied) != 0 {
		t.Fatalf("%v", err)
	}
	out, err := deployDirectory(ctx, deployDirIn{New: true, Without: []string{"STRIPE_SECRET_KEY"}})
	if err != nil || len(s.applied) != 1 {
		t.Fatalf("%v", err)
	}
	if got := out.(map[string]any)["services"].([]result); got[0].URL != "https://shop.example.com" || got[0].DeploymentID != "d1" {
		t.Errorf("%+v", got)
	}

	// Linked now, and what it goes without is remembered; the database is still not connected.
	_, err = deployDirectory(ctx, deployDirIn{})
	if err == nil || !strings.HasPrefix(err.Error(), "missing: DATABASE_URL (from its Postgres") || strings.Contains(err.Error(), "STRIPE") || s.uploads != 0 {
		t.Fatalf("%v", err)
	}
	if _, err = deployDirectory(ctx, deployDirIn{Variables: map[string]string{"DATABASE_URL": "${{postgres.DATABASE_URL}}"}}); err != nil || s.uploads != 1 || len(s.sets) != 1 {
		t.Fatalf("%v, %d uploads, %v", err, s.uploads, s.sets)
	}
}

func TestDatabaseHostIsNeverMore(t *testing.T) {
	for address, want := range map[string]string{
		"postgres://u:p@db.example.com:5432/x": "db.example.com", "mongodb+srv://u:p%40@c0.example.net/x?y": "c0.example.net",
		"postgres://u:p@w@h.example.com/x": "h.example.com", "host=db password=secret": "the one in your .env", "redis://h": "h",
	} {
		if got := databaseHost(address); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}
