package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/servera-build/servera/internal/cli/tui"
	planner "github.com/servera-build/servera/internal/plan"
	"github.com/servera-build/servera/internal/words"
)

// planned is what the server made of a folder (POST /plans).
type planned struct {
	ID     string       `json:"id"`
	Plan   planner.Plan `json:"plan"`
	Update *struct {
		ProjectID     string            `json:"projectId"`
		Project       string            `json:"project"`
		EnvironmentID string            `json:"environmentId"`
		Environment   string            `json:"environment"`
		Services      map[string]string `json:"services"`
		Ask           []string          `json:"ask"`
	} `json:"update"`
	Databases []struct {
		Kind      string `json:"kind"`
		ServiceID string `json:"serviceId"`
		Name      string `json:"name"`
	} `json:"databases"`
	Address bool `json:"address"`
}

// applied is what came of it (POST /plans/{id}/apply).
type applied struct {
	Project     Project      `json:"project"`
	Environment Environment  `json:"environment"`
	Services    []Service    `json:"services"`
	Deployments []Deployment `json:"deployments"`
	Updated     bool         `json:"updated"`
}

// drop is a folder on its way online (ADR 0106).
type drop struct {
	client  *Client
	folder  *folder
	planned *planned

	project, environment, workspace string // where it goes; no project is a new one
	service                         string // it is a new version of this one
	name                            string // the new project's
	update                          bool   // a new version of what is there
	server, message                 string
	answers                         map[string]string // --variable, and what was typed
	without                         []string
	start                           map[string]string
	databases                       map[string]string
}

// errNoPlans is a server from before plans.
var errNoPlans = errors.New("this server does not plan folders yet")

// send has the server look at the packed folder. Nothing is made.
func (d *drop) send(ctx context.Context) error {
	resp, err := d.client.req(ctx, http.MethodPost, "/plans"+q("name", d.folder.name, "project", d.project, "environment", d.environment, "service", d.service, "workspace", d.workspace),
		bytes.NewReader(d.folder.archive), "application/gzip")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	switch {
	case resp.StatusCode == http.StatusMethodNotAllowed, resp.StatusCode == http.StatusNotFound && (e.Error == "" || e.Error == "not found"):
		return errNoPlans
	case resp.StatusCode >= 300:
		return &APIError{Status: resp.StatusCode, Message: firstNonEmpty(e.Error, resp.Status)}
	}
	return json.Unmarshal(raw, &d.planned)
}

// missingError is an apply that needs values only a person knows. Nothing was made.
type missingError struct {
	message string
	names   []string // variables
	starts  []string // apps whose start command nobody knows
}

func (e *missingError) Error() string { return e.message }

// apply makes everything the plan says, or nothing.
func (d *drop) apply(ctx context.Context) (*applied, error) {
	body := map[string]any{"answers": d.given(), "without": d.without, "start": d.start, "databases": d.databases, "update": d.update, "message": d.message}
	switch {
	case d.update:
	case d.project != "":
		body["projectId"], body["environmentId"] = d.project, d.environment
	default:
		if d.name != "" {
			body["project"] = d.name
		}
		if d.workspace != "" {
			body["workspaceId"] = d.workspace
		}
	}
	if err := serverBody(ctx, d.client, d.server, body); err != nil {
		return nil, err
	}
	for k, v := range body {
		if s, ok := v.(string); ok && s == "" {
			delete(body, k)
		}
	}
	send, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	resp, err := d.client.req(ctx, http.MethodPost, "/plans/"+d.planned.ID+"/apply", bytes.NewReader(send), "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode < 300 {
		var res applied
		return &res, json.Unmarshal(raw, &res)
	}
	var e struct {
		Error   string `json:"error"`
		Code    string `json:"code"`
		Missing []struct {
			Name  string `json:"name"`
			Start string `json:"start"`
		} `json:"missing"`
	}
	_ = json.Unmarshal(raw, &e)
	if e.Code != "missing" {
		return nil, &APIError{Status: resp.StatusCode, Message: firstNonEmpty(e.Error, resp.Status)}
	}
	out := &missingError{message: e.Error}
	for _, m := range e.Missing {
		if m.Name != "" {
			out.names = append(out.names, m.Name)
		} else {
			out.starts = append(out.starts, m.Start)
		}
	}
	return nil, out
}

// asks sorts the plan's variables: those only the person knows, those the folder's own .env has, and
// those the app starts without. A new version is asked only for what is new since.
func (d *drop) asks() (fields, own, optional []planner.Variable) {
	for _, v := range d.planned.Plan.Variables {
		switch {
		case d.update && d.planned.Update != nil && !slices.Contains(d.planned.Update.Ask, v.Name):
		case v.From == planner.FromDatabase, v.From == planner.FromSecret: // they follow the database that is chosen
		case v.Own && d.folder.value(&d.planned.Plan, v) != "":
			own = append(own, v)
		case v.From != planner.FromPerson:
		case v.Optional:
			optional = append(optional, v)
		default:
			fields = append(fields, v)
		}
	}
	return fields, own, optional
}

// elsewhere is the server that the folder's own .env names for a database, and its variables.
func (d *drop) elsewhere(db planner.Database) (host string, values map[string]string) {
	if !db.Elsewhere || d.update {
		return "", nil
	}
	values = map[string]string{}
	for _, v := range d.planned.Plan.Variables {
		if v.Of == db.Name && v.Own {
			if s := d.folder.value(&d.planned.Plan, v); s != "" {
				values[v.Name] = s
				if host == "" && v.From == planner.FromDatabase {
					host = databaseHost(s)
				}
			}
		}
	}
	return host, values
}

// databaseHost is the server in a database's address, and never more of it than that.
func databaseHost(address string) string {
	_, rest, ok := strings.Cut(address, "://")
	if !ok {
		return "the one in your .env"
	}
	rest = rest[strings.LastIndex(rest, "@")+1:]
	if i := strings.IndexAny(rest, "/?#:"); i >= 0 {
		rest = rest[:i]
	}
	return firstNonEmpty(rest, "the one in your .env")
}

// given are the values that go with Deploy: the .env's own, then what was said.
func (d *drop) given() map[string]string {
	out := map[string]string{}
	_, own, _ := d.asks()
	for _, v := range own {
		out[v.Name] = d.folder.value(&d.planned.Plan, v)
	}
	for _, db := range d.planned.Plan.Databases {
		if _, chosen := d.databases[db.Kind]; !chosen {
			_, values := d.elsewhere(db)
			maps.Copy(out, values)
		}
	}
	for _, name := range d.without {
		delete(out, name)
	}
	maps.Copy(out, d.answers)
	return out
}

// says is what a person reads of the plan before anything is made.
func (d *drop) says() (what string, more []string) {
	p := &d.planned.Plan
	what = p.Summary
	if d.update {
		what = "A new version of " + strings.Join(slices.Sorted(maps.Keys(d.planned.Update.Services)), " and ") + " in " + d.planned.Update.Project
		if d.planned.Update.Environment != "production" {
			what += " / " + d.planned.Update.Environment
		}
	}
	more = append(more, p.Notes...)
	if !d.planned.Address && slices.ContainsFunc(p.Apps, func(a planner.App) bool { return a.Answers }) {
		more = append(more, "It gets an address when this Servera has a domain.")
	}
	for _, db := range p.Databases {
		if host, values := d.elsewhere(db); len(values) > 0 && d.databases[db.Kind] == "" {
			more = append(more, fmt.Sprintf("Its %s is %s, with %s from your .env", db.Name, host, strings.Join(slices.Sorted(maps.Keys(values)), ", ")))
		}
	}
	_, own, optional := d.asks()
	if len(own) > 0 {
		names := make([]string, len(own))
		for i, v := range own {
			names[i] = v.Name
		}
		more = append(more, fmt.Sprintf("%s from your .env: %s", plural(len(own), "value"), strings.Join(names, ", ")))
	}
	var open []string
	for _, v := range optional {
		if d.answers[v.Name] == "" {
			open = append(open, v.Name)
		}
	}
	if len(open) > 0 {
		more = append(more, "Not set, and it starts without: "+strings.Join(open, ", "))
	}
	if stayed := d.folder.secrets(len(own) > 0); len(stayed) > 0 {
		more = append(more, fmt.Sprintf("%s with secrets stayed on this computer: %s", plural(len(stayed), "file"), strings.Join(stayed, ", ")))
	}
	return what, more
}

// upFlags are the flags of `servera up` that matter for a folder that is planned, and the service it
// is a new version of.
type upFlags struct {
	service                          string
	name, workspace, server, message string
	variables, without               []string
	newProject, detach, ci, asJSON   bool
	yes, verbose                     bool
}

// upFolder puts a folder online, as something new or as the next version of what it became: the server says what it becomes,
// what only the person knows is asked for, and everything is made at once, or nothing.
func upFolder(ctx context.Context, t targetFlags, dir string, o upFlags, notLinked error) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return err
	}
	d := &drop{client: cl, name: o.name, server: o.server, message: o.message, without: o.without, service: o.service,
		answers: map[string]string{}, start: map[string]string{}, databases: map[string]string{}}
	for _, kv := range o.variables {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return fmt.Errorf("%q must be KEY=VALUE", kv)
		}
		d.answers[k] = v
	}
	link, linked := cfg.linkOf(dir)
	switch {
	case t.project != "":
		p, err := cl.ResolveProject(ctx, t.project)
		if err != nil {
			return err
		}
		e, err := cl.ResolveEnvironment(ctx, p.ID, t.environment)
		if err != nil {
			return err
		}
		d.project, d.environment = p.ID, e.ID
	case linked && !o.newProject:
		d.project, d.environment = link.ProjectID, link.EnvironmentID
		if t.environment != "" {
			e, err := cl.ResolveEnvironment(ctx, link.ProjectID, t.environment)
			if err != nil {
				return err
			}
			d.environment = e.ID
		}
	}
	if o.workspace != "" {
		if d.workspace, err = workspaceID(ctx, cl, o.workspace); err != nil {
			return err
		}
	}

	asking := !o.yes && !o.ci && !o.asJSON && isTTY(stdin()) && moving()
	info := func(format string, a ...any) {
		if !o.asJSON {
			fmt.Fprintf(os.Stderr, format+"\n", a...)
		}
	}
	if d.folder, err = d.lookAt(ctx, dir, asking && !o.verbose, info); err != nil {
		if !errors.Is(err, errNoPlans) {
			return err
		}
		return errNoPlans
	}
	p := &d.planned.Plan
	if p.Kind == planner.KindUnclear {
		return errors.New(p.Problem)
	}
	if err := d.settle(o.newProject, linked && t.project == "", asking, notLinked); err != nil {
		var there *thereError
		if errors.As(err, &there) {
			return fmt.Errorf("%w: pass --project %s for a new version of it, or --new for a project of its own", err, there.project)
		}
		if errors.Is(err, errSeveral) {
			return fmt.Errorf("%w; or add this directory to the project with --new --project %s", err, link.ProjectName)
		}
		return err
	}
	what, more := d.says()
	if asking {
		showErr(tui.Header(p.Name, what) + quiet(more))
		if err := d.ask(); err != nil {
			return err
		}
	} else {
		info("%s: %s", p.Name, what)
		for _, m := range more {
			info("%s", m)
		}
	}

	res, err := d.apply(ctx)
	var missing *missingError
	if errors.As(err, &missing) {
		info("%s", missing.message)
		for _, n := range missing.names {
			info("Give it with --variable %s=…, or go without it with --without %s.", n, n)
		}
		if len(missing.starts) > 0 {
			info("Say how it starts in the folder: a start script in package.json, a Procfile or a Dockerfile.")
		}
		if o.asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"error": missing.message, "missing": nonNil(missing.names), "start": nonNil(missing.starts)})
		}
		return &exitError{code: 1}
	}
	if err != nil {
		return err
	}
	if err := d.link(dir, res); err != nil {
		info("The directory is not linked: %s", err)
	}
	return d.follow(ctx, res, o, asking, info)
}

// link remembers where the directory went, so that the next deployment of it is a new version.
func (d *drop) link(dir string, res *applied) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	cfg, err := LoadConfig() // as it is now: another command may have written it while this one asked
	if err != nil {
		return err
	}
	l := Link{ProjectID: res.Project.ID, ProjectName: res.Project.Name, EnvironmentID: res.Environment.ID, EnvironmentName: res.Environment.Name}
	apps := appsOf(res)
	if len(apps) == 1 {
		l.ServiceID, l.ServiceName = apps[0].ID, apps[0].Name
	}
	cfg.Links[abs] = l
	return cfg.Save()
}

func nonNil(list []string) []string { return append([]string{}, list...) }

func appsOf(res *applied) (out []Service) {
	for _, s := range res.Services {
		if s.Kind == "app" {
			out = append(out, s)
		}
	}
	return out
}

func quiet(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("  " + tui.Muted.Render(l) + "\n")
	}
	return b.String()
}

// lookAt packs the folder and has the server plan it.
func (d *drop) lookAt(ctx context.Context, dir string, live bool, info func(string, ...any)) (*folder, error) {
	size := func(f *folder) string {
		return fmt.Sprintf("%s, %s", plural(f.files, "file"), words.Bytes(float64(len(f.archive))))
	}
	if !live {
		info("Packing %s …", dir)
		f, err := packFolder(dir)
		if err != nil {
			return nil, err
		}
		d.folder = f
		info("Sending %s …", size(f))
		return f, d.send(ctx)
	}
	abs, _ := filepath.Abs(dir)
	p := newProcess(filepath.Base(abs), []string{hostOf(d.client.URL)}, "Packing", "Sending")
	defer p.stop()
	p.at(0, "")
	f, err := packFolder(dir)
	if err != nil {
		p.fail()
		return nil, err
	}
	d.folder = f
	p.label(0, "Packed")
	p.detail(0, size(f))
	p.at(1, "")
	if err := d.send(ctx); err != nil {
		p.fail()
		return nil, err
	}
	p.label(1, "Sent")
	p.done()
	return f, nil
}

// thereError: a folder of this name is online, and nobody said whether this is the same one.
type thereError struct{ project string }

func (e *thereError) Error() string {
	return "a directory of this name is online already in " + e.project
}

// settle decides between a new version of what is there and something new.
func (d *drop) settle(isNew, linked, asking bool, notLinked error) error {
	there := d.planned.Update
	switch {
	case d.service != "":
		if d.update = there != nil; !d.update {
			return errors.New("this directory is not a new version of that service: what is in it is something else")
		}
	case isNew || there == nil:
		if linked && !isNew && errors.Is(notLinked, errSeveral) {
			return notLinked
		}
		d.update = false
	case d.project != "":
		d.update = true
	case asking:
		i, err := tui.Pick(there.Project+" is online already", []string{"A new version of it", "A new project"}, nil, os.Stdin, os.Stderr)
		if err != nil {
			return err
		}
		d.update = i == 0
	default:
		return &thereError{there.Project}
	}
	return nil
}

// ask asks a person for what only they know.
func (d *drop) ask() error {
	for _, a := range d.planned.Plan.Apps {
		if !a.AskStart || d.start[a.Name] != "" || d.update {
			continue
		}
		title := "Start command"
		if len(d.planned.Plan.Apps) > 1 {
			title += " of " + a.Name
		}
		s, err := tui.Ask(title, "Nothing in the folder says how it starts", false, os.Stdin, os.Stderr)
		if err != nil {
			return err
		}
		d.start[a.Name] = s
	}
	fields, _, _ := d.asks()
	for _, v := range fields {
		if d.answers[v.Name] != "" || slices.Contains(d.without, v.Name) {
			continue
		}
		s, err := tui.Ask(v.Name, strings.TrimSpace(v.Hint+"\nEnter alone goes without it"), v.Secret, os.Stdin, os.Stderr)
		if err != nil {
			return err
		}
		if s == "" {
			d.without = append(d.without, v.Name)
		} else {
			d.answers[v.Name] = s
		}
	}
	if d.update {
		return nil
	}
	for _, db := range d.planned.Plan.Databases {
		var items, ids []string
		if host, values := d.elsewhere(db); len(values) > 0 {
			items, ids = append(items, host+", from your .env"), append(ids, "")
		}
		items, ids = append(items, "A new "+db.Name), append(ids, "new")
		for _, there := range d.planned.Databases {
			if there.Kind == db.Kind {
				items, ids = append(items, there.Name+" of this project"), append(ids, there.ServiceID)
			}
		}
		if len(items) == 1 {
			continue
		}
		i, err := tui.Pick(db.Name, items, nil, os.Stdin, os.Stderr)
		if err != nil {
			return err
		}
		if ids[i] != "" {
			d.databases[db.Kind] = ids[i]
		}
	}
	return nil
}

// workspaceID finds a workspace by its name or ID.
func workspaceID(ctx context.Context, cl *Client, ref string) (string, error) {
	me, err := whoami(ctx, cl)
	if err != nil {
		return "", err
	}
	for _, w := range me.Workspaces {
		if w.ID == ref || strings.EqualFold(w.Name, ref) {
			return w.ID, nil
		}
	}
	return "", fmt.Errorf("workspace %q not found", ref)
}

// result is one service of a folder that went online.
type result struct {
	Service      string `json:"service"`
	Kind         string `json:"kind"`
	URL          string `json:"url,omitempty"`
	DeploymentID string `json:"deploymentId,omitempty"`
	Status       string `json:"status,omitempty"`
	StatusDetail string `json:"statusDetail,omitempty"`

	Check *DeploymentCheck `json:"check,omitempty"`
}

// results pairs what was made with its deployments and addresses.
func (d *drop) results(ctx context.Context, res *applied) []result {
	urls := map[string]string{}
	if there, err := d.client.Canvas(ctx, res.Project.ID, res.Environment.ID); err == nil {
		for _, s := range there {
			if len(s.Domains) > 0 {
				urls[s.Service.ID] = d.client.address(s.Domains[0])
			}
		}
	}
	out := make([]result, 0, len(res.Services))
	for _, s := range res.Services {
		r := result{Service: s.Name, Kind: s.Kind, URL: urls[s.ID]}
		for _, dep := range res.Deployments {
			if dep.ServiceID == s.ID {
				r.DeploymentID, r.Status, r.StatusDetail = dep.ID, dep.Status, dep.StatusDetail
			}
		}
		out = append(out, r)
	}
	return out
}

// follow says how the deployments go until each has ended.
func (d *drop) follow(ctx context.Context, res *applied, o upFlags, live bool, info func(string, ...any)) error {
	list := d.results(ctx, res)
	summary := func() error {
		if !o.asJSON {
			return nil
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"project": res.Project.Name, "environment": res.Environment.Name, "updated": res.Updated, "services": list})
	}
	if o.detach {
		for _, r := range list {
			if r.DeploymentID != "" {
				info("%s queued\nBuild logs: servera logs -b %s", r.Service, r.DeploymentID)
			}
		}
		return summary()
	}
	var p *process
	if live {
		labels := make([]string, len(list))
		for i, r := range list {
			labels[i] = r.Service
		}
		p = newProcess(res.Project.Name, []string{res.Environment.Name, hostOf(d.client.URL)}, labels...)
		defer p.stop()
	} else if !res.Updated {
		info("Created project %s", res.Project.Name)
	}
	var all sync.WaitGroup
	var said sync.Mutex
	errs := make([]error, len(list))
	for i := range list {
		if list[i].DeploymentID == "" {
			continue
		}
		all.Add(1)
		go func() {
			defer all.Done()
			line := func(l LogLine) {
				said.Lock()
				defer said.Unlock()
				if p != nil {
					p.line(l.Line)
				} else {
					printServiceLog(l, list[i].Service, 0, o.asJSON)
				}
			}
			state := func(dep Deployment) {
				if p != nil {
					p.state(i, dep.Status)
				}
			}
			last, err := followToEnd(ctx, d.client, list[i].DeploymentID, line, state)
			errs[i] = err
			if last != nil {
				list[i].Status, list[i].StatusDetail, list[i].Check = last.Status, last.StatusDetail, last.Check
			}
			if p != nil {
				p.state(i, list[i].Status)
			}
		}()
	}
	all.Wait()
	if err := errors.Join(errs...); err != nil {
		if ctx.Err() != nil {
			info("Stopped watching; the deployments go on: servera status")
			return nil
		}
		return err
	}
	var lines []string
	failed := false
	for _, r := range list {
		switch {
		case r.DeploymentID == "":
		case r.Status == "active":
			if r.Kind == "app" {
				lines = append(lines, tui.Done(r.Service+" is live", r.URL))
			}
		case heldBack(Deployment{Check: r.Check}):
			failed = true
			what, why, _ := strings.Cut(r.StatusDetail, ": ")
			lines = append(append(lines, tui.Failed(what, why)), heldLines(r.Check)...)
			lines = append(lines, tui.Note("Deploy it all the same:", anywayCommand+" -s "+r.Service), tui.Note("The whole log:", "servera logs -b "+r.DeploymentID))
		default:
			failed = true
			lines = append(lines, tui.Failed(r.Service+" is not live", firstNonEmpty(words.Why(r.StatusDetail).String(), "The deployment ended "+r.Status+".")), tui.Note("The whole log:", "servera logs -b "+r.DeploymentID))
		}
	}
	switch {
	case p != nil && failed:
		p.fail(indent(lines)...)
	case p != nil:
		p.done(indent(lines)...)
	case !o.asJSON:
		for _, l := range lines {
			showErr(l)
		}
	}
	if err := summary(); err != nil {
		return err
	}
	if failed {
		return &exitError{code: 1}
	}
	return nil
}

func indent(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = "  " + strings.ReplaceAll(l, "\n", "\n  ")
	}
	return out
}
