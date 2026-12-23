package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/codebundle"
	"github.com/servera-build/servera/internal/protocol"
)

// Functions (ADR 0067). A function's files are fetched from the control plane by hash and prepared
// once per server into a volume: copied in, their packages installed by the runtime image's
// prepare, then marked ready. Its containers mount that volume read-only and need neither the
// network nor the package cache to start. Package caches are a project's own: a prepare reads and
// writes only its project's, and a running function sees none.

const (
	fnReadyMarker  = "/fn/app/.servera/ready"
	fnPrepareLimit = 10 * time.Minute
	fnPrepareMemMB = 1024
)

var bundleHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// functionVolume is the volume a function's prepared files live in on this server: one per
// project, files and runtime image, so nothing prepared for one project is used by another.
func functionVolume(image string, f protocol.Function) string {
	h := sha256.Sum256([]byte(f.Project + "\n" + f.Bundle + "\n" + image))
	return "servera-fn-" + hex.EncodeToString(h[:12])
}

// functionCache is the package cache of a project's prepares for a runtime.
func functionCache(f protocol.Function) string {
	h := sha256.Sum256([]byte(f.Project))
	return "servera-fn-cache-" + hex.EncodeToString(h[:8]) + "-" + f.Runtime
}

// fnState is what the runtime remembers of prepared volumes in this process: a volume it prepared
// or checked is ready; one it finds from before a restart is checked once.
type fnState struct {
	mu    sync.Mutex
	ready map[string]bool
	locks map[string]*sync.Mutex
}

func (s *fnState) lock(vol string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	if s.locks[vol] == nil {
		s.locks[vol] = &sync.Mutex{}
	}
	return s.locks[vol]
}

func (s *fnState) isReady(vol string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready[vol]
}

func (s *fnState) setReady(vol string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready == nil {
		s.ready = map[string]bool{}
	}
	if ok {
		s.ready[vol] = true
	} else {
		delete(s.ready, vol)
	}
}

// fetchBundle returns a function's files as their gzipped archive, from this server's copy or the
// control plane, checked against their hash either way.
func (r *Runtime) fetchBundle(ctx context.Context, hash string) ([]byte, error) {
	if !bundleHash.MatchString(hash) {
		return nil, fmt.Errorf("%q is not a function's files", hash)
	}
	path := ""
	if r.bundleDir != "" {
		path = filepath.Join(r.bundleDir, hash+".tar.gz")
		if b, err := os.ReadFile(path); err == nil {
			if _, err := codebundle.Unpack(b, hash); err == nil {
				return b, nil
			}
			_ = os.Remove(path)
		}
	}
	if r.downloadBundle == nil {
		return nil, errors.New("this agent cannot fetch functions' files")
	}
	b, err := r.downloadBundle(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("fetch the function's files: %w", err)
	}
	if _, err := codebundle.Unpack(b, hash); err != nil {
		return nil, fmt.Errorf("the function's files: %w", err)
	}
	if path != "" {
		if err := os.MkdirAll(r.bundleDir, 0o700); err == nil {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, b, 0o600) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	return b, nil
}

// PrepareFunction makes sure the function's files are prepared on this server and returns their
// volume. Prepared reports whether this call did it; output goes to send.
func (r *Runtime) PrepareFunction(ctx context.Context, image, pullAuth string, f protocol.Function, send func(protocol.LogLine)) (string, bool, error) {
	vol := functionVolume(image, f)
	if r.fn.isReady(vol) {
		return vol, false, nil
	}
	l := r.fn.lock(vol)
	l.Lock()
	defer l.Unlock()
	if r.fn.isReady(vol) {
		return vol, false, nil
	}
	image, err := r.serviceImage(ctx, image, pullAuth, "")
	if err != nil {
		return "", false, err
	}
	if _, err := r.docker.VolumeInspect(ctx, vol, client.VolumeInspectOptions{}); err == nil {
		// From before this agent started: ready if its prepare finished.
		if code, _ := r.runInVolume(ctx, image, vol, "test -f "+fnReadyMarker); code == 0 {
			r.fn.setReady(vol, true)
			return vol, false, nil
		}
		if _, err := r.docker.VolumeRemove(ctx, vol, client.VolumeRemoveOptions{Force: true}); err != nil {
			return "", false, fmt.Errorf("remove an unfinished prepare: %w", err)
		}
	}
	archive, err := r.fetchBundle(ctx, f.Bundle)
	if err != nil {
		return "", false, err
	}
	labels := map[string]string{LabelManaged: "true", LabelKind: "function", "dev.servera.fn-bundle": f.Bundle}
	if _, err := r.docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: vol, Labels: labels}); err != nil {
		return "", false, err
	}
	cache := functionCache(f)
	if _, err := r.docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: cache, Labels: map[string]string{LabelManaged: "true", LabelKind: "function-cache"}}); err != nil {
		return "", false, err
	}
	code, err := r.prepareInto(ctx, image, vol, cache, archive, send)
	if err == nil && code != 0 {
		err = fmt.Errorf("preparing the function failed (exit code %d)", code)
	}
	if err != nil {
		_, _ = r.docker.VolumeRemove(context.WithoutCancel(ctx), vol, client.VolumeRemoveOptions{Force: true})
		return "", false, err
	}
	r.fn.setReady(vol, true)
	return vol, true, nil
}

// prepareInto copies the files into the volume and runs the image's prepare on them, with the
// network (packages are downloaded) and the project's cache.
func (r *Runtime) prepareInto(ctx context.Context, image, vol, cache string, archive []byte, send func(protocol.LogLine)) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, fnPrepareLimit)
	defer cancel()
	cfg := &container.Config{
		User:       "0", // the volume is root's; the function itself runs as the image's user
		Entrypoint: []string{"/bin/sh", "-c"},
		Cmd:        []string{"/opt/servera/fn prepare && mkdir -p /fn/app/.servera && touch " + fnReadyMarker},
		Labels:     map[string]string{LabelManaged: "true", LabelKind: "function-prepare"},
	}
	host := &container.HostConfig{
		SecurityOpt: []string{"no-new-privileges:true"},
		CapDrop:     []string{"NET_RAW"},
		Init:        boolPtr(true),
		Mounts: []mount.Mount{
			{Type: mount.TypeVolume, Source: vol, Target: "/fn/app"},
			{Type: mount.TypeVolume, Source: cache, Target: "/fn/cache"},
		},
	}
	host.Resources.Memory = fnPrepareMemMB << 20
	host.Resources.PidsLimit = int64Ptr(defaultPidsLimit)
	name := "srv-fnprep-" + vol[len("servera-fn-"):]
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Name: name, Config: cfg, HostConfig: host, Image: image})
	if err != nil {
		return -1, err
	}
	defer func() {
		_, _ = r.docker.ContainerRemove(context.Background(), created.ID, client.ContainerRemoveOptions{Force: true})
	}()
	if _, err := r.docker.CopyToContainer(ctx, created.ID, client.CopyToContainerOptions{DestinationPath: "/fn/app", Content: bytes.NewReader(archive)}); err != nil {
		return -1, fmt.Errorf("copy the function's files: %w", err)
	}
	wait := r.docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return -1, err
	}
	logsDone := make(chan struct{})
	go func() {
		defer close(logsDone)
		if send != nil {
			_ = r.StreamLogsByID(ctx, created.ID, name, send)
		}
	}()
	select {
	case res := <-wait.Result:
		<-logsDone
		if res.Error != nil && res.Error.Message != "" {
			return int(res.StatusCode), errors.New(res.Error.Message)
		}
		return int(res.StatusCode), nil
	case err := <-wait.Error:
		return -1, err
	case <-ctx.Done():
		return -1, fmt.Errorf("preparing the function took longer than %s", fnPrepareLimit)
	}
}

// runInVolume runs a shell command in the image with the volume at /fn/app, read-only, and returns
// its exit code.
func (r *Runtime) runInVolume(ctx context.Context, image, vol, command string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cfg := &container.Config{Entrypoint: []string{"/bin/sh", "-c"}, Cmd: []string{command},
		Labels: map[string]string{LabelManaged: "true", LabelKind: "function-check"}}
	host := &container.HostConfig{NetworkMode: "none", ReadonlyRootfs: true,
		Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: vol, Target: "/fn/app", ReadOnly: true}}}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: cfg, HostConfig: host, Image: image})
	if err != nil {
		return -1, err
	}
	defer func() {
		_, _ = r.docker.ContainerRemove(context.Background(), created.ID, client.ContainerRemoveOptions{Force: true})
	}()
	wait := r.docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return -1, err
	}
	select {
	case res := <-wait.Result:
		return int(res.StatusCode), nil
	case err := <-wait.Error:
		return -1, err
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}

// functionContainer turns a container's settings into a function's: the runtime's launcher in the
// given mode, the prepared files read-only, a read-only root file system and a private /tmp.
func functionContainer(cfg *container.Config, host *container.HostConfig, vol, mode string) {
	cfg.Entrypoint = nil // the image's launcher
	cfg.Cmd = []string{mode}
	host.Mounts = append(host.Mounts, mount.Mount{Type: mount.TypeVolume, Source: vol, Target: "/fn/app", ReadOnly: true})
	host.ReadonlyRootfs = true
	host.Tmpfs = map[string]string{"/tmp": "rw,nosuid,nodev,size=256m"}
}

// bundleDownloader fetches a function's files from the control plane with the node's token: it
// answers only for files a deployment on this server runs.
func bundleDownloader(serverHTTP func() string, token string) func(ctx context.Context, hash string) ([]byte, error) {
	return func(ctx context.Context, hash string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverHTTP()+"/api/agent/bundles/"+hash, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("download: %s", resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, codebundle.MaxTotalSize*2))
	}
}

// Invoke sends one request to a function and returns its answer (ADR 0067). A serverless one is
// asked through its gateway, which starts or resumes an instance when none runs. The container is
// found by name: the address is its own or its gateway's, never one the caller gives.
func (r *Runtime) Invoke(ctx context.Context, req protocol.InvokeRequest) (protocol.InvokeResult, error) {
	if !strings.HasPrefix(req.Path, "/") || req.Port <= 0 || req.Port > 65535 {
		return protocol.InvokeResult{}, errors.New("a path starting with / and a port are needed")
	}
	target := r.gw.front(req.Container)
	if target == "" {
		ip := r.runningIP(ctx, req.Container, req.Network)
		if ip == "" {
			return protocol.InvokeResult{}, errors.New("the function is not running here")
		}
		target = net.JoinHostPort(ip, strconv.Itoa(req.Port))
	}
	ctx, cancel := context.WithTimeout(ctx, gwStartTimeout+60*time.Second)
	defer cancel()
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	hr, err := http.NewRequestWithContext(ctx, method, "http://"+target+req.Path, strings.NewReader(req.Body))
	if err != nil {
		return protocol.InvokeResult{}, err
	}
	for k, v := range req.Headers {
		hr.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(hr)
	if errors.Is(err, context.DeadlineExceeded) {
		return protocol.InvokeResult{}, errors.New("the function did not answer in time")
	}
	if err != nil {
		// Without the address it was asked at, which only this server knows.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		if oe, ok := errors.AsType[*net.OpError](err); ok {
			err = oe.Err
		}
		return protocol.InvokeResult{}, fmt.Errorf("the function did not answer: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, protocol.InvokeMaxBody+1))
	out := protocol.InvokeResult{Status: resp.StatusCode, Headers: map[string]string{}, DurationMS: time.Since(start).Milliseconds()}
	if len(body) > protocol.InvokeMaxBody {
		body, out.Truncated = body[:protocol.InvokeMaxBody], true
	}
	out.Body = string(body)
	for k, v := range resp.Header {
		out.Headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return out, nil
}

// functionSkips are what a repository folder holds that is not a function: installed packages,
// caches, build output.
var functionSkips = []string{"node_modules", "__pycache__", ".venv", "venv", "vendor", "dist"}

// FetchFiles checks out a commit and returns the text files of a folder, as a function's files (ADR
// 0067): hidden files and installed packages are left out, and a folder too big for a function is
// refused with what went wrong.
func (b *Builder) FetchFiles(ctx context.Context, req protocol.FetchFilesRequest, logf LogFunc) (*protocol.FetchFilesResult, error) {
	if strings.Contains(req.RootDir, "..") {
		return nil, errors.New("the folder must not contain ..")
	}
	dir, err := os.MkdirTemp(b.WorkDir, "fn-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	logf("system", "Fetching "+redactURL(req.RepoURL)+" at "+firstNonEmpty(req.Commit, req.Branch, "its default branch"))
	sha, msg, author, err := gitCheckout(ctx, dir, protocol.BuildRequest{DeploymentID: req.DeploymentID, RepoURL: req.RepoURL,
		Branch: req.Branch, Commit: req.Commit, GitToken: req.GitToken, GitUser: req.GitUser}, logf)
	if err != nil {
		return nil, err
	}
	// As a build does: a symlink in the repository must not lead out of it (to the node's own files,
	// which the agent can read), neither inside the folder nor on the way to it.
	src, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if _, err := removeEscapingSymlinks(src); err != nil {
		return nil, err
	}
	root, err := containedPath(src, strings.Trim(req.RootDir, "/"))
	if err != nil {
		return nil, fmt.Errorf("the repository has no folder %q at %.7s", req.RootDir, sha)
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("the repository has no folder %q at %.7s", req.RootDir, sha)
	}
	var files []codebundle.File
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || slices.Contains(functionSkips, d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, codebundle.File{Path: filepath.ToSlash(rel), Content: string(raw)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := codebundle.Check(files); err != nil {
		return nil, fmt.Errorf("the folder is not a function's: %w", err)
	}
	out := &protocol.FetchFilesResult{Commit: sha, Message: msg, AuthorName: author.name, AuthorEmail: author.email}
	for _, f := range files {
		out.Files = append(out.Files, protocol.FunctionFile(f))
	}
	logf("system", fmt.Sprintf("%d file(s) at %.7s", len(files), sha))
	return out, nil
}
