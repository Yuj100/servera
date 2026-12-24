package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/words"
)

// The switch of a move from Dokploy (ADR 0125). It is the cutover of a move from Railway, but the data is
// read by a command that a person runs on Dokploy's server. Nothing stops there before that command runs:
// its script asks whether it may read, Servera then stops the apps through Dokploy's API, and the script waits
// for that. That it was fetched means nothing yet: sudo may still ask for a password.

// moveSwitch is a switch that waits for its command or copies with it. moveSends.mu guards it.
type moveSwitch struct {
	first []string // the script's lines that look at the apps while they still run
	halt  []string // those that see to it that the apps stopped
	send  *moveSend
	ran   bool      // the script runs, and asked whether it may read
	ready bool      // the apps were stopped: the script may read
	seen  time.Time // when something last came from the script
	ended error     // why it goes no further
	apps  movedApps // what becomes of the apps, for the script
}

// movedApps is what becomes of the apps that a switch stopped. Its script stays until that is clear, as it can
// start them where Servera cannot: with a key that may not, or a Dokploy that does not answer.
type movedApps int

const (
	appsStay  movedApps = iota // they stay stopped while the switch goes on
	appsStart                  // Servera starts them
	appsDone                   // nothing is left to do: they run, or the switch is done
	appsDown                   // Servera could not start all of them
)

var errMoveCancelled = errors.New("it was cancelled")

// copiedAll says whether each of them was copied, and the last time it was tried.
func (e *MigrationEnv) copiedAll(items []*moveItem) bool {
	return !slices.ContainsFunc(items, func(it *moveItem) bool {
		return !slices.ContainsFunc(e.Copies, func(c MigrationCopy) bool {
			return c.ServiceID == it.ms.ServiceID && c.Path == it.path && c.State == "done"
		})
	})
}

// begin has a switch wait for its command. One left over from before would write over what is written here
// after it.
func (m *moveSends) begin(env uuid.UUID, first, halt []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.switches == nil {
		m.switches = map[uuid.UUID]*moveSwitch{}
	}
	m.switches[env] = &moveSwitch{first: first, halt: halt}
}

// switchIn is the switch of an environment, nil for one without a command.
func (m *moveSends) switchIn(env uuid.UUID) *moveSwitch {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.switches[env]
}

// tell has the script of a switch know what becomes of the apps, and why it goes no further where it failed.
func (m *moveSends) tell(sw *moveSwitch, apps movedApps, why error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sw == nil {
		return
	}
	sw.apps = apps
	if sw.ended == nil {
		sw.ended = why
	}
}

// end stops a switch that has not changed DNS yet; it then puts back what it did.
func (m *moveSends) end(env uuid.UUID, why error) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	sw := m.switches[env]
	if sw == nil {
		return false
	}
	if sw.ended == nil {
		sw.ended = why
	}
	return true
}

// endedBy says why the switch of an environment goes no further, nil while it does.
func (m *moveSends) endedBy(env uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sw := m.switches[env]; sw != nil {
		return sw.ended
	}
	return nil
}

// waiting is the switch of an environment whose command has not run yet.
func (m *moveSends) waiting(env uuid.UUID) *moveSwitch {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sw := m.switches[env]; sw != nil && !sw.ran && sw.ended == nil {
		return sw
	}
	return nil
}

// switchOf finds the switch whose script has this token, the last one that was fetched, and says whether it
// still waits or copies.
func (m *moveSends) switchOf(token string) (sw *moveSwitch, copies bool) {
	is := func(sw *moveSwitch) bool { return sw.send != nil && isToken(token, sw.send.run) }
	for _, sw := range m.switches {
		if is(sw) {
			return sw, true
		}
	}
	if i := slices.IndexFunc(m.past, is); i >= 0 {
		return m.past[i], false
	}
	return nil, false
}

// GET /api/move/switch: whether the script may read: 202 not yet, 204 yes, 410 never, or no more. With the first
// one the switch goes on, and its script is not given out any more.
func (s *Server) moveSwitchReady(w http.ResponseWriter, r *http.Request) {
	s.sends.mu.Lock()
	sw, _ := s.sends.switchOf(bearer(r))
	goes, ready := sw != nil && sw.ended == nil && sw.apps == appsStay, false
	if goes {
		sw.ran, sw.send.begun, sw.seen, ready = true, true, time.Now(), sw.ready
	}
	s.sends.mu.Unlock()
	switch {
	case !goes:
		http.Error(w, "the switch ended in Servera, or a newer command took its place", http.StatusGone)
	case !ready:
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "not yet")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/move/switch: the script stops, and why, and asks what becomes of the apps: 202 Servera starts them,
// ask again; 204 nothing is left to do; 409 it could not. 410 is for a script that it does not know, as after a
// restart. After the last two the script starts them.
func (s *Server) moveSwitchStopped(w http.ResponseWriter, r *http.Request) {
	said, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 2000))
	s.sends.mu.Lock()
	defer s.sends.mu.Unlock()
	sw, copies := s.sends.switchOf(bearer(r))
	switch {
	case sw == nil:
		http.Error(w, "Servera does not know this switch any more", http.StatusGone)
	case sw.apps == appsDown:
		http.Error(w, "Servera could not start all of the apps", http.StatusConflict)
	case sw.apps == appsStart || copies && sw.ran:
		if sw.ended == nil {
			why := strings.Join(strings.Fields(storable(string(said))), " ")
			sw.ended = errors.New(words.Cut(cmp.Or(why, "the command on Dokploy's server was stopped"), 600))
		}
		w.WriteHeader(http.StatusAccepted)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// awaitSwitch looks at the switch every second until done says so.
func (j *cutoverJob) awaitSwitch(ctx context.Context, done func(sw *moveSwitch) (bool, error)) error {
	for {
		j.s.sends.mu.Lock()
		sw := j.s.sends.switches[j.envID]
		err := errMoveCancelled
		ok := false
		if sw != nil {
			// What a copy failed of says more than that the script ended.
			if ok, err = done(sw); err == nil {
				err = sw.ended
			}
		}
		j.s.sends.mu.Unlock()
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the copy took longer than %s", plural(int(moveSwitchLimit.Hours()), "hour"))
		case <-time.After(moveSwitchLook):
		}
	}
}

var (
	// moveSwitchLook is how often a switch looks at how far its command is.
	moveSwitchLook = time.Second
	// moveSwitchQuiet is how long nothing may come of its script, which says three times a minute that it
	// is there: the apps are down meanwhile.
	moveSwitchQuiet = 5 * time.Minute
	// moveSwitchLimit is how long a switch may take from when its command runs until all the data is in place.
	// One load alone may take six hours.
	moveSwitchLimit = 12 * time.Hour
)

// awaitCommand waits until the person has run the command. Nothing has stopped yet, so a new command makes it
// wait for another hour.
func (j *cutoverJob) awaitCommand() error {
	until := time.Now().Add(moveCommandTTL)
	return j.awaitSwitch(context.Background(), func(sw *moveSwitch) (bool, error) {
		if sw.send != nil && sw.send.expires.After(until) {
			until = sw.send.expires
		}
		if !sw.ran && time.Now().After(until) {
			return false, errors.New("the command was not run within the hour")
		}
		return sw.ran, nil
	})
}

// awaitCopies lets the script read, and waits until all it sends is in place.
func (j *cutoverJob) awaitCopies(ctx context.Context) error {
	return j.awaitSwitch(ctx, func(sw *moveSwitch) (bool, error) {
		sw.ready = true
		arrived, placed := true, true
		for _, it := range sw.send.items {
			// Without its lock, which is held for as long as a piece takes to arrive.
			arrived, placed = arrived && it.ended.Load(), placed && it.finished.Load()
			if it.finished.Load() && it.err != nil {
				return false, fmt.Errorf("could not copy %s (%w)", it.name(), it.err)
			}
		}
		if !arrived && time.Since(sw.seen) > moveSwitchQuiet {
			return false, errors.New("nothing more came from Dokploy's server")
		}
		return placed, nil
	})
}

// endCommand ends the command of a switch, and what it is still sending.
func (j *cutoverJob) endCommand() {
	if j.c != nil {
		return
	}
	j.s.failReceiving(j.s.sends.drop(j.projectID, j.envID), "The switch ended")
	j.s.forgetCommand(j.projectID, j.envID, nil)
}

// dokployApp names the application or the stack on Dokploy that a service is, or is in: "application:<id>" or
// "compose:<id>".
func dokployApp(ms MigrationService) string {
	if id, _, ok := strings.Cut(ms.SourceID, "/"); ok {
		return "compose:" + id
	}
	return "application:" + ms.SourceID
}

// pauseDokploy stops the environment's apps on Dokploy, recording each one so it can be started again.
// Stopping a stack there stops its databases too, which the copy still needs: with a command, its script
// stops the stack's apps instead.
func (j *cutoverJob) pauseDokploy(ctx context.Context, env MigrationEnv, command bool) (int, error) {
	runs, err := j.d.running(ctx, &env, env.Cutover.Stopped)
	if err != nil {
		return 0, err
	}
	// The stacks last: a key that is refused at an application has stopped nothing of them.
	services := slices.DeleteFunc(slices.Clone(env.Services), func(ms MigrationService) bool { return ms.Kind != "app" || runs[dokployApp(ms)] == "" })
	slices.SortStableFunc(services, func(a, b MigrationService) int { return strings.Compare(dokployApp(a), dokployApp(b)) })
	done := map[string]bool{}
	for n, ms := range services {
		app := runs[dokployApp(ms)]
		if err := j.s.sends.endedBy(j.envID); err != nil {
			return n, err
		}
		if done[app] {
			continue
		}
		done[app] = true
		// Before it stops: one that stopped without an answer is started again too.
		before := slices.Contains(env.Cutover.Stopped, app)
		if !before && j.update(func(co *Cutover) { co.Stopped = append(co.Stopped, app) }) != nil {
			j.forget(app)
			return n, fmt.Errorf("could not write down that %s stops, so it was not stopped", ms.Name)
		}
		if command && !strings.HasPrefix(app, "application:") {
			continue
		}
		if err := j.d.stop(ctx, app); err != nil {
			if errors.Is(err, errDokployDeploy) && !before {
				j.forget(app)
			}
			return n, fmt.Errorf("could not stop %s on Dokploy: %w", ms.Name, err)
		}
	}
	return len(services), nil
}

// forget takes back that an app is being stopped.
func (j *cutoverJob) forget(app string) {
	_ = j.update(func(co *Cutover) { co.Stopped = removeString(co.Stopped, app) })
}

// one reads an application or a stack.
func (c *dokployClient) one(ctx context.Context, app string, into any) error {
	kind, id := dokployKind(app)
	return c.get(ctx, kind+".one", url.Values{kind + "Id": {id}}, into)
}

// dokployKind is what the API calls an app that was recorded, and its ID.
func dokployKind(app string) (kind, id string) {
	kind, id, _ = strings.Cut(app, ":")
	if kind == "stack" {
		kind = "compose"
	}
	return kind, id
}

// running reads which of the environment's apps run on Dokploy, and what each is recorded as once it is
// stopped: as itself, or "stack:<id>" for a stack of a Swarm, which starts otherwise. One that was stopped there
// is left out, so that putting everything back does not start it, but not one that an earlier switch stopped.
func (c *dokployClient) running(ctx context.Context, env *MigrationEnv, stopped []string) (map[string]string, error) {
	runs, asked := map[string]string{}, map[string]bool{}
	for _, ms := range env.Services {
		app := dokployApp(ms)
		if ms.Kind != "app" || asked[app] {
			continue
		}
		asked[app] = true
		var sv dkService
		if err := c.one(ctx, app, &sv); err != nil {
			if isGone(err) { // deleted there since
				continue
			}
			return nil, unread(ms.Name, err)
		}
		if sv.global { // also one that shows as stopped there: it may run all the same
			return nil, validationError{fmt.Errorf("%s has the Swarm mode Global, which Dokploy cannot stop: it would say so and leave it running. Set it to Replicated there and deploy it, or switch without pausing the apps", ms.Name)}
		}
		as := app
		if sv.ComposeType == "stack" {
			as = strings.Replace(app, "compose:", "stack:", 1)
		}
		if sv.ApplicationStatus != "idle" && sv.ComposeStatus != "idle" || slices.Contains(stopped, as) {
			runs[app] = as
		}
	}
	return runs, nil
}

// unread says that an app could not be read there. A key may see some of a project's apps and not others.
func unread(name string, err error) error {
	if de := (dokployError{}); errors.As(err, &de) && de.closed {
		return validationError{fmt.Errorf("this API key has no access to %s on Dokploy", name)}
	}
	return validationError{fmt.Errorf("could not read %s on Dokploy: %w", name, err)}
}

var errDokployDeploy = validationError{errors.New("this API key may not stop and start apps there")}

func (c *dokployClient) do(ctx context.Context, procedure string, in map[string]string) error {
	err := c.post(ctx, procedure, in)
	if de := (dokployError{}); errors.As(err, &de) && de.refused() {
		return errDokployDeploy
	}
	return err
}

func (c *dokployClient) stop(ctx context.Context, app string) error {
	kind, id := dokployKind(app)
	return c.do(ctx, kind+".stop", map[string]string{kind + "Id": id})
}

// start starts what was stopped, unless it was deleted there since. Dokploy's own start gives an application
// one replica, and does nothing for a stack of a Swarm: those are set up again from what Dokploy has, without a
// build. One without a service in Docker never had a deployment that worked: there is nothing to start.
func (c *dokployClient) start(ctx context.Context, app string) error {
	var sv dkService
	if err := c.one(ctx, app, &sv); isGone(err) {
		return nil
	} else if err != nil {
		return err
	}
	kind, id := dokployKind(app)
	var err error
	switch {
	case strings.HasPrefix(app, "stack:"):
		return c.redeployStack(ctx, app, id)
	case kind == "application" && (sv.Replicas > 1 || sv.swarm):
		err = c.do(ctx, "application.reload", map[string]string{"applicationId": id, "appName": sv.AppName})
	default:
		err = c.do(ctx, kind+".start", map[string]string{kind + "Id": id})
	}
	if de := (dokployError{}); errors.As(err, &de) && sv.AppName != "" && strings.Contains(de.said, "service "+sv.AppName+" not found") {
		return nil
	}
	return err
}

// stackDeploys is how long Dokploy may take to deploy a stack again: other deployments there go first, also
// those of the other stacks of the switch.
const stackDeploys = 30 * time.Minute

// redeployStack waits until a new deployment has ended: Dokploy answers once it has queued it.
func (c *dokployClient) redeployStack(ctx context.Context, app, id string) error {
	type deployment struct {
		ID     string `json:"deploymentId"`
		Status string `json:"status"`
	}
	type deployments struct {
		Deployments []deployment `json:"deployments"`
	}
	var before deployments
	if err := c.one(ctx, app, &before); err != nil {
		return err
	}
	if err := c.do(ctx, "compose.redeploy", map[string]string{"composeId": id}); err != nil {
		return err
	}
	for until := time.Now().Add(stackDeploys); time.Now().Before(until); time.Sleep(moveSwitchLook) {
		var now deployments
		if err := c.one(ctx, app, &now); err != nil {
			if de := (dokployError{}); errors.As(err, &de) && (de.passes() || de.fails()) { // it is queued: asked again, it would be twice
				continue
			}
			if isGone(err) {
				return nil
			}
			return err
		}
		for _, d := range now.Deployments {
			if d.Status == "running" || slices.ContainsFunc(before.Deployments, func(b deployment) bool { return b.ID == d.ID }) {
				continue
			}
			if d.Status != "done" {
				return errors.New("its deployment there failed")
			}
			return nil
		}
	}
	return errors.New("Dokploy has not deployed it yet")
}

// checkKey asks for the project with the key, before anything depends on it.
func (c *dokployClient) checkKey(ctx context.Context, projectID string) (pr dkProject, err error) {
	return pr, c.get(ctx, "project.one", url.Values{"projectId": {projectID}}, &pr)
}

// others names the apps of an environment there that were not imported and run: a switch does not stop them.
func (pr dkProject) others(env *MigrationEnv) (names []string) {
	for _, e := range pr.Environments {
		if e.EnvironmentID != env.SourceID {
			continue
		}
		for _, r := range slices.Concat(e.Applications, e.Compose) {
			if r.ApplicationStatus != "idle" && r.ComposeStatus != "idle" && !slices.ContainsFunc(env.Services, func(ms MigrationService) bool {
				id, _, _ := strings.Cut(ms.SourceID, "/")
				return id == r.id()
			}) {
				names = append(names, r.Name)
			}
		}
	}
	return names
}

// haltLines are the script's lines for the apps of an environment: first, which look at each while everything
// still runs, and halt, which stop those that run, or see that they stopped.
func haltLines(env *MigrationEnv, runs map[string]string) (first, halt []string) {
	for _, ms := range env.Services {
		if ms.Kind != "app" || ms.Container == "" {
			continue
		}
		app, service, _ := strings.Cut(ms.Container, "/")
		line := func(do string) string { return compose.ShellJoin([]string{do, ms.Name, app, service}) }
		if runs[dokployApp(ms)] == "" {
			first = append(first, line("idle"))
			continue
		}
		first, halt = append(first, line("app")), append(halt, line("halt"))
	}
	return first, halt
}
