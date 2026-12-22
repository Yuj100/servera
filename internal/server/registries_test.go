package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

func TestNormalizeRegistry(t *testing.T) {
	ok := map[string]string{
		"ghcr.io":                        "ghcr.io",
		" https://GHCR.io/Acme/ ":        "ghcr.io/acme",
		"index.docker.io/acme":           "docker.io/acme",
		"registry-1.docker.io":           "docker.io",
		"registry.gitlab.com/group/sub":  "registry.gitlab.com/group/sub",
		"registry.example.com:5000/team": "registry.example.com:5000/team",
		"localhost:5000":                 "localhost:5000",
	}
	for in, want := range ok {
		if got, err := normalizeRegistry(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	// A bare word is a Docker Hub namespace, not a registry: say so rather than guess.
	for _, bad := range []string{"", "acme", "ghcr.io/Acme Corp", "ghcr.io//x", "-bad.io", "ghcr.io/acme?x=1"} {
		if got, err := normalizeRegistry(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestCredentialForTakesTheLongestMatch(t *testing.T) {
	creds := []RegistryCredential{
		{Registry: "ghcr.io", Username: "any"},
		{Registry: "ghcr.io/acme", Username: "acme"},
		{Registry: "docker.io/acme", Username: "hub"},
	}
	cases := map[string]string{
		"ghcr.io/acme/api:1": "acme",
		"ghcr.io/acme/api@sha256:" + strings.Repeat("a", 64): "acme",
		"ghcr.io/acme-other/api:1":                           "any", // a prefix only at a slash
		"ghcr.io/someone/tool":                               "any",
		"acme/api:2":                                         "hub", // Docker Hub's short names
		"docker.io/acme/api":                                 "hub",
		"redis:8":                                            "", // docker.io/library/redis
		"quay.io/acme/api":                                   "",
	}
	for ref, want := range cases {
		got := ""
		if c := credentialFor(creds, ref); c != nil {
			got = c.Username
		}
		if got != want {
			t.Errorf("%s: pulled as %q, want %q", ref, got, want)
		}
	}
}

func TestDockerAuthIsWhatDockerReads(t *testing.T) {
	for _, tc := range []struct{ registry, server string }{
		{"ghcr.io/acme", "ghcr.io"},
		{"docker.io", "https://index.docker.io/v1/"},
	} {
		c := RegistryCredential{Registry: tc.registry, Username: "u", secret: "p@ss"}
		raw, err := base64.URLEncoding.DecodeString(c.dockerAuth())
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]string
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got["username"] != "u" || got["password"] != "p@ss" || got["serveraddress"] != tc.server {
			t.Errorf("%s: %v", tc.registry, got)
		}
	}
}

// A new token reaches the next pull; it must not restart what runs.
func TestWorkloadHashIgnoresPullAuth(t *testing.T) {
	w := protocol.Workload{Name: "x", Image: "ghcr.io/acme/api@sha256:" + strings.Repeat("b", 64), PullAuth: "one"}
	h := hashWorkload(w)
	w.PullAuth = "two"
	if hashWorkload(w) != h {
		t.Fatal("changing the pull credentials changes the workload hash")
	}
}

// fakeRegistry answers like ghcr.io: /v2/ asks for a Bearer token; the token endpoint hands one to
// u:p (and an anonymous one, which manifests refuse, to anybody); manifests need the signed-in token.
func fakeRegistry(t *testing.T, basicOnly bool) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, hasBasic := r.BasicAuth()
		mu.Lock()
		seen = append(seen, r.URL.Path+" basic="+u+" bearer="+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		switch {
		case r.URL.Path == "/token":
			if hasBasic && (u != "u" || p != "p") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			tok := "anonymous"
			if hasBasic {
				tok = "signed-in"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"token": tok, "expires_in": 300})
		case basicOnly:
			if !hasBasic || u != "u" || p != "p" {
				w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("c", 64))
		case r.Header.Get("Authorization") != "Bearer signed-in":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="fake"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("d", 64))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestRegistryLogin(t *testing.T) {
	for _, basicOnly := range []bool{false, true} {
		srv, _ := fakeRegistry(t, basicOnly)
		c := newRegistryClient(srv.Client())
		host := strings.TrimPrefix(srv.URL, "https://")
		if err := c.login(context.Background(), host+"/acme", "u", "p"); err != nil {
			t.Errorf("basic=%v: right credentials refused: %v", basicOnly, err)
		}
		err := c.login(context.Background(), host, "u", "wrong")
		if err == nil || !strings.Contains(err.Error(), "the credentials were refused") {
			t.Errorf("basic=%v: wrong credentials: %v", basicOnly, err)
		}
		if p := explainRegistryError(host, err.Error()); p == nil || !strings.Contains(p.Summary, "refused these credentials") {
			t.Errorf("basic=%v: explained as %+v", basicOnly, p)
		}
	}
}

// A private image's digest is read with the workspace's credentials, and the token they got is
// never handed to an anonymous request.
func TestRegistryDigestWithCredentials(t *testing.T) {
	for _, basicOnly := range []bool{false, true} {
		srv, seen := fakeRegistry(t, basicOnly)
		c := newRegistryClient(srv.Client())
		host := strings.TrimPrefix(srv.URL, "https://")
		ref := host + "/acme/api:1"
		cred := &RegistryCredential{ID: uuid.New(), Registry: host + "/acme", Username: "u", secret: "p"}
		d, err := c.Digest(withRegistryCredential(context.Background(), cred), ref)
		if err != nil || !strings.HasPrefix(d, "sha256:") {
			t.Fatalf("basic=%v: %q, %v", basicOnly, d, err)
		}
		if _, err := c.Digest(context.Background(), ref); err == nil {
			t.Errorf("basic=%v: an anonymous request read the private image: %v", basicOnly, *seen)
		}
	}
}

func TestExplainRegistryErrorUnreachable(t *testing.T) {
	p := explainRegistryError("registry.lan:5000/team", `Get "https://registry.lan:5000/v2/": dial tcp 10.0.0.5:5000: connect: connection refused`)
	if p == nil || p.Summary != "Servera could not reach registry.lan:5000 to sign in" || !strings.Contains(p.Fix, "save it anyway") {
		t.Fatalf("got %+v", p)
	}
}
