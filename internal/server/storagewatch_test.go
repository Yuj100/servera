package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The storage is lost once it has been quiet for a minute, and back with its first answer. A refusal is
// an answer; a proxy's 502 for it is none.
func TestStorageWatch(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	s := &Server{garage: &garageClient{url: srv.URL, http: srv.Client()}}
	for _, c := range []struct {
		answers int
		quiet   bool
	}{{200, false}, {502, true}, {403, false}, {503, true}} {
		status = c.answers
		s.askStorage(t.Context())
		if got := s.storageQuiet.Load() != 0; got != c.quiet {
			t.Errorf("after %d quiet is %v", c.answers, got)
		}
		if s.storageLost() {
			t.Errorf("lost right after %d", c.answers)
		}
	}
	since := time.Now().Add(-2 * time.Minute).Unix()
	s.storageQuiet.Store(since)
	s.askStorage(t.Context())
	if s.storageQuiet.Load() != since || !s.storageLost() {
		t.Error("two minutes without an answer, and it is not lost")
	}
}
