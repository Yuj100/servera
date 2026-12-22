package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// pieces serves content as an agent does, and counts what was asked for.
func pieces(content []byte, asked *int) func(int64, int) ([]byte, int64, error) {
	return func(off int64, n int) ([]byte, int64, error) {
		*asked++
		size := int64(len(content))
		off = min(off, size)
		return content[off:min(off+int64(n), size)], size, nil
	}
}

func testBackupFile(t *testing.T, content []byte, sum string, asked *int) *backupFile {
	t.Helper()
	f := &backupFile{want: sum, sum: sha256.New(), next: 3, piece: pieces(content, asked)}
	if err := f.load(); err != nil {
		t.Fatal(err)
	}
	return f
}

func sumOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestBackupDownloadIsWholeOrFails(t *testing.T) {
	content := bytes.Repeat([]byte("servera "), 400)
	serve := func(sum, rng string) (*http.Response, []byte, error) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var n int
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, "", time.Now(), testBackupFile(t, content, sum, &n))
		}))
		defer srv.Close()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		return res, body, err
	}
	if res, body, err := serve(sumOf(content), ""); err != nil || res.StatusCode != http.StatusOK || !bytes.Equal(body, content) {
		t.Fatalf("whole: %v %v, %d bytes", res.Status, err, len(body))
	}
	// Going on where a download stopped.
	if res, body, err := serve(sumOf(content), "bytes=1000-"); err != nil || res.StatusCode != http.StatusPartialContent || !bytes.Equal(body, content[1000:]) {
		t.Fatalf("rest: %v %v, %d bytes", res.Status, err, len(body))
	}
	// The browser must see a failed download, not a short file.
	if _, body, err := serve(sumOf([]byte("something else")), ""); err == nil || len(body) == len(content) {
		t.Fatalf("a damaged file was given out whole: %v, %d bytes", err, len(body))
	}
}

func TestBackupFileReadsAhead(t *testing.T) {
	content := bytes.Repeat([]byte{7}, 1000)
	var asked int
	f := testBackupFile(t, content, sumOf(content), &asked)
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("read %d bytes: %v", len(got), err)
	}
	if asked > 10 { // 3, 6, 12, …: they grow
		t.Fatalf("asked %d times", asked)
	}
}

func TestOffsiteFileGoesBack(t *testing.T) {
	content := []byte("0123456789")
	opened := 0
	o := &offsiteFile{open: func() io.ReadCloser { opened++; return io.NopCloser(bytes.NewReader(content)) }}
	for _, step := range []struct {
		off    int64
		n      int
		want   string
		opened int
	}{{0, 4, "0123", 1}, {4, 4, "4567", 1}, {8, 4, "89", 1}, {2, 3, "234", 2}, {7, 9, "789", 2}} {
		got, err := o.readAt(step.off, step.n)
		if err != nil || string(got) != step.want || opened != step.opened {
			t.Fatalf("at %d: %q, %v, opened %d times", step.off, got, err, opened)
		}
	}
}

func TestBackupFileName(t *testing.T) {
	b := Backup{CreatedAt: time.Date(2026, 12, 22, 3, 17, 2, 0, time.UTC), Location: "e/s/20261222T031702Z-" + uuid.NewString() + ".sql.gz"}
	if got := backupFileName(Service{Slug: "orders"}, b); got != "orders-2026-12-22-0317Z.sql.gz" {
		t.Fatal(got)
	}
}

// Removing: not while it is made, not while previews start with it, and a failed one that left no
// file needs no server.
func TestRemoveBackup(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	s := &Server{store: store, hub: newHub(nil)}
	ctx := t.Context()
	take := func(status, location string) Backup {
		t.Helper()
		b, err := store.CreateBackup(ctx, f.service.ID, f.deployment.EnvironmentID, "logical", "manual")
		if err != nil {
			t.Fatal(err)
		}
		if status != "pending" {
			if err := store.FinishBackup(ctx, b.ID, status, "", location, "", 1); err != nil {
				t.Fatal(err)
			}
		}
		b, _ = store.GetBackup(ctx, b.ID)
		return b
	}
	var conflict conflictError
	if err := s.removeBackup(ctx, take("pending", "")); !errors.As(err, &conflict) {
		t.Fatalf("a running backup: %v", err)
	}
	if err := s.removeBackup(ctx, take("succeeded", "e/s/x.dump")); !errors.As(err, &conflict) {
		t.Fatalf("its server is offline: %v", err)
	}
	failed := take("failed", "")
	if _, err := store.db.Exec(ctx, `UPDATE projects SET previews = jsonb_build_object('seeds', jsonb_build_array(jsonb_build_object('backupId', $2::text))) WHERE id=$1`,
		f.project.ID, failed.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := s.removeBackup(ctx, failed); !errors.As(err, &conflict) {
		t.Fatalf("previews start with it: %v", err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE projects SET previews = '{}' WHERE id=$1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.removeBackup(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetBackup(ctx, failed.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("it is still there: %v", err)
	}
}
