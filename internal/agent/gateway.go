package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/words"
)

// The function gateway (ADR 0067, phase 2). For each serverless function whose home is this server,
// the agent listens on its own address on the function's network, at the port the planner gave the
// function; the edge and the function's private name point there. Every request goes through it,
// so it knows what each instance is doing: it holds a request while an instance starts, starts more
// up to the function's maximum when every running one is busy, pauses an instance nobody called for
// a while and stops it later. Instances are the function's workload, as the desired state describes
// it, under replica numbers the gateway picks.

const (
	gwStartTimeout   = 60 * time.Second
	gwStartBackoff   = 10 * time.Second // after an instance failed to start
	gwQueuePerSlot   = 100              // requests that may wait, per instance the function may have
	gwRecent         = 50
	gwIdleTick       = time.Second
	gwSettle         = 20 * time.Second // an instance that just started runs at least this long
	instanceStopped  = "stopped"
	instanceStarting = "starting"
	instanceRunning  = "running"
	instancePaused   = "paused"
)

var (
	errGatewayFull     = errors.New("too many requests are waiting for this function")
	errGatewayStarting = errors.New("the function could not start")
)

type gateway struct {
	rt  *Runtime
	log *slog.Logger

	mu  sync.Mutex
	fns map[string]*gwFunc // by "<service id>/<environment id>"
}

type gwFunc struct {
	key string
	gw  *gateway

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced whenever an instance's state or load changes
	tmpl     protocol.Workload
	spec     protocol.Serverless
	insts    []*gwInstance
	addr     string // ip:port the listener is on
	srv      *http.Server
	queued   int
	lastReq  time.Time
	startErr error
	failedAt time.Time

	requests, errors, coldStarts int64
	recent                       []protocol.Invocation
}

type gwInstance struct {
	replica  int
	name     string
	ip       string
	state    string
	inflight int
	shells   int // terminals and commands a person has open in it
	lastUsed time.Time
	since    time.Time // when it last started answering
	// stoppedByGateway: the gateway removed its container as idle; the reconcile loop leaves it.
	stoppedByGateway bool
}

// busy: a request is on its way through it, or somebody has a shell open in it.
func (in *gwInstance) busy() bool { return in.inflight > 0 || in.shells > 0 }

// hold keeps an instance awake while a person works in it; the function it returns lets go. A shell in
// a paused container answers nothing, and says nothing either. A container the gateway does not run
// needs no hold.
func (g *gateway) hold(name string) (release func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, f := range g.fns {
		f.mu.Lock()
		for _, in := range f.insts {
			if in.name == name {
				in.shells++
				f.mu.Unlock()
				return func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					in.shells--
					in.lastUsed = time.Now()
				}
			}
		}
		f.mu.Unlock()
	}
	return func() {}
}

func newGateway(rt *Runtime, log *slog.Logger) *gateway {
	g := &gateway{rt: rt, log: log, fns: map[string]*gwFunc{}}
	return g
}

// replicaName is the container name of a function's instance n, from its first one's name.
func replicaName(first string, n int) string {
	return strings.TrimSuffix(first, "-0") + "-" + strconv.Itoa(n)
}

func (f *gwFunc) notify() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// sync makes the gateway match the desired state's serverless functions: new ones get a listener,
// a new deployment's template replaces the old one, and functions no longer here are closed.
func (g *gateway) sync(ctx context.Context, ds protocol.DesiredState) {
	want := newestFunctions(ds, func(protocol.Workload) bool { return true })
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, f := range g.fns {
		if _, ok := want[key]; !ok {
			f.close()
			delete(g.fns, key)
		}
	}
	for key, w := range want {
		f := g.fns[key]
		if f == nil {
			f = &gwFunc{key: key, gw: g, changed: make(chan struct{})}
			g.fns[key] = f
		}
		f.update(ctx, w, nil)
	}
}

// resume takes up the functions that ran before this agent started, with the instances they have. A
// deployment without one yet is left to sync: until it has, the one before it answers. Where none has
// one, the function sleeps, and its newest deployment is waited for.
func (g *gateway) resume(ctx context.Context, ds protocol.DesiredState, existing map[string]container.Summary) {
	runs := newestFunctions(ds, func(protocol.Workload) bool { return true })
	maps.Copy(runs, newestFunctions(ds, func(w protocol.Workload) bool {
		for n := range max(w.Function.Serverless.MaxInstances, 1) {
			if _, ok := existing[replicaName(w.Name, n)]; ok {
				return true
			}
		}
		return false
	}))
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, w := range runs {
		if g.fns[key] == nil {
			f := &gwFunc{key: key, gw: g, changed: make(chan struct{})}
			g.fns[key] = f
			f.update(ctx, w, existing)
		}
	}
}

// newestFunctions are the serverless functions among the workloads that take() accepts, by their key.
func newestFunctions(ds protocol.DesiredState, take func(protocol.Workload) bool) map[string]protocol.Workload {
	want := map[string]protocol.Workload{}
	for _, w := range ds.Workloads {
		if w.Function == nil || w.Function.Serverless == nil || w.Replica != 0 || !take(w) {
			continue
		}
		// While a deploy overlaps, the old deployment's workload is desired too: the gateway runs
		// the newest one (deployment ids sort by time).
		key := w.ServiceID + "/" + w.EnvironmentID
		if cur, ok := want[key]; !ok || w.DeploymentID > cur.DeploymentID {
			want[key] = w
		}
	}
	return want
}

// update takes the function's current workload as its template. A new deployment starts over: its
// first instance is the one the reconcile loop creates for the deployment; the old deployment's
// instances go with their deployment. existing are the containers an agent that has just started finds:
// the function's other instances among them are its own too.
func (f *gwFunc) update(ctx context.Context, w protocol.Workload, existing map[string]container.Summary) {
	f.mu.Lock()
	spec := *w.Function.Serverless
	newDeployment := f.tmpl.DeploymentID != w.DeploymentID || f.tmpl.ConfigHash != w.ConfigHash
	f.tmpl, f.spec = w, spec
	if newDeployment {
		f.insts = nil
		f.startErr, f.failedAt = nil, time.Time{}
	}
	maxN := max(spec.MaxInstances, 1)
	for len(f.insts) < maxN {
		n := len(f.insts)
		f.insts = append(f.insts, &gwInstance{replica: n, name: replicaName(w.Name, n), state: instanceStopped})
	}
	var adopted []*gwInstance
	if newDeployment {
		// The deployment starts its first instance; it counts as running once it answers.
		for _, in := range f.insts {
			if _, ok := existing[in.name]; ok || in.replica == 0 {
				in.state, in.lastUsed = instanceStarting, time.Now()
				adopted = append(adopted, in)
			}
		}
	}
	addr := ""
	if ip := f.gw.rt.selfIP(ctx, w.Network); ip != "" {
		addr = net.JoinHostPort(ip, strconv.Itoa(spec.GatewayPort))
	}
	listening := f.srv != nil && f.addr == addr
	f.notify()
	f.mu.Unlock()
	for _, in := range adopted {
		go f.adopt(w, in)
	}
	if !listening && addr != "" {
		f.listen(addr)
	}
}

// adopt waits for an instance the gateway did not start itself, the deployment's first one or one from
// before the agent restarted, and marks it running when it answers. A paused one stays paused: it takes
// connections, which is the kernel's doing, and answers none of them.
func (f *gwFunc) adopt(w protocol.Workload, in *gwInstance) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	state := instancePaused
	ip := f.gw.rt.pausedIP(ctx, in.name, w.Network)
	var err error
	if ip == "" {
		state = instanceRunning
		ip, err = f.gw.rt.waitAnswering(ctx, in.name, w.Network, w.Function.Serverless.AppPort)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.state != instanceStarting {
		return
	}
	if err != nil {
		in.state = instanceStopped
	} else {
		in.state, in.ip, in.lastUsed, in.since = state, ip, time.Now(), time.Now()
	}
	f.notify()
}

func (f *gwFunc) listen(addr string) {
	f.mu.Lock()
	if f.srv != nil {
		_ = f.srv.Close()
		f.srv = nil
	}
	f.mu.Unlock()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		f.gw.log.Warn("function gateway: listen", "function", f.key, "addr", addr, "err", err)
		return
	}
	srv := &http.Server{Handler: http.HandlerFunc(f.serve), ReadHeaderTimeout: 30 * time.Second}
	f.mu.Lock()
	f.srv, f.addr = srv, addr
	f.mu.Unlock()
	go func() { _ = srv.Serve(ln) }()
}

func (f *gwFunc) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.srv != nil {
		_ = f.srv.Close()
		f.srv = nil
	}
	f.notify()
}

// acquire returns an instance with room for one more request, starting or resuming one when
// none has room, and waiting when the function is at its maximum.
func (f *gwFunc) acquire(ctx context.Context) (*gwInstance, bool, error) {
	f.mu.Lock()
	waiting := false
	defer func() {
		if waiting {
			f.queued--
		}
		f.mu.Unlock()
	}()
	cold := false
	for {
		conc := max(f.spec.Concurrency, 1)
		var best *gwInstance
		for _, in := range f.insts {
			if in.state == instanceRunning && in.inflight < conc && (best == nil || in.inflight < best.inflight) {
				best = in
			}
		}
		if best != nil {
			best.inflight++
			best.lastUsed = time.Now()
			f.lastReq = best.lastUsed
			f.notify()
			return best, cold, nil
		}
		// A paused instance resumes at once.
		if p := f.first(instancePaused); p != nil {
			p.state = instanceStarting
			f.mu.Unlock()
			err := f.gw.rt.unpause(ctx, p.name)
			f.mu.Lock()
			if err != nil {
				p.state = instanceStopped
			} else {
				p.state, p.lastUsed = instanceRunning, time.Now()
			}
			f.notify()
			continue
		}
		// One more instance when none has room, one start at a time: a burst waits for the instance
		// that is starting, and starts the next only once that one is full too.
		starting := f.count(instanceStarting)
		if s := f.first(instanceStopped); s != nil && starting == 0 {
			if !f.failedAt.IsZero() && time.Since(f.failedAt) < gwStartBackoff {
				if f.count(instanceRunning) == 0 && starting == 0 {
					return nil, false, fmt.Errorf("%w: %v", errGatewayStarting, f.startErr)
				}
			} else {
				s.state = instanceStarting
				tmpl := f.tmpl
				f.mu.Unlock()
				ip, err := f.gw.rt.startInstance(ctx, tmpl, s.replica, f.spec.AppPort)
				f.mu.Lock()
				if f.tmpl.DeploymentID != tmpl.DeploymentID {
					continue // a new deployment came meanwhile
				}
				if err != nil {
					s.state = instanceStopped
					f.startErr, f.failedAt = err, time.Now()
					f.gw.log.Warn("function gateway: start", "function", f.key, "instance", s.name, "err", err)
				} else {
					s.state, s.ip, s.lastUsed, s.since, s.stoppedByGateway = instanceRunning, ip, time.Now(), time.Now(), false
					f.coldStarts++
					cold = true
				}
				f.notify()
				continue
			}
		}
		if !waiting {
			if f.queued >= gwQueuePerSlot*max(f.spec.MaxInstances, 1) {
				return nil, false, errGatewayFull
			}
			f.queued++
			waiting = true
		}
		ch := f.changed
		f.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			f.mu.Lock()
			return nil, false, ctx.Err()
		}
		f.mu.Lock()
	}
}

func (f *gwFunc) release(in *gwInstance) {
	f.mu.Lock()
	in.inflight--
	in.lastUsed = time.Now()
	f.notify()
	f.mu.Unlock()
}

func (f *gwFunc) first(state string) *gwInstance {
	for _, in := range f.insts {
		if in.state == state {
			return in
		}
	}
	return nil
}

func (f *gwFunc) count(state string) int {
	n := 0
	for _, in := range f.insts {
		if in.state == state {
			n++
		}
	}
	return n
}

// serve passes one request to an instance.
func (f *gwFunc) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	timeout := time.Duration(max(f.spec.TimeoutSeconds, 1)) * time.Second
	port := f.spec.AppPort
	f.mu.Unlock()
	start := time.Now()
	// Starting an instance gets its own time; the request's timeout begins once it is passed on.
	actx, cancel := context.WithTimeout(r.Context(), gwStartTimeout)
	in, cold, err := f.acquire(actx)
	cancel()
	rec := &statusRecorder{ResponseWriter: w}
	if err != nil {
		switch {
		case errors.Is(err, errGatewayFull):
			http.Error(w, "Too many requests are waiting for this function.", http.StatusServiceUnavailable)
		case errors.Is(err, errGatewayStarting):
			// Why is the dashboard's and the logs' to say, not every visitor's.
			http.Error(w, "The function could not start.", http.StatusBadGateway)
		default:
			http.Error(w, "The function did not start in time.", http.StatusGatewayTimeout)
		}
		f.record(r, 0, time.Since(start), false, -1)
		return
	}
	defer f.release(in)
	target := net.JoinHostPort(in.ip, strconv.Itoa(port))
	ctx, cancelReq := context.WithTimeout(r.Context(), timeout)
	defer cancelReq()
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", target
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			// The edge already set these for a public request; keep what it said.
			for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host"} {
				if v := pr.In.Header.Get(h); v != "" {
					pr.Out.Header.Set(h, v)
				}
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				http.Error(w, "The function did not answer in time.", http.StatusGatewayTimeout)
				return
			}
			http.Error(w, "The function did not answer.", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(rec, r.WithContext(ctx))
	f.record(r, rec.code(), time.Since(start), cold, in.replica)
}

func (f *gwFunc) record(r *http.Request, status int, d time.Duration, cold bool, instance int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if status == 0 || status >= 500 {
		f.errors++
	}
	inv := protocol.Invocation{At: time.Now().UnixMilli(), Method: r.Method, Path: truncatePath(r.URL.RequestURI()),
		Status: status, DurationMS: d.Milliseconds(), Cold: cold, Instance: instance}
	f.recent = append([]protocol.Invocation{inv}, f.recent...)
	if len(f.recent) > gwRecent {
		f.recent = f.recent[:gwRecent]
	}
}

func truncatePath(p string) string {
	return words.Cut(p, 200)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if fl, ok := s.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusRecorder) code() int { return s.status }

// idle pauses instances nobody called for the function's pause time, and stops paused ones after
// its stop time; the first MinInstances keep running.
func (g *gateway) idle(ctx context.Context) {
	t := time.NewTicker(gwIdleTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g.mu.Lock()
		fns := make([]*gwFunc, 0, len(g.fns))
		for _, f := range g.fns {
			fns = append(fns, f)
		}
		g.mu.Unlock()
		for _, f := range fns {
			f.idleOnce(ctx)
		}
	}
}

func (f *gwFunc) idleOnce(ctx context.Context) {
	f.mu.Lock()
	type act struct {
		in    *gwInstance
		pause bool
	}
	var acts []act
	keep := f.spec.MinInstances
	now := time.Now()
	for _, in := range f.insts {
		if keep > 0 && (in.state == instanceRunning || in.state == instanceStarting) {
			keep--
			continue
		}
		idle := now.Sub(in.lastUsed)
		if in.state == instanceRunning && now.Sub(in.since) < gwSettle {
			continue // just started: its deployment is told it runs before it may idle
		}
		switch {
		case in.state == instanceRunning && !in.busy() && f.spec.PauseAfter > 0 && idle >= time.Duration(f.spec.PauseAfter)*time.Second:
			in.state = instanceStarting // busy changing; acquire waits
			acts = append(acts, act{in, true})
		case (in.state == instancePaused || in.state == instanceRunning && !in.busy() && f.spec.PauseAfter <= 0) &&
			idle >= time.Duration(max(f.spec.StopAfter, f.spec.PauseAfter))*time.Second:
			in.state = instanceStarting
			acts = append(acts, act{in, false})
		}
	}
	f.mu.Unlock()
	for _, a := range acts {
		var err error
		if a.pause {
			err = f.gw.rt.pause(ctx, a.in.name)
		} else {
			err = f.gw.rt.stopInstance(ctx, a.in.name)
		}
		f.mu.Lock()
		switch {
		case err != nil:
			f.gw.log.Warn("function gateway: idle", "instance", a.in.name, "err", err)
			a.in.state = instanceRunning
		case a.pause:
			a.in.state = instancePaused
		default:
			a.in.state, a.in.ip, a.in.stoppedByGateway = instanceStopped, "", true
		}
		f.notify()
		f.mu.Unlock()
	}
}

// leavesStopped reports whether the reconcile loop must not create this workload: the gateway
// stopped it as idle and starts it again on demand.
func (g *gateway) leavesStopped(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, f := range g.fns {
		f.mu.Lock()
		for _, in := range f.insts {
			if in.name == name && in.stoppedByGateway {
				f.mu.Unlock()
				return true
			}
		}
		f.mu.Unlock()
	}
	return false
}

// owns reports whether a container is one of the instances the gateway added; the reconcile loop
// leaves it.
func (g *gateway) owns(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, f := range g.fns {
		f.mu.Lock()
		for _, in := range f.insts {
			if in.name == name && in.replica > 0 {
				f.mu.Unlock()
				return true
			}
		}
		f.mu.Unlock()
	}
	return false
}

// state is an instance's state as the gateway sees it, "" for a container it does not run.
func (g *gateway) state(name string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, f := range g.fns {
		f.mu.Lock()
		for _, in := range f.insts {
			if in.name == name {
				st := in.state
				f.mu.Unlock()
				return st
			}
		}
		f.mu.Unlock()
	}
	return ""
}

// front is where the gateway takes the requests of the function an instance belongs to, "" for a
// container it does not run.
func (g *gateway) front(instance string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, f := range g.fns {
		f.mu.Lock()
		for _, in := range f.insts {
			if in.name == instance && f.srv != nil {
				addr := f.addr
				f.mu.Unlock()
				return addr
			}
		}
		f.mu.Unlock()
	}
	return ""
}

// statuses reports every function the gateway fronts.
func (g *gateway) statuses() []protocol.FunctionStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []protocol.FunctionStatus{}
	keys := make([]string, 0, len(g.fns))
	for k := range g.fns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := g.fns[k]
		svc, env, _ := strings.Cut(k, "/")
		f.mu.Lock()
		st := protocol.FunctionStatus{ServiceID: svc, EnvironmentID: env, DeploymentID: f.tmpl.DeploymentID, Queued: f.queued, LastError: f.lastError(),
			Requests: f.requests, Errors: f.errors, ColdStarts: f.coldStarts, Recent: append([]protocol.Invocation(nil), f.recent...)}
		if !f.lastReq.IsZero() {
			st.LastRequest = f.lastReq.Unix()
		}
		for _, in := range f.insts {
			st.InFlight += in.inflight
			switch in.state {
			case instanceRunning:
				st.Running++
			case instancePaused:
				st.Paused++
			case instanceStarting:
				st.Starting++
			}
		}
		f.mu.Unlock()
		out = append(out, st)
	}
	return out
}

// ---- the runtime's side ---------------------------------------------------------------------------

// selfIP is this agent's address on a network, "" until it is joined.
func (r *Runtime) selfIP(ctx context.Context, network string) string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return r.runningIP(ctx, h, network)
}

// startInstance runs a function's instance n and returns its address once it answers.
func (r *Runtime) startInstance(ctx context.Context, tmpl protocol.Workload, n, port int) (string, error) {
	w := tmpl
	w.Replica, w.Name = n, replicaName(tmpl.Name, n)
	if ip := r.runningIP(ctx, w.Name, w.Network); ip == "" {
		_, _ = r.docker.ContainerRemove(ctx, w.Name, client.ContainerRemoveOptions{Force: true})
		if err := r.createWorkload(ctx, w); err != nil {
			return "", err
		}
	} else if r.pausedIP(ctx, w.Name, w.Network) != "" {
		if err := r.unpause(ctx, w.Name); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, gwStartTimeout)
	defer cancel()
	return r.waitAnswering(ctx, w.Name, w.Network, port)
}

// waitAnswering waits until a container runs and accepts connections on the port, and returns its
// address.
func (r *Runtime) waitAnswering(ctx context.Context, name, network string, port int) (string, error) {
	for {
		insp, err := r.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
		if err == nil && insp.Container.State != nil {
			st := insp.Container.State
			// A crash while starting ends the wait at once, whatever Docker would do next.
			if st.Restarting || !st.Running && st.Status != "created" {
				return "", fmt.Errorf("it exited with code %d while starting%s", st.ExitCode, r.lastLines(ctx, name))
			}
			if ip := r.runningIP(ctx, name, network); ip != "" {
				if c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), 500*time.Millisecond); err == nil {
					_ = c.Close()
					return ip, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", errors.New("it did not answer in time")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// pausedIP is a paused container's address on a network, else "".
func (r *Runtime) pausedIP(ctx context.Context, name, network string) string {
	insp, err := r.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil || insp.Container.State == nil || !insp.Container.State.Paused {
		return ""
	}
	return r.runningIP(ctx, name, network)
}

func (r *Runtime) pause(ctx context.Context, name string) error {
	_, err := r.docker.ContainerPause(ctx, name, client.ContainerPauseOptions{})
	return err
}

func (r *Runtime) unpause(ctx context.Context, name string) error {
	_, err := r.docker.ContainerUnpause(ctx, name, client.ContainerUnpauseOptions{})
	return err
}

// stopInstance removes an idle instance's container; the gateway runs it again on demand.
func (r *Runtime) stopInstance(ctx context.Context, name string) error {
	_, _ = r.docker.ContainerUnpause(ctx, name, client.ContainerUnpauseOptions{})
	if err := r.removeContainer(ctx, name, 10); err != nil {
		return err
	}
	r.dropHealth(name)
	return nil
}

// selfAddrs is this agent's address on each environment network it is joined to.
func (r *Runtime) selfAddrs(ctx context.Context) map[string]string {
	h, err := os.Hostname()
	if err != nil {
		return nil
	}
	insp, err := r.docker.ContainerInspect(ctx, h, client.ContainerInspectOptions{})
	if err != nil || insp.Container.NetworkSettings == nil {
		return nil
	}
	out := map[string]string{}
	for name, ep := range insp.Container.NetworkSettings.Networks {
		if strings.HasPrefix(name, "servera-env-") && ep != nil && ep.IPAddress.IsValid() {
			out[name] = ep.IPAddress.String()
		}
	}
	return out
}

// lastError is why the latest start failed, while that is recent.
func (f *gwFunc) lastError() string {
	if f.startErr == nil || time.Since(f.failedAt) > 10*time.Minute {
		return ""
	}
	return f.startErr.Error()
}

// lastLines is the end of a container's output, for the reason a start failed.
func (r *Runtime) lastLines(ctx context.Context, name string) string {
	rc, err := r.docker.ContainerLogs(ctx, name, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: "5"})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var b strings.Builder
	_, _ = stdcopy.StdCopy(&b, &b, io.LimitReader(rc, 4096))
	out := strings.TrimSpace(b.String())
	if out == "" {
		return ""
	}
	return ": " + strings.ReplaceAll(out, "\n", " | ")
}
