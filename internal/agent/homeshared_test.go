package agent

import (
	"archive/tar"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each server keeps what is its own; everything else is the installation's and moves, also lines
// nobody here knows (ADR 0115).
func TestTheNewHomesSettings(t *testing.T) {
	old := "# kept\nSERVERA_SECRET_KEY=k\nSERVERA_NODE_NAME=small\nSERVERA_NODE_TOKEN=t-old\nSERVERA_MESH_ENDPOINT=1.1.1.1\nSERVERA_PUBLIC_IPS=1.1.1.1\nSERVERA_AGENT_IMAGE=a-old\nSOMETHING_NEW=\"x y\"\nSERVERA_ACME_EMAIL=me@example.com\nSERVERA_UPGRADE_REGISTRY=mirror.example/old\n"
	own := "SERVERA_NODE_TOKEN=t-new\nSERVERA_MESH_ENDPOINT=2.2.2.2\nSERVERA_AGENT_IMAGE=a-new\nSERVERA_SERVER_URL=https://old.example.com\nSERVERA_SECRET_KEY=must-not-win\n"
	got := newHomeEnv(old, own, "big")
	for key, want := range map[string]string{"SERVERA_SECRET_KEY": "k", "SOMETHING_NEW": "x y", "SERVERA_NODE_NAME": "big", "SERVERA_NODE_TOKEN": "t-new",
		"SERVERA_MESH_ENDPOINT": "2.2.2.2", "SERVERA_AGENT_IMAGE": "a-new", "SERVERA_PUBLIC_IPS": "", "SERVERA_SERVER_URL": "", "SERVERA_UPGRADE_REGISTRY": "mirror.example/old"} {
		if v := envValue(got, key); v != want {
			t.Errorf("new home: %s = %q, want %q", key, v, want)
		}
	}
	const mine = "SERVERA_UPGRADE_REGISTRY=mirror.example/new\n"
	if got := newHomeEnv(old, own+mine, "big"); strings.Count(got, "SERVERA_UPGRADE_REGISTRY=") != 1 || !strings.Contains(got, mine) {
		t.Errorf("the registry this server has: %s", got)
	}
	if got := newHomeEnv(old, own+"SERVERA_UPGRADE_REGISTRY=\n", "big"); envValue(got, "SERVERA_UPGRADE_REGISTRY") != "mirror.example/old" {
		t.Errorf("an empty registry names none: %s", got)
	}
	left := workerEnv(old, "http://10.127.0.2:51880", "n1", "https://servera.example.com", false)
	for key, want := range map[string]string{"SERVERA_SECRET_KEY": "", "SOMETHING_NEW": "", "SERVERA_NODE_TOKEN": "t-old", "SERVERA_SERVER_URL": "http://10.127.0.2:51880",
		"SERVERA_NO_PUBLIC_ADDRESS": "1", "SERVERA_NODE_NAME": "", "SERVERA_AGENT_IMAGE": "a-old", "SERVERA_UPGRADE_REGISTRY": "mirror.example/old"} {
		if v := envValue(left, key); v != want {
			t.Errorf("old home: %s = %q, want %q", key, v, want)
		}
	}
}

// What arrives is written under its own directory only, and never over what a home says about itself.
func TestAHomesFilesStayInTheirDirectory(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	uid, gid := os.Getuid(), os.Getgid()
	send := func(set string, hs ...*tar.Header) error {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		for _, h := range hs {
			h.Uid, h.Gid, h.ModTime = uid, gid, time.Unix(1700000000, 0)
			if h.Typeflag == tar.TypeReg {
				h.Size = 4
			}
			if err := w.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg {
				_, _ = w.Write([]byte("data"))
			}
		}
		_ = w.Close()
		return readHomeTarTo(dir, &b, set)
	}
	if err := send(setUploads, &tar.Header{Name: "a/", Typeflag: tar.TypeDir, Mode: 0o750}, &tar.Header{Name: "a/f", Typeflag: tar.TypeReg, Mode: 0o640}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "a/f"))
	if err != nil || info.Mode().Perm() != 0o640 || info.ModTime().Unix() != 1700000000 {
		t.Fatalf("a/f: %v, %v", info, err)
	}
	for _, name := range []string{"../x", "/etc/x", "a/../../x", "retired.json", "waiting.json", "./home.sock"} {
		if err := send(setUploads, &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600}); err == nil {
			t.Errorf("%q was taken in", name)
		}
	}
	if err := send(setUploads, &tar.Header{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o600}); err == nil {
		t.Error("a device was taken in")
	}
	// Through a link that leads out.
	if err := send(setUploads, &tar.Header{Name: "out", Typeflag: tar.TypeSymlink, Linkname: filepath.Dir(outside)},
		&tar.Header{Name: "out/outside", Typeflag: tar.TypeReg, Mode: 0o600}); err == nil {
		t.Error("a file was written through a link that leads out")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("something was written outside")
	}
}

func TestDifferentNamesWhatDiffers(t *testing.T) {
	a := map[string]string{"t": "3", "u": "1"}
	if d := different(a, map[string]string{"t": "3", "u": "1"}); d != "" {
		t.Errorf("equal: %q", d)
	}
	for _, b := range []map[string]string{{"t": "2", "u": "1"}, {"t": "3"}, {"t": "3", "u": "1", "v": "0"}} {
		if different(a, b) == "" {
			t.Errorf("%v and %v count as equal", a, b)
		}
	}
	if d := different(a, map[string]string{"t": "2", "u": "1"}); !strings.Contains(d, "t") {
		t.Errorf("does not name the table: %q", d)
	}
}

// A Mac whose app does not know that a home can move keeps its home until it is updated.
func TestAnOldMacAppKeepsItsHome(t *testing.T) {
	dir := t.TempDir()
	vendor := func(name string) string {
		p := filepath.Join(dir, "vendor")
		if err := os.WriteFile(p, []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const mac = "SERVERA_DOOR=none\n"
	if !oldMacApp(mac, dir, vendor("Apple Inc.")) {
		t.Error("an old app's virtual machine may be moved away from")
	}
	if oldMacApp(mac, dir, vendor("Hetzner")) || oldMacApp("SERVERA_DOOR=\n", dir, vendor("Apple Inc.")) || oldMacApp(mac, dir, filepath.Join(dir, "none")) {
		t.Error("something else is taken for a Mac")
	}
	if err := os.WriteFile(filepath.Join(dir, "mac-helper"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if oldMacApp(mac, dir, vendor("Apple Inc.")) {
		t.Error("an app that knows is held up")
	}
}

// An installation that never had a bucket has a storage without a layout, which answers 500 to a
// question for its buckets. That is none, and no reason to stop a move.
func TestAStorageThatNeverHadABucket(t *testing.T) {
	layout := "0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer secret":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/v2/GetClusterStatus":
			io.WriteString(w, `{"layoutVersion": `+layout+`, "nodes": [{"role": null}]}`)
		case layout == "0":
			http.Error(w, "Internal error: Layout not ready", http.StatusInternalServerError)
		case r.URL.Path == "/v2/ListBuckets":
			io.WriteString(w, `[{"id": "b1"}]`)
		default:
			io.WriteString(w, `{"globalAliases": ["photos"], "objects": 2, "bytes": 9, "keys": [{"accessKeyId": "GK1"}]}`)
		}
	}))
	defer srv.Close()
	none, err := storageCounts(t.Context(), srv.URL, "secret")
	if err != nil || len(none) != 1 || none["buckets"] != "0" {
		t.Fatalf("without a layout: %v %v", none, err)
	}
	layout = "1"
	one, err := storageCounts(t.Context(), srv.URL, "secret")
	if err != nil || one["buckets"] != "1" || one["photos b1"] != "2 objects, 9 bytes, keys GK1" {
		t.Fatalf("with one bucket: %v %v", one, err)
	}
	if different(one, none) == "" {
		t.Fatal("a storage that lost its layout on the way passes for the same")
	}
	if _, err := storageCounts(t.Context(), srv.URL, "wrong"); err == nil {
		t.Fatal("a storage that refuses passes for an empty one")
	}
}
