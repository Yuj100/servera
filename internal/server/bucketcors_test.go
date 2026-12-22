package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Whether browsers may use a bucket is what was set here, no while it has no rule, and not known
// when it has a rule of its own or cannot be asked.
func TestBrowsersMayUse(t *testing.T) {
	status, body := http.StatusNotFound, `<Error><Code>NoSuchCORSConfiguration</Code><Message>none</Message></Error>`
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer storage.Close()
	s := &Server{cfg: Config{StorageS3Addr: storage.Listener.Addr().String()}}
	b := BucketInstance{BucketName: "uploads-k3x9q2ab", AccessKeyID: "GK0", Secret: "secret"}
	ask := func(cfg model.ServiceConfig) string {
		switch on := s.browsersMayUse(t.Context(), b, cfg); {
		case on == nil:
			return "not known"
		case *on:
			return "yes"
		default:
			return "no"
		}
	}
	if got := ask(model.ServiceConfig{Bucket: &model.BucketConfig{CORS: true}}); got != "yes" {
		t.Errorf("set here: %s", got)
	}
	if got := ask(model.ServiceConfig{}); got != "no" {
		t.Errorf("without a rule: %s", got)
	}
	status, body = http.StatusOK, `<CORSConfiguration><CORSRule><AllowedOrigin>https://example.com</AllowedOrigin><AllowedMethod>GET</AllowedMethod></CORSRule></CORSConfiguration>`
	if got := ask(model.ServiceConfig{}); got != "not known" {
		t.Errorf("a rule of its own: %s", got)
	}
	status, body = http.StatusForbidden, `<Error><Code>AccessDenied</Code></Error>`
	if got := ask(model.ServiceConfig{}); got != "not known" {
		t.Errorf("refused: %s", got)
	}
}
