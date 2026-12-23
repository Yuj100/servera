package agent

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// The receiver runs on the server that becomes the home (ADR 0115). It only answers the mover: it
// takes the copies in at the places they stay at, starts the database and the storage on them, has
// the new control plane stand ready, and lets it go when it is told to. Until then this server is an
// ordinary one, and what the receiver made can be taken away again.

// HomeReceiverConfig is the receiver's configuration, as JSON in SERVERA_HOME.
type HomeReceiverConfig struct {
	protocol.StartHomeReceiverRequest
	Dir string `json:"dir"` // the installation's directory on this host
}

type receiver struct {
	cfg HomeReceiverConfig
	rt  *Runtime
	log *slog.Logger
	mu  sync.Mutex // one step at a time
	st  receiverState

	version string
	upgrade *os.File // upgrade.sh's lock, for as long as the move runs
	left    bool     // the work here is over
}

// receiverState is kept on disk: a receiver that restarts knows what it has begun.
type receiverState struct {
	Attempt string    `json:"attempt"`
	Staged  bool      `json:"staged"`          // something of the home has been made here
	Term    int64     `json:"term,omitempty"`  // set when the database has the new term
	Ready   bool      `json:"ready,omitempty"` // the new control plane stands ready
	Gone    bool      `json:"gone,omitempty"`  // it was let go: nothing is ever taken away any more
	GoneAt  time.Time `json:"goneAt,omitzero"`
	// Finished: the work here is over, and what it was done with is taken away.
	Finished bool `json:"finished,omitempty"`
}

func (v *receiver) stagedEnv() string     { return filepath.Join(homeStateDir, "env") }
func (v *receiver) stagedCompose() string { return filepath.Join(homeStateDir, "compose.yaml") }

func (v *receiver) keep() error {
	return writeJSONSynced(filepath.Join(homeStateDir, "receiver.json"), v.st)
}

// StartHomeReceiver starts the receiver on this server, unless it still keeps an old home.
func (r *Runtime) StartHomeReceiver(ctx context.Context, req protocol.StartHomeReceiverRequest) error {
	dir, err := r.installDir(ctx)
	if err != nil {
		return err
	}
	var last receiverState
	if b, err := os.ReadFile(filepath.Join(homeStateDir, "receiver.json")); err == nil {
		_ = json.Unmarshal(b, &last)
	}
	if last.Staged && !last.Gone {
		// What an earlier attempt left, which never became a home.
		if err := r.dropStaged(ctx, dir); err != nil {
			return fmt.Errorf("take away what an earlier attempt left: %w", err)
		}
	}
	if c, err := r.HomeCopy(ctx, protocol.HomeCopyRequest{}); err != nil {
		return err
	} else if c.Present {
		return errors.New("this server still keeps a copy of Servera from when it was the home: delete that copy first")
	}
	_, _ = r.docker.ContainerRemove(ctx, receiverName, client.ContainerRemoveOptions{Force: true})
	labels := func(volume string) map[string]string {
		return map[string]string{homeAttemptLabel: req.Attempt, "com.docker.compose.project": "servera", "com.docker.compose.volume": volume}
	}
	for name, vol := range map[string]string{homeDBVolume: "servera-db", homeDataVolume: "servera-server-data"} {
		if _, err := r.docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: labels(vol)}); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(homeStateDir, 0o700); err != nil {
		return err
	}
	if err := writeJSONSynced(filepath.Join(homeStateDir, "receiver.json"), receiverState{Attempt: req.Attempt, Staged: true}); err != nil {
		return err
	}
	cfg, _ := json.Marshal(HomeReceiverConfig{StartHomeReceiverRequest: req, Dir: dir})
	return r.startHomeProgram(ctx, receiverName, "home-receive", string(cfg), dir)
}

// dropStaged takes away what a move that did not happen made on this server.
func (r *Runtime) dropStaged(ctx context.Context, dir string) error {
	for _, c := range []string{"servera-home-door", "servera-server", "servera-storage", "servera-db", receiverName} {
		if _, err := r.docker.ContainerRemove(ctx, c, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			return err
		}
	}
	for _, v := range []string{homeDBVolume, homeDataVolume} {
		insp, err := r.docker.VolumeInspect(ctx, v, client.VolumeInspectOptions{})
		if errdefs.IsNotFound(err) {
			continue
		} else if err != nil {
			return err
		}
		if insp.Volume.Labels[homeAttemptLabel] == "" {
			return fmt.Errorf("the volume %s was not made by a move; it is left alone", v)
		}
		if _, err := r.docker.VolumeRemove(ctx, v, client.VolumeRemoveOptions{}); err != nil {
			return err
		}
	}
	return errors.Join(os.RemoveAll(homeStorageDir), os.RemoveAll(filepath.Join(homeStateDir, "env")),
		os.RemoveAll(filepath.Join(homeStateDir, "compose.yaml")), os.RemoveAll(filepath.Join(homeStateDir, "receiver.json")))
}

// HomeCopy says what an old home still keeps on this server, and deletes it when asked.
func (r *Runtime) HomeCopy(ctx context.Context, req protocol.HomeCopyRequest) (*protocol.HomeCopy, error) {
	dir, err := r.installDir(ctx)
	if err != nil {
		return nil, err
	}
	if req.Attempt != "" {
		var last receiverState
		if b, err := os.ReadFile(filepath.Join(homeStateDir, "receiver.json")); err == nil {
			_ = json.Unmarshal(b, &last)
		}
		if last.Attempt != req.Attempt || !last.Staged || last.Gone {
			return &protocol.HomeCopy{}, nil
		}
		return &protocol.HomeCopy{}, r.dropStaged(ctx, dir)
	}
	if env, err := os.ReadFile(filepath.Join(dir, ".env")); err == nil && envValue(string(env), "SERVERA_SERVER_IMAGE") != "" {
		return nil, errors.New("this server runs Servera itself")
	}
	// The home itself runs its database here; a former one does not.
	if insp, err := r.docker.ContainerInspect(ctx, "servera-db", client.ContainerInspectOptions{}); err == nil && insp.Container.State != nil && insp.Container.State.Running {
		return nil, errors.New("this server runs Servera itself")
	}
	out := &protocol.HomeCopy{}
	var vols []string
	for _, v := range []string{homeDBVolume, homeDataVolume} {
		if _, err := r.docker.VolumeInspect(ctx, v, client.VolumeInspectOptions{}); err == nil {
			vols = append(vols, v)
		} else if !errdefs.IsNotFound(err) {
			return nil, err
		}
	}
	_ = filepath.WalkDir(homeStorageDir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				out.Bytes += info.Size()
				out.Present = true
			}
		}
		return nil
	})
	if _, err := os.Stat(homeKeptDir); err == nil {
		out.Present = true
	}
	out.Present = out.Present || len(vols) > 0
	if !req.Delete || !out.Present {
		return out, nil
	}
	for _, c := range []string{"servera-server", "servera-storage", "servera-db"} {
		if _, err := r.docker.ContainerRemove(ctx, c, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			return nil, err
		}
	}
	for _, v := range vols {
		if _, err := r.docker.VolumeRemove(ctx, v, client.VolumeRemoveOptions{}); err != nil && !errdefs.IsNotFound(err) {
			return nil, err
		}
	}
	return &protocol.HomeCopy{}, errors.Join(os.RemoveAll(homeStorageDir), os.RemoveAll(homeKeptDir),
		os.RemoveAll(filepath.Join(homeStateDir, "env")), os.RemoveAll(filepath.Join(homeStateDir, "compose.yaml")))
}

// ---- the program ----------------------------------------------------------------------------

// HomeReceiveMain is the receiver's program.
func HomeReceiveMain(ctx context.Context, rt *Runtime, version string, log *slog.Logger) error {
	v := &receiver{rt: rt, log: log, version: version}
	if err := json.Unmarshal([]byte(os.Getenv("SERVERA_HOME")), &v.cfg); err != nil {
		return fmt.Errorf("SERVERA_HOME: %w", err)
	}
	if b, err := os.ReadFile(filepath.Join(homeStateDir, "receiver.json")); err == nil {
		_ = json.Unmarshal(b, &v.st)
	}
	if v.st.Attempt != v.cfg.Attempt {
		return errors.New("another attempt has begun since")
	}
	if v.st.Finished {
		// It was restarted before it had removed itself. The old home takes the closed port for the end.
		_ = os.Remove(v.stagedEnv())
		_ = os.Remove(v.stagedCompose())
		v.removeSelf(ctx)
		return nil
	}
	mux := http.NewServeMux()
	step := func(pattern string, f func(ctx context.Context, r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v.mu.Lock()
			defer v.mu.Unlock()
			out, err := f(r.Context(), r)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				log.Warn("a step of the move failed", "step", r.URL.Path, "err", err)
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			log.Info("a step of the move is done", "step", r.URL.Path)
			_ = json.NewEncoder(w).Encode(out)
		})
	}
	step("GET /state", func(context.Context, *http.Request) (any, error) { return v.st, nil })
	step("POST /check", v.check)
	step("POST /settings", v.settings)
	step("POST /images", v.images)
	step("PUT /image", v.image)
	step("PUT /database", v.database)
	step("POST /files", v.filesWanted)
	step("PUT /files", v.filesIn)
	step("POST /storage", v.storage)
	step("POST /ready", v.ready)
	step("POST /go", v.letGo)
	step("POST /finish", v.finish)
	step("POST /cancel", v.cancel)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+v.cfg.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})}
	// After a restart the mesh comes up with the agent.
	var ln net.Listener
	for {
		var err error
		if ln, err = net.Listen("tcp", v.cfg.Listen); err == nil {
			break
		}
		log.Info("waiting for the mesh", "listen", v.cfg.Listen, "err", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	go func() { <-ctx.Done(); srv.Close() }()
	go v.finishAlone(ctx)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type homeFacts struct {
	Version string `json:"version"`
	Arch    string `json:"arch"`
	Free    int64  `json:"free"`
	Kept    int64  `json:"kept"` // what an earlier round has brought here already
}

type homeSettings struct {
	Env   string            `json:"env"`
	Files map[string]string `json:"files"` // garage.toml
}

type homeReady struct {
	Term int64  `json:"term"`
	From string `json:"from"`
}

// check looks for what would stop the new home from starting here.
func (v *receiver) check(ctx context.Context, _ *http.Request) (any, error) {
	info, err := v.rt.docker.Info(ctx, client.InfoOptions{})
	if err != nil {
		return nil, err
	}
	// A former home passes connections on at the same addresses, until the new home is made ready.
	_, ferr := v.rt.docker.ContainerInspect(ctx, formerDoorName, client.ContainerInspectOptions{})
	if !v.st.Ready && errdefs.IsNotFound(ferr) {
		for _, a := range []string{"127.0.0.1:8080", fmt.Sprintf("%s:%d", strings.Split(v.cfg.Listen, ":")[0], protocol.HomeDoorPort)} {
			ln, err := net.Listen("tcp", a)
			if err != nil {
				return nil, fmt.Errorf("something else on this server uses %s, which Servera needs", a)
			}
			ln.Close()
		}
	}
	if v.upgrade == nil {
		if v.upgrade, err = upgradeLock(); err != nil {
			return nil, err
		}
	}
	facts := homeFacts{Version: v.version, Arch: info.Info.Architecture, Free: roomAt("/var/lib/servera")}
	for _, set := range []string{setUploads, setObjects} {
		files, err := listHomeFiles(set)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			facts.Kept += f.Size
		}
	}
	return facts, nil
}

// settings takes in the old home's .env and the files its stack needs, beside this server's own.
func (v *receiver) settings(ctx context.Context, r *http.Request) (any, error) {
	var in homeSettings
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
		return nil, err
	}
	own, err := os.ReadFile(filepath.Join(v.cfg.Dir, ".env"))
	if err != nil {
		return nil, err
	}
	if err := writeSynced(v.stagedEnv(), []byte(newHomeEnv(in.Env, string(own), v.cfg.Name)), 0o600); err != nil {
		return nil, err
	}
	stack, err := os.ReadFile(filepath.Join(homeShare, "compose.yaml"))
	if err != nil {
		return nil, err
	}
	if err := writeSynced(v.stagedCompose(), stack, 0o644); err != nil {
		return nil, err
	}
	for name, content := range in.Files {
		if name != "garage.toml" {
			return nil, fmt.Errorf("an unknown file %q", name)
		}
		path := filepath.Join(v.cfg.Dir, name)
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			// Docker made it for a file that was not there.
			if err := os.Remove(path); err != nil {
				return nil, err
			}
		}
		if err := writeSynced(path, []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	return struct{}{}, homeCompose(ctx, v.cfg.Dir, v.stagedCompose(), v.stagedEnv(), "config", "-q")
}

func (v *receiver) compose(ctx context.Context, args ...string) error {
	return homeCompose(ctx, v.cfg.Dir, v.stagedCompose(), v.stagedEnv(), args...)
}

// images says which of the home's images this server neither has nor can get by itself, and why.
func (v *receiver) images(ctx context.Context, _ *http.Request) (any, error) {
	out, err := homeComposeOutput(ctx, v.cfg.Dir, v.stagedCompose(), v.stagedEnv(), "config", "--images", "servera-db", "servera-server", "servera-storage", "servera-home-door")
	if err != nil {
		return nil, err
	}
	missing := map[string]string{}
	for ref := range strings.FieldsSeq(out) {
		if _, err := v.rt.docker.ImageInspect(ctx, ref); err == nil {
			continue
		}
		if err := v.rt.pullOwnImage(ctx, ref); err != nil {
			missing[ref] = err.Error()
		}
	}
	return missing, nil
}

// image takes an image in that no registry gives this server.
func (v *receiver) image(ctx context.Context, r *http.Request) (any, error) {
	res, err := v.rt.docker.ImageLoad(ctx, r.Body)
	if err != nil {
		return nil, err
	}
	defer res.Close()
	if _, err := io.Copy(io.Discard, res); err != nil {
		return nil, err
	}
	_, err = v.rt.docker.ImageInspect(ctx, r.URL.Query().Get("ref"))
	return struct{}{}, err
}

type databaseIn struct {
	Counts map[string]string `json:"counts"`
	Millis int64             `json:"millis"`
	Bytes  int64             `json:"bytes"`
}

func (v *receiver) dbExec(ctx context.Context, stdin io.Reader, args ...string) error {
	var errOut strings.Builder
	code, err := v.rt.execIn(ctx, "servera-db", args, stdin, io.Discard, &errOut)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%s: %s", args[0], lastLine(errOut.String()))
	}
	return nil
}

// database restores a dump into a new database, whatever an earlier try left, and counts it.
func (v *receiver) database(ctx context.Context, r *http.Request) (any, error) {
	start := time.Now()
	if v.st.Gone {
		return nil, errors.New("this server is the home already")
	}
	if err := v.compose(ctx, "up", "-d", "--no-deps", "servera-db"); err != nil {
		return nil, err
	}
	if err := v.dbReady(ctx); err != nil {
		return nil, err
	}
	// The new control plane, if it stands ready, would hold the database open.
	_, _ = v.rt.docker.ContainerRemove(ctx, "servera-server", client.ContainerRemoveOptions{Force: true})
	if err := errors.Join(v.dbExec(ctx, nil, "dropdb", "-U", "servera", "--if-exists", "--force", "--maintenance-db=postgres", "servera")); err != nil {
		return nil, err
	}
	if err := v.dbExec(ctx, nil, "createdb", "-U", "servera", "--maintenance-db=postgres", "servera"); err != nil {
		return nil, err
	}
	h := newHashing()
	if err := v.dbExec(ctx, io.TeeReader(r.Body, h), "pg_restore", "-U", "servera", "-d", "servera", "--exit-on-error"); err != nil {
		return nil, fmt.Errorf("restore Servera's database: %w", err)
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err // the dump broke off at the other end
	}
	counts, err := v.rt.tableCounts(ctx, "servera")
	if err != nil {
		return nil, err
	}
	return databaseIn{Counts: counts, Millis: time.Since(start).Milliseconds(), Bytes: h.n}, nil
}

func (v *receiver) dbReady(ctx context.Context) error {
	var err error
	for range 120 {
		// Not the socket: while a new cluster is made, a server without TCP answers there.
		if err = v.dbExec(ctx, nil, "pg_isready", "-h", "127.0.0.1", "-U", "servera", "-d", "postgres"); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("the database does not start here: %w", err)
}

// filesWanted compares a set with what is here, takes away what is not there any more and names the
// paths to send. The storage's records are always wanted whole, into an empty directory.
func (v *receiver) filesWanted(ctx context.Context, r *http.Request) (any, error) {
	set := r.URL.Query().Get("set")
	dir, ok := homeSetDir(set)
	if !ok || v.st.Gone {
		return nil, fmt.Errorf("files of %q are not taken", set)
	}
	var there []homeFile
	if err := json.NewDecoder(r.Body).Decode(&there); err != nil {
		return nil, err
	}
	if set != setUploads {
		// The storage must not run while its files change under it.
		_, _ = v.rt.docker.ContainerRemove(ctx, "servera-storage", client.ContainerRemoveOptions{Force: true})
	}
	if set == setRecords && r.URL.Query().Get("check") == "" {
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	here, err := listHomeFiles(set)
	if err != nil {
		return nil, err
	}
	have := map[string]homeFile{}
	for _, f := range here {
		have[f.Path] = f
	}
	want := []string{}
	keep := map[string]bool{}
	for _, f := range there {
		keep[f.Path] = true
		if h, ok := have[f.Path]; !ok || !sameFile(h, f) {
			want = append(want, f.Path)
		}
	}
	slices.Reverse(here) // what is in a directory before the directory
	for _, f := range here {
		if !keep[f.Path] {
			if err := os.RemoveAll(filepath.Join(dir, f.Path)); err != nil {
				return nil, err
			}
		}
	}
	return want, nil
}

func (v *receiver) filesIn(_ context.Context, r *http.Request) (any, error) {
	set := r.URL.Query().Get("set")
	if _, ok := homeSetDir(set); !ok || v.st.Gone {
		return nil, fmt.Errorf("files of %q are not taken", set)
	}
	h := newHashing()
	body := io.TeeReader(r.Body, h)
	if err := readHomeTar(body, set); err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		return nil, err
	}
	return map[string]any{"sum": h.sum(), "bytes": h.n}, nil
}

// storage starts the storage on the copied files and counts what it knows.
func (v *receiver) storage(ctx context.Context, _ *http.Request) (any, error) {
	if err := v.compose(ctx, "up", "-d", "--no-deps", "servera-storage"); err != nil {
		return nil, err
	}
	env, err := os.ReadFile(v.stagedEnv())
	if err != nil {
		return nil, err
	}
	var counts map[string]string
	for range 60 {
		if counts, err = v.rt.bucketCounts(ctx, envValue(string(env), "SERVERA_STORAGE_ADMIN_TOKEN")); err == nil {
			return counts, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("the storage does not start on the copied files: %w", err)
}

// ready gives the database its new term, has the new control plane stand ready and waits until it says
// that its first start will succeed. After this everything is on the disk.
func (v *receiver) ready(ctx context.Context, r *http.Request) (any, error) {
	var in homeReady
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	if room := roomAt("/var/lib/servera"); room < 1<<30 {
		return nil, fmt.Errorf("this server has only %d MB left", room>>20)
	}
	// The term is part of the copy, so a home that starts from it is the new one from its first moment.
	set := `INSERT INTO settings (key, value) VALUES ('home', jsonb_build_object('term', :'term'::bigint, 'from', :'from', 'fresh', true))
		ON CONFLICT (key) DO UPDATE SET value = settings.value || excluded.value`
	if err := v.dbExec(ctx, strings.NewReader(set), "psql", "-U", "servera", "-d", "servera", "-q", "-v", "ON_ERROR_STOP=1", "-v", fmt.Sprintf("term=%d", in.Term), "-v", "from="+in.From, "-f", "-"); err != nil {
		return nil, fmt.Errorf("write the new term: %w", err)
	}
	if err := errors.Join(os.Chown(homeMount, 10001, 10001), os.Chmod(homeMount, 0o700)); err != nil {
		return nil, err
	}
	if err := home.Write(homeMount, home.WaitingFile, home.Waiting{Attempt: v.cfg.Attempt, Term: in.Term}); err != nil {
		return nil, err
	}
	if _, err := v.rt.docker.ContainerRemove(ctx, formerDoorName, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
		return nil, err
	}
	if err := v.compose(ctx, "up", "-d", "--no-deps", "--force-recreate", "servera-server", "servera-home-door"); err != nil {
		return nil, err
	}
	var last string
	for range 120 {
		st, err := waitingHome(ctx)
		if err == nil && st.Ready {
			syncAll()
			v.st.Ready, v.st.Term = true, in.Term
			return struct{}{}, v.keep()
		}
		if last = st.Error; err != nil {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("Servera would not start on this server: %s", last)
}

type waitingState struct {
	Status string `json:"status"`
	Ready  bool   `json:"ready"`
	Error  string `json:"error"`
}

func waitingHome(ctx context.Context) (waitingState, error) {
	var st waitingState
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/healthz", nil)
	if err != nil {
		return st, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	return st, json.NewDecoder(resp.Body).Decode(&st)
}

// letGo makes this server the home. It may be asked again and again, and goes on where it was.
func (v *receiver) letGo(ctx context.Context, _ *http.Request) (any, error) {
	if v.st.Finished {
		return struct{}{}, nil
	}
	if !v.st.Ready {
		return nil, errors.New("the new home is not ready")
	}
	if !v.st.Gone {
		v.st.Gone, v.st.GoneAt = true, time.Now().UTC()
		if err := v.keep(); err != nil {
			return nil, err
		}
	}
	// The settings first: from here on whatever starts this server's stack starts the home.
	for from, to := range map[string]string{v.stagedEnv(): ".env", v.stagedCompose(): "compose.yaml"} {
		b, err := os.ReadFile(from)
		if err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if to == ".env" {
			mode = 0o600
		}
		if err := writeSynced(filepath.Join(v.cfg.Dir, to), b, mode); err != nil {
			return nil, err
		}
	}
	if err := home.Remove(homeMount, home.WaitingFile); err != nil {
		return nil, err
	}
	if err := v.compose(ctx, "up", "-d", "--no-deps", "servera-db", "servera-storage", "servera-server", "servera-home-door"); err != nil {
		return nil, err
	}
	for range 60 {
		if st, err := waitingHome(ctx); err == nil && st.Status == "ok" {
			return struct{}{}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil, errors.New("the new home does not answer yet")
}

// aloneAfter is how long the new home waits for the old one to finish the work here. The old one does so
// within seconds; a server that restarts at that moment may still be a minute away.
const aloneAfter = 2 * time.Minute

// finishAlone ends the work here when the old home does not: its server is gone right after letting this
// one go, or before it could and someone made the copy here the home ("servera-server home take"). The
// home would run, with its own agent and edge still asking for the old one.
func (v *receiver) finishAlone(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		v.mu.Lock()
		if v.leftAlone(ctx) {
			_, err := v.letGo(ctx, nil)
			if err == nil {
				_, err = v.finish(ctx, nil)
			}
			v.log.Warn("finishing the move without the old home", "err", err)
		}
		v.mu.Unlock()
	}
}

func (v *receiver) leftAlone(ctx context.Context) bool {
	if v.left || v.st.Finished {
		return false
	}
	if v.st.Gone {
		return time.Since(v.st.GoneAt) > aloneAfter
	}
	if !v.st.Ready {
		return false
	}
	st, err := waitingHome(ctx) // it waits, unless someone let it go
	return err == nil && st.Status == "ok"
}

// finish starts the rest of the home's stack, this server's agent last: it knew the home by its old
// address until now.
func (v *receiver) finish(ctx context.Context, _ *http.Request) (any, error) {
	if !v.st.Gone {
		return nil, errors.New("this server is not the home")
	}
	if v.st.Finished {
		v.leave()
		return struct{}{}, nil
	}
	// What runs is left alone: another compose than the installer's writes other marks on the same
	// containers, and would restart the edge for nothing.
	if err := v.compose(ctx, "up", "-d", "--no-recreate"); err != nil {
		return nil, err
	}
	if err := v.compose(ctx, "up", "-d", "--no-deps", "--force-recreate", "servera-agent"); err != nil {
		return nil, err
	}
	// Kept before the files go: a restart from here on has nothing left to do it with.
	v.st.Finished = true
	if err := v.keep(); err != nil {
		v.st.Finished = false
		return nil, err
	}
	_ = os.Remove(v.stagedEnv())
	_ = os.Remove(v.stagedCompose())
	v.leave()
	return struct{}{}, nil
}

func (v *receiver) cancel(ctx context.Context, _ *http.Request) (any, error) {
	if v.st.Gone {
		return nil, errors.New("this server is the home already")
	}
	// Everything but this program, whose volume is taken away with it by the next attempt.
	for _, c := range []string{"servera-home-door", "servera-server", "servera-storage", "servera-db"} {
		if _, err := v.rt.docker.ContainerRemove(ctx, c, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			return nil, err
		}
	}
	v.leave()
	return struct{}{}, nil
}

// leave removes this program's own container once the answer is out.
func (v *receiver) leave() {
	v.left = true
	time.AfterFunc(2*time.Second, func() { v.removeSelf(context.Background()) })
}

func (v *receiver) removeSelf(ctx context.Context) {
	for {
		_, err := v.rt.docker.ContainerRemove(ctx, receiverName, client.ContainerRemoveOptions{Force: true})
		if err == nil || errdefs.IsNotFound(err) {
			return
		}
		v.log.Warn("remove this program's container; trying again", "err", err)
		if pause(ctx, 5*time.Second) != nil {
			return
		}
	}
}

func queryPath(path string, kv ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return path + "?" + q.Encode()
}
