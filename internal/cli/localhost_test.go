package cli

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// A private installation is reached by a name under .localhost, which some systems do not resolve.
func TestLocalhostNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Host)) }))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	base := "http://k7f3q.servera.run.localhost:" + u.Port()
	res, err := (&http.Client{}).Get(base)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	c := &Client{URL: base}
	if got := c.address(Domain{Hostname: "shop.k7f3q.servera.run", LocalHostname: "shop.localhost"}); got != "http://shop.localhost:"+u.Port() {
		t.Errorf("private address %s", got)
	}
	if got := c.address(Domain{Hostname: "shop.example.com"}); got != "https://shop.example.com" {
		t.Errorf("public address %s", got)
	}
}
