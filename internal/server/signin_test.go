package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
)

// TestIssuerProblem: an address that is no provider's is answered in one line, not with the page it sent.
func TestIssuerProblem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.Split(r.URL.Path, "/")[1] {
		case "page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>Welcome</body></html>"))
		case "other":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"issuer":"https://auth.example.com/realms/shop"}`))
		default:
			http.Error(w, "<html><body>There is nothing here</body></html>", http.StatusNotFound)
		}
	}))
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	defer srv.Close()

	for issuer, want := range map[string]string{
		srv.URL + "/none":  srv.URL + "/none does not answer as an OpenID provider: 404 Not Found",
		srv.URL + "/page":  srv.URL + "/page does not answer as an OpenID provider: it sent something else than its configuration",
		srv.URL + "/other": "this provider's issuer is https://auth.example.com/realms/shop",
	} {
		_, err := oidc.NewProvider(t.Context(), issuer)
		if err == nil {
			t.Fatalf("%s passed for a provider", issuer)
		}
		if got := issuerProblem(issuer, err).Error(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", issuer, got, want)
		}
	}
	_, err := oidc.NewProvider(t.Context(), closed.URL)
	if err == nil {
		t.Fatal("a closed port passed for a provider")
	}
	if got, want := issuerProblem(closed.URL, err).Error(), closed.URL+" does not answer as an OpenID provider: connection refused"; got != want {
		t.Errorf("a closed port:\n got %s\nwant %s", got, want)
	}
}
