package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// volumeDocker is a Docker with one app, web, and the helper of a backup or a restore. The archive and
// the extraction never end.
type volumeDocker struct {
	mu       sync.Mutex
	web      string // its state
	policy   string
	helper   string // the label the helper was made with; "" when there is none
	half     bool   // a restore was cut half-way
	broken   bool   // and the disk does not let it end
	cmd      string
	did      []string
	inStream chan struct{}
	streams  []net.Conn
}

func (f *volumeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	say := func(code int, body string) { w.WriteHeader(code); _, _ = io.WriteString(w, body) }
	switch {
	case path == "containers/json" && strings.Contains(r.URL.RawQuery, "volume-work"):
		if f.helper == "" {
			say(200, `[]`)
			return
		}
		labels, _ := json.Marshal(map[string]string{labelVolumeWork: f.helper})
		say(200, `[{"Id":"helper","Names":["/srv-volbak-x"],"State":"running","Labels":`+string(labels)+`}]`)
	case path == "containers/json":
		if strings.Contains(r.URL.RawQuery, "servera-vol-x") && f.web == "exited" { // the running ones
			say(200, `[]`)
			return
		}
		say(200, fmt.Sprintf(`[{"Id":"web","Names":["/web"],"State":%q,"Labels":{"dev.servera.config-hash":"h"}}]`, f.web))
	case path == "containers/create":
		var body struct{ Labels map[string]string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.helper = body.Labels[labelVolumeWork]
		say(201, `{"Id":"helper"}`)
	case r.Method == http.MethodDelete && strings.HasPrefix(path, "containers/"):
		f.helper = ""
		say(204, "")
	case path == "containers/web/pause":
		if f.web == "paused" {
			say(409, `{"message":"Container web is already paused"}`)
			return
		}
		f.web = "paused"
		say(204, "")
	case path == "containers/web/unpause" || path == "containers/web/start":
		f.web = "running"
		f.did = append(f.did, "web "+strings.TrimPrefix(path, "containers/web/"))
		say(204, "")
	case path == "containers/web/stop":
		f.web = "exited"
		say(204, "")
	case path == "containers/web/update":
		var body struct{ RestartPolicy struct{ Name string } }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.policy = body.RestartPolicy.Name
		say(200, `{}`)
	case path == "containers/helper/exec":
		var body struct{ Cmd []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.cmd = strings.Join(body.Cmd, " ")
		say(201, `{"Id":"ex"}`)
	case path == "exec/ex/start":
		_, _ = io.Copy(io.Discard, r.Body) // unread, closing it would be a reset
		c, _, _ := w.(http.Hijacker).Hijack()
		_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Type: application/vnd.docker.raw-stream\r\n\r\n")
		if strings.Contains(f.cmd, "volume-archive") || strings.Contains(f.cmd, "volume-extract") {
			f.half = strings.Contains(f.cmd, "volume-extract")
			f.inStream <- struct{}{}
			f.streams = append(f.streams, c) // left open: it goes on
			return
		}
		_ = c.Close()
	case path == "exec/ex/json":
		code := 0
		switch {
		case strings.HasPrefix(f.cmd, "test -e") && !f.half, strings.Contains(f.cmd, "volume-settle") && f.broken:
			code = 1
		case strings.Contains(f.cmd, "volume-settle"):
			f.half = false
			f.did = append(f.did, "settled while web is "+f.web)
		}
		say(200, fmt.Sprintf(`{"ID":"ex","ExitCode":%d}`, code))
	case path == "containers/web/json":
		say(200, fmt.Sprintf(`{"Id":"web","HostConfig":{"RestartPolicy":{"Name":%q}},"State":{"Status":%q,"Running":%t,"Paused":%t,"StartedAt":"2026-03-01T08:00:00Z","FinishedAt":"2026-03-01T09:00:00Z"}}`,
			f.policy, f.web, f.web != "exited", f.web == "paused"))
	case path == "networks":
		say(200, `[]`)
	default:
		say(200, `{}`)
	}
}

// An agent that ends while it copies or restores a volume, in whatever way, leaves the app paused or
// stopped. The next one sets it going again, and first ends the exchange of the data.
func TestVolumeWorkOfAnEarlierAgentEnds(t *testing.T) {
	src, dir := t.TempDir(), t.TempDir()
	plant(t, src, map[string]string{"f": "hello"})
	file, err := os.Create(filepath.Join(dir, "b.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if err := VolumeArchiveMain(src, file, io.Discard); err != nil {
		t.Fatal(err)
	}
	file.Close()
	want := protocol.DesiredState{Workloads: []protocol.Workload{{Name: "web", Restart: "on-failure", ConfigHash: "h", Port: 80, WaitForPort: true}}}
	backup := func(r *Runtime) {
		_, _ = r.VolumeBackup(t.Context(), t.TempDir(), "img", protocol.VolumeBackupRequest{Volume: "servera-vol-x", Target: "a/b.tar.gz", Pause: true})
	}
	restore := func(r *Runtime) {
		_ = r.VolumeRestore(t.Context(), dir, "img", protocol.VolumeRestoreRequest{Volume: "servera-vol-x", Location: "b.tar.gz"})
	}
	began := func(t *testing.T, f *volumeDocker) {
		t.Helper()
		select {
		case <-f.inStream:
		case <-time.After(10 * time.Second):
			t.Fatal("the copy never began")
		}
	}
	setup := func(t *testing.T, work func(*Runtime), left string) (*volumeDocker, func(boot string) *Runtime) {
		f := &volumeDocker{web: "running", policy: "on-failure", inStream: make(chan struct{}, 2)}
		srv := httptest.NewServer(f)
		agent := func(boot string) *Runtime {
			c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
			if err != nil {
				t.Fatal(err)
			}
			r := NewRuntime(c, slog.New(slog.DiscardHandler), []string{"servera-edge", "servera-agent"})
			r.boot = boot
			return r
		}
		// Never heard of again: what it had left to do when it ends does not happen.
		go work(agent("first"))
		began(t, f)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.web != left {
			t.Fatalf("during the copy the app is %s, want %s", f.web, left)
		}
		return f, agent
	}
	check := func(t *testing.T, f *volumeDocker, did ...string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.web != "running" || f.policy != "on-failure" || f.helper != "" || !slices.Equal(f.did, did) {
			t.Errorf("the app is %s with policy %s, the helper %q, after %q; want it running after %q", f.web, f.policy, f.helper, f.did, did)
		}
	}
	t.Run("backup", func(t *testing.T) {
		f, agent := setup(t, backup, "paused")
		// By itself, before the control plane has said anything.
		a := &Agent{runtime: agent("second"), log: slog.New(slog.DiscardHandler)}
		go a.reconcileLoop(t.Context())
		for range 500 {
			f.mu.Lock()
			gone := f.helper == ""
			f.mu.Unlock()
			if gone {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		check(t, f, "web unpause")
	})
	t.Run("restore", func(t *testing.T) {
		f, agent := setup(t, restore, "exited")
		if f.policy != "no" {
			t.Errorf("the restart policy is %s: Docker would start the app on half the data after a power cut", f.policy)
		}
		if err := agent("second").resumeVolumeWork(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		check(t, f, "settled while web is exited", "web start")
	})
	t.Run("restore on a disk that fails", func(t *testing.T) {
		f, agent := setup(t, restore, "exited")
		f.broken = true
		r := agent("second")
		always := protocol.DesiredState{Workloads: slices.Clone(want.Workloads)}
		always.Workloads[0].Restart = "always"
		if err := r.resumeVolumeWork(t.Context(), ""); err == nil {
			t.Error("nothing said about it")
		}
		if err := r.Apply(t.Context(), always); err != nil {
			t.Fatal(err)
		}
		if f.web != "exited" {
			t.Errorf("the app is %s on data half exchanged", f.web)
		}
		f.broken = false
		if err := r.resumeVolumeWork(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		check(t, f, "settled while web is exited", "web start")
	})
	t.Run("the next backup comes first", func(t *testing.T) {
		f, agent := setup(t, restore, "exited")
		go backup(agent("second"))
		began(t, f)
		f.mu.Lock()
		defer f.mu.Unlock()
		if want := []string{"settled while web is exited", "web start"}; !slices.Equal(f.did, want) || f.web != "paused" {
			t.Errorf("the app is %s after %q, want paused after %q", f.web, f.did, want)
		}
	})
	t.Run("its own goes on", func(t *testing.T) {
		f, agent := setup(t, backup, "paused")
		if err := agent("first").resumeVolumeWork(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if f.web != "paused" || f.helper == "" {
			t.Errorf("the app is %s and the helper %q: the agent broke off its own backup", f.web, f.helper)
		}
	})
}

// A restore that is undone and cut off while it clears up does not take the old data's place with what
// is left of the new.
func TestSettleRestoreUndoneTwice(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	dir := t.TempDir()
	before := map[string]string{"a.db": "old", "locked/b": "old"}
	plant(t, dir, before)
	plant(t, filepath.Join(dir, restoreDir, "whole"), map[string]string{"a.db": "new", "fixed/c": "new"})
	was := tree(t, dir)
	maps.DeleteFunc(was, func(name, _ string) bool { return strings.HasPrefix(name, restoreDir) })
	locked, fixed := filepath.Join(dir, "locked"), filepath.Join(dir, restoreDir, "whole", "fixed")
	for _, p := range []string{locked, fixed} { // one cannot be moved, the other not be deleted
		if err := os.Chmod(p, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error { return os.Chmod(p, 0o700) })
	})
	if err := settleRestore(dir); err == nil {
		t.Fatal("exchanged what cannot be moved")
	}
	_, _ = os.Chmod(locked, 0o700), os.Chmod(fixed, 0o700)
	_ = settleRestore(dir)
	got := tree(t, dir)
	maps.DeleteFunc(got, func(name, _ string) bool { return strings.HasPrefix(name, restoreDir) })
	if !maps.Equal(got, was) {
		t.Errorf("the volume holds %v, want %v", got, was)
	}
}
