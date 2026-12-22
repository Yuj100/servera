package agent

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// A function's files from a folder of a repository (ADR 0067): the folder's text files at the
// commit, without hidden files or installed packages; a missing folder or one too big for a
// function is refused.
func TestFetchFunctionFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	write := func(p, content string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write("functions/hello/index.ts", "export default { fetch() { return new Response('hi') } }\n")
	write("functions/hello/lib/util.ts", "export const x = 1\n")
	write("functions/hello/.env", "SECRET=1\n")
	write("functions/hello/node_modules/pkg/index.js", "module.exports = 1\n")
	write("functions/big/a.txt", strings.Repeat("x", 600<<10))
	write("README.md", "elsewhere\n")
	// Symlinks out of the repository: one on the way to a folder, one inside a function's folder.
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "mesh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "private.key"), []byte("node secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "mesh", "key.ts"), []byte("node secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "host")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "private.key"), filepath.Join(repo, "functions/hello/key.ts")); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "Add hello")

	// The agent fetches over the network only; a local repository is this test's alone.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	b := &Builder{WorkDir: t.TempDir()}
	logf := func(string, string) {}
	res, err := b.FetchFiles(t.Context(), protocol.FetchFilesRequest{RepoURL: "file://" + repo, Branch: "main", RootDir: "functions/hello"}, logf)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range res.Files {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, ",") != "index.ts,lib/util.ts" {
		t.Fatalf("files: %v", paths)
	}
	if len(res.Commit) != 40 || res.Message != "Add hello" {
		t.Fatalf("commit %q message %q", res.Commit, res.Message)
	}
	for _, f := range res.Files {
		if strings.Contains(f.Content, "node secret") {
			t.Fatalf("a file outside the repository was fetched as %s", f.Path)
		}
	}
	// The way the node's files would be read: a folder below a symlink out of the repository.
	if got, err := b.FetchFiles(t.Context(), protocol.FetchFilesRequest{RepoURL: "file://" + repo, Branch: "main", RootDir: "host/mesh"}, logf); err == nil {
		t.Fatalf("a folder behind a symlink out of the repository was fetched: %+v", got.Files)
	}
	if _, err := b.FetchFiles(t.Context(), protocol.FetchFilesRequest{RepoURL: "file://" + repo, Branch: "main", RootDir: "functions/none"}, logf); err == nil ||
		!strings.Contains(err.Error(), "no folder") {
		t.Fatalf("a missing folder: %v", err)
	}
	if _, err := b.FetchFiles(t.Context(), protocol.FetchFilesRequest{RepoURL: "file://" + repo, Branch: "main", RootDir: "functions/big"}, logf); err == nil ||
		!strings.Contains(err.Error(), "not a function's") {
		t.Fatalf("a folder too big: %v", err)
	}
	if _, err := b.FetchFiles(t.Context(), protocol.FetchFilesRequest{RepoURL: "file://" + repo, RootDir: "../etc"}, logf); err == nil {
		t.Fatal("a folder outside the repository was fetched")
	}
}

// A serverless function is asked through its gateway, which starts an instance when none runs:
// its first container, paused or stopped while nobody calls, would not answer.
func TestInvokeThroughTheGateway(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s", r.Method, r.URL.RequestURI())
	}))
	defer app.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	_ = free.Close()

	r := &Runtime{}
	r.gw = newGateway(r, slog.New(slog.DiscardHandler))
	f := &gwFunc{key: "s/e", gw: r.gw, changed: make(chan struct{}),
		spec: protocol.Serverless{AppPort: app.Listener.Addr().(*net.TCPAddr).Port, TimeoutSeconds: 5, MaxInstances: 2},
		insts: []*gwInstance{{name: "srv-hello-1-0", state: instanceStopped, stoppedByGateway: true},
			{name: "srv-hello-1-1", ip: "127.0.0.1", state: instanceRunning}}}
	r.gw.fns[f.key] = f
	if got := r.gw.front("srv-hello-1-0"); got != "" {
		t.Fatalf("a gateway that does not listen yet takes no requests, got %q", got)
	}
	f.listen(addr)
	defer f.close()

	res, err := r.Invoke(t.Context(), protocol.InvokeRequest{Container: "srv-hello-1-0", Port: 8080, Method: "post", Path: "/orders?id=1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusOK || res.Body != "POST /orders?id=1" {
		t.Fatalf("the function answered %d %q", res.Status, res.Body)
	}
	_ = f.srv.Close()
	_, err = r.Invoke(t.Context(), protocol.InvokeRequest{Container: "srv-hello-1-0", Port: 8080, Path: "/"})
	if err == nil || strings.Contains(err.Error(), addr) {
		t.Fatalf("a refusal without the address was expected, got %v", err)
	}
}

// A terminal open in an instance keeps it awake: the idler counts requests, and a shell makes none.
func TestAShellKeepsAnInstanceAwake(t *testing.T) {
	r := &Runtime{}
	r.gw = newGateway(r, slog.New(slog.DiscardHandler))
	long := time.Now().Add(-time.Hour)
	in := &gwInstance{name: "srv-hello-1-0", state: instanceRunning, lastUsed: long, since: long}
	f := &gwFunc{key: "s/e", gw: r.gw, changed: make(chan struct{}), spec: protocol.Serverless{PauseAfter: 60, StopAfter: 600}, insts: []*gwInstance{in}}
	r.gw.fns[f.key] = f

	first, second := r.gw.hold("srv-hello-1-0"), r.gw.hold("srv-hello-1-0")
	first()
	in.lastUsed = long
	f.idleOnce(t.Context())
	if in.state != instanceRunning || !in.busy() {
		t.Fatalf("one of two shells is still open, and the instance is %s", in.state)
	}
	second()
	if in.busy() || time.Since(in.lastUsed) > time.Minute {
		t.Error("the last shell left, and its time does not count from then")
	}
	r.gw.hold("srv-web-1-0")() // no function's
}
