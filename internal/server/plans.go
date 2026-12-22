package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/archive"
	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/plan"
)

// ---- A dropped folder becomes a running app (ADR 0106) ------------------------------------------
//
// POST /plans takes a packed folder and answers what Servera makes of it: internal/archive reads it
// without unpacking anything, internal/plan decides. The folder waits an hour, without what no build
// needs. POST /plans/{planID}/apply (planapply.go) makes everything the plan names, or nothing.

const (
	planLife    = time.Hour
	plansKept   = 5       // of one person; an older one makes room
	planReserve = 1 << 30 // of the disk, for everything else that lives on it
	planTime    = 3 * time.Minute
)

// planSlots bounds how many folders are read at once: reading one is work for the processor, and a
// person's folder must not slow down everybody's dashboard. planTurns gives each person one of them:
// somebody who sends ten folders holds up nobody else.
var (
	planSlots = make(chan struct{}, 2)
	planTurns sync.Map // of user ids, to chan struct{}
)

// planTurn waits until a folder of this person may be read.
func planTurn(ctx context.Context, user uuid.UUID) (done func(), err error) {
	turn, _ := planTurns.LoadOrStore(user, make(chan struct{}, 1))
	own := turn.(chan struct{})
	select {
	case own <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case planSlots <- struct{}{}:
		return func() { <-planSlots; <-own }, nil
	case <-ctx.Done():
		<-own
		return nil, ctx.Err()
	}
}

var planRoutes = []route{
	{Method: http.MethodPost, Path: "/plans", Access: accessMember, NoAsk: onlyAdds, Status: http.StatusCreated,
		Description: "Say what Servera makes of a folder, without making anything. The body is the folder as a .tar.gz or a .zip (at most 1 GiB), or JSON that names a repository. " +
			"The plan and the folder are kept for an hour. Files with secrets, installed packages and build output are left out of what is kept, and named in plan.left; " +
			"of a .env only the names of its variables are used. With a project or a service, or when the same person dropped the folder before, update says which services a new version would go to.",
		Request: createPlanRequest{}, Response: planResponse{}, RequestContentType: "application/gzip,application/zip,application/json", Handler: (*Server).createPlan},
	{Method: http.MethodPost, Path: "/plans/{planID}/apply", Access: accessMember, NoAsk: shipsCode, Status: http.StatusCreated,
		Description: "Make everything the plan names (project, services, databases, variables) and deploy it, or make nothing. " +
			"While a value that only a person knows is missing the answer is 422 with the code missing and the list of what is missing. Applying a plan again answers what the first time made.",
		Request: applyPlanRequest{}, Response: appliedPlan{}, Handler: (*Server).applyPlan},
}

type createPlanRequest struct {
	Name          string     `query:"name" json:"-" description:"The folder's name."`
	ProjectID     *uuid.UUID `query:"project" json:"-" description:"The project it is meant for; without one, a new project."`
	EnvironmentID *uuid.UUID `query:"environment" json:"-" description:"An environment of the project; production when it is left out."`
	ServiceID     *uuid.UUID `query:"service" json:"-" description:"A service the folder is a new version of. What else is in the folder is left alone."`
	WorkspaceID   *uuid.UUID `query:"workspace" json:"-" description:"For a new project. Defaults to the person's first workspace."`
	planRepository
}

// planRepository names a repository instead of sending a folder.
type planRepository struct {
	Repository string `json:"repository,omitempty" description:"Instead of an archive: a GitHub owner/name, or a repository's https URL."`
	Branch     string `json:"branch,omitempty" description:"The repository's default branch when it is left out."`
	Path       string `json:"path,omitempty" description:"Only this folder of the repository."`
}

type planResponse struct {
	ID        uuid.UUID `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
	Plan      plan.Plan `json:"plan"`
	// Update is there when the project already has these apps from an earlier folder.
	Update *planUpdate `json:"update,omitempty" description:"The project already has these apps from an earlier folder: with update set, apply deploys a new version of them."`
	// Databases are the project's own that the plan's could be instead of new ones.
	Databases []planChoice `json:"databases" nullable:"false" description:"Databases the project already has, of the kinds the plan needs."`
	// Address says whether an app that answers gets an address.
	Address bool `json:"address" description:"Whether an app is reachable from outside once it answers. False on an installation without a domain."`
}

type planChoice struct {
	Kind      string    `json:"kind"`
	ServiceID uuid.UUID `json:"serviceId"`
	Name      string    `json:"name"`
}

// planUpdate is where a new version of the folder would go.
type planUpdate struct {
	ProjectID     uuid.UUID            `json:"projectId"`
	Project       string               `json:"project"`
	EnvironmentID uuid.UUID            `json:"environmentId"`
	Environment   string               `json:"environment"`
	Services      map[string]uuid.UUID `json:"services" nullable:"false" description:"The service of each app that is already there, by the app's name in the plan."`
	Ask           []string             `json:"ask" nullable:"false" description:"The variables that are new since, and only a person knows. The others keep the values they have."`
	Address       string               `json:"address,omitempty" description:"The address of what the new version replaces."`
}

// FolderSource says which folder an upload is a version of. The next version is recognized by it.
type FolderSource struct {
	Name    string    `json:"name"`
	By      uuid.UUID `json:"by" description:"Who sent it."`
	Stack   string    `json:"stack,omitempty"`
	Compose string    `json:"compose,omitempty" description:"The hash of its Compose file."`
	Without []string  `json:"without,omitempty" description:"The variables it goes without on purpose: they are not asked for again."`
}

// planSource is what a plan was made of.
type planSource struct {
	SHA256  string      `json:"sha256,omitempty"`
	Compose string      `json:"compose,omitempty"` // the Compose file's text
	Repo    string      `json:"repo,omitempty"`
	Branch  string      `json:"branch,omitempty"`
	Path    string      `json:"path,omitempty"`
	Update  *planUpdate `json:"update,omitempty"`
	// Code are the directories a Compose file lays over its own images (plan.CodeMounts).
	Code map[string][]string `json:"code,omitempty"`
	// Changed is what a new version of each app brings, by the app's name (uploadChange).
	Changed map[string]string `json:"changed,omitempty"`
}

type storedPlan struct {
	ID      uuid.UUID `json:"-"`
	Plan    plan.Plan
	Source  planSource
	Result  []byte    `json:"-"`
	Expires time.Time `json:"-"`
}

func (s *Server) planDir() string { return filepath.Join(s.cfg.DataDir, "plans") }

func (s *Server) planFile(id uuid.UUID) string {
	return filepath.Join(s.planDir(), id.String()+".tar.gz")
}

// planTarget is where a plan is meant to go: a project the caller may create services in, or a
// workspace they may create a project in.
func (s *Server) planTarget(r *http.Request, min string, projectID, environmentID, workspaceID *uuid.UUID) (p *Project, env *Environment, ws uuid.UUID, err error) {
	ctx := r.Context()
	if projectID != nil {
		if err := s.authorizeProject(r, *projectID, min); err != nil {
			return nil, nil, ws, err
		}
		got, err := s.store.GetProject(ctx, *projectID)
		if err != nil {
			return nil, nil, ws, err
		}
		e, err := s.planEnvironment(ctx, got.ID, environmentID)
		if err != nil {
			return nil, nil, ws, err
		}
		return &got, &e, got.WorkspaceID, nil
	}
	who := principal(ctx)
	if who.Scope.restricted() {
		return nil, nil, ws, errRestrictedToken
	}
	if workspaceID != nil {
		role, err := s.store.WorkspaceRole(ctx, who.UserID, *workspaceID)
		if err != nil || !can(role, min) {
			return nil, nil, ws, errForbidden
		}
		return nil, nil, *workspaceID, nil
	}
	all, err := s.store.UserWorkspaces(ctx, who.UserID)
	if err != nil {
		return nil, nil, ws, err
	}
	i := slices.IndexFunc(all, func(w Workspace) bool { return can(w.Role, min) })
	if i < 0 {
		return nil, nil, ws, errForbidden
	}
	return nil, nil, all[i].ID, nil
}

// planEnvironment is the environment a folder goes to: the one that is named, production, or the
// project's first that no pull request made.
func (s *Server) planEnvironment(ctx context.Context, projectID uuid.UUID, id *uuid.UUID) (Environment, error) {
	envs, err := s.store.ListEnvironments(ctx, projectID)
	if err != nil {
		return Environment{}, err
	}
	if id != nil {
		if i := slices.IndexFunc(envs, func(e Environment) bool { return e.ID == *id }); i >= 0 {
			return envs[i], nil
		}
		return Environment{}, ErrNotFound
	}
	envs = slices.DeleteFunc(envs, func(e Environment) bool { return e.Preview != nil })
	if len(envs) == 0 {
		return Environment{}, ErrNotFound
	}
	if i := slices.IndexFunc(envs, func(e Environment) bool { return e.Slug == "production" }); i > 0 {
		return envs[i], nil
	}
	return envs[0], nil
}

// POST /plans
func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	var in createPlanRequest
	q := r.URL.Query()
	in.Name = q.Get("name")
	for key, to := range map[string]**uuid.UUID{"project": &in.ProjectID, "environment": &in.EnvironmentID, "service": &in.ServiceID, "workspace": &in.WorkspaceID} {
		if v := q.Get(key); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, key+" is not an id")
				return
			}
			*to = &id
		}
	}
	var target *Service
	if in.ServiceID != nil {
		sv, err := s.store.GetService(r.Context(), *in.ServiceID)
		if err == nil && (sv.Kind != "app" || in.ProjectID != nil && *in.ProjectID != sv.ProjectID) {
			err = ErrNotFound
		}
		if err != nil {
			s.refusePlan(w, r, err)
			return
		}
		target, in.ProjectID = &sv, &sv.ProjectID
	}
	p, env, ws, err := s.planTarget(r, routeAccess(r), in.ProjectID, in.EnvironmentID, in.WorkspaceID)
	if err != nil {
		s.refusePlan(w, r, err)
		return
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "application/json" {
		if err := decode(r, &in.planRepository); err != nil {
			s.fail(w, err)
			return
		}
	}

	id := ids.New()
	if err := os.MkdirAll(s.planDir(), 0o700); err != nil {
		s.refusePlan(w, r, err)
		return
	}
	raw := filepath.Join(s.planDir(), id.String()+".part")
	defer os.Remove(raw)
	src := planSource{}
	body, size := io.Reader(r.Body), r.ContentLength
	if in.Repository != "" {
		repo, err := s.repositoryArchive(r.Context(), ws, in.planRepository)
		if err != nil {
			s.refusePlan(w, r, err)
			return
		}
		defer repo.body.Close()
		body, size, in.Name = repo.body, -1, repo.name
		src.Repo, src.Branch, src.Path = repo.repo, repo.branch, strings.Trim(in.Path, "/")
	}
	if err := s.receivePlan(raw, body, size); err != nil {
		s.refusePlan(w, r, err)
		return
	}

	done, err := planTurn(r.Context(), principal(r.Context()).UserID)
	if err != nil {
		s.refusePlan(w, r, err)
		return
	}
	defer done()
	made, err := s.makePlan(r.Context(), id, raw, in.Name, &src)
	kept := false
	defer func() {
		if !kept {
			_ = os.Remove(s.planFile(id))
		}
	}()
	if err != nil {
		s.refusePlan(w, r, err)
		return
	}
	out := planResponse{ID: id, ExpiresAt: time.Now().Add(planLife), Plan: *made, Databases: []planChoice{}, Address: s.baseDomain() != ""}
	if src.Repo == "" && made.Kind != plan.KindUnclear {
		if out.Update, err = s.updateOf(r.Context(), p, env, ws, target, made, &src); err != nil {
			s.fail(w, err)
			return
		}
		if out.Update != nil {
			src.Changed = s.planChanges(r.Context(), out.Update, s.planFile(id))
		}
	}
	src.Update, out.Plan = out.Update, *made
	if p != nil && made.Compose == "" { // the services of a Compose file name its own databases
		if out.Databases, err = s.databasesFor(r.Context(), p.ID, made); err != nil {
			s.fail(w, err)
			return
		}
	}
	gone, err := s.store.CreatePlan(r.Context(), storedPlan{ID: id, Plan: *made, Source: src, Expires: out.ExpiresAt}, principal(r.Context()).UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	kept = true
	for _, old := range gone {
		_ = os.Remove(s.planFile(old))
	}
	writeJSON(w, http.StatusCreated, out)
}

var (
	errPlanSpace = errors.New("the server's disk is too full for this folder")
	errPlanSlow  = errors.New("reading this folder takes too long: name what the app does not need in a .gitignore")
)

// roomyWriter writes as long as the disk has room for everything else that lives on it: how large
// something is to become is often known only at its end, and others write at the same time.
type roomyWriter struct {
	io.Writer
	dir   string
	since int
}

func (w *roomyWriter) Write(p []byte) (int, error) {
	if w.since += len(p); w.since > 16<<20 {
		w.since = 0
		if free, ok := freeSpace(w.dir); ok && free < planReserve {
			return 0, errPlanSpace
		}
	}
	return w.Writer.Write(p)
}

// receivePlan writes what was sent to a file, as far as the limits and the disk allow.
func (s *Server) receivePlan(name string, body io.Reader, size int64) error {
	if size > archive.MaxPacked {
		return validationError{errTooLarge}
	}
	if free, ok := freeSpace(s.planDir()); ok && free < planReserve+2*max(size, 0) {
		return errPlanSpace
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(&roomyWriter{Writer: f, dir: s.planDir()}, io.LimitReader(body, archive.MaxPacked+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, errPlanSpace):
		return errPlanSpace
	case err != nil:
		return errUnfinished
	case n > archive.MaxPacked:
		return validationError{errTooLarge}
	case n == 0:
		return validationError{errors.New("send a folder as a .zip or a .tar.gz, or name a repository")}
	}
	return nil
}

var (
	errTooLarge   = errors.New("the folder is larger than 1 GB once it is packed")
	errUnfinished = errors.New("the folder did not arrive completely: try again")

	errRestrictedToken = errors.New("a restricted token cannot create projects: name the project to add to")
)

// freeSpace is how much a disk still takes.
func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true //nolint:unconvert // their types differ between systems
}

func (s *Server) refusePlan(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case r.Context().Err() != nil: // whoever sent it is gone
		writeError(w, http.StatusBadRequest, errUnfinished.Error())
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusUnprocessableEntity, errPlanSlow.Error())
	case errors.Is(err, archive.ErrRefused):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, errUnfinished):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errRestrictedToken):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errPlanSpace), errors.Is(err, syscall.ENOSPC):
		writeError(w, http.StatusInsufficientStorage, errPlanSpace.Error())
	case errors.Is(err, errRepoUnreadable):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		s.fail(w, err)
	}
}

// makePlan reads the folder, decides what becomes of it, and keeps what a build needs.
func (s *Server) makePlan(ctx context.Context, id uuid.UUID, raw, name string, src *planSource) (*plan.Plan, error) {
	ctx, cancel := context.WithTimeout(ctx, planTime)
	defer cancel()
	in, err := os.Open(raw)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	read := archive.Read
	if src.Repo != "" {
		read = archive.ReadRepository
	}
	folder, err := read(ctx, in)
	if err != nil {
		return nil, err
	}
	// The folder's own name, unless it was dropped with the one around it.
	if folder.Name != "" && (name == "" || src.Repo == "") {
		name = folder.Name
	}
	tree := folder.Tree
	if src.Path != "" {
		if !tree.HasDir(src.Path) {
			return nil, validationError{fmt.Errorf("the repository has no folder %s", src.Path)}
		}
		tree, name = tree.Sub(src.Path), src.Path
	}
	made := plan.Make(name, tree, plan.Options{Compose: compose.Options{Offered: offeredVersions, Buckets: s.storageEnabled()}})
	made.Left = folder.Left
	if made.Left == nil || src.Repo != "" {
		made.Left = []plan.Left{}
	}
	if src.Repo != "" { // a .env in the repository is there for the build too: nobody has to send it
		for i := range made.Variables {
			if v := &made.Variables[i]; v.Own {
				v.Own, v.Optional = false, v.From == plan.FromPerson
			}
		}
		for i := range made.Databases {
			made.Databases[i].Elsewhere = false
		}
	}
	if s.baseDomain() == "" {
		withoutAddress(made)
	}
	if made.Compose != "" {
		src.Compose, src.Code = tree.Text(made.Compose), made.CodeMounts()
	}
	if src.Repo != "" || made.Kind == plan.KindUnclear {
		return made, nil // a repository is read again by whoever builds it
	}
	also := map[string]string{}
	for _, a := range made.Apps {
		if a.Page != "" {
			also[pathIn(a.Dir, a.StaticDir, "index.html")] = pathIn(a.Dir, a.StaticDir, a.Page)
		}
	}
	h := sha256.New()
	out, err := os.OpenFile(s.planFile(id), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	err = folder.Write(ctx, io.MultiWriter(&roomyWriter{Writer: out, dir: s.planDir()}, h), also)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	src.SHA256 = hex.EncodeToString(h.Sum(nil))
	return made, err
}

func pathIn(parts ...string) string {
	return strings.TrimPrefix(filepath.ToSlash(filepath.Join(parts...)), "./")
}

// withoutAddress is for an installation without a domain: an app has no address that could be
// filled in, so what wants one is left to the person, and never asked for.
func withoutAddress(p *plan.Plan) {
	for i := range p.Variables {
		if v := &p.Variables[i]; v.From == plan.FromAddress && !strings.Contains(v.Value, "private}") {
			v.From, v.Of, v.Value, v.Optional = plan.FromPerson, "", "", true
			v.Hint = "the address of the app, once this installation has a domain"
		}
	}
}

// nameLimit is how long looking for the name of a version may take: whoever sent it waits meanwhile.
const nameLimit = 20 * time.Second

// planChanges says for each app of a plan what its new version brings. Services that were sent the same
// folder, as those of a stack are, are compared with it once.
func (s *Server) planChanges(ctx context.Context, u *planUpdate, file string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, nameLimit)
	defer cancel()
	out, said := map[string]string{}, map[uuid.UUID]string{}
	for name, service := range u.Services {
		last, err := s.store.UploadBefore(ctx, service, u.EnvironmentID, nil)
		if err != nil {
			continue
		}
		if _, known := said[last]; !known {
			said[last] = s.uploadChange(ctx, last, file)
		}
		out[name] = said[last]
	}
	return out
}

// uploadChange says what is different in a folder from one that was sent before, for the name of its
// version. It is empty when that is not known: the one before is gone, or they are too large to be read
// in time.
func (s *Server) uploadChange(ctx context.Context, before uuid.UUID, file string) string {
	was, err := os.Open(filepath.Join(s.uploadDir(), before.String()+".tar.gz"))
	if err != nil {
		return ""
	}
	defer was.Close()
	now, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer now.Close()
	words, err := archive.Changed(ctx, was, now)
	if err != nil {
		s.log.Debug("what an upload changes", "before", before, "err", err)
	}
	return words
}

// databasesFor are the databases a project already has, of the kinds a plan needs.
func (s *Server) databasesFor(ctx context.Context, projectID uuid.UUID, p *plan.Plan) ([]planChoice, error) {
	out := []planChoice{}
	services, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, d := range p.Databases {
		for _, sv := range services {
			if sv.Kind == "database" && sv.StandbyOf == nil && sameEngine(sv.Template, d.Kind) {
				out = append(out, planChoice{Kind: d.Kind, ServiceID: sv.ID, Name: sv.Name})
			}
		}
	}
	return out, nil
}

// sameEngine reports whether a database made from one template serves for another: MariaDB answers
// MySQL's clients, and Redis is Valkey to its own.
func sameEngine(have, want string) bool {
	family := map[string]string{"mariadb": "mysql", "redis": "valkey"}
	name := func(k string) string {
		if f := family[k]; f != "" {
			return f
		}
		return k
	}
	return have != "" && name(have) == name(want)
}

// noName are what folders are called that say nothing about what is in them: another one of that name
// is more likely something else than a new version. The dashboard calls a lone page "website".
var noName = map[string]bool{"website": true, "site": true, "www": true, "html": true, "web": true, "app": true, "dist": true, "build": true, "out": true, "public": true, "src": true,
	"new-folder": true, "untitled-folder": true, "downloads": true, "desktop": true, "project": true, "test": true}

// updateOf finds the services this folder is a new version of: the one that is named, those of the
// project it was dropped on, or, when it was dropped where a new project would be made, those that
// the same person's folder of the same name went to.
func (s *Server) updateOf(ctx context.Context, p *Project, env *Environment, ws uuid.UUID, target *Service, made *plan.Plan, src *planSource) (*planUpdate, error) {
	home := p == nil
	if home {
		if len(made.Apps) == 0 || noName[model.Slugify(made.Name)] {
			return nil, nil
		}
		found, err := s.store.ProjectOfFolder(ctx, ws, principal(ctx).UserID, made.Name)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		e, err := s.planEnvironment(ctx, found.ID, nil)
		if err != nil {
			return nil, nil //nolint:nilerr // a project without an environment takes no new version
		}
		p, env = &found, &e
	}
	uploaded, err := s.store.UploadedServices(ctx, p.ID, env.ID)
	if err != nil {
		return nil, err
	}
	u := &planUpdate{ProjectID: p.ID, Project: p.Name, EnvironmentID: env.ID, Environment: env.Name, Services: map[string]uuid.UUID{}, Ask: []string{}}
	was := map[uuid.UUID]*FolderSource{}
	for _, sv := range uploaded {
		was[sv.ID] = sv.Folder
	}
	if target != nil {
		name, err := s.onlyFor(ctx, made, *target, env.ID)
		if err != nil {
			return nil, err
		}
		u.Services[name] = target.ID
	} else {
		taken := map[uuid.UUID]bool{}
		for _, a := range made.Apps {
			if a.Image != "" {
				continue
			}
			for _, sv := range uploaded {
				if home && (sv.Folder == nil || sv.Folder.Name != made.Name || sv.Folder.Stack != a.Stack) {
					continue // the project is this person's folder, but this app of it is not
				}
				if !taken[sv.ID] && sv.RootDir == a.RootDir && isCalled(sv.Name, sv.Slug, a.Name) {
					u.Services[a.Name], taken[sv.ID] = sv.ID, true
					break
				}
			}
		}
	}
	if len(u.Services) == 0 {
		return nil, nil
	}
	have, _, err := s.variablesOf(ctx, env.ID, u.Services)
	if err != nil {
		return nil, err
	}
	if made.Compose != "" {
		if same, err := s.composeUpdate(ctx, u, made, src, was, have); err != nil || !same {
			return nil, err
		}
	}
	for _, v := range made.Variables {
		if v.From == plan.FromPerson && !v.Optional && (made.Compose == "" || v.File != made.Compose) && slices.ContainsFunc(v.Apps, func(a string) bool { return have.lacks(a, v.Name) }) {
			u.Ask = append(u.Ask, v.Name)
		}
	}
	for _, a := range made.Apps {
		id, ok := u.Services[a.Name]
		if !ok || u.Address != "" {
			continue
		}
		domains, err := s.store.ListDomains(ctx, id, env.ID)
		if err != nil {
			return nil, err
		}
		if len(domains) > 0 {
			u.Address = domains[0].Hostname
		}
	}
	return u, nil
}

// isCalled reports whether a service has the name of an app: its card may be called something else
// by now, its name on the network stays.
func isCalled(name, slug, app string) bool {
	return strings.EqualFold(name, app) || slug == model.Slugify(app)
}

// onlyFor cuts the plan down to the one app that is a new version of a service, and says its name.
func (s *Server) onlyFor(ctx context.Context, p *plan.Plan, sv Service, envID uuid.UUID) (string, error) {
	inst, err := s.store.GetInstance(ctx, sv.ID, envID)
	if err != nil {
		return "", err
	}
	if inst.Config.Source.Type != "" {
		return "", conflictError{fmt.Errorf("%s does not run what is sent to it: it is deployed from its repository or image", sv.Name)}
	}
	root := strings.Trim(strings.TrimPrefix(inst.Config.Source.RootDir, "./"), "/")
	apps := slices.DeleteFunc(slices.Clone(p.Apps), func(a plan.App) bool { return a.Image != "" })
	var others []string
	for _, a := range apps {
		others = append(others, a.Name)
	}
	for _, fits := range []func(plan.App) bool{
		func(plan.App) bool { return true },
		func(a plan.App) bool { return a.RootDir == root },
		func(a plan.App) bool { return isCalled(sv.Name, sv.Slug, a.Name) },
	} {
		if rest := slices.DeleteFunc(slices.Clone(apps), func(a plan.App) bool { return !fits(a) }); len(rest) > 0 {
			apps = rest
		}
		if len(apps) == 1 {
			break
		}
	}
	if len(apps) != 1 {
		return "", validationError{fmt.Errorf("there is %s in this folder, and nothing says which of them is %s", strings.Join(others, " and "), sv.Name)}
	}
	name := apps[0].Name
	if len(others) > 1 {
		p.Notes = append(p.Notes, fmt.Sprintf("Only %s gets a new version: %s of this folder stays as it is.", sv.Name, strings.Join(slices.DeleteFunc(others, func(n string) bool { return n == name }), " and ")))
	}
	p.Apps, p.Summary = apps, apps[0].Stack
	p.Variables = slices.DeleteFunc(p.Variables, func(v plan.Variable) bool { return !slices.Contains(v.Apps, name) })
	for i := range p.Variables {
		p.Variables[i].Apps = []string{name}
	}
	p.Databases = slices.DeleteFunc(p.Databases, func(d plan.Database) bool { return !slices.Contains(d.Apps, name) })
	return name, nil
}

// hasVariables are the variables that apps which are there need nothing for: those they see, their
// own and the shared ones, and those they go without on purpose.
type hasVariables map[string]map[string]bool

func (h hasVariables) lacks(app, name string) bool { return !h[app][name] }

func (s *Server) variablesOf(ctx context.Context, envID uuid.UUID, services map[string]uuid.UUID) (hasVariables, map[string][]string, error) {
	out, without := hasVariables{}, map[string][]string{}
	shared, err := s.store.ListVariables(ctx, envID, nil, false)
	if err != nil {
		return nil, nil, err
	}
	for app, id := range services {
		out[app] = map[string]bool{}
		own, err := s.store.ListVariables(ctx, envID, &id, false)
		if err != nil {
			return nil, nil, err
		}
		for _, v := range append(own, shared...) {
			out[app][v.Key] = true
		}
		was, err := s.store.FolderOf(ctx, id, envID)
		if err != nil {
			return nil, nil, err
		}
		without[app] = was.Without
		for _, name := range was.Without {
			out[app][name] = true
		}
	}
	return out, without, nil
}

// ---- store --------------------------------------------------------------------------------------

// CreatePlan keeps a plan, and drops the person's oldest beyond the few that are kept.
func (s *Store) CreatePlan(ctx context.Context, p storedPlan, userID uuid.UUID) (gone []uuid.UUID, err error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plans (id,user_id,sealed,expires_at) VALUES ($1,$2,$3,$4)`, p.ID, userID, s.box.Seal(raw, p.ID[:]), p.Expires); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `DELETE FROM plans WHERE id IN (SELECT id FROM plans WHERE user_id=$1 AND result IS NULL ORDER BY created_at DESC, id DESC OFFSET $2) RETURNING id`, userID, plansKept)
		if err != nil {
			return err
		}
		gone, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return gone, err
}

// LockPlan reads a person's plan and holds it for the transaction the context carries: a second
// apply waits here, and then sees what the first one made. One that was applied has only its result.
func (s *Store) LockPlan(ctx context.Context, id, userID uuid.UUID) (storedPlan, error) {
	p := storedPlan{ID: id}
	var sealed []byte
	err := s.db.QueryRow(ctx, `SELECT sealed,result FROM plans WHERE id=$1 AND user_id=$2 AND expires_at>now() FOR UPDATE`, id, userID).Scan(&sealed, &p.Result)
	if err != nil || p.Result != nil {
		return p, mapErr(err)
	}
	raw, err := s.box.Open(sealed, id[:])
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(raw, &p)
}

func (s *Store) SetPlanResult(ctx context.Context, id uuid.UUID, result []byte) error {
	_, err := s.db.Exec(ctx, `UPDATE plans SET result=$2, sealed='' WHERE id=$1`, id, result)
	return err
}

// uploadedService is an app that runs what was sent to it, not a repository or an image.
type uploadedService struct {
	ID      uuid.UUID
	Name    string
	Slug    string
	RootDir string
	Folder  *FolderSource // of its last upload; nil when Servera did not plan that one
}

// lastUpload is the last upload deployed of a service, and the folder it is a version of. A deployment that
// repeated it before the folder was carried along does not say so itself: the one that brought it does.
const lastUpload = `SELECT (SELECT f.source->'folder' FROM deployments f WHERE f.service_id=d.service_id AND f.source->>'upload'=d.source->>'upload' AND f.source ? 'folder' LIMIT 1) AS folder
	FROM deployments d WHERE d.service_id=%s AND d.environment_id=$2 AND coalesce(d.source->>'upload','')<>'' ORDER BY d.created_at DESC LIMIT 1`

// UploadedServices are the apps of an environment that run what was sent to them.
func (s *Store) UploadedServices(ctx context.Context, projectID, envID uuid.UUID) ([]uploadedService, error) {
	rows, err := s.db.Query(ctx, `SELECT sv.id, sv.name, sv.slug, coalesce(i.config->'source'->>'rootDir',''), d.folder FROM services sv
		JOIN service_instances i ON i.service_id=sv.id AND i.environment_id=$2
		JOIN LATERAL (`+fmt.Sprintf(lastUpload, "sv.id")+`) d ON true
		WHERE sv.project_id=$1 AND sv.deleted_at IS NULL AND sv.kind='app' AND coalesce(i.config->'source'->>'type','')='' ORDER BY sv.created_at`, projectID, envID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[uploadedService])
}

// FolderOf is the folder a service's last upload is a version of; an empty one when that is not known.
func (s *Store) FolderOf(ctx context.Context, serviceID, envID uuid.UUID) (out FolderSource, err error) {
	var f *FolderSource
	err = mapErr(s.db.QueryRow(ctx, fmt.Sprintf(lastUpload, "$1"), serviceID, envID).Scan(&f))
	if errors.Is(err, ErrNotFound) {
		return out, nil
	}
	if f != nil {
		out = *f
	}
	return out, err
}

// UploadBefore is what a service was last sent, or last before a moment.
func (s *Store) UploadBefore(ctx context.Context, serviceID, envID uuid.UUID, before *time.Time) (id uuid.UUID, err error) {
	return id, mapErr(s.db.QueryRow(ctx, `SELECT (source->>'upload')::uuid FROM deployments WHERE service_id=$1 AND environment_id=$2 AND ($3::timestamptz IS NULL OR created_at<$3)
		AND coalesce(source->>'upload','')<>'' ORDER BY created_at DESC LIMIT 1`, serviceID, envID, before).Scan(&id))
}

// ProjectOfFolder is the workspace's project that a person's folder of this name went to last. What was only
// deployed again since, by a changed variable or a move, does not count: nobody sent the folder there.
func (s *Store) ProjectOfFolder(ctx context.Context, ws, user uuid.UUID, name string) (Project, error) {
	return scanProject(s.db.QueryRow(ctx, `SELECT `+projectCols+` FROM projects WHERE id = (SELECT p.id FROM deployments d
		JOIN services sv ON sv.id=d.service_id AND sv.deleted_at IS NULL JOIN projects p ON p.id=sv.project_id AND p.deleted_at IS NULL
		WHERE p.workspace_id=$1 AND d.source->'folder'->>'by'=$2 AND d.source->'folder'->>'name'=$3 AND d.trigger='cli' ORDER BY d.created_at DESC LIMIT 1)`, ws, user.String(), name))
}

// prunePlans forgets the plans whose hour is over, and removes every folder that belongs to none:
// one whose plan was applied or never finished.
func (s *Server) prunePlans(ctx context.Context) {
	rows, err := s.store.db.Query(ctx, `DELETE FROM plans WHERE expires_at<=now() RETURNING id`)
	if err != nil {
		s.log.Warn("old plans", "err", err)
		return
	}
	rows.Close()
	files, err := os.ReadDir(s.planDir())
	if err != nil {
		return
	}
	for _, f := range files {
		info, err := f.Info()
		if err != nil || time.Since(info.ModTime()) < time.Minute {
			continue
		}
		name, ending, _ := strings.Cut(f.Name(), ".")
		id, err := uuid.Parse(name)
		if err != nil {
			continue
		}
		if ending == "part" {
			if time.Since(info.ModTime()) > planLife { // still arriving, or left by a restart
				_ = os.Remove(filepath.Join(s.planDir(), f.Name()))
			}
			continue
		}
		var waiting bool
		if err := s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plans WHERE id=$1 AND result IS NULL)`, id).Scan(&waiting); err == nil && !waiting {
			_ = os.Remove(filepath.Join(s.planDir(), f.Name()))
		}
	}
}
