package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// What a phone waits for comes small; a stream comes as it is, line by line.
func TestAnswersAreCompressed(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	script := strings.Repeat("export const dashboard = 'servera'\n", 200)
	f.s.web = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "index.js", time.Time{}, strings.NewReader(script))
	})
	sess := "session-" + uuid.NewString()
	if err := f.store.CreateSession(t.Context(), hashToken(sess), f.owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f.s.routes())
	t.Cleanup(srv.Close)
	get := func(path, accept string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Accept-Encoding", accept)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		res, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	for path, want := range map[string]string{"/assets/index.js": script, "/api/v1/projects": f.project.Name} {
		res := get(path, "gzip, deflate, br")
		if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s: %d with %v", path, res.StatusCode, res.Header)
			continue
		}
		z, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if body, err := io.ReadAll(z); err != nil || !strings.Contains(string(body), want) {
			t.Errorf("%s: %v %.200s", path, err, body)
		}
		plain := get(path, "identity")
		if body, _ := io.ReadAll(plain.Body); plain.Header.Get("Content-Encoding") != "" || !strings.Contains(string(body), want) {
			t.Errorf("%s to a client without gzip: %v", path, plain.Header)
		}
	}
	if res := get("/api/v1/changes", "gzip"); res.Header.Get("Content-Encoding") != "" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Errorf("the stream of changes: %d %v", res.StatusCode, res.Header)
	}
}
