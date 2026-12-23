package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// The mover moves the home away from the server it runs on (ADR 0115). It drives everything; the
// receiver on the other server only answers. One line decides: before home.RetiredFile is written, any
// failure ends with the old home running and nothing lost; after it, the mover goes on until the new
// one runs.

// HomeMoverConfig is the mover's configuration, as JSON in SERVERA_HOME.
type HomeMoverConfig struct {
	protocol.StartHomeMoveRequest
	Dir string `json:"dir"`
}

type mover struct {
	cfg      HomeMoverConfig
	rt       *Runtime
	log      *slog.Logger
	http     *http.Client
	receiver string // http://10.127.0.N:51881
	env      string // the old home's .env
	lock     *os.File
	step     moverStep
	expected int
	sent     atomic.Int64
}

// moverStep is kept on disk, for a mover that starts again.
type moverStep struct {
	Attempt string `json:"attempt"`
	Step    string `json:"step"`
}

const (
	stepCheck   = "check"
	stepPrepare = "prepare"
	stepHold    = "hold"
	stepSwitch  = "switch"
	stepStart   = "start"
	stepFollow  = "follow"
	stepDone    = "done"
)

var errMoveCancelled = errors.New("cancelled")

// errTaken: after the mark somebody made this server the home again ("servera-server home take"). The
// copy on the other server must not take its place any more.
var errTaken = errors.New("this server was made the home again")

// refusal is an answer of the receiver: the line works, the step does not.
type refusal struct{ msg string }

func (r refusal) Error() string { return r.msg }

// StartHomeMove starts the mover on this server.
func (r *Runtime) StartHomeMove(ctx context.Context, req protocol.StartHomeMoveRequest) error {
	dir, err := r.installDir(ctx)
	if err != nil {
		return err
	}
	if insp, err := r.docker.ContainerInspect(ctx, moverName, client.ContainerInspectOptions{}); err == nil {
		if insp.Container.State != nil && insp.Container.State.Running {
			return errors.New("a move is already running")
		}
		_, _ = r.docker.ContainerRemove(ctx, moverName, client.ContainerRemoveOptions{Force: true})
	}
	if err := os.MkdirAll(homeStateDir, 0o700); err != nil {
		return err
	}
	if err := writeJSONSynced(filepath.Join(homeStateDir, "mover.json"), moverStep{Attempt: req.Attempt, Step: stepCheck}); err != nil {
		return err
	}
	cfg, _ := json.Marshal(HomeMoverConfig{StartHomeMoveRequest: req, Dir: dir})
	return r.startHomeProgram(ctx, moverName, "home-move", string(cfg), dir)
}

// HomeMoveMain is the mover's program.
func HomeMoveMain(ctx context.Context, rt *Runtime, log *slog.Logger) error {
	m := &mover{rt: rt, log: log, http: &http.Client{Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 10 * time.Second, KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 10 * time.Second, Count: 4}}).DialContext,
	}}}
	if err := json.Unmarshal([]byte(os.Getenv("SERVERA_HOME")), &m.cfg); err != nil {
		return fmt.Errorf("SERVERA_HOME: %w", err)
	}
	m.receiver = fmt.Sprintf("http://%s:%d", m.cfg.ToMesh, protocol.HomeReceiverPort)
	b, err := os.ReadFile(filepath.Join(homeStateDir, "mover.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &m.step); err != nil || m.step.Attempt != m.cfg.Attempt {
		m.leave()
		return errors.New("another attempt has begun since")
	}
	// The .env is read before it is replaced; afterwards the old one is among what is kept.
	if env, err := os.ReadFile(filepath.Join(homeKeptDir, ".env")); err == nil && m.step.Step == stepFollow {
		m.env = string(env)
	} else if env, err := os.ReadFile(filepath.Join(m.cfg.Dir, ".env")); err == nil {
		m.env = string(env)
	} else {
		return err
	}
	away, err := movedAway(homeMount, m.cfg.Attempt)
	if err != nil {
		return err
	}
	switch goesOn(m.step.Step, away) {
	case goesAfter:
		m.log.Info("the home has moved; going on with the new one", "to", m.cfg.ToName)
		return m.after(ctx)
	case goesTaken:
		return m.back(ctx, errTaken)
	case goesBack:
		// This program, or the whole server, was restarted in the short stop.
		return m.back(ctx, errors.New("this server restarted in the middle of it"))
	}
	upgrade, err := upgradeLock()
	if err != nil {
		return m.back(ctx, err)
	}
	defer upgrade.Close()
	if err := m.before(ctx); err != nil {
		if ctx.Err() != nil {
			return nil // this container is being stopped: it goes on when it starts again
		}
		return m.back(ctx, err)
	}
	return m.after(ctx)
}

// movedAway reports whether the control plane in dir still carries the mark of this move.
func movedAway(dir, attempt string) (bool, error) {
	r, there, err := home.Read[home.Retired](dir, home.RetiredFile)
	return there && r.Attempt == attempt, err
}

// How a mover that starts goes on.
const (
	goesBefore = "before" // from the start: nothing was stopped yet
	goesBack   = "back"   // the old home first
	goesTaken  = "taken"  // the same: it was made the home again after the mark
	goesAfter  = "after"  // with the new home
)

func goesOn(step string, away bool) string {
	switch {
	case away:
		return goesAfter
	case step == stepStart || step == stepFollow:
		return goesTaken
	case step == stepHold || step == stepSwitch:
		return goesBack
	}
	return goesBefore
}

// upgradeLock is upgrade.sh's: an update and a move never run together on a server.
func upgradeLock() (*os.File, error) {
	if err := os.MkdirAll(upgradeStateDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(upgradeStateDir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("an update is running on this server")
	}
	return f, nil
}

func (m *mover) at(step string) error {
	m.step.Step = step
	m.log.Info("moving the home", "step", step, "to", m.cfg.ToName)
	return writeJSONSynced(filepath.Join(homeStateDir, "mover.json"), m.step)
}

// ---- before the line ------------------------------------------------------------------------

func (m *mover) before(ctx context.Context) error {
	if err := m.at(stepCheck); err != nil {
		return err
	}
	if err := m.tell(ctx, protocol.HomeMoverReport{Step: stepCheck}); err != nil {
		return err
	}
	facts, err := m.check(ctx)
	if err != nil {
		return err
	}
	if err := m.at(stepPrepare); err != nil {
		return err
	}
	if err := m.prepare(ctx, facts); err != nil {
		return err
	}
	if err := m.at(stepHold); err != nil {
		return err
	}
	if err := m.hold(ctx); err != nil {
		return err
	}
	if err := m.at(stepSwitch); err != nil {
		return err
	}
	return m.switchOver(ctx)
}

// noWay says that the new home does not answer over the private network. Where nothing came back at all, a
// firewall is in between: Servera moves only to a server with a public address, which the others connect to.
func noWay(name string, err error) error {
	if n := net.Error(nil); errors.As(err, &n) && n.Timeout() {
		return fmt.Errorf("%s cannot be reached from here: its firewall has to let in UDP 51820", name)
	}
	return fmt.Errorf("%s cannot be reached from here: %w", name, err)
}

func (m *mover) check(ctx context.Context) (homeFacts, error) {
	var there homeFacts
	if oldMacApp(m.env, m.cfg.Dir, "/sys/class/dmi/id/sys_vendor") {
		return there, errors.New("Servera for Mac on this computer is too old for this: update it, open it once, then try again")
	}
	// The receiver has just been started.
	err := m.again(ctx, 2*time.Minute, func(ctx context.Context) error {
		return m.call(ctx, http.MethodPost, "/check", nil, &there)
	})
	var no refusal
	if errors.As(err, &no) {
		return there, fmt.Errorf("%s: %w", m.cfg.ToName, err)
	} else if err != nil {
		return there, noWay(m.cfg.ToName, err)
	}
	if there.Version != m.cfg.Version {
		return there, fmt.Errorf("%s runs %s and this server %s: update them to the same version first", m.cfg.ToName, there.Version, m.cfg.Version)
	}
	need := int64(2 << 30)
	for _, set := range []string{setUploads, setObjects, setRecords} {
		files, err := listHomeFiles(set)
		if err != nil {
			return there, err
		}
		for _, f := range files {
			need += f.Size
		}
	}
	var size strings.Builder
	code, err := m.rt.execIn(ctx, "servera-db", []string{"psql", "-U", "servera", "-d", "servera", "-Atq", "-c", "SELECT pg_database_size('servera')"}, nil, &size, io.Discard)
	if err != nil || code != 0 {
		return there, fmt.Errorf("measure the database: exit code %d: %w", code, errors.Join(err))
	}
	var db int64
	fmt.Sscan(size.String(), &db)
	if need += 2 * db; there.Free+there.Kept < need {
		return there, fmt.Errorf("%s has %.1f GB free, and Servera needs %.1f GB there", m.cfg.ToName, float64(there.Free)/(1<<30), float64(need)/(1<<30))
	}
	return there, nil
}

// oldMacApp: this home is the virtual machine of Servera for Mac, and the app does not know yet that a
// home can move. It would wait for the control plane at the next start of the Mac, and remove all of
// it with "Remove from This Mac". One that knows leaves its mark beside the .env.
func oldMacApp(env, dir, vendorFile string) bool {
	vendor, _ := os.ReadFile(vendorFile)
	if envValue(env, "SERVERA_DOOR") != "none" || strings.TrimSpace(string(vendor)) != "Apple Inc." {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "mac-helper"))
	return err != nil
}

// prepare does ahead, while everything runs, what takes long, and tries the copy once.
func (m *mover) prepare(ctx context.Context, there homeFacts) error {
	garage, err := os.ReadFile(filepath.Join(m.cfg.Dir, "garage.toml"))
	if err != nil {
		return err
	}
	settings, _ := json.Marshal(homeSettings{Env: m.env, Files: map[string]string{"garage.toml": string(garage)}})
	if err := m.patiently(ctx, "Settings", 0, func(ctx context.Context) error {
		return m.call(ctx, http.MethodPost, "/settings", bytes.NewReader(settings), nil)
	}); err != nil {
		return err
	}
	if err := m.patiently(ctx, "Programs", 2, m.images(there)); err != nil {
		return err
	}
	// The files first: they are the most, and what they take tells how long the rest takes.
	for round := range 6 {
		var moved int64
		for _, set := range []string{setUploads, setObjects} {
			detail := map[string]string{setUploads: "Uploads", setObjects: "Buckets"}[set]
			if err := m.patiently(ctx, detail, 10, func(ctx context.Context) error {
				n, err := m.files(ctx, set, func(done, all int64) {
					if round == 0 && all > 0 {
						m.say(ctx, detail, 10+int(70*done/all))
					}
				})
				moved += n
				return err
			}); err != nil {
				return err
			}
		}
		if moved < 32<<20 {
			break
		}
	}
	start := time.Now()
	if err := m.patiently(ctx, "Trying the database", 85, func(ctx context.Context) error {
		start = time.Now()
		res, err := m.database(ctx)
		if err != nil {
			return err
		}
		here, err := m.rt.tableCounts(ctx, "servera")
		if err != nil {
			return err
		}
		// Rows change while Servera runs; the tables do not.
		for t := range here {
			if _, ok := res.Counts[t]; !ok {
				return refusal{fmt.Sprintf("the table %s did not arrive in the trial copy", t)}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	m.expected = int(time.Since(start).Seconds()) + 20
	return nil
}

// images makes sure the new server has the programs of the home, sending those no registry gives it.
func (m *mover) images(there homeFacts) func(context.Context) error {
	return func(ctx context.Context) error {
		var missing map[string]string
		if err := m.call(ctx, http.MethodPost, "/images", nil, &missing); err != nil {
			return err
		}
		info, err := m.rt.docker.Info(ctx, client.InfoOptions{})
		if err != nil {
			return err
		}
		for ref, why := range missing {
			if _, err := m.rt.docker.ImageInspect(ctx, ref); err != nil || info.Info.Architecture != there.Arch {
				return refusal{fmt.Sprintf("%s cannot get %s: %s", m.cfg.ToName, ref, why)}
			}
			saved, err := m.rt.docker.ImageSave(ctx, []string{ref})
			if err != nil {
				return err
			}
			err = m.send(ctx, queryPath("/image", "ref", ref), nil, func(w io.Writer) error { _, err := io.Copy(w, saved); return err })
			saved.Close()
			if err != nil {
				return fmt.Errorf("send %s: %w", ref, err)
			}
		}
		return nil
	}
}

// files brings a set on the new server up to date and says how much went over.
func (m *mover) files(ctx context.Context, set string, progress func(done, all int64)) (int64, error) {
	here, err := listHomeFiles(set)
	if err != nil {
		return 0, err
	}
	list, _ := json.Marshal(here)
	var want []string
	if err := m.call(ctx, http.MethodPost, queryPath("/files", "set", set), bytes.NewReader(list), &want); err != nil {
		return 0, err
	}
	if len(want) == 0 {
		return 0, nil
	}
	wanted := map[string]bool{}
	for _, p := range want {
		wanted[p] = true
	}
	var all, done int64
	var send []homeFile
	for _, f := range here {
		if wanted[f.Path] {
			send = append(send, f)
			all += f.Size
		}
	}
	h := newHashing()
	var res struct {
		Sum string `json:"sum"`
	}
	if err := m.send(ctx, queryPath("/files", "set", set), &res, func(w io.Writer) error {
		return writeHomeTar(ctx, io.MultiWriter(w, h), set, send, func(n int64) {
			done += n
			progress(done, all)
		})
	}); err != nil {
		return 0, err
	}
	if res.Sum != h.sum() {
		return 0, refusal{"the files that arrived are not the ones that were sent"}
	}
	return all, nil
}

// same reports whether a set is the same on both servers.
func (m *mover) same(ctx context.Context, set string) error {
	here, err := listHomeFiles(set)
	if err != nil {
		return err
	}
	list, _ := json.Marshal(here)
	var want []string
	if err := m.call(ctx, http.MethodPost, queryPath("/files", "set", set, "check", "1"), bytes.NewReader(list), &want); err != nil {
		return err
	}
	if len(want) > 0 {
		return refusal{fmt.Sprintf("%d files differ on %s, the first is %s", len(want), m.cfg.ToName, want[0])}
	}
	return nil
}

func (m *mover) database(ctx context.Context) (databaseIn, error) {
	var res databaseIn
	err := m.send(ctx, "/database", &res, func(w io.Writer) error {
		var errOut strings.Builder
		code, err := m.rt.execIn(ctx, "servera-db", []string{"pg_dump", "-U", "servera", "-d", "servera", "-Fc", "-Z", "1"}, nil, w, &errOut)
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("pg_dump: %s", lastLine(errOut.String()))
		}
		return nil
	})
	return res, err
}

// hold waits until nothing runs that a stop would break. It is a lease: the old home takes long work
// again by itself when this program is gone.
func (m *mover) hold(ctx context.Context) error {
	var waits []string
	for end := time.Now().Add(2 * time.Hour); time.Now().Before(end); {
		a, err := m.report(ctx, protocol.HomeMoverReport{Step: stepHold, Hold: true, ExpectedSeconds: m.expected})
		if err != nil {
			return err
		}
		if a.Held && len(a.WaitsFor) == 0 {
			return nil
		}
		waits = a.WaitsFor
		if err := pause(ctx, 2*time.Second); err != nil {
			return err
		}
	}
	return fmt.Errorf("%s did not end within two hours", strings.Join(waits, ", "))
}

// switchOver is the short stop: from here to the mark the dashboard shows a page.
func (m *mover) switchOver(ctx context.Context) error {
	// A line that does not come back within this time ends the stop, not the installation.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute+3*time.Duration(m.expected)*time.Second)
	defer cancel()
	since := time.Now().UTC()
	page := func(step string) {
		if err := home.Write(homeMount, home.ProgressFile, home.Progress{To: m.cfg.ToName, Step: step, Since: since, ExpectedSeconds: m.expected}); err != nil {
			m.log.Warn("the page of the move", "err", err)
		}
	}
	page("stop")
	// Whoever starts the control plane from now on, it waits until this lock is free.
	type held struct {
		f   *os.File
		err error
	}
	got := make(chan held, 1)
	lctx, lcancel := context.WithTimeout(ctx, 90*time.Second)
	defer lcancel()
	go func() {
		f, err := home.Hold(lctx, homeMount)
		got <- held{f, err}
	}()
	grace := 20
	if _, err := m.rt.docker.ContainerRestart(ctx, "servera-server", client.ContainerRestartOptions{Timeout: &grace}); err != nil {
		lcancel()
		if h := <-got; h.f != nil {
			h.f.Close()
		}
		return fmt.Errorf("stop Servera: %w", err)
	}
	h := <-got
	if h.err != nil {
		return fmt.Errorf("Servera did not step aside: %w", h.err)
	}
	m.lock = h.f

	page("database")
	here, err := m.rt.tableCounts(ctx, "servera")
	if err != nil {
		return err
	}
	if err := m.steadily(ctx, func(ctx context.Context) error {
		res, err := m.database(ctx)
		if err != nil {
			return err
		}
		if d := different(here, res.Counts); d != "" {
			return refusal{"the copied database differs: " + d}
		}
		return nil
	}); err != nil {
		return err
	}

	page("buckets")
	token := envValue(m.env, "SERVERA_STORAGE_ADMIN_TOKEN")
	buckets, err := m.rt.bucketCounts(ctx, token)
	if err != nil {
		return fmt.Errorf("count the buckets: %w", err)
	}
	stop := 60
	if _, err := m.rt.docker.ContainerStop(ctx, "servera-storage", client.ContainerStopOptions{Timeout: &stop}); err != nil {
		return fmt.Errorf("stop the storage: %w", err)
	}
	quiet := func(int64, int64) {}
	for _, set := range []string{setUploads, setObjects, setRecords} {
		if err := m.steadily(ctx, func(ctx context.Context) error {
			if _, err := m.files(ctx, set, quiet); err != nil {
				return err
			}
			return m.same(ctx, set)
		}); err != nil {
			return err
		}
	}
	// Its counters settle in the background: a difference has to last.
	var d string
	for range 15 {
		var there map[string]string
		if err := m.steadily(ctx, func(ctx context.Context) error { return m.call(ctx, http.MethodPost, "/storage", nil, &there) }); err != nil {
			return err
		}
		if d = different(buckets, there); d == "" {
			break
		}
		if err := pause(ctx, time.Second); err != nil {
			return err
		}
	}
	if d != "" {
		return refusal{"the copied buckets differ: " + d}
	}

	page("ready")
	ready, _ := json.Marshal(homeReady{Term: m.cfg.Term, From: m.cfg.FromID})
	if err := m.steadily(ctx, func(ctx context.Context) error {
		return m.call(ctx, http.MethodPost, "/ready", bytes.NewReader(ready), nil)
	}); err != nil {
		return err
	}
	// Nothing after this line goes back.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := home.Write(homeMount, home.RetiredFile, home.Retired{To: m.cfg.ToName, Address: m.door(), Term: m.cfg.Term, Attempt: m.cfg.Attempt, At: time.Now().UTC()}); err != nil {
		// Written or not is not known: what the disk says decides, now and after a power cut alike.
		if _, there, rerr := home.Read[home.Retired](homeMount, home.RetiredFile); rerr != nil || !there {
			return err
		}
	}
	return nil
}

// back leaves the old home running, as it was, and ends the move.
func (m *mover) back(ctx context.Context, why error) error {
	m.log.Warn("the home stays where it is", "why", why)
	// This must happen also when the program is being stopped or its time is up.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	for errors.Is(why, errTaken) {
		err := m.restoreKept()
		if err == nil {
			break
		}
		m.log.Error("put this home's settings back", "err", err)
		if pause(ctx, 3*time.Second) != nil {
			return err
		}
	}
	for {
		// The storage and the database first: the control plane needs both.
		err := homeCompose(ctx, m.cfg.Dir, filepath.Join(m.cfg.Dir, "compose.yaml"), filepath.Join(m.cfg.Dir, ".env"), "up", "-d", "--no-deps", "--no-recreate", "servera-db", "servera-storage", "servera-server", "servera-home-door")
		if err == nil {
			break
		}
		m.log.Error("start the old home's parts again", "err", err)
		if pause(ctx, 3*time.Second) != nil {
			return err // Docker starts this program again, which comes back here
		}
	}
	if m.lock != nil {
		m.lock.Close()
		m.lock = nil
	}
	cctx, ccancel := context.WithTimeout(ctx, 20*time.Second)
	if err := m.call(cctx, http.MethodPost, "/cancel", nil, nil); err != nil {
		m.log.Warn("tell the other server that nothing moves; the next move clears it", "err", err)
	}
	ccancel()
	msg := why.Error()
	if errors.Is(why, errMoveCancelled) {
		msg = "cancelled"
	}
	step := m.step.Step
	if step == stepFollow {
		step = stepStart // said to the home here, not to the other one (post)
	}
	for range 60 {
		if _, err := m.post(ctx, protocol.HomeMoverReport{Step: step, Error: msg}); err == nil || errors.Is(err, errMoveCancelled) {
			break
		}
		if pause(ctx, 2*time.Second) != nil {
			break
		}
	}
	_ = home.Remove(homeMount, home.ProgressFile)
	_ = os.Remove(filepath.Join(homeStateDir, "mover.json"))
	m.leave()
	return nil
}

// restoreKept undoes what becomeWorker had begun with when this server was made the home again.
func (m *mover) restoreKept() error {
	if _, err := os.Stat(filepath.Join(homeKeptDir, ".env")); errors.Is(err, os.ErrNotExist) {
		return nil // it had not replaced anything
	} else if err != nil {
		return err
	}
	for name, mode := range map[string]os.FileMode{"compose.yaml": 0o644, ".env": 0o600} {
		b, err := os.ReadFile(filepath.Join(homeKeptDir, name))
		if err != nil {
			return err
		}
		if err := writeSynced(filepath.Join(m.cfg.Dir, name), b, mode); err != nil {
			return err
		}
	}
	// The .env first: with it all of it was kept, without it nothing is put back again.
	return errors.Join(os.Remove(filepath.Join(homeKeptDir, ".env")), os.RemoveAll(homeKeptDir))
}

// ---- after the line -------------------------------------------------------------------------

func (m *mover) door() string { return fmt.Sprintf("%s:%d", m.cfg.ToMesh, protocol.HomeDoorPort) }

// unlessTaken does f only while this server still carries the mark: every step after it takes something
// away from the home here. A mark that cannot be read says nothing, and is looked at again. The mark is
// watched while f runs too: a call to a server that has just died hangs for minutes.
func (m *mover) unlessTaken(f func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if away, err := movedAway(homeMount, m.cfg.Attempt); err != nil {
			return err
		} else if !away {
			return errTaken
		}
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		go func() {
			for pause(ctx, time.Second) == nil {
				if away, err := movedAway(homeMount, m.cfg.Attempt); err == nil && !away {
					cancel(errTaken)
				}
			}
		}()
		err := f(ctx)
		if errors.Is(context.Cause(ctx), errTaken) {
			return errTaken
		}
		return err
	}
}

// tellNew tells the new home, through its door, how far this server is. It may have ended the move by
// itself, or have begun another since: with the mark written nothing can be cancelled, and this server
// goes on.
func (m *mover) tellNew(step string) func(context.Context) error {
	return func(ctx context.Context) error {
		if _, err := m.post(ctx, protocol.HomeMoverReport{Step: step}); !errors.Is(err, errMoveCancelled) {
			return err
		}
		return nil
	}
}

// ended is how after leaves a step that did not come through: back to the home here when it was taken,
// otherwise this program is being stopped, and goes on when it starts again.
func (m *mover) ended(ctx context.Context, err error) error {
	if errors.Is(err, errTaken) {
		return m.back(ctx, err)
	}
	return nil
}

// after goes on until the new home runs and this server is an ordinary one. Only one thing ends it
// before: that somebody made this server the home again.
func (m *mover) after(ctx context.Context) error {
	if m.lock != nil {
		m.lock.Close() // the old control plane sees the mark and passes everything on
		m.lock = nil
	}
	if m.step.Step != stepFollow {
		if err := m.at(stepStart); err != nil {
			return err
		}
		if err := m.untilDone(ctx, "start the new home", m.unlessTaken(func(ctx context.Context) error {
			err := m.call(ctx, http.MethodPost, "/go", nil, nil)
			if errors.Is(err, syscall.ECONNREFUSED) {
				// This server was away for so long that the new home finished by itself, and the other end
				// of the move left with it: the home answers for it.
				err = m.tellNew(stepFollow)(ctx)
			}
			return err
		})); err != nil {
			return m.ended(ctx, err)
		}
		if err := m.at(stepFollow); err != nil {
			return err
		}
	}
	// The new home looks after its own server's other parts; this one's agent reaches it through the
	// old control plane, which passes it on.
	if err := m.untilDone(ctx, "tell the new home", m.unlessTaken(m.tellNew(stepFollow))); err != nil {
		return m.ended(ctx, err)
	}
	if err := m.untilDone(ctx, "finish on the new server", m.unlessTaken(func(ctx context.Context) error {
		err := m.call(ctx, http.MethodPost, "/finish", nil, nil)
		if errors.Is(err, syscall.ECONNREFUSED) {
			return nil // it has finished, and left
		}
		return err
	})); err != nil {
		return m.ended(ctx, err)
	}
	// This server's edge has its new routes before the old control plane goes: visitors whose names
	// still lead here notice nothing.
	for end := time.Now().Add(5 * time.Minute); time.Now().Before(end); {
		if away, err := movedAway(homeMount, m.cfg.Attempt); err == nil && !away {
			break // the next step looks again, and goes back
		}
		a, err := m.post(ctx, protocol.HomeMoverReport{Step: stepFollow})
		if err == nil && a.FromConnected {
			break
		}
		if pause(ctx, 2*time.Second) != nil {
			return nil
		}
	}
	if err := m.untilDone(ctx, "make this an ordinary server", m.unlessTaken(m.becomeWorker)); err != nil {
		return m.ended(ctx, err)
	}
	if err := m.untilDone(ctx, "tell the new home", m.tellNew(stepDone)); err != nil {
		return nil
	}
	_ = os.Remove(filepath.Join(homeStateDir, "mover.json"))
	m.leave()
	return nil
}

func (m *mover) becomeWorker(ctx context.Context) error {
	dir := m.cfg.Dir
	if err := os.MkdirAll(homeKeptDir, 0o700); err != nil {
		return err
	}
	for _, name := range []string{"compose.yaml", ".env"} { // the .env last: with it, all of it is kept
		if _, err := os.Stat(filepath.Join(homeKeptDir, name)); err == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := writeSynced(filepath.Join(homeKeptDir, name), b, 0o600); err != nil {
			return err
		}
	}
	stack, err := os.ReadFile(filepath.Join(homeShare, "node-compose.yaml"))
	if err != nil {
		return err
	}
	env := workerEnv(m.env, "ws://"+m.door()+"/api/agent/connect", m.cfg.FromID, m.cfg.URL, m.cfg.FromPublic)
	if err := errors.Join(writeSynced(filepath.Join(dir, ".env"), []byte(env), 0o600), writeSynced(filepath.Join(dir, "compose.yaml"), stack, 0o644)); err != nil {
		return err
	}
	compose := func(args ...string) error {
		return homeCompose(ctx, dir, filepath.Join(dir, "compose.yaml"), filepath.Join(dir, ".env"), args...)
	}
	// The home's own parts go; their volumes stay, until a person deletes the copy. The edge is left
	// alone (see the receiver's finish).
	for _, c := range []string{"servera-home-door", "servera-server", "servera-storage", "servera-db"} {
		stop := 30
		if _, err := m.rt.docker.ContainerStop(ctx, c, client.ContainerStopOptions{Timeout: &stop}); err != nil && !errdefs.IsNotFound(err) {
			return err
		}
		if _, err := m.rt.docker.ContainerRemove(ctx, c, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			return err
		}
	}
	return errors.Join(compose("up", "-d", "--no-recreate", "servera-edge", "servera-buildkit"), compose("up", "-d", "--no-deps", "--force-recreate", "servera-agent"))
}

// ---- how it talks ---------------------------------------------------------------------------

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// again tries f until it works, the receiver refuses, or the time is up.
func (m *mover) again(ctx context.Context, long time.Duration, f func(context.Context) error) error {
	end := time.Now().Add(long)
	for wait := time.Second; ; wait = min(wait*2, 15*time.Second) {
		err := f(ctx)
		var no refusal
		if err == nil || errors.As(err, &no) || errors.Is(err, errMoveCancelled) || ctx.Err() != nil || time.Now().Add(wait).After(end) {
			return err
		}
		m.log.Warn("the line to the other server; trying again", "err", err)
		if pause(ctx, wait) != nil {
			return err
		}
	}
}

// patiently is a step of the preparation: nobody waits for it, so a cut line only makes it longer. It
// stops when the person cancels.
func (m *mover) patiently(ctx context.Context, detail string, percent int, f func(context.Context) error) error {
	if err := m.tell(ctx, protocol.HomeMoverReport{Step: stepPrepare, Detail: detail, Percent: percent}); err != nil {
		return err
	}
	sctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() {
		for pause(sctx, 3*time.Second) == nil {
			if _, err := m.post(sctx, protocol.HomeMoverReport{Step: stepPrepare}); errors.Is(err, errMoveCancelled) {
				stop(err)
			}
		}
	}()
	err := m.again(sctx, 12*time.Hour, f)
	if cause := context.Cause(sctx); errors.Is(cause, errMoveCancelled) {
		return cause
	}
	return err
}

// say reports how far a step is, at most once a second.
func (m *mover) say(ctx context.Context, detail string, percent int) {
	now := time.Now().Unix()
	if last := m.sent.Load(); now <= last || !m.sent.CompareAndSwap(last, now) {
		return
	}
	go func() {
		_, _ = m.post(ctx, protocol.HomeMoverReport{Step: stepPrepare, Detail: detail, Percent: percent})
	}()
}

// steadily is a step of the short stop: a line that is cut for a moment is waited for, one that stays
// cut ends the stop.
func (m *mover) steadily(ctx context.Context, f func(context.Context) error) error {
	return m.again(ctx, 90*time.Second, f)
}

// untilDone never gives up; it returns only when f worked, this server was made the home again, or this
// program is being stopped.
func (m *mover) untilDone(ctx context.Context, what string, f func(context.Context) error) error {
	for wait := time.Second; ; wait = min(wait*2, 10*time.Second) {
		fctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		err := f(fctx)
		cancel()
		if err == nil || errors.Is(err, errTaken) {
			return err
		}
		m.log.Warn(what+"; trying again", "err", err)
		if err := pause(ctx, wait); err != nil {
			return err
		}
	}
}

// call makes a request to the receiver.
func (m *mover) call(ctx context.Context, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, m.receiver+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.cfg.Token)
	resp, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return refusal{e.Error}
		}
		return fmt.Errorf("the other server answered %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

// send streams what write writes. A stream that does not move for a minute is given up: a cut line
// says nothing by itself for much longer.
func (m *mover) send(ctx context.Context, path string, out any, write func(io.Writer) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	pr, pw := io.Pipe()
	w := &moving{w: pw}
	w.last.Store(time.Now().UnixNano())
	wrote := make(chan error, 1)
	go func() {
		err := write(w)
		w.done.Store(true)
		pw.CloseWithError(err)
		wrote <- err
	}()
	go func() {
		for pause(ctx, 5*time.Second) == nil {
			if !w.done.Load() && time.Since(time.Unix(0, w.last.Load())) > time.Minute {
				cancel(errors.New("nothing went over for a minute"))
			}
		}
	}()
	err := m.call(ctx, http.MethodPut, path, pr, out)
	pr.CloseWithError(errors.New("the other server stopped listening"))
	werr := <-wrote
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		// What broke here breaks the stream, and the other end only says that it broke.
		var no refusal
		if errors.As(err, &no) && werr != nil && !strings.Contains(werr.Error(), "stopped listening") {
			return werr
		}
		return err
	}
	return werr
}

type moving struct {
	w    io.Writer
	last atomic.Int64
	done atomic.Bool
}

func (m *moving) Write(p []byte) (int, error) {
	n, err := m.w.Write(p)
	m.last.Store(time.Now().UnixNano())
	return n, err
}

// tell is report for steps that need no answer.
func (m *mover) tell(ctx context.Context, r protocol.HomeMoverReport) error {
	_, err := m.report(ctx, r)
	return err
}

// report tells the home how far the move is. The home may be restarting for a moment.
func (m *mover) report(ctx context.Context, r protocol.HomeMoverReport) (protocol.HomeMoverAnswer, error) {
	var a protocol.HomeMoverAnswer
	err := m.again(ctx, 3*time.Minute, func(ctx context.Context) error {
		var err error
		a, err = m.post(ctx, r)
		return err
	})
	return a, err
}

// post reaches the home on this machine, or after the move the new one through its door.
func (m *mover) post(ctx context.Context, r protocol.HomeMoverReport) (protocol.HomeMoverAnswer, error) {
	var a protocol.HomeMoverAnswer
	r.Attempt = m.cfg.Attempt
	b, _ := json.Marshal(r)
	base := "http://127.0.0.1:8080"
	if slices.Contains([]string{stepFollow, stepDone}, r.Step) {
		base = "http://" + m.door()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/home/move", bytes.NewReader(b))
	if err != nil {
		return a, err
	}
	req.Header.Set("Authorization", "Bearer "+m.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.http.Do(req)
	if err != nil {
		return a, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		if resp.StatusCode == http.StatusGone {
			return a, errMoveCancelled // this attempt is not known any more
		}
		return a, fmt.Errorf("Servera answered %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
		return a, err
	}
	if a.Cancelled {
		return a, errMoveCancelled
	}
	return a, nil
}

// leave removes this program's own container.
func (m *mover) leave() {
	_, _ = m.rt.docker.ContainerRemove(context.Background(), moverName, client.ContainerRemoveOptions{Force: true})
}

// startHomeProgram runs one end of the move from this agent's own image, on the host's network. It
// starts again with the machine until it removes itself.
func (r *Runtime) startHomeProgram(ctx context.Context, name, command, cfg, dir string) error {
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:  name,
		Image: r.agentImage,
		Config: &container.Config{
			Cmd:    []string{command},
			Env:    []string{"SERVERA_HOME=" + cfg},
			Labels: map[string]string{LabelManaged: "true", LabelKind: "system"},
		},
		HostConfig: &container.HostConfig{
			NetworkMode:   "host",
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyAlways},
			Binds: []string{"/var/run/docker.sock:/var/run/docker.sock", dir + ":" + dir, "/var/lib/servera:/var/lib/servera",
				homeDataVolume + ":" + homeMount},
			LogConfig: container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "10m", "max-file": "3"}},
		},
	})
	if err != nil {
		return err
	}
	_, err = r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{})
	return err
}
