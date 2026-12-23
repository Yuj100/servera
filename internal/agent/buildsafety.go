package agent

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/solver/pb"
	"github.com/opencontainers/go-digest"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// removeEscapingSymlinks deletes every symlink under root that resolves to a path outside
// root, and returns their paths relative to root. root must already be a resolved path.
// Dangling links and loops stay: nothing can be read through them.
func removeEscapingSymlinks(root string) ([]string, error) {
	var removed []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil || within(root, real) {
			return nil
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		removed = append(removed, rel)
		return nil
	})
	return removed, err
}

// within reports whether p is root or below it. Both must be clean, resolved paths.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// containedPath resolves rel (a path inside the source) under root and fails when the result,
// after following symlinks, is outside root or does not exist.
func containedPath(root, rel string) (string, error) {
	real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean("/"+rel)))
	if err != nil {
		return "", err
	}
	if !within(root, real) {
		return "", fmt.Errorf("%s is outside the source", rel)
	}
	return real, nil
}

// gitAuthArgs are the git -c options for a build checkout: only HTTPS remotes (and plain HTTP to a
// Git server on a private network, ADR 0044), for the repository and its submodules (no file://,
// ssh or ext:: submodule URLs that would reach the node itself), and the credential only for the
// repository owner's namespace on its host, never for a submodule hosted elsewhere.
func gitAuthArgs(req protocol.BuildRequest) []string {
	args := []string{"-c", "protocol.allow=never", "-c", "protocol.https.allow=always"}
	if u, err := url.Parse(req.RepoURL); err == nil && u.Scheme == "http" && model.PrivateGitHost(u.Hostname()) {
		args = append(args, "-c", "protocol.http.allow=always")
	}
	if req.GitToken != "" {
		if scope, ok := credentialScope(req.RepoURL); ok {
			user := req.GitUser
			if user == "" {
				user = "x-access-token"
			}
			cred := base64.StdEncoding.EncodeToString([]byte(user + ":" + req.GitToken))
			args = append(args, "-c", "http."+scope+".extraHeader=Authorization: Basic "+cred)
		}
	}
	return args
}

// credentialScope returns the URL prefix a Git credential for repoURL may be sent to: the
// repository owner's namespace on the same host (https://github.com/owner/), over HTTPS, or over
// HTTP to a Git server on a private network.
func credentialScope(repoURL string) (string, bool) {
	u, err := url.Parse(repoURL)
	if err != nil || u.Host == "" || u.User != nil {
		return "", false
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !model.PrivateGitHost(u.Hostname())) {
		return "", false
	}
	owner, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if owner == "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host + "/" + owner + "/", true
}

// cacheScope keeps build caches apart per service, so one service's build can neither read
// nor poison another's dependency caches.
func cacheScope(req protocol.BuildRequest) string {
	id := req.CacheID
	if id == "" {
		id = "shared"
	}
	return "servera-" + id
}

// dockerfileAttrs are the options of BuildKit's Dockerfile frontend for a build whose caches are kept
// under scope.
func dockerfileAttrs(filename, platform, scope string, env map[string]string) map[string]string {
	attrs := map[string]string{
		"filename": filename,
		"platform": platform,
		// Setting cmdline stops the built-in frontend from handing the build to the image a
		// "# syntax=" line names: such a frontend could use any cache mount on the builder.
		"cmdline": "servera",
	}
	for k, v := range env {
		attrs["build-arg:"+k] = v
	}
	// BuildKit puts this in front of the id of every cache mount once it has read the mount: quotes,
	// variables and a base image's ONBUILD lines are resolved by then, so the Dockerfile needs no
	// reading here. Set after the variables: one of the same name must not replace it.
	attrs["build-arg:BUILDKIT_CACHE_MOUNT_NS"] = scope
	// The layers of its commands and the image itself are the service's own too: scopeSteps, buildLabel.
	attrs["add-hosts"] = scope + "=" + scopeHostIP
	attrs["label:"+buildLabel] = scope
	return attrs
}

// buildLabel is a label every build gets, with the service it is for. Nothing reads it. It makes the
// image the service's own: a Dockerfile of one FROM line would make its base image again, digest and
// all, and that public image would count as a build (Runtime.othersBuild).
const buildLabel = "dev.servera.build"

// scopeHostIP is the address of the host name that scopeSteps gives a step. Nothing asks for it.
const scopeHostIP = "127.0.0.1"

// scopeSteps keeps the layers of a build's commands under scope, as its cache mounts are. BuildKit
// reuses a command's layer wherever the command and its inputs are the same, and does not count what
// was in its cache mounts or secrets. It does count the names of extra hosts, so every command gets one
// that is the service's own.
func scopeSteps(def *llb.Definition, scope string) error {
	moved := make(map[string]digest.Digest, len(def.Def)) // a step is named by its digest, which changes
	metadata := make(map[digest.Digest]llb.OpMetadata, len(def.Metadata))
	for i, dt := range def.Def {
		var op pb.Op
		if err := op.Unmarshal(dt); err != nil {
			return err
		}
		for _, in := range op.Inputs {
			to, ok := moved[in.Digest]
			if !ok {
				return fmt.Errorf("build step %d comes before its input", i)
			}
			in.Digest = string(to)
		}
		if exec := op.GetExec(); exec != nil {
			exec.Meta.ExtraHosts = append(exec.Meta.ExtraHosts, &pb.HostIP{Host: scope, IP: scopeHostIP})
		}
		scoped, err := op.Marshal()
		if err != nil {
			return err
		}
		from, to := digest.FromBytes(dt), digest.FromBytes(scoped)
		moved[string(from)] = to
		def.Def[i] = scoped
		if md, ok := def.Metadata[from]; ok {
			metadata[to] = md
		}
	}
	def.Metadata = metadata
	def.Source = nil // where each step stands in a source file: a plan has none
	return nil
}

var syntaxRe = regexp.MustCompile(`(?im)^#\s*syntax\s*=\s*(\S+)`)

// prepareDockerfile copies the service's Dockerfile (and its Dockerfile.dockerignore) into a
// fresh directory, and returns that directory.
func (b *Builder) prepareDockerfile(appDir, dockerfile string, logf LogFunc) (string, error) {
	src, err := containedPath(appDir, dockerfile)
	if err != nil {
		return "", fmt.Errorf("dockerfile %q not found in the source", dockerfile)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("dockerfile %q: %w", dockerfile, err)
	}
	if m := syntaxRe.FindSubmatch(data); m != nil {
		logf("system", fmt.Sprintf("Ignoring the syntax directive (%s): builds use the built-in Dockerfile frontend", m[1]))
	}
	dir, err := os.MkdirTemp(b.WorkDir, "dockerfile-")
	if err != nil {
		return "", err
	}
	name := filepath.Base(dockerfile)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if ign, err := containedPath(appDir, dockerfile+".dockerignore"); err == nil {
		if data, err := os.ReadFile(ign); err == nil {
			_ = os.WriteFile(filepath.Join(dir, name+".dockerignore"), data, 0o600)
		}
	}
	return dir, nil
}
