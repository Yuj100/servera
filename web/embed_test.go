package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()
	for _, c := range []struct {
		path, cache string
		code        int
	}{
		{"/", "no-cache", http.StatusOK},
		{"/projects/1", "no-cache", http.StatusOK}, // the dashboard's own address
		{"/api/v1/nothing", "", http.StatusNotFound},
		{"/assets/index-of-an-older-version.js", "", http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.code || rec.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s: %d, Cache-Control %q; want %d, %q", c.path, rec.Code, rec.Header().Get("Cache-Control"), c.code, c.cache)
		}
	}
}
