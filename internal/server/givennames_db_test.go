package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// signedIn asks the API as the owner at the dashboard; header is a name and its value.
func (f *keptFixture) signedIn(t *testing.T) func(ctx context.Context, method, path, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	sess := "session-" + uuid.NewString()
	if err := f.store.CreateSession(t.Context(), hashToken(sess), f.owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context, method, path, body string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		req.Header.Set("Origin", "http://"+req.Host)
		if len(header) == 2 {
			req.Header.Set(header[0], header[1])
		}
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec
	}
}

// A name is as long as the letters in it, whatever alphabet they are of, and what cannot be created
// under a name cannot be renamed to it.
func TestNamesAreCountedInLetters(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ask := f.signedIn(t)
	call := func(method, path, name string) (int, string) {
		t.Helper()
		w := ask(t.Context(), method, path, fmt.Sprintf(`{"name":%q}`, name))
		return w.Code, w.Body.String()
	}
	project, env, service := "/projects/"+f.project.ID.String(), "/environments/"+f.env.ID.String(), "/services/"+f.service.ID.String()
	for i, c := range []struct {
		method, path string
		max          int
		done         int
	}{
		{http.MethodPost, "/projects", projectNameMax, http.StatusCreated},
		{http.MethodPatch, project, projectNameMax, http.StatusOK},
		{http.MethodPost, project + "/environments", environmentNameMax, http.StatusCreated},
		{http.MethodPatch, project + env, environmentNameMax, http.StatusOK},
		{http.MethodPost, project + "/services", serviceNameMax, http.StatusCreated},
		{http.MethodPatch, service, serviceNameMax, http.StatusOK},
	} {
		letter := string([]rune("şğıöяü京")[i])
		if code, body := call(c.method, c.path, strings.Repeat(letter, c.max)); code != c.done || !strings.Contains(body, strings.Repeat(letter, c.max)) {
			t.Errorf("%s %s with %d letters: %d %s", c.method, c.path, c.max, code, body)
		}
		if code, body := call(c.method, c.path, strings.Repeat(letter, c.max+1)); code != http.StatusUnprocessableEntity || !strings.Contains(body, fmt.Sprintf("at most %d characters", c.max)) {
			t.Errorf("%s %s with one more: %d %s", c.method, c.path, code, body)
		}
	}
}
