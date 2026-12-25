package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hostOnly says whether browsers take a cookie as one of the host's own: the __Host- prefix is only honoured
// with Secure, Path=/ and no Domain.
func hostOnly(c *http.Cookie) bool {
	return strings.HasPrefix(c.Name, "__Host-") && c.Secure && c.Path == "/" && c.Domain == "" && c.HttpOnly
}

func TestSessionCookieName(t *testing.T) {
	s := &Server{}
	plain := httptest.NewRequest(http.MethodPost, "http://servera.localhost/api/v1/auth/login", nil)
	behindEdge := httptest.NewRequest(http.MethodPost, "http://app.example.com/api/v1/auth/login", nil)
	behindEdge.Header.Set("X-Forwarded-Proto", "https")

	w := httptest.NewRecorder()
	s.setSessionCookie(w, behindEdge, "tok")
	c := w.Result().Cookies()[0]
	if c.Name != "__Host-servera_session" || !hostOnly(c) {
		t.Errorf("HTTPS session cookie: %+v", c)
	}

	w = httptest.NewRecorder()
	s.setSessionCookie(w, plain, "tok")
	if c := w.Result().Cookies()[0]; c.Name != "servera_session" || c.Secure {
		t.Errorf("development session cookie: %+v", c)
	}

	// A cookie an app on a sibling subdomain set for the parent domain has the plain name, which an
	// HTTPS dashboard never reads.
	behindEdge.AddCookie(&http.Cookie{Name: "servera_session", Value: "tossed"})
	if _, err := behindEdge.Cookie(sessionCookieName(behindEdge)); err == nil {
		t.Error("the dashboard read a cookie a sibling subdomain could have set")
	}
}
