package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/pagecheck"
	"github.com/servera-build/servera/internal/protocol"
)

// The first visitor of every deploy is Servera (ADR 0105). Between "healthy" and "live" it opens the
// pages people open, on the new version and on the one that serves, and compares. When a page that
// worked is broken, or a secret can be read by everybody, the deployment is not switched: it ends as
// failed, and visitors keep the version they had. A check that cannot be made never holds a deploy.

// How a check ended.
const (
	checkPassed  = "passed"
	checkHeld    = "held"
	checkBroken  = "broken" // what would be held, in a pull request's preview
	checkSkipped = "skipped"
)

// DeploymentCheck is what the first visit saw, saved with the deployment as it is sent.
type DeploymentCheck struct {
	Result string        `json:"result" enum:"passed,held,broken,skipped" description:"held: something is broken, and the deployment was not switched. broken: the same in a pull request's preview, which goes live all the same. skipped: it could not be checked, or was deployed without the check."`
	Why    string        `json:"why,omitempty" description:"Why it was skipped, in one sentence."`
	Pages  []CheckedPage `json:"pages" nullable:"false"`
	Leaks  []CheckedLeak `json:"leaks,omitempty" description:"Secrets that everybody could read."`
	At     time.Time     `json:"at"`
}

// CheckedPage is one page on both versions.
type CheckedPage struct {
	Host   string   `json:"host,omitempty" description:"Set when the page is not at the service's busiest address."`
	Path   string   `json:"path"`
	Before int      `json:"before" description:"What the version before answered: an HTTP status, 0 for no answer."`
	After  int      `json:"after" description:"What the new version answered: an HTTP status, 0 for no answer."`
	MS     int64    `json:"ms" description:"How long the new version took, in milliseconds."`
	Broken bool     `json:"broken,omitempty" description:"The version before answers it and the new one does not, however often it was opened."`
	Note   string   `json:"note,omitempty" description:"What differs, or why it could not be compared, in one sentence."`
	Lines  []string `json:"lines,omitempty" description:"What the new version printed while a broken page was opened."`
}

// CheckedLeak is a secret that could be read, by name.
type CheckedLeak struct {
	Name   string `json:"name" description:"The variable that holds it, or .git when the source code can be read. The value is never sent or saved."`
	Path   string `json:"path" description:"Where it can be read."`
	Before bool   `json:"before,omitempty" description:"The version before shows it too, as far as could be told: it held nothing back."`
}

// ---- in words ---------------------------------------------------------------------------

// name is the page as a person would say it.
func (p CheckedPage) name() string { return shortPath(p.Host + p.Path) }

func shortPath(p string) string {
	if r := []rune(p); len(r) > 60 {
		return string(r[:40]) + "…" + string(r[len(r)-16:])
	}
	return p
}

// answered is a status in a sentence.
func answered(status int) string {
	if status == 0 {
		return "nothing"
	}
	return strconv.Itoa(status)
}

func (c DeploymentCheck) brokenPages() (out []CheckedPage) {
	for _, p := range c.Pages {
		if p.Broken {
			out = append(out, p)
		}
	}
	return out
}

// newLeaks are the secrets the version before did not show.
func (c DeploymentCheck) newLeaks() (out []CheckedLeak) {
	for _, l := range c.Leaks {
		if !l.Before {
			out = append(out, l)
		}
	}
	return out
}

// finding is what is wrong, without a full stop: "/checkout answers 500 on the new version". Empty when
// nothing holds the deployment back.
func (c DeploymentCheck) finding() string {
	var out []string
	if b := c.brokenPages(); len(b) > 0 {
		text := fmt.Sprintf("%s answers %s on the new version", b[0].name(), answered(b[0].After))
		if len(b) == 2 {
			text += fmt.Sprintf(", and %s answers %s", b[1].name(), answered(b[1].After))
		} else if len(b) > 2 {
			text += fmt.Sprintf(", and %d other pages are broken too", len(b)-1)
		}
		out = append(out, text)
	}
	var secrets []CheckedLeak
	code := false
	for _, l := range c.newLeaks() {
		if l.Name == pagecheck.GitName {
			code = true
		} else {
			secrets = append(secrets, l)
		}
	}
	if n := len(secrets); n > 0 {
		text := fmt.Sprintf("%s can be read in %s", secrets[0].Name, shortPath(secrets[0].Path))
		switch {
		case n == 2 && secrets[1].Path == secrets[0].Path:
			text = fmt.Sprintf("%s and %s can be read in %s", secrets[0].Name, secrets[1].Name, shortPath(secrets[0].Path))
		case n == 2:
			text += fmt.Sprintf(", and %s in %s", secrets[1].Name, shortPath(secrets[1].Path))
		case n > 2:
			text += fmt.Sprintf(", and %d other secrets can be read too", n-1)
		}
		out = append(out, text)
	}
	if code {
		out = append(out, "the source code can be read in /.git")
	}
	return strings.Join(out, "; ")
}

// heldDetail is the sentence of a deployment that was held back.
func (c DeploymentCheck) heldDetail() string {
	return notSwitched + c.finding() + ". Visitors still have the version before."
}

const notSwitched = "Not switched: "

// uncheckedWhy marks a deployment that somebody wanted without the check.
const uncheckedWhy = "Deployed without the check."

// summary is the check's line in the deployment's log.
func (c DeploymentCheck) summary() string {
	switch {
	case c.Why == uncheckedWhy:
		return c.Why
	case c.Result == checkSkipped:
		return "Pages not checked. " + c.Why
	}
	what := fmt.Sprintf("Opened %d pages on both versions", len(c.Pages))
	if len(c.Pages) == 1 {
		what = "Opened " + c.Pages[0].name() + " on both versions"
	}
	var differ []string
	for _, p := range c.Pages {
		switch {
		case p.Broken:
			differ = append(differ, fmt.Sprintf("%s answers %s, %s before", p.name(), answered(p.After), answered(p.Before)))
		case p.Note != "":
			note := strings.TrimSuffix(p.Note, ".")
			differ = append(differ, p.name()+" "+strings.ToLower(note[:1])+note[1:])
		}
	}
	const most = 4
	switch {
	case len(differ) == 0:
		return what + ": the same"
	case len(differ) > most:
		return fmt.Sprintf("%s: %s; %d more differ", what, strings.Join(differ[:most], "; "), len(differ)-most)
	}
	return what + ": " + strings.Join(differ, "; ")
}

// ---- the step ---------------------------------------------------------------------------

const (
	visitLimit = 30 * time.Second // the whole check, whatever it waits for
	visitLeast = 8 * time.Second  // with less than this left, asking again is no use
)

// firstVisit is what watch remembers of the visit between two looks at a deployment that starts.
type firstVisit struct {
	over  bool // it was here, or there is nothing to compare
	spent time.Duration
}

// visit opens the pages people open on dep and on the version before it, once. It returns false when
// that ended the deployment; otherwise watch looks at everything again, and switches once v is over.
func (d *deployer) visit(ctx context.Context, dep Deployment, v *firstVisit) bool {
	if dep.Check != nil { // Deploy Anyway, or it was here before Servera restarted
		v.over = true
		if dep.Check.Why == uncheckedWhy {
			d.logf(dep.ID, "deploy", "%s", uncheckedWhy)
		}
		return true
	}
	start := time.Now()
	plan, why, err := d.srv.planVisit(ctx, dep)
	if err == nil && why == "" {
		if plan == nil { // nothing to compare: nothing to say
			v.over = true
			return true
		}
		var res protocol.CheckPagesResult
		var wanted bool
		if res, wanted, err = d.askVisit(ctx, dep, plan, visitLimit-v.spent); !wanted {
			return true // cancelled, or overtaken by a newer deployment
		}
		if err == nil {
			d.srv.log.Info("first visit", "deployment", dep.ID, "pages", len(res.Pages), "took", time.Since(start).Round(time.Millisecond).String())
			return d.settleVisit(dep, v, plan, plan.check(res))
		}
	}
	if ctx.Err() != nil {
		return true // Servera is stopping: the next one starts over
	}
	if errors.Is(err, errVisitCutOff) { // the server's agent restarted, or lost its connection
		select {
		case <-ctx.Done():
			return true
		case <-time.After(time.Second):
		}
		if v.spent += time.Since(start); visitLimit-v.spent >= visitLeast {
			return true
		}
		why = "The server did not stay connected."
	}
	if why == "" {
		d.srv.log.Warn("the first visit of a deployment failed", "deployment", dep.ID, "err", err)
		why = "Servera could not open them."
		if errors.Is(err, context.DeadlineExceeded) {
			why = "It took longer than 30 seconds."
		}
	}
	d.passVisit(dep, v, DeploymentCheck{Result: checkSkipped, Why: why, Pages: []CheckedPage{}})
	return true
}

// settleVisit decides what a visit means for the deployment.
func (d *deployer) settleVisit(dep Deployment, v *firstVisit, plan *visitPlan, c DeploymentCheck) bool {
	switch {
	case c.finding() != "" && !plan.preview:
		c.Result = checkHeld
		return !d.hold(dep, c)
	case c.finding() != "":
		c.Result = checkBroken
	case !slices.ContainsFunc(c.Pages, func(p CheckedPage) bool { return p.Before != 0 }):
		c.Result, c.Why = checkSkipped, "The version before did not answer."
	}
	d.passVisit(dep, v, c)
	return true
}

// errVisitCutOff: nobody can say what the visit saw, and it is worth asking again.
var errVisitCutOff = errors.New("the server's agent went away")

// askVisit has the agent open the pages. wanted is false when the deployment came to another end
// meanwhile.
func (d *deployer) askVisit(ctx context.Context, dep Deployment, plan *visitPlan, limit time.Duration) (res protocol.CheckPagesResult, wanted bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	type outcome struct {
		protocol.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := d.srv.hub.Request(ctx, plan.server, protocol.RequestCheckPages, plan.request, nil)
		done <- outcome{r, err}
	}()
	look := time.NewTicker(500 * time.Millisecond)
	defer look.Stop()
	for {
		select {
		case o := <-done:
			switch {
			case errors.Is(o.err, ErrNodeOffline), o.err == nil && !o.OK && !d.srv.hub.Online(plan.server),
				o.err == nil && (o.Error == "agent disconnected" || o.Error == "the agent restarted"):
				return res, true, errVisitCutOff
			case o.err != nil:
				return res, true, o.err
			case !o.OK:
				return res, true, errors.New(o.Error)
			}
			return res, true, json.Unmarshal(o.Data, &res)
		case <-look.C:
			if cur, err := d.srv.store.GetDeployment(ctx, dep.ID); err == nil && cur.Status != StatusDeploying {
				return res, false, nil
			}
		}
	}
}

// passVisit writes down a visit that holds nothing back.
func (d *deployer) passVisit(dep Deployment, v *firstVisit, c DeploymentCheck) {
	v.over = true
	c.At = time.Now().UTC()
	if err := d.srv.store.SetDeploymentCheck(context.Background(), dep.ID, c); err != nil {
		d.srv.log.Warn("save what the first visit saw", "deployment", dep.ID, "err", err)
	}
	d.logf(dep.ID, "deploy", "%s", c.summary())
	if c.Result == checkBroken {
		d.logf(dep.ID, "deploy", "%s. A preview goes live all the same.", upperFirst(c.finding()))
	}
	for _, l := range c.Leaks {
		if l.Before && l.Name == pagecheck.GitName {
			d.logf(dep.ID, "deploy", "warning: the source code can be read in /.git, on the version before too")
		} else if l.Before {
			d.logf(dep.ID, "deploy", "warning: %s can be read in %s, on the version before too. Replace it with a new one, and keep that out of what the app sends.", l.Name, l.Path)
		}
	}
}

// hold ends a deployment that will not be switched. It is false when that could not be written down, or
// the deployment had come to another end: watch looks again, and nothing is switched meanwhile.
func (d *deployer) hold(dep Deployment, c DeploymentCheck) bool {
	c.At = time.Now().UTC()
	detail := c.heldDetail()
	// What was seen first: whoever follows the log until the deployment has ended gets all of it.
	d.logf(dep.ID, "deploy", "%s", c.summary())
	for _, p := range c.brokenPages() {
		if len(p.Lines) == 0 {
			continue
		}
		d.logf(dep.ID, "deploy", "The app printed, while %s was opened:", p.name())
		lines := make([]LogLine, len(p.Lines))
		for i, l := range p.Lines {
			lines[i] = LogLine{TS: time.Now(), Stream: "deploy", Line: "  │ " + l}
		}
		_ = d.srv.store.AppendLogs(context.Background(), dep.ID, "deploy", lines)
	}
	if leaks := c.newLeaks(); len(leaks) > 2 { // the sentence counts them: here is each
		for _, l := range leaks {
			if l.Name != pagecheck.GitName {
				d.logf(dep.ID, "deploy", "%s can be read in %s", l.Name, l.Path)
			}
		}
	}
	held, err := d.srv.store.HoldDeployment(context.Background(), dep.ID, detail, c)
	if err != nil {
		d.srv.log.Error("hold a deployment back", "deployment", dep.ID, "err", err)
		time.Sleep(time.Second)
	}
	if !held {
		return false
	}
	d.logf(dep.ID, "deploy", "✖ %s", detail)
	d.srv.log.Warn("deployment held back", "deployment", dep.ID, "why", c.finding())
	d.srv.reportStatus(dep, "failure", detail)
	d.srv.emitDeployment(dep, EventDeploymentFailed, detail)
	d.srv.hub.PushAll(context.Background()) // its containers go
	return true
}

// ---- what to open, and where ------------------------------------------------------------

// visitPlan is one visit: the server whose agent makes it, and what it opens.
type visitPlan struct {
	server  uuid.UUID
	request protocol.CheckPagesRequest
	main    string // the host whose pages are named without it
	preview bool
}

// check puts the agent's answer beside what was asked.
func (p *visitPlan) check(res protocol.CheckPagesResult) DeploymentCheck {
	c := DeploymentCheck{Result: checkPassed, Pages: []CheckedPage{}}
	for i, a := range res.Pages {
		page := CheckedPage{Path: a.Path, Before: a.Before, After: a.After, MS: a.MS, Broken: a.Broken, Note: a.Note, Lines: a.Lines}
		if i < len(p.request.Pages) && p.request.Pages[i].Host != p.main {
			page.Host = p.request.Pages[i].Host
		}
		c.Pages = append(c.Pages, page)
	}
	for _, l := range res.Leaks {
		c.Leaks = append(c.Leaks, CheckedLeak{Name: l.Name, Path: l.Path, Before: l.Before || l.Unsure})
	}
	return c
}

// planVisit decides whether there is anything to compare. No plan and no reason: there is not, and
// nobody needs to hear of it. A reason: there is, and it cannot be done.
func (s *Server) planVisit(ctx context.Context, dep Deployment) (plan *visitPlan, why string, err error) {
	cfg := dep.Config
	if !cfg.Deploy.ChecksPages() || cfg.Deploy.CronSchedule != "" || cfg.Source.Type == model.SourceCode {
		return nil, "", nil
	}
	sv, err := s.store.GetService(ctx, dep.ServiceID)
	if err != nil || sv.Kind != "app" {
		return nil, "", err
	}
	prev, err := s.store.ActiveDeployment(ctx, dep.ServiceID, dep.EnvironmentID)
	if errors.Is(err, ErrNotFound) {
		return nil, "", nil // the first deployment
	}
	if err != nil || prev.ID == dep.ID {
		return nil, "", err
	}
	if vols, err := s.store.ServiceVolumes(ctx, dep.ServiceID, dep.EnvironmentID); err != nil || len(vols) > 0 {
		return nil, "", err // its old containers are gone already: two versions never share a volume
	}
	domains, err := s.store.ListDomains(ctx, dep.ServiceID, dep.EnvironmentID)
	if err != nil || len(domains) == 0 {
		return nil, "", err
	}
	before := s.hub.healthyContainers(prev.ID)
	if len(before) == 0 {
		if s.hub.unsettled(prev) {
			return nil, "", errVisitCutOff // it may well serve: nobody can say yet
		}
		return nil, "", nil // nothing serves
	}

	// Beside a new container, on a server that has one of the version before too if there is one.
	now := s.hub.healthyContainers(dep.ID)
	if len(now) == 0 {
		return nil, "", errVisitCutOff // its server went away a moment ago
	}
	var at, old uuid.UUID
	for n := range now {
		_, both := before[n]
		if s.hub.hasFeature(n, protocol.FeaturePageCheck) && (at == uuid.Nil || both) {
			at = n
		} else {
			old = n
		}
	}
	if at == uuid.Nil {
		name := ""
		if n, err := s.store.GetNode(ctx, old); err == nil {
			name = " " + n.Name
		}
		return nil, "The server" + name + " runs an older Servera: upgrade it to have deploys checked there.", nil
	}
	plan = &visitPlan{server: at}
	plan.request.New = protocol.CheckVersion{Container: now[at].Name, Network: networkName(dep.EnvironmentID)}
	if w, ok := before[at]; ok {
		plan.request.Old = protocol.CheckVersion{Container: w.Name, Network: networkName(dep.EnvironmentID)}
	} else {
		for _, w := range before { // over the servers' own network, as the edge reaches it
			if w.IP != "" {
				plan.request.Old = protocol.CheckVersion{Address: w.IP}
			}
		}
		if plan.request.Old.Address == "" {
			return nil, "", errors.New("the version before has no address on another server")
		}
	}

	newEnv, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return nil, "", err
	}
	oldEnv, err := s.store.DeploymentEnv(ctx, prev.ID)
	if err != nil {
		return nil, "", err
	}
	opened, err := s.pagesOpened(ctx, dep.ServiceID, dep.EnvironmentID)
	if err != nil {
		return nil, "", err
	}
	hosts := s.visitHosts(domains, servicePort(prev.Config.Networking.Port, oldEnv), servicePort(cfg.Networking.Port, newEnv))
	if plan.request.Pages, plan.main = choosePages(hosts, opened, time.Now()); len(plan.request.Pages) == 0 {
		return nil, "", nil // only a wildcard, and nobody came yet: no address to open
	}
	if plan.request.SecretNames, err = s.secretNames(ctx, sv, dep.EnvironmentID, newEnv); err != nil {
		return nil, "", err
	}
	if plan.request.PublicNames, err = s.store.PublicVariables(ctx, sv.ID); err != nil {
		return nil, "", err
	}
	err = s.store.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM previews WHERE environment_id=$1)`, dep.EnvironmentID).Scan(&plan.preview)
	return plan, "", err
}

// healthyContainers is one healthy container of a deployment on each connected server that has one.
func (h *Hub) healthyContainers(deployment uuid.UUID) map[uuid.UUID]protocol.WorkloadStatus {
	out := map[uuid.UUID]protocol.WorkloadStatus{}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for node, st := range h.status {
		if h.agents[node] == nil {
			continue
		}
		for _, w := range st.Workloads {
			if w.DeploymentID == deployment.String() && w.State == protocol.StateHealthy {
				out[node] = w
				break
			}
		}
	}
	return out
}

// unsettled says that a deployment without a healthy container may have one all the same: the agent that
// knows was started, or went away, a moment ago. One that starts reports every container as starting
// until it has seen each of them answer, and the new version's can be the first.
func (h *Hub) unsettled(d Deployment) bool {
	const moment = time.Minute
	h.mu.RLock()
	defer h.mu.RUnlock()
	servers := map[uuid.UUID]bool{} // where it runs, and whether it is starting there
	if d.NodeID != nil {
		servers[*d.NodeID] = false
	}
	for node, st := range h.status {
		for _, w := range st.Workloads {
			if w.DeploymentID == d.ID.String() {
				servers[node] = servers[node] || w.State == protocol.StateStarting
			}
		}
	}
	for node, starting := range servers {
		agent := h.agents[node]
		if agent == nil {
			if time.Since(h.disconnectedAt[node]) < moment || time.Since(h.started) < moment {
				return true
			}
			continue
		}
		if _, reported := h.status[node]; !reported || starting && time.Since(agent.connected) < moment {
			return true
		}
	}
	return false
}

// secretNames are the variables of a deployment that are secret whatever they look like: those that
// hold a sealed value, and those that hold the password of a database of its environment.
func (s *Server) secretNames(ctx context.Context, sv Service, envID uuid.UUID, env map[string]string) ([]string, error) {
	resolve, err := s.envResolverSealed(ctx, sv.ProjectID, envID)
	if err != nil {
		return nil, err
	}
	services, err := s.store.ListServices(ctx, sv.ProjectID)
	if err != nil {
		return nil, err
	}
	var passwords []string
	for _, db := range services {
		if v := passwordVariable(engineOf(db.Template)); db.Kind == "database" && v != "" {
			vars, _, _ := resolve(db.ID, nil)
			if p := vars[v]; len(p) >= 8 {
				passwords = append(passwords, p)
			}
		}
	}
	_, _, sealed := resolve(sv.ID, nil)
	out := []string{}
	for name, value := range env {
		if sealed[name] || slices.ContainsFunc(passwords, func(p string) bool { return strings.Contains(value, p) }) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// visitHost is a name people reach the service by, and the port behind it in each version.
type visitHost struct {
	name     string // may be *.example.com
	scheme   string
	old, new int
}

func (s *Server) visitHosts(domains []Domain, oldPort, newPort int) []visitHost {
	var out []visitHost
	for _, d := range domains {
		h := visitHost{name: d.Hostname, scheme: "https", old: oldPort, new: newPort}
		if s.routeTLS(d.Hostname) == "none" && !s.tunnelEnabled() {
			h.scheme = "http"
		}
		if d.TargetPort != nil {
			h.old, h.new = *d.TargetPort, *d.TargetPort
		}
		if s.private() {
			h.name = s.names().localHost(d.Hostname)
		}
		out = append(out, h)
		if d.PreviousHostname != "" {
			h.name = d.PreviousHostname
			out = append(out, h)
		}
	}
	return out
}

// hostOf finds the domain a host belongs to: its own, or a wildcard's.
func hostOf(hosts []visitHost, name string) (visitHost, bool) {
	_, parent, _ := strings.Cut(name, ".")
	at := slices.IndexFunc(hosts, func(h visitHost) bool { return strings.EqualFold(h.name, name) })
	if at < 0 {
		at = slices.IndexFunc(hosts, func(h visitHost) bool { return strings.EqualFold(h.name, "*."+parent) })
	}
	if at < 0 {
		return visitHost{}, false
	}
	return hosts[at], true
}

// choosePages picks what is opened: the front page of the busiest address (main), then the pages opened
// most in the last day, then those opened before.
func choosePages(hosts []visitHost, opened []protocol.PageCount, now time.Time) (pages []protocol.CheckPage, main string) {
	opened = slices.DeleteFunc(slices.Clone(opened), func(c protocol.PageCount) bool {
		_, ours := hostOf(hosts, c.Host)
		return !ours || pagecheck.Path(c.Path) != c.Path
	})
	today := func(c protocol.PageCount) int {
		if now.Sub(c.SeenAt) < 24*time.Hour {
			return 1
		}
		return 0
	}
	slices.SortFunc(opened, func(a, b protocol.PageCount) int {
		return cmp.Or(cmp.Compare(today(b), today(a)), cmp.Compare(b.Opened, a.Opened), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Path, b.Path))
	})

	// The busiest address, today's visits before last week's; without visits the first that is a name.
	visits := map[string][2]int{}
	for _, c := range opened {
		v := visits[c.Host]
		v[1-today(c)] += c.Opened
		visits[c.Host] = v
	}
	for _, c := range opened {
		if a, b := visits[c.Host], visits[main]; main == "" || cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) > 0 {
			main = c.Host
		}
	}
	for _, h := range hosts {
		if main == "" && !strings.HasPrefix(h.name, "*.") {
			main = h.name
		}
	}
	if main == "" {
		return nil, ""
	}

	type page struct {
		path     string
		old, new int
	}
	seen := map[page]bool{}
	add := func(host, path string) {
		h, _ := hostOf(hosts, host)
		if p := (page{path, h.old, h.new}); !seen[p] && len(pages) < pagecheck.MaxPages {
			seen[p] = true
			pages = append(pages, protocol.CheckPage{Scheme: h.scheme, Host: host, Path: path, OldPort: h.old, NewPort: h.new})
		}
	}
	add(main, "/")
	for _, c := range opened {
		add(c.Host, c.Path)
	}
	return pages, main
}
