package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/plan"
)

// ---- Making what a plan says (ADR 0106) ---------------------------------------------------------
//
// Everything is one transaction: the project, its services, their variables, volumes and addresses,
// the deployments, and the plan's own note of what it made. A failure anywhere, or a server that
// stops in the middle, leaves nothing. What is outside the database is made before it (the folder's
// place among the uploads, a bucket) and taken back when it fails.

type applyPlanRequest struct {
	PlanID        uuid.UUID         `path:"planID" json:"-"`
	ProjectID     *uuid.UUID        `json:"projectId,omitempty" description:"The project to add to. Without it a new one is made."`
	Project       string            `json:"project,omitempty" description:"The new project's name; the folder's when it is left out."`
	WorkspaceID   *uuid.UUID        `json:"workspaceId,omitempty" description:"The new project's workspace. Defaults to the person's first."`
	EnvironmentID *uuid.UUID        `json:"environmentId,omitempty" description:"The environment it is deployed in; production when it is left out."`
	Update        bool              `json:"update,omitempty" description:"Deploy a new version of the services in the plan's update, where they are. Their settings and values stay; what is new is added."`
	Answers       map[string]string `json:"answers,omitempty" description:"Values by variable. An answer is used whatever the plan would have filled in; a database whose variables are all answered is not made."`
	Without       []string          `json:"without,omitempty" description:"Variables that stay empty on purpose, by name."`
	Start         map[string]string `json:"start,omitempty" description:"Start commands by app, for an app with askStart."`
	Databases     map[string]string `json:"databases,omitempty" description:"By kind: the service id of a database of the project to use instead of a new one."`
	Message       string            `json:"message,omitempty" description:"What the deployments of the folder say about themselves."`
	NodeID        *uuid.UUID        `json:"nodeId,omitempty" description:"The server everything runs on; Servera picks one when it is left out."`
}

type appliedPlan struct {
	Project     Project      `json:"project"`
	Environment Environment  `json:"environment"`
	Services    []Service    `json:"services" nullable:"false" description:"What was made or got a new version: apps in the plan's order, then databases."`
	Deployments []Deployment `json:"deployments" nullable:"false"`
	Updated     bool         `json:"updated" description:"Whether services that were there got a new version."`
}

// planResult is what the plan remembers of being applied.
type planResult struct {
	Project     uuid.UUID   `json:"project"`
	Environment uuid.UUID   `json:"environment"`
	Services    []uuid.UUID `json:"services"`
	Deployments []uuid.UUID `json:"deployments"`
	Updated     bool        `json:"updated"`
}

const codeMissing = "missing" // a plan needs values that only a person knows

// missingValues is the answer to an apply that lacks something.
type missingValues struct {
	Error   string         `json:"error"`
	Code    string         `json:"code"`
	Missing []missingValue `json:"missing"`
}

type missingValue struct {
	Name string   `json:"name,omitempty"`  // a variable, or
	App  string   `json:"start,omitempty"` // the app whose start command is not known
	Apps []string `json:"apps,omitempty"`
	Hint string   `json:"hint,omitempty"`
	File string   `json:"file,omitempty"`
}

func (m missingValue) String() string {
	if m.Name == "" {
		return "a start command for " + m.App
	}
	if m.Hint == "" || m.File == "" {
		return m.Name
	}
	return fmt.Sprintf("%s (%s says %q)", m.Name, m.File, m.Hint)
}

func missingAnswer(list []missingValue) missingValues {
	var words []string
	for _, m := range list {
		words = append(words, m.String())
	}
	return missingValues{Error: "missing: " + strings.Join(words, ", "), Code: codeMissing, Missing: list}
}

var errPlanGone = "this folder is no longer here: it is kept for an hour. Send it again"

// POST /plans/{planID}/apply
func (s *Server) applyPlan(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "planID")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in applyPlanRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	ctx, who := r.Context(), principal(r.Context())
	pl, err := s.store.LockPlan(ctx, id, who.UserID)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errPlanGone)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if pl.Result != nil {
		s.answerApplied(w, r, pl.Result)
		return
	}
	if pl.Plan.Kind == plan.KindUnclear {
		writeError(w, http.StatusUnprocessableEntity, pl.Plan.Problem)
		return
	}
	job := &planJob{s: s, id: id, plan: &pl.Plan, src: pl.Source, in: in, by: who.UserID}
	if in.Update {
		if pl.Source.Update == nil {
			writeError(w, http.StatusConflict, "this project has none of its apps")
			return
		}
		job.update = pl.Source.Update
		in.ProjectID, in.EnvironmentID = &job.update.ProjectID, &job.update.EnvironmentID
	}
	if job.project, job.env, job.workspace, err = s.planTarget(r, routeAccess(r), in.ProjectID, in.EnvironmentID, in.WorkspaceID); err != nil {
		s.refusePlan(w, r, err)
		return
	}
	if in.NodeID != nil {
		node, err := s.chosenNode(r, *in.NodeID)
		if err != nil {
			s.fail(w, err)
			return
		}
		job.node = &node
	}
	missing, err := job.prepare(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(missing) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, missingAnswer(missing))
		return
	}

	var result []byte
	made := false
	for try := 0; ; try++ {
		err = s.store.atomically(ctx, func(ctx context.Context) error {
			locked, err := s.store.LockPlan(ctx, id, who.UserID)
			if err != nil {
				return err
			}
			if result = locked.Result; result != nil {
				return nil // another click was faster
			}
			res, err := job.make(ctx)
			if err != nil {
				return err
			}
			if result, err = json.Marshal(res); err != nil {
				return err
			}
			made = true
			return s.store.SetPlanResult(ctx, id, result)
		})
		if errors.Is(mapErr(err), ErrConflict) && try < 3 {
			made = false
			job.undo(ctx)
			if job.compose != nil {
				if err = job.prepareCompose(ctx); err != nil {
					break
				}
			}
			continue // something else took one of its names meanwhile: plan the names again
		}
		break
	}
	if err != nil {
		job.undo(ctx)
		if errors.Is(err, ErrNotFound) && job.project != nil {
			writeError(w, http.StatusConflict, "the project changed meanwhile: try again")
			return
		}
		s.fail(w, err)
		return
	}
	if !made {
		s.answerApplied(w, r, result)
		return
	}
	// It is made: from here on nothing may stop it, a closed browser included.
	done := context.WithoutCancel(ctx)
	_ = os.Remove(s.planFile(id))
	var res planResult
	_ = json.Unmarshal(result, &res)
	r = r.WithContext(done)
	if job.project == nil {
		s.audit(r, &res.Project, "project.create", "project", &res.Project, map[string]string{"name": job.name})
	}
	for _, sv := range job.made {
		s.audit(r, &res.Project, "service.create", "service", &sv.ID, map[string]string{"name": sv.Name, "template": sv.Template})
	}
	for _, d := range job.uploads {
		s.audit(r, &res.Project, "deployment.upload", "deployment", &d, map[string]any{"bytes": pl.Plan.Bytes})
	}
	// Every node learns of the new services before any of them starts (announceService).
	s.hub.PushAll(done)
	s.deployer.kick()
	if job.src.Repo != "" {
		s.kickGitHooks()
	}
	s.answerApplied(w, r, result)
}

// answerApplied shows what an applied plan made, as it is now.
func (s *Server) answerApplied(w http.ResponseWriter, r *http.Request, raw []byte) {
	ctx := r.Context()
	var res planResult
	if err := json.Unmarshal(raw, &res); err != nil {
		s.fail(w, err)
		return
	}
	out := appliedPlan{Services: []Service{}, Deployments: []Deployment{}, Updated: res.Updated}
	var err error
	if out.Project, err = s.store.GetProject(ctx, res.Project); err == nil {
		out.Environment, err = s.store.GetEnvironment(ctx, res.Environment)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	services, err := s.store.ServicesByID(ctx, res.Services)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, id := range res.Services {
		if sv, ok := services[id]; ok {
			out.Services = append(out.Services, sv)
		}
	}
	for _, id := range res.Deployments {
		if d, err := s.store.GetDeployment(ctx, id); err == nil {
			out.Deployments = append(out.Deployments, d)
		}
	}
	writeJSON(w, http.StatusCreated, out)
}

// planJob is one apply of a plan.
type planJob struct {
	s         *Server
	id        uuid.UUID
	plan      *plan.Plan
	src       planSource
	in        applyPlanRequest
	by        uuid.UUID
	project   *Project // nil: a new one
	env       *Environment
	workspace uuid.UUID
	node      *Node
	update    *planUpdate

	name    string // the project's
	compose *composePreview
	have    map[string]map[string]bool // the variables that apps which are there already see
	extra   map[string]string          // answers for variables that nobody planned

	linked  bool // the folder is among the uploads
	buckets []BucketInstance
	made    []Service
	uploads []uuid.UUID
}

func (j *planJob) answered(name string) bool { return strings.TrimSpace(j.in.Answers[name]) != "" }

// lacks reports whether a variable is to be set for an app: always for a new one, and for one that
// is there when it does not have it yet, or when it was answered.
func (j *planJob) lacks(app, name string) bool {
	have, there := j.have[app]
	return !there || !have[name] || j.answered(name)
}

// prepare finds what is missing, and does what cannot be done inside the transaction.
func (j *planJob) prepare(ctx context.Context) (missing []missingValue, err error) {
	j.name = strings.TrimSpace(j.in.Project)
	if j.name == "" {
		j.name = j.plan.Name
	}
	if len([]rune(j.name)) > 80 {
		return nil, validationError{errors.New("name must be 1-80 characters")}
	}
	if j.update != nil {
		if j.have, err = j.s.variablesOf(ctx, j.env.ID, j.update.Services); err != nil {
			return nil, err
		}
	}
	for _, v := range j.plan.Variables {
		if j.update != nil && v.File == j.plan.Compose && v.File != "" {
			continue // a value that was written into the services when they were made
		}
		if v.From == plan.FromPerson && !v.Optional && !j.answered(v.Name) && !slices.Contains(j.in.Without, v.Name) &&
			slices.ContainsFunc(v.Apps, func(a string) bool { return j.lacks(a, v.Name) }) {
			missing = append(missing, missingValue{Name: v.Name, Apps: v.Apps, Hint: v.Hint, File: v.File})
		}
	}
	for _, a := range j.plan.Apps {
		if _, there := j.have[a.Name]; a.AskStart && !there && strings.TrimSpace(j.in.Start[a.Name]) == "" {
			missing = append(missing, missingValue{App: a.Name})
		}
	}
	j.extra = map[string]string{}
	for name, value := range j.in.Answers {
		if !envKeyRe.MatchString(name) {
			return nil, validationError{fmt.Errorf("%q is not a variable's name", name)}
		}
		if !slices.ContainsFunc(j.plan.Variables, func(v plan.Variable) bool { return v.Name == name }) && strings.TrimSpace(value) != "" {
			j.extra[name] = value
		}
	}
	if len(missing) > 0 || j.plan.Compose == "" || j.update != nil {
		return missing, nil
	}
	return nil, j.prepareCompose(ctx)
}

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// undo takes back what a failed apply made outside the database.
func (j *planJob) undo(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)
	if j.linked {
		_ = os.Remove(j.upload())
		j.linked = false
	}
	for _, b := range j.buckets {
		_ = j.s.garage.deleteKey(ctx, b.AccessKeyID)
		_ = j.s.garage.deleteBucket(ctx, b.GarageBucketID)
	}
	j.buckets, j.made, j.uploads = nil, nil, nil
}

func (j *planJob) upload() string {
	return filepath.Join(j.s.uploadDir(), j.id.String()+".tar.gz")
}

// link puts the folder among the uploads, where the building server fetches it. It is the same file
// under a second name: it takes no space, and the plan's goes when the plan does.
func (j *planJob) link() error {
	if j.src.Repo != "" || j.linked {
		return nil
	}
	if err := os.MkdirAll(j.s.uploadDir(), 0o700); err != nil {
		return err
	}
	err := os.Link(j.s.planFile(j.id), j.upload())
	if errors.Is(err, os.ErrExist) { // left by a server that stopped in the middle: the same bytes
		err = nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return validationError{errors.New(errPlanGone)}
	}
	j.linked = err == nil
	return err
}

// make writes everything into the transaction that ctx carries.
func (j *planJob) make(ctx context.Context) (*planResult, error) {
	if err := j.link(); err != nil {
		return nil, err
	}
	p, env := j.project, j.env
	if p == nil {
		np, ne, err := j.s.store.CreateProject(ctx, j.workspace, j.name, "")
		if err != nil {
			return nil, err
		}
		p, env = &np, &ne
	}
	res := &planResult{Project: p.ID, Environment: env.ID, Services: []uuid.UUID{}, Deployments: []uuid.UUID{}, Updated: j.update != nil}
	existing, err := j.s.store.ListServices(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	m := &planMaker{planJob: j, project: *p, env: *env, existing: existing, res: res}
	if j.plan.Compose != "" {
		return res, m.fromCompose(ctx)
	}
	return res, m.apps(ctx)
}

// planMaker makes the services in a project.
type planMaker struct {
	*planJob
	project  Project
	env      Environment
	existing []Service
	res      *planResult
	taken    map[string]bool // names and slugs in use
	of       map[string]Service
	db       map[string]Service // by the database's name in the plan
	hosts    map[string]string
}

// free is a name nothing else in the project has.
func (m *planMaker) free(name string) string {
	if m.taken == nil {
		m.taken = map[string]bool{}
		for _, sv := range m.existing {
			m.taken[strings.ToLower(sv.Name)], m.taken[sv.Slug] = true, true
		}
	}
	got := name
	for n := 2; m.taken[strings.ToLower(got)] || m.taken[model.Slugify(got)]; n++ {
		got = fmt.Sprintf("%s-%d", name, n)
	}
	m.taken[strings.ToLower(got)], m.taken[model.Slugify(got)] = true, true
	return got
}

func (m *planMaker) apps(ctx context.Context) error {
	m.of, m.db, m.hosts = map[string]Service{}, map[string]Service{}, map[string]string{}
	if m.update != nil {
		for name, id := range m.update.Services {
			i := slices.IndexFunc(m.existing, func(sv Service) bool { return sv.ID == id })
			if i < 0 {
				return ErrNotFound // deleted since the folder was read
			}
			m.of[name] = m.existing[i]
		}
	}
	places := m.places()
	// Databases first: the apps' variables name them.
	fresh := []Service{}
	for _, d := range m.plan.Databases {
		sv, isNew, err := m.database(ctx, d, places)
		if err != nil {
			return err
		}
		if isNew {
			fresh = append(fresh, sv)
		}
	}
	for i := range m.plan.Apps {
		if err := m.app(ctx, &m.plan.Apps[i], places); err != nil {
			return err
		}
	}
	for _, a := range m.plan.Apps {
		if err := m.address(ctx, a); err != nil {
			return err
		}
	}
	for _, a := range m.plan.Apps {
		if err := m.variables(ctx, a); err != nil {
			return err
		}
	}
	// A database is on its way before the apps that wait for it.
	for _, sv := range fresh {
		if err := m.deploy(ctx, sv, DeploymentSource{}, "create"); err != nil {
			return err
		}
	}
	for _, a := range m.plan.Apps {
		sv := m.of[a.Name]
		src, trigger := m.source(), "cli"
		if m.src.Repo != "" {
			src, trigger = DeploymentSource{}, "create"
		}
		if err := m.deploy(ctx, sv, src, trigger); err != nil {
			return err
		}
	}
	for _, a := range m.plan.Apps {
		m.res.Services = append(m.res.Services, m.of[a.Name].ID)
	}
	for _, sv := range fresh {
		m.res.Services = append(m.res.Services, sv.ID)
	}
	return nil
}

// ---- Compose files ------------------------------------------------------------------------------

// prepareCompose plans the file in the project it goes to, with the answers. It asks registries, so
// it runs before the transaction.
func (j *planJob) prepareCompose(ctx context.Context) error {
	existing := []Service{}
	if j.project != nil {
		var err error
		if existing, err = j.s.store.ListServices(ctx, j.project.ID); err != nil {
			return err
		}
	}
	values := map[string]string{}
	for _, v := range j.plan.Variables {
		switch {
		case v.File != j.plan.Compose, slices.Contains(j.in.Without, v.Name):
		case j.answered(v.Name):
			values[v.Name] = j.in.Answers[v.Name]
		case v.From == plan.FromSecret:
			made, err := planSecret(v.Value)
			if err != nil {
				return err
			}
			values[v.Name] = made
		case v.From == plan.FromAddress:
			values[v.Name] = composeAddress(v)
		}
	}
	pv, err := j.s.planCompose(j.s.withWorkspaceRegistries(ctx, j.workspace), composeRequest{Content: j.src.Compose, Values: values}, existing)
	if err != nil {
		return err
	}
	for _, v := range j.plan.Variables {
		if v.From != plan.FromAddress || v.File != j.plan.Compose {
			continue
		}
		at := ""
		if i := slices.IndexFunc(pv.Plan.Services, func(s compose.Service) bool { return s.Name == v.Of || s.Title != "" && s.Title == v.Of }); i >= 0 {
			at = j.at(v, pv.Plan.Services[i].Slug, "")
		}
		pv.Plan.Replace(composeAddress(v), at)
	}
	for i := range pv.Plan.Services {
		sv := &pv.Plan.Services[i]
		sv.Volumes = slices.DeleteFunc(sv.Volumes, func(v compose.Volume) bool { return slices.Contains(j.src.Code[sv.Name], v.Path) })
	}
	j.compose = pv
	return nil
}

// composeAddress holds the place of an address in a Compose file until its service has a name.
func composeAddress(v plan.Variable) string { return "__servera_address_" + v.Name + "__" }

// fromCompose makes a Compose file's services, or gives those that are built a new version.
func (m *planMaker) fromCompose(ctx context.Context) error {
	if m.update != nil {
		for _, a := range m.plan.Apps {
			id, ok := m.update.Services[a.Name]
			if !ok {
				continue
			}
			i := slices.IndexFunc(m.existing, func(sv Service) bool { return sv.ID == id })
			if i < 0 {
				return ErrNotFound
			}
			if err := m.deploy(ctx, m.existing[i], m.source(), "cli"); err != nil {
				return err
			}
			m.res.Services = append(m.res.Services, id)
		}
		return nil
	}
	made, err := m.s.createPlanned(ctx, m.project, m.compose, m.existing, plannedOptions{Prefix: m.name, Node: m.node, Whole: m})
	if err != nil {
		return err
	}
	m.made = made
	byName := map[string]Service{} // by the name in the file, which is the app's in the plan
	for i, cs := range m.compose.Plan.Services {
		byName[cs.Name] = made[i]
		if cs.Title != "" {
			byName[cs.Title] = made[i]
		}
	}
	m.of, m.db, m.hosts = map[string]Service{}, map[string]Service{}, map[string]string{}
	for _, a := range m.plan.Apps {
		m.of[a.Name] = byName[a.Name]
		m.res.Services = append(m.res.Services, byName[a.Name].ID)
	}
	for _, d := range m.plan.Databases {
		if i := slices.IndexFunc(made, func(sv Service) bool { return sv.Template == d.Kind }); i >= 0 {
			m.db[d.Name] = made[i]
		}
	}
	for _, sv := range made {
		if sv.Kind != "app" {
			m.res.Services = append(m.res.Services, sv.ID)
		}
	}
	// What its env_file lines name is not in the file's own variables: it goes to the services.
	for _, a := range m.plan.Apps {
		domains, err := m.s.store.ListDomains(ctx, m.of[a.Name].ID, m.env.ID)
		if err != nil {
			return err
		}
		if len(domains) > 0 {
			m.hosts[a.Name] = domains[0].Hostname
		}
	}
	of := slices.Clone(m.plan.Variables)
	m.plan.Variables = slices.DeleteFunc(of, func(v plan.Variable) bool { return v.File == m.plan.Compose })
	for _, a := range m.plan.Apps {
		a.Port = 0 // the file has said it
		if err := m.variables(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

// built completes a Compose service that is built from the folder.
func (m *planMaker) built(ns *NewService, cs compose.Service) {
	if cs.Build == nil {
		return
	}
	i := slices.IndexFunc(m.plan.Apps, func(a plan.App) bool { return a.Name == cs.Name || cs.Title != "" && a.Name == cs.Title })
	if i < 0 {
		return
	}
	from := m.settings(m.plan.Apps[i])
	ns.Config.Source, ns.Config.Build = from.Source, from.Build
}

// deployPlanned deploys a Compose service: from the folder when it is built, from its image
// otherwise.
func (m *planMaker) deployPlanned(ctx context.Context, sv Service, cs compose.Service) error {
	if cs.Build != nil && m.src.Repo == "" {
		return m.deploy(ctx, sv, m.source(), "cli")
	}
	return m.deploy(ctx, sv, DeploymentSource{}, "create")
}

func (m *planMaker) source() DeploymentSource {
	return DeploymentSource{Upload: m.id.String(), UploadSHA256: m.src.SHA256, Message: m.in.Message}
}

// places are where the new cards go on the map, beside what is there.
func (m *planMaker) places() map[string][2]float64 {
	var nodes []layoutNode
	var edges [][2]string
	for _, a := range m.plan.Apps {
		nodes = append(nodes, layoutNode{ID: "app " + a.Name, Name: a.Name})
	}
	for _, d := range m.plan.Databases {
		nodes = append(nodes, layoutNode{ID: "db " + d.Name, Name: d.Name, Database: true})
		for _, a := range d.Apps {
			edges = append(edges, [2]string{"app " + a, "db " + d.Name})
		}
	}
	for _, v := range m.plan.Variables {
		for _, a := range v.Apps {
			if v.From == plan.FromAddress && v.Of != a {
				edges = append(edges, [2]string{"app " + a, "app " + v.Of})
			}
		}
	}
	offset := 0.0
	for _, sv := range m.existing {
		offset = max(offset, sv.CanvasX+layoutColumn)
	}
	out := layeredLayout(nodes, edges)
	for id, at := range out {
		out[id] = [2]float64{at[0] + offset, at[1]}
	}
	return out
}

// create adds a service, on the chosen server when there is one.
func (m *planMaker) create(ctx context.Context, ns NewService, at [2]float64) (Service, error) {
	ns.ProjectID, ns.CanvasX, ns.CanvasY, ns.Placed = m.project.ID, at[0], at[1], true
	if err := ns.Config.Validate(); err != nil {
		return Service{}, validationError{err}
	}
	sv, err := m.s.store.CreateService(ctx, ns)
	if err != nil {
		return sv, err
	}
	if m.node != nil && sv.Kind != "bucket" {
		if err := m.s.placeOn(ctx, m.project.ID, sv.ID, m.node.ID); err != nil {
			return sv, err
		}
	}
	m.made = append(m.made, sv)
	return sv, nil
}

// database finds or makes the database d of the plan. None is made when every variable that would
// name it has a value already.
func (m *planMaker) database(ctx context.Context, d plan.Database, places map[string][2]float64) (sv Service, isNew bool, err error) {
	if id := m.in.Databases[d.Kind]; id != "" && id != "new" {
		i := slices.IndexFunc(m.existing, func(sv Service) bool { return sv.ID.String() == id })
		if i < 0 || m.existing[i].Kind != "database" || !sameEngine(m.existing[i].Template, d.Kind) {
			return sv, false, validationError{fmt.Errorf("databases: %s is no %s database of this project", id, d.Name)}
		}
		m.db[d.Name] = m.existing[i]
		return m.existing[i], false, nil
	}
	needed := false
	for _, v := range m.plan.Variables {
		if v.From == plan.FromDatabase && v.Of == d.Name && !m.answered(v.Name) && slices.ContainsFunc(v.Apps, func(a string) bool { return m.lacks(a, v.Name) }) {
			needed = true
		}
	}
	if !needed {
		return sv, false, nil
	}
	if m.update != nil { // the one its apps already talk to
		if sv, ok, err := m.connected(ctx, d); ok || err != nil {
			m.db[d.Name] = sv
			return sv, false, err
		}
	}
	t, ok := templateByKey(d.Kind)
	if !ok {
		return sv, false, validationError{fmt.Errorf("there is no template for %s", d.Name)}
	}
	name := m.free(d.Name)
	slug := model.Slugify(name)
	cfg, vars, err := m.s.instantiate(t, d.Version, slug, "")
	if err != nil {
		return sv, false, validationError{err}
	}
	sv, err = m.create(ctx, NewService{Name: name, Slug: slug, Kind: "database", Template: t.Key, Icon: t.Icon, Config: cfg, Variables: vars, VolumeMount: t.MountPath}, places["db "+d.Name])
	if err == nil && sv.Slug != slug {
		err = ErrConflict // somebody took the name in this moment: its variables name the other one
	}
	m.db[d.Name] = sv
	return sv, true, err
}

// connected is the database of a kind that the apps to be updated already use.
func (m *planMaker) connected(ctx context.Context, d plan.Database) (Service, bool, error) {
	for _, id := range m.update.Services {
		vars, err := m.s.store.ListVariables(ctx, m.env.ID, &id, false)
		if err != nil {
			return Service{}, false, err
		}
		for _, v := range vars {
			for _, ref := range refRe.FindAllStringSubmatch(v.Value, -1) {
				for _, sv := range m.existing {
					if sv.Kind == "database" && sameEngine(sv.Template, d.Kind) && (strings.EqualFold(refScope(ref[1]), sv.Slug) || strings.EqualFold(refScope(ref[1]), sv.Name)) {
						return sv, true, nil
					}
				}
			}
		}
	}
	return Service{}, false, nil
}

// settings are an app's, in the words of a service.
func (m *planMaker) settings(a plan.App) model.ServiceConfig {
	cfg := model.ServiceConfig{}
	cfg.Source.RootDir = a.RootDir
	if m.src.Repo != "" {
		cfg.Source = model.SourceConfig{Type: model.SourceRepo, Repo: m.src.Repo, Branch: m.src.Branch, AutoDeploy: true,
			RootDir: strings.Trim(m.src.Path+"/"+a.RootDir, "/")}
	}
	cfg.Build = model.BuildConfig{Builder: a.Builder, DockerfilePath: a.Dockerfile, BuildCommand: a.BuildCommand, StaticDir: a.StaticDir}
	cfg.Deploy.StartCommand, cfg.Deploy.PreDeployCommand = a.Start, a.PreDeploy
	if start := strings.TrimSpace(m.in.Start[a.Name]); start != "" {
		cfg.Deploy.StartCommand = start
	}
	if a.Builder != "dockerfile" {
		cfg.Networking.Port = a.Port
	}
	return cfg
}

func (m *planMaker) app(ctx context.Context, a *plan.App, places map[string][2]float64) error {
	if sv, there := m.of[a.Name]; there {
		// Its settings are the person's. Only the command that fills a database that is new with
		// this version comes along.
		if a.PreDeploy == "" || !slices.ContainsFunc(m.plan.Databases, func(d plan.Database) bool {
			return slices.Contains(d.Apps, a.Name) && slices.ContainsFunc(m.made, func(sv Service) bool { return sv.ID == m.db[d.Name].ID })
		}) {
			return nil
		}
		inst, err := m.s.store.GetInstance(ctx, sv.ID, m.env.ID)
		if err != nil || inst.Config.Deploy.PreDeployCommand != "" {
			return err
		}
		inst.Config.Deploy.PreDeployCommand = a.PreDeploy
		return m.s.store.UpdateInstanceConfig(ctx, sv.ID, m.env.ID, inst.Config)
	}
	name := m.free(a.Name)
	sv, err := m.create(ctx, NewService{Name: name, Slug: model.Slugify(name), Kind: "app", Config: m.settings(*a), VolumeMount: a.Volume}, places["app "+a.Name])
	m.of[a.Name] = sv
	return err
}

// address gives a new app that answers requests its address at once: others may have to be told it
// before it runs.
func (m *planMaker) address(ctx context.Context, a plan.App) error {
	sv := m.of[a.Name]
	domains, err := m.s.store.ListDomains(ctx, sv.ID, m.env.ID)
	if err != nil {
		return err
	}
	if len(domains) > 0 {
		m.hosts[a.Name] = domains[0].Hostname
		return nil
	}
	if !a.Answers || m.s.baseDomain() == "" || m.update != nil && m.have[a.Name] != nil {
		return nil // one whose address was taken away stays without
	}
	host := m.s.generatedHost(ctx, sv, m.project, m.env, m.env.Slug == "production")
	err = m.s.store.atomically(ctx, func(ctx context.Context) error {
		_, err := m.s.store.CreateDomain(ctx, sv.ID, m.env.ID, host, "generated", nil)
		return err
	})
	if errors.Is(mapErr(err), ErrConflict) {
		return nil // somebody else's domain already: it gets another once it is live
	}
	m.hosts[a.Name] = host
	return err
}

func (m *planMaker) variables(ctx context.Context, a plan.App) error {
	set := map[string]string{}
	_, there := m.have[a.Name]
	put := func(k, v string) {
		if m.lacks(a.Name, k) {
			set[k] = v
		}
	}
	for k, v := range a.Env {
		put(k, v)
	}
	if a.Builder == "dockerfile" && a.Port > 0 && !there {
		put("PORT", strconv.Itoa(a.Port)) // the image says where it listens; one that reads PORT listens there too
	}
	for _, v := range m.plan.Variables {
		if !slices.Contains(v.Apps, a.Name) || !m.lacks(a.Name, v.Name) {
			continue
		}
		if m.answered(v.Name) {
			set[v.Name] = m.in.Answers[v.Name]
			continue
		}
		if slices.Contains(m.in.Without, v.Name) || v.From == plan.FromPerson {
			continue
		}
		value, err := m.fill(v)
		if err != nil {
			return err
		}
		if value != "" {
			set[v.Name] = value
		}
	}
	// What nobody planned was given for a reason: a value for every app of the folder.
	maps.Copy(set, m.extra)
	if len(set) == 0 {
		return nil
	}
	return m.s.store.UpsertVariables(ctx, m.project.ID, m.env.ID, ptr(m.of[a.Name].ID), set, nil)
}

func ptr[T any](v T) *T { return &v }

var planPart = regexp.MustCompile(`\{([A-Za-z_]+)\}`)

// fill makes the value of a variable that Servera knows.
func (m *planMaker) fill(v plan.Variable) (string, error) {
	switch v.From {
	case plan.FromDatabase:
		db, ok := m.db[v.Of]
		if !ok {
			return "", nil
		}
		return planPart.ReplaceAllStringFunc(v.Value, func(part string) string {
			return "${{" + db.Slug + "." + strings.Trim(part, "{}") + "}}"
		}), nil
	case plan.FromAddress:
		return m.addressOf(v), nil
	case plan.FromSecret:
		return planSecret(v.Value)
	}
	return v.Value, nil
}

// addressOf is the value of an address, "" when the app it belongs to has none.
func (m *planMaker) addressOf(v plan.Variable) string {
	sv, ok := m.of[v.Of]
	if !ok || m.hosts[v.Of] == "" && !strings.Contains(v.Value, "private}") {
		return ""
	}
	return m.at(v, sv.Slug, m.hosts[v.Of])
}

// at writes an address as references to the service that has it. A WebSocket's address has no
// variable of its own to refer to: it is written out.
func (j *planJob) at(v plan.Variable, slug, host string) string {
	port := "8080"
	if i := slices.IndexFunc(j.plan.Apps, func(a plan.App) bool { return a.Name == v.Of }); i >= 0 && j.plan.Apps[i].Port > 0 {
		port = strconv.Itoa(j.plan.Apps[i].Port)
	}
	ref := func(key string) string { return "${{" + slug + "." + key + "}}" }
	return planPart.ReplaceAllStringFunc(v.Value, func(part string) string {
		switch part {
		case "{private}":
			return "http://" + ref("SERVERA_PRIVATE_DOMAIN") + ":" + port
		case "{wsprivate}":
			return "ws://" + ref("SERVERA_PRIVATE_DOMAIN") + ":" + port
		case "{host}":
			return ref("SERVERA_PUBLIC_DOMAIN")
		case "{wsurl}":
			return "ws" + strings.TrimPrefix(j.s.openURL(host), "http")
		}
		return ref("SERVERA_PUBLIC_URL")
	})
}

// planSecret makes a secret in the form a plan asks for (plan.Variable.Value).
func planSecret(form string) (string, error) {
	kind, size, ok := strings.Cut(strings.Replace(form, "base64::", "base64-:", 1), ":")
	n, err := strconv.Atoi(size)
	if !ok || err != nil || n < 1 || n > 256 {
		return "", fmt.Errorf("a plan asks for a secret of an unknown form %q", form)
	}
	draw := func(n int) []byte {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		return b
	}
	switch kind {
	case "hex":
		return hex.EncodeToString(draw(n)), nil
	case "base64":
		return base64.StdEncoding.EncodeToString(draw(n)), nil
	case "base64-":
		return "base64:" + base64.StdEncoding.EncodeToString(draw(n)), nil
	case "list":
		var out []string
		for range n {
			out = append(out, base64.StdEncoding.EncodeToString(draw(16)))
		}
		return strings.Join(out, ","), nil
	}
	return "", fmt.Errorf("a plan asks for a secret of an unknown form %q", form)
}

// deploy queues a service's deployment, from the folder when src names it.
func (m *planMaker) deploy(ctx context.Context, sv Service, src DeploymentSource, trigger string) error {
	inst, err := m.s.store.GetInstance(ctx, sv.ID, m.env.ID)
	if err != nil {
		return err
	}
	if _, err := m.s.store.MovingDeployment(ctx, sv.ID, m.env.ID); err == nil {
		return conflictError{fmt.Errorf("%s is moving to another server: deploy it once the move is done", sv.Name)}
	}
	d := Deployment{ServiceID: sv.ID, EnvironmentID: m.env.ID, Trigger: trigger, TriggeredBy: &m.by, Config: inst.Config, NodeID: inst.NodeID, Source: src}
	if err := m.s.store.CreateDeployment(ctx, &d); err != nil {
		return err
	}
	// As enqueueDeployment: a Postgres runs with the start libraries of its extensions, and the
	// settings stay what they were.
	if eff := effectiveConfig(sv, inst.Config); eff.Deploy.StartCommand != inst.Config.Deploy.StartCommand {
		if err := m.s.store.SetDeploymentConfig(ctx, d.ID, eff); err != nil {
			return err
		}
	}
	m.res.Deployments = append(m.res.Deployments, d.ID)
	if src.Upload != "" {
		m.uploads = append(m.uploads, d.ID)
	}
	return nil
}
