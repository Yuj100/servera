package server

import (
	"net/http"
	"os"
	"testing"
)

// An upload is a gzipped tar; anything else is refused before it is on the disk.
func TestAnUploadIsAnArchive(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	project, env, err := f.store.CreateProject(t.Context(), f.ws, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := f.store.CreateService(t.Context(), NewService{ProjectID: project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	at := "/services/" + sv.ID.String() + "/uploads?environment=" + env.ID.String()
	for name, tc := range map[string]struct {
		body []byte
		want int
	}{
		"text":      {[]byte("KEY=value\n"), http.StatusUnprocessableEntity},
		"a zip":     {[]byte("PK\x03\x04 and more"), http.StatusUnprocessableEntity},
		"one byte":  {[]byte("\x1f"), http.StatusUnprocessableEntity},
		"nothing":   {nil, http.StatusBadRequest},
		"a gzipped": {packed(t, "shop", map[string]string{"index.html": "<h1>Hi</h1>"}), http.StatusCreated},
	} {
		if code := f.call(t, f.owner, at, tc.body, "application/gzip", nil); code != tc.want {
			t.Errorf("%s: %d, want %d", name, code, tc.want)
		}
	}
	files, err := os.ReadDir(f.s.uploadDir())
	if err != nil || len(files) != 1 {
		t.Errorf("only the archive is kept: %v %v", files, err)
	}
}
