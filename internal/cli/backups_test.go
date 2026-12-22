package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// backups answers for a database whose backups and restores go on after the request: each look finds
// them a step further, and every other one is lost on its way.
type backups struct {
	states []string // of the backup, a look each
	looks  int
	lost   bool
	sent   []string
}

func (b *backups) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	reply := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	if r.Method == http.MethodPost {
		b.sent = append(b.sent, r.URL.RequestURI())
		switch {
		case strings.HasSuffix(path, "backups"):
			reply(202, map[string]any{"status": "pending", "backups": []string{"b1", "b2"}})
		case strings.HasSuffix(path, "/drills"):
			reply(202, map[string]any{"status": "running", "id": "t1"})
		default:
			reply(202, map[string]any{"status": "pending", "serviceId": "s1", "environmentId": "e1"})
		}
		return
	}
	if b.lost = !b.lost; b.lost && strings.HasPrefix(path, "/services/s1/") {
		reply(http.StatusBadGateway, map[string]any{})
		return
	}
	state := func() string {
		s := b.states[min(b.looks, len(b.states)-1)]
		b.looks++
		return s
	}
	switch path {
	case "/services/s1/backups":
		reply(200, []any{map[string]any{"id": "b0", "status": "failed"}, map[string]any{"id": "b1", "status": "succeeded", "sizeBytes": 2048},
			map[string]any{"id": "b2", "status": state(), "statusDetail": "no space left on device", "sizeBytes": 1024}})
	case "/services/s1/recovery":
		at := map[string]any{"startedAt": time.Now()}
		switch s := state(); s {
		case "running":
		case "gone":
			at = nil
		default:
			at["finishedAt"], at["serviceId"] = time.Now(), "s9"
			if s == "failed" {
				at["error"] = "the backup's file is damaged"
			}
		}
		reply(200, map[string]any{"restore": at})
	case "/services/s1/backups/drills":
		list := []any{}
		if s := state(); s != "gone" {
			list = append(list, map[string]any{"id": "t1", "status": s, "detail": "restored 3 tables", "durationMs": 1000})
		}
		reply(200, list)
	case "/services/s9":
		reply(200, map[string]any{"id": "s9", "name": "14:02 Postgres"})
	default:
		code, text := shop(r.Method, path, nil)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, text)
	}
}

func TestBackupsAreFollowedToTheirEnd(t *testing.T) {
	was := followEvery
	followEvery = time.Millisecond
	defer func() { followEvery = was }()
	restore := "backup restore 01a2b3c4-0000-7000-8000-000000000001 -y"
	for _, c := range []struct {
		args, states string
		out, err     string
	}{
		{"backup create", "pending running succeeded", "Backed up, 2 KB: b1\nBacked up, 1 KB: b2\n", ""},
		{"backup create --base", "running failed", "Backed up, 2 KB: b1\n", "No space left"},
		{restore, "running succeeded", "Restored", ""},
		{restore, "running failed", "", "damaged"},
		{restore, "running gone", "", "Servera restarted"},
		{"postgres pitr --to 10m", "running succeeded", "14:02 Postgres", ""},
		{"backup drill", "gone running succeeded", "restored 3 tables", ""},
		{"backup drill", "running gone", "", "Servera restarted"},
	} {
		b := &backups{states: strings.Fields(c.states)}
		srv := httptest.NewServer(b)
		installation(t, shop) // links this folder
		t.Setenv("SERVERA_URL", srv.URL)
		outR, outW, _ := os.Pipe()
		stdout := os.Stdout
		os.Stdout = outW
		err := runCLI(t.Context(), strings.Fields(c.args)...)
		os.Stdout = stdout
		outW.Close()
		out, _ := io.ReadAll(outR)
		if !strings.Contains(string(out), c.out) || (c.err == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s, %s: %v\n%s", c.args, c.states, err, out)
		}
		if len(b.sent) != 1 {
			t.Errorf("%s: asked for more than once: %q", c.args, b.sent)
		}
		srv.Close()
	}
}

func TestABackupIsDownloadedWhole(t *testing.T) {
	was := followEvery
	followEvery = time.Millisecond
	defer func() { followEvery = was }()
	file := bytes.Repeat([]byte("a row of a table\n"), 50_000)
	sum := sha256.Sum256(file)
	const id = "01a2b3c4-0000-7000-8000-000000000001"
	cuts, wrong := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/backups/"+id+"/download" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
			return
		}
		at := 0
		if v := r.Header.Get("Range"); v != "" {
			_, _ = fmt.Sscanf(v, "bytes=%d-", &at)
		}
		w.Header().Set("Content-Disposition", `attachment; filename="../db-2026-12-22.dump"`)
		w.Header().Set("X-Content-SHA256", hex.EncodeToString(sum[:]))
		w.Header().Set("Content-Length", fmt.Sprint(len(file)-at))
		if at > 0 {
			w.WriteHeader(http.StatusPartialContent)
		}
		body := file[at:]
		if wrong {
			body = bytes.ToUpper(body)
		}
		if cuts < 2 {
			cuts++
			_, _ = w.Write(body[:100_000])
			panic(http.ErrAbortHandler) // the connection breaks
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	cl := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
	dir := t.TempDir()
	name, n, err := downloadBackup(t.Context(), cl, id, dir)
	got, _ := os.ReadFile(name)
	if err != nil || name != filepath.Join(dir, "db-2026-12-22.dump") || n != int64(len(file)) || !bytes.Equal(got, file) || cuts != 2 {
		t.Fatalf("%s, %d bytes, %d cuts: %v", name, n, cuts, err)
	}
	if st, _ := os.Stat(name); st.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v", st.Mode())
	}
	if _, _, err := downloadBackup(t.Context(), cl, id, dir); err == nil || !strings.Contains(err.Error(), "there already") {
		t.Errorf("written over: %v", err)
	}
	wrong = true
	other := filepath.Join(dir, "other")
	if _, _, err := downloadBackup(t.Context(), cl, id, other); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("a damaged file: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
	if _, _, err := downloadBackup(t.Context(), cl, "nothing", other); err == nil || err.Error() != "not found" {
		t.Errorf("no such backup: %v", err)
	}
}
