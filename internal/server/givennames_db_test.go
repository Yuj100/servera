package server

import (
	"context"
	"encoding/json"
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

// Two services with one name are told apart by nobody who names them, so a taken one is refused, and a
// name nobody chose is made free.
func TestServiceNamesAreTheirOwn(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ask := f.signedIn(t)
	ctx := t.Context()
	services := "/projects/" + f.project.ID.String() + "/services"
	name := func(w *httptest.ResponseRecorder) string {
		var sv Service
		_ = json.Unmarshal(w.Body.Bytes(), &sv)
		return sv.Name
	}
	made := ask(ctx, http.MethodPost, services, `{"name":"web"}`)
	if made.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", made.Code, made.Body)
	}
	var web Service
	_ = json.Unmarshal(made.Body.Bytes(), &web)
	if w := ask(ctx, http.MethodPost, services, `{"name":" Web "}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "there is already a service called web") {
		t.Errorf("a second web: %d %s", w.Code, w.Body)
	}
	path := "/services/" + f.service.ID.String()
	if w := ask(ctx, http.MethodPatch, path, `{"name":"WEB"}`); w.Code != http.StatusConflict {
		t.Errorf("renamed to a taken name: %d %s", w.Code, w.Body)
	}
	if w := ask(ctx, http.MethodPatch, "/services/"+web.ID.String(), `{"name":"Web"}`); w.Code != http.StatusOK || name(w) != "Web" {
		t.Errorf("its own name in capitals: %d %s", w.Code, w.Body)
	}
	image := `{"source":{"type":"image","image":"example.com/tools/web:1"}}`
	if w := ask(ctx, http.MethodPost, services, image); w.Code != http.StatusCreated || name(w) != "web-2" {
		t.Errorf("an image's name that is taken: %d %s", w.Code, w.Body)
	}
	// What comes back after a delete takes another name when somebody has its own by then.
	if err := f.store.SoftDeleteService(ctx, web.ID, f.drop(deletedService, web.ID, "Web")); err != nil {
		t.Fatal(err)
	}
	if w := ask(ctx, http.MethodPatch, path, `{"name":"Web"}`); w.Code != http.StatusOK {
		t.Fatalf("the name of a deleted service: %d %s", w.Code, w.Body)
	}
	back, err := f.store.Restore(ctx, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sv, err := f.store.GetService(ctx, web.ID); err != nil || sv.Name != "Web 2" || len(back.Notes) == 0 {
		t.Errorf("came back as %q with %v (%v)", sv.Name, back.Notes, err)
	}
}

// Text with a zero byte is refused where it is typed, not by the database or the container it ends in.
func TestZeroBytesAreRefused(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ask := f.signedIn(t)
	for _, c := range [][3]string{
		{http.MethodPost, "/projects", `{"name":"a\u0000b"}`},
		{http.MethodPatch, "/services/" + f.service.ID.String() + "/variables?environment=" + f.env.ID.String(), `{"set":{"A":"x\u0000"}}`},
		{http.MethodPost, "/projects", `{"name":"\u200b\u2060"}`},
		{http.MethodPost, "/projects", `{"name":"one\ntwo"}`},
	} {
		if w := ask(t.Context(), c[0], c[1], c[2]); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s %s %s: %d %s", c[0], c[1], c[2], w.Code, w.Body)
		}
	}
	for in, want := range map[string]bool{`"a\u0000"`: true, `"\\u0000"`: false, `"\\\u0000"`: true, `"\u00001"`: true, `"\u0001"`: false, `"\u000`: false} {
		if hasZeroByte([]byte(in)) != want {
			t.Errorf("%s: want %v", in, want)
		}
	}
	if got, err := givenName(" \u200bShop\ufeff ", 80); err != nil || got != "Shop" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := givenName("👩‍💻 Büro", 80); err != nil || got != "👩‍💻 Büro" {
		t.Errorf("got %q, %v", got, err)
	}
}

// Adding a domain that is taken says who has it.
func TestTakenDomainSaysWhose(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ask := f.signedIn(t)
	ctx := t.Context()
	domains := func(id string) string { return "/services/" + id + "/domains?environment=" + f.env.ID.String() }
	other := ask(ctx, http.MethodPost, "/projects/"+f.project.ID.String()+"/services", `{"name":"other"}`)
	var sv Service
	_ = json.Unmarshal(other.Body.Bytes(), &sv)
	if w := ask(ctx, http.MethodPost, domains(f.service.ID.String()), `{"hostname":"www.example.org"}`); w.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	for id, want := range map[string]string{f.service.ID.String(): "This service has it already.", sv.ID.String(): "Another service has it already."} {
		if w := ask(ctx, http.MethodPost, domains(id), `{"hostname":"WWW.example.org"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
			t.Errorf("again: %d %s, want %q", w.Code, w.Body, want)
		}
	}
}
