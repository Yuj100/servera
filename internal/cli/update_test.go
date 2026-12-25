package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOlderThan(t *testing.T) {
	for _, tc := range []struct {
		have, want string
		older      bool
	}{
		{"v0.1.0-rc.24", "v0.1.0-rc.34", true},
		{"v0.1.0-rc.9", "v0.1.0-rc.10", true}, // numerically, not as text
		{"v0.1.0-rc.34", "v0.1.0-rc.34", false},
		{"v0.1.0", "v0.1.0-rc.34", false}, // the release is newer than its candidates
		{"v0.1.0-rc.35", "v0.1.0-rc.34", false},
		{"main-cc91231", "v0.1.0-rc.34", false}, // built from a commit: no telling
		{"dev", "v0.1.0-rc.34", false},
		{"v0.1.0-rc.24", "", false}, // the installation did not say
	} {
		if got := olderThan(tc.have, tc.want); got != tc.older {
			t.Errorf("olderThan(%q, %q) = %v, want %v", tc.have, tc.want, got, tc.older)
		}
	}
}

// upgrade never goes down on its own: rc.35 installed rc.34, which had no upgrade command.
func TestUpgradesTo(t *testing.T) {
	for _, tc := range []struct {
		have, want string
		up         bool
	}{
		{"v0.1.0-rc.24", "v0.1.0-rc.35", true},
		{"main-cc91231", "v0.1.0-rc.35", true}, // a commit build takes the installation's release
		{"v0.1.0-rc.35", "v0.1.0-rc.34", false},
		{"v0.1.0-rc.35", "v0.1.0-rc.35", false},
		{"v0.1.0-rc.35", "dev", false},
	} {
		if got := upgradesTo(tc.have, tc.want); got != tc.up {
			t.Errorf("upgradesTo(%q, %q) = %v, want %v", tc.have, tc.want, got, tc.up)
		}
	}
}

// A final CLI is never offered a pre-release: the rule is compiled in, and one that is out keeps it.
func TestNewestFor(t *testing.T) {
	rels := func(tags ...string) (out []githubRelease) {
		for _, tag := range tags {
			out = append(out, githubRelease{Tag: tag, Prerelease: strings.Contains(tag, "-")})
		}
		return out
	}
	for name, tc := range map[string]struct {
		have string
		rels []githubRelease
		want string
	}{
		"a final CLI skips a candidate":              {"v1.0.0", rels("v1.1.0-rc.1", "v1.0.0"), "v1.0.0"},
		"a fix of an older series is not the newest": {"v1.0.0", rels("v1.0.5", "v1.1.0-rc.1", "v1.1.0", "v1.0.4"), "v1.1.0"},
		"a candidate takes the next one":             {"v1.1.0-rc.9", rels("v1.1.0-rc.10", "v1.1.0-rc.9", "v1.0.0"), "v1.1.0-rc.10"},
		"a candidate takes the release":              {"v1.1.0-rc.9", rels("v1.1.0", "v1.1.0-rc.10"), "v1.1.0"},
		"a commit build takes a final release":       {"main-cc91231", rels("v1.1.0-rc.1", "v1.0.0"), "v1.0.0"},
		"a commit build before the first one":        {"dev", rels("v0.1.0-rc.9", "v0.1.0-rc.54"), "v0.1.0-rc.54"},
		"only candidates in the list":                {"v1.0.0", rels("v1.1.0-rc.31", "v1.1.0-rc.30"), "v1.0.0"},
		"other tags":                                 {"v1.0.0", rels("nightly", "v1.0.1"), "v1.0.1"},
		"nothing":                                    {"v1.0.0", nil, ""},
	} {
		if got := newestFor(tc.have, tc.rels); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// What GitHub marks as a pre-release is read, and neither version nor upgrade speaks of it.
func TestAFinalCLIHearsOfNoCandidate(t *testing.T) {
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v1.1.0-rc.1","prerelease":true},{"tag_name":"v1.0.0","prerelease":false}]`))
	}))
	defer github.Close()
	was, wasURL := Version, releasesURL
	defer func() { Version, releasesURL = was, wasURL }()
	Version, releasesURL = "v1.0.0", github.URL
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SERVERA_URL", "")
	t.Setenv("SERVERA_TOKEN", "")
	if out, err := said(t, "version"); err != nil || out != "servera v1.0.0\n" {
		t.Errorf("version: %v\n%s", err, out)
	}
	if out, err := said(t, "upgrade"); err != nil || !strings.Contains(out, "runs already") {
		t.Errorf("upgrade: %v\n%s", err, out)
	}
	Version = "v1.1.0-rc.0"
	if out, err := said(t, "version"); err != nil || !strings.Contains(out, "v1.1.0-rc.1 is out") {
		t.Errorf("version of a candidate: %v\n%s", err, out)
	}
}

// The running program is replaced whole, keeping its permissions.
func TestReplaceSelf(t *testing.T) {
	self := filepath.Join(t.TempDir(), "servera")
	if err := os.WriteFile(self, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceSelf(self, []byte("new program")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(self)
	info, _ := os.Stat(self)
	if string(got) != "new program" || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("after replace: %q, mode %v", got, info.Mode())
	}
	if _, err := os.Stat(self + ".new"); !os.IsNotExist(err) {
		t.Fatal("the temporary file was left behind")
	}
}

// The notice stays quiet for a CLI built from a commit, and when it is turned off.
func TestUpdateNoticeQuiet(t *testing.T) {
	t.Setenv("SERVERA_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	old := Version
	defer func() { Version = old }()
	Version = "main-cc91231"
	if n := updateNotice(t.Context()); n != "" {
		t.Fatalf("a commit build: %q", n)
	}
	Version = "v0.1.0-rc.24"
	t.Setenv("SERVERA_NO_UPDATE_NOTICE", "1")
	if n := updateNotice(t.Context()); n != "" {
		t.Fatalf("turned off: %q", n)
	}
}

// A server is found by its ID or its name, in any case; an unknown one lists the servers there are.
func TestResolveServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"a1","name":"ubuntu-16gb-fsn1-1"},{"id":"b2","name":"mac-studio"}]`))
	}))
	defer srv.Close()
	cl := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
	for ref, want := range map[string]string{"b2": "b2", "mac-studio": "b2", "Mac-Studio": "b2", "ubuntu-16gb-fsn1-1": "a1"} {
		if got, err := resolveServer(t.Context(), cl, ref); err != nil || got != want {
			t.Errorf("resolveServer(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
	if _, err := resolveServer(t.Context(), cl, "mars"); err == nil || !strings.Contains(err.Error(), "mac-studio") {
		t.Errorf("an unknown server: %v", err)
	}
	body := map[string]any{}
	if err := serverBody(t.Context(), cl, "", body); err != nil || len(body) != 0 {
		t.Errorf("no server chosen: %v, %v", body, err)
	}
}
