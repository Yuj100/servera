package agent

import (
	"encoding/base64"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/moby/buildkit/solver/pb"
	"github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/railwayapp/railpack/buildkit"
	"github.com/railwayapp/railpack/core/plan"

	"github.com/servera-build/servera/internal/protocol"
)

func TestRemoveEscapingSymlinks(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "src")
	secret := filepath.Join(base, "secret")
	must(t, os.MkdirAll(filepath.Join(root, "sub"), 0o755))
	must(t, os.WriteFile(secret, []byte("node secret"), 0o600))
	must(t, os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0o644))

	links := map[string]string{
		"inside":      "package.json",        // stays
		"sub/up":      "..",                  // the source root itself: stays
		"Procfile":    secret,                // absolute, outside: removed
		"sub/rel":     "../../secret",        // relative, outside: removed
		"sub/via":     "up/../secret",        // through another link, outside: removed
		"hosts":       "/etc/hosts",          // node file: removed
		"dangling":    "/app/node_modules/x", // nothing to read: stays
		"sub/sibling": "../inside",           // chain inside: stays
	}
	for name, target := range links {
		must(t, os.Symlink(target, filepath.Join(root, name)))
	}
	removed, err := removeEscapingSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(sorted(removed), ",")
	if want := "Procfile,hosts,sub/rel,sub/via"; got != want {
		t.Fatalf("removed %s, want %s", got, want)
	}
	for _, keep := range []string{"inside", "sub/up", "dangling", "sub/sibling"} {
		if _, err := os.Lstat(filepath.Join(root, keep)); err != nil {
			t.Errorf("%s should stay: %v", keep, err)
		}
	}

	// A root directory that is a symlink out of the source is refused.
	must(t, os.Symlink(base, filepath.Join(root, "escape")))
	if _, err := containedPath(root, "escape"); err == nil {
		t.Error("containedPath followed a symlink out of the source")
	}
	if p, err := containedPath(root, "../../sub"); err != nil || p != filepath.Join(root, "sub") {
		t.Errorf("containedPath(../../sub) = %q, %v; want the sub directory", p, err)
	}
}

func TestCredentialScope(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/app.git":    "https://github.com/acme/",
		"https://gitlab.example.com/g/p.git": "https://gitlab.example.com/g/",
		"https://u:p@github.com/acme/app":    "",
		"http://github.com/acme/app":         "",
		"https://github.com/":                "",
		// Plain HTTP only to a Git server on a private network (ADR 0044).
		"http://192.168.1.5:3000/acme/app.git": "http://192.168.1.5:3000/acme/",
		"http://gitea.lan/acme/app.git":        "http://gitea.lan/acme/",
		"http://gitea:3000/acme/app.git":       "http://gitea:3000/acme/",
		"http://8.8.8.8/acme/app.git":          "",
		"http://git.example.com/acme/app.git":  "",
	} {
		got, ok := credentialScope(in)
		if got != want || ok != (want != "") {
			t.Errorf("credentialScope(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

// A service's variable cannot choose the frontend either: it would read the Dockerfile its own way.
func TestDockerfileAttrs(t *testing.T) {
	attrs := dockerfileAttrs("Dockerfile", "linux/amd64", "servera-svc", map[string]string{"A": "b", "BUILDKIT_CACHE_MOUNT_NS": "x"})
	for k, want := range map[string]string{"filename": "Dockerfile", "platform": "linux/amd64", "build-arg:A": "b",
		"build-arg:BUILDKIT_CACHE_MOUNT_NS": "servera-svc", "cmdline": "servera", "add-hosts": "servera-svc=127.0.0.1",
		"label:" + buildLabel: "servera-svc"} {
		if attrs[k] != want {
			t.Errorf("%s = %q, want %q", k, attrs[k], want)
		}
	}
}

// Two services with the same source have no command of a Railpack build in common; the base image they
// do.
func TestScopeSteps(t *testing.T) {
	p := plan.NewBuildPlan()
	p.Secrets = []string{"TOKEN"}
	p.Caches["npm"] = &plan.Cache{Directory: "/root/.npm", Type: plan.CacheTypeShared}
	install := plan.NewStep("install")
	install.Inputs = []plan.Layer{plan.NewImageLayer("debian:13")}
	install.Caches = []string{"npm"}
	install.Secrets = []string{"TOKEN"}
	install.Commands = []plan.Command{plan.NewExecCommand("npm ci"), plan.NewExecCommand("npm test")}
	p.AddStep(*install)
	p.Deploy.Base = plan.NewImageLayer("debian:13")
	p.Deploy.Inputs = []plan.Layer{plan.NewStepLayer("install", plan.NewIncludeFilter([]string{"/app"}))}

	platform := specs.Platform{OS: "linux", Architecture: "amd64"}
	build := func(scope string) (steps, others map[digest.Digest]bool) {
		// The same cache key for both: BuildKit leaves it out when it looks for a layer.
		state, _, err := buildkit.ConvertPlanToLLB(p, buildkit.ConvertPlanOptions{BuildPlatform: platform, SecretsHash: "x", CacheKey: "k"})
		must(t, err)
		def, err := state.Marshal(t.Context(), platformConstraint(platform))
		must(t, err)
		named := 0
		for _, md := range def.Metadata {
			if md.Description["llb.customname"] != "" {
				named++
			}
		}
		must(t, scopeSteps(def, scope))
		steps, others = map[digest.Digest]bool{}, map[digest.Digest]bool{}
		for i, dt := range def.Def {
			var op pb.Op
			must(t, op.Unmarshal(dt))
			d := digest.FromBytes(dt)
			for _, in := range op.Inputs {
				if !steps[digest.Digest(in.Digest)] && !others[digest.Digest(in.Digest)] {
					t.Errorf("step %d has an input that is not in the build", i)
				}
			}
			if _, ok := def.Metadata[d]; !ok {
				t.Errorf("step %d lost its metadata", i)
			} else if def.Metadata[d].Description["llb.customname"] != "" {
				named--
			}
			exec := op.GetExec()
			if exec == nil {
				others[d] = true
				continue
			}
			steps[d] = true
			if hosts := exec.Meta.ExtraHosts; len(hosts) != 1 || hosts[0].Host != scope {
				t.Errorf("%q has the hosts %v", exec.Meta.Args, hosts)
			}
		}
		if named != 0 {
			t.Errorf("%d steps lost their names", named)
		}
		return steps, others
	}
	stepsA, othersA := build("servera-a")
	stepsB, othersB := build("servera-b")
	again, _ := build("servera-a")
	if len(stepsA) < 3 || !maps.Equal(stepsA, again) {
		t.Errorf("a service's own steps change from build to build: %v, then %v", stepsA, again)
	}
	shared := 0
	for d := range stepsA {
		if stepsB[d] {
			t.Errorf("the services share the command %s", d)
		}
	}
	for d := range othersA {
		if othersB[d] {
			shared++
		}
	}
	if shared == 0 {
		t.Error("the services do not share the base image")
	}
}

// TestGitAuthScope runs real git against a TLS server and checks that the credential is sent
// to the repository owner's namespace only, and that non-HTTPS remotes are refused.
func TestGitAuthScope(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	var mu sync.Mutex
	auth := map[string]string{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth[strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")[0]] = r.Header.Get("Authorization")
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")

	args := gitAuthArgs(protocol.BuildRequest{RepoURL: srv.URL + "/acme/app.git", GitToken: "tok"})
	for _, repo := range []string{srv.URL + "/acme/app.git", srv.URL + "/acme/lib.git", srv.URL + "/evil/app.git"} {
		_ = exec.Command("git", append(args, "ls-remote", repo)...).Run()
	}
	mu.Lock()
	defer mu.Unlock()
	if auth["acme"] == "" {
		t.Error("credential not sent to the repository owner")
	}
	if auth["evil"] != "" {
		t.Error("credential sent to another owner")
	}

	out, err := exec.Command("git", append(args, "ls-remote", "file://"+t.TempDir())...).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not allowed") {
		t.Errorf("file:// remote not refused: %v %s", err, out)
	}
}

// TestGitAuthPrivateHTTP runs real git against a plain HTTP server on loopback, as a Gitea on a
// private network would answer: the protocol is allowed and the provider's username is sent; a
// public address over HTTP is never allowed.
func TestGitAuthPrivateHTTP(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	var mu sync.Mutex
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Get("Authorization")
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	repo := srv.URL + "/acme/app.git" // http://127.0.0.1:port
	args := gitAuthArgs(protocol.BuildRequest{RepoURL: repo, GitToken: "tok", GitUser: "oauth2"})
	_ = exec.Command("git", append(args, "ls-remote", repo)...).Run()
	mu.Lock()
	defer mu.Unlock()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:tok"))
	if got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
	public := gitAuthArgs(protocol.BuildRequest{RepoURL: "http://git.example.com/acme/app.git", GitToken: "tok"})
	if strings.Contains(strings.Join(public, " "), "protocol.http.allow") || strings.Contains(strings.Join(public, " "), "extraHeader") {
		t.Errorf("a public http:// remote got the protocol or the credential: %v", public)
	}
	def := gitAuthArgs(protocol.BuildRequest{RepoURL: "https://github.com/acme/app.git", GitToken: "tok"})
	if !strings.Contains(strings.Join(def, " "), base64.StdEncoding.EncodeToString([]byte("x-access-token:tok"))) {
		t.Errorf("without GitUser the credential is not GitHub's: %v", def)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
