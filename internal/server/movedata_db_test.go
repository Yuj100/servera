package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/protocol"
)

// moveFixture is a project from Dokploy with a running Postgres that has a volume at /data.
type moveFixture struct {
	*keptFixture
	mu    sync.Mutex
	loads []string // what the agent was told to put in place: its kind and what it downloads
	fail  error
}

func newMoveFixture(t *testing.T) *moveFixture {
	f := &moveFixture{keptFixture: newKeptFixture(t)}
	f.s.cfg.DataDir, f.s.cfg.PublicURL = t.TempDir(), "https://panel.example.com"
	nodeToken, hash := newToken("svn_")
	if err := f.store.SetNodeToken(t.Context(), *f.deployment.NodeID, hash); err != nil {
		t.Fatal(err)
	}
	download := func(up *protocol.Upload) {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/uploads/"+up.ID, nil)
		req.Header.Set("Authorization", "Bearer "+nodeToken)
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		f.loads = append(f.loads, rec.Body.String())
	}
	fakeAgent(t, f.s, *f.deployment.NodeID, func(kind string, payload json.RawMessage) (any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch kind {
		case protocol.RequestImportDB:
			var req protocol.ImportDBRequest
			_ = json.Unmarshal(payload, &req)
			download(req.Upload)
			return protocol.ImportDBResult{Counts: []protocol.ImportCount{{Name: "public.users", Source: -1, Target: 3}}}, f.fail
		case protocol.RequestVolumeRestore:
			var req protocol.VolumeRestoreRequest
			_ = json.Unmarshal(payload, &req)
			download(req.Upload)
			return struct{}{}, f.fail
		}
		return struct{}{}, nil
	})
	f.takesUploads()
	m := &Migration{ProjectID: f.project.ID, Source: sourceDokploy, SourceURL: "https://dokploy.example.com", SourceProjectID: "p", SourceProjectName: "Shop",
		Environments: []MigrationEnv{{SourceID: "e", Name: "production", EnvironmentID: f.env.ID, Copies: []MigrationCopy{},
			Services: []MigrationService{{SourceID: "s", ServiceID: f.service.ID, Name: "It's db", Kind: "database", Engine: "postgres", Container: "shop-db-a1b2c3", Volumes: []string{"/data"}}}}}}
	if err := f.store.CreateMigration(t.Context(), m, "key"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *keptFixture) takesUploads() {
	f.s.hub.mu.Lock()
	defer f.s.hub.mu.Unlock()
	c := f.s.hub.agents[*f.deployment.NodeID]
	c.features = append(c.features, protocol.FeatureUploads)
}

func (f *moveFixture) send(token, method, path, body string) (int, string) {
	req := httptest.NewRequest(method, "https://panel.example.com/api/move"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// moveCommandLine makes a command for all there is to copy.
func (f *keptFixture) moveCommandLine(t *testing.T) string {
	t.Helper()
	token, hash := newToken(tokenPrefix)
	if _, err := f.store.CreateAPIToken(t.Context(), f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.example.com/api/v1/projects/"+f.project.ID.String()+"/migration/command?environment="+f.env.ID.String(), strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	var out migrationCommand
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("command: %d %s", rec.Code, rec.Body)
	}
	return out.Command
}

// command makes one, and returns the token that fetches its script.
func (f *moveFixture) command(t *testing.T) string {
	t.Helper()
	line := f.moveCommandLine(t)
	before, rest, ok := strings.Cut(line, "Bearer ")
	token, after, _ := strings.Cut(rest, "'")
	if !ok || before != "curl -fsSL -H 'Authorization: " || after != " https://panel.example.com/api/move/script | sudo bash" {
		t.Fatalf("command: %s", line)
	}
	return token
}

// itemTokens are those of the database and of the volume in a script.
func itemTokens(t *testing.T, script string) (db, vol string) {
	t.Helper()
	for line := range strings.Lines(script) {
		f := strings.Fields(line)
		switch {
		case strings.HasPrefix(line, "database svm_"):
			db = f[1]
			if want := compose.ShellJoin([]string{"It's db", "shop-db-a1b2c3", "", "postgres"}); !strings.HasSuffix(strings.TrimSpace(line), want) {
				t.Errorf("%s, want it to end with %s", line, want)
			}
		case strings.HasPrefix(line, "volume svm_"):
			vol = f[1]
		}
	}
	if db == "" || vol == "" {
		t.Fatalf("no tokens in %s", script)
	}
	return db, vol
}

func (f *moveFixture) copied(t *testing.T, path string) MigrationCopy {
	t.Helper()
	for range 200 {
		m, err := f.store.ProjectMigration(t.Context(), f.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if c := *m.env(f.env.ID).copyAt(f.service.ID, path); c.State == "done" || c.State == "failed" {
			return c
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the copy did not end")
	return MigrationCopy{}
}

func TestMoveData(t *testing.T) {
	t.Parallel()
	f := newMoveFixture(t)
	old := f.command(t)
	token := f.command(t)
	if code, _ := f.send(old, http.MethodGet, "/script", ""); code != http.StatusGone {
		t.Errorf("the command before this one still works: %d", code)
	}
	code, script := f.send(token, http.MethodGet, "/script", "")
	if code != http.StatusOK {
		t.Fatalf("script: %d %s", code, script)
	}
	if code, _ := f.send(token, http.MethodGet, "/script", ""); code != http.StatusGone {
		t.Errorf("the script was given twice: %d", code)
	}
	db, vol := itemTokens(t, script)

	for _, wrong := range []string{"", token, "svm_nothing"} {
		if code, _ := f.send(wrong, http.MethodPut, "/data/00000", "x"); code != http.StatusGone {
			t.Errorf("a piece with %q: %d", wrong, code)
		}
	}
	// A piece may be sent again, and none may be left out.
	for _, piece := range []struct {
		path, body string
		want       int
	}{{"/data/00001", "x", http.StatusConflict}, {"/data/00000", "half", http.StatusNoContent}, {"/data/00000", "the dump", http.StatusNoContent}, {"/data/00001", "x", http.StatusConflict}} {
		if code, _ := f.send(db, http.MethodPut, piece.path, piece.body); code != piece.want {
			t.Errorf("%s: %d, want %d", piece.path, code, piece.want)
		}
	}
	if code, _ := f.send(db, http.MethodPost, "/done", "count\tpublic.users\t5\ncount\tpublic.gone\t2\nwarn\tsomething stays\npieces\t1\n"); code != http.StatusNoContent {
		t.Errorf("done: %d", code)
	}
	want := []protocol.ImportCount{{Name: "public.gone", Source: 2, Target: -1}, {Name: "public.users", Source: 5, Target: 3}}
	if c := f.copied(t, ""); c.State != "done" || !slices.Equal(c.Counts, want) {
		t.Errorf("the database: %+v", c)
	}
	if code, _ := f.send(db, http.MethodPut, "/data/00000", "again"); code != http.StatusGone {
		t.Errorf("a token takes data in twice: %d", code)
	}

	f.send(vol, http.MethodPut, "/data/00000", "the files")
	f.send(vol, http.MethodPost, "/done", "pieces\t1\n")
	if c := f.copied(t, "/data"); c.State != "done" {
		t.Errorf("the volume: %+v", c)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.loads, []string{"the dump", "the files"}) {
		t.Errorf("the agent got %q", f.loads)
	}
	time.Sleep(100 * time.Millisecond)
	if left, _ := os.ReadDir(f.s.uploadDir()); len(left) > 0 {
		t.Errorf("%d files stay on the server", len(left))
	}
}

// What did not arrive whole is never put in place, and says why.
func TestMoveDataFails(t *testing.T) {
	t.Parallel()
	f := newMoveFixture(t)
	_, script := f.send(f.command(t), http.MethodGet, "/script", "")
	db, vol := itemTokens(t, script)
	f.send(db, http.MethodPut, "/data/00000", "half a dump")
	f.send(db, http.MethodPost, "/done", "failed\tpg_dump: error: connection lost\n")
	if c := f.copied(t, ""); c.State != "failed" || c.Error != "Pg_dump: error: connection lost" {
		t.Errorf("the database: %+v", c)
	}
	f.send(vol, http.MethodPut, "/data/00000", "x")
	f.send(vol, http.MethodPost, "/done", "pieces\t2\n")
	if c := f.copied(t, "/data"); c.State != "failed" || c.Error != "Not all of it arrived" {
		t.Errorf("the volume: %+v", c)
	}
	f.mu.Lock()
	if len(f.loads) > 0 {
		t.Errorf("the agent was told to load %q", f.loads)
	}
	f.fail = errors.New("the disk is full")
	f.mu.Unlock()

	_, script = f.send(f.command(t), http.MethodGet, "/script", "")
	db, _ = itemTokens(t, script)
	f.send(db, http.MethodPut, "/data/00000", "a dump")
	f.send(db, http.MethodPost, "/done", "pieces\t1\n")
	if c := f.copied(t, ""); c.State != "failed" || c.Error != "The disk is full" {
		t.Errorf("the database: %+v", c)
	}
}

func TestWritePiece(t *testing.T) {
	t.Parallel()
	name := t.TempDir() + "/x"
	for _, p := range []struct {
		at   int64
		body string
		want int64
	}{{0, "aaaa", 4}, {4, "bbbb", 8}, {4, "bb", 6}} { // the last one is sent again, and is shorter
		if n, err := writePiece(name, p.at, strings.NewReader(p.body)); err != nil || n != p.want {
			t.Errorf("%+v: %d %v", p, n, err)
		}
	}
	f, _ := os.Open(name)
	defer f.Close()
	if got, _ := io.ReadAll(f); string(got) != "aaaabb" {
		t.Errorf("%q", got)
	}
}
