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
)

// planSlots bounds how many folders are read at once: reading one is work for the processor, and a
// person's folder must not slow down everybody's dashboard.
var planSlots = make(chan struct{}, 2)

var planRoutes = []route{
	{Method: http.MethodPost, Path: "/plans", Access: accessMember, NoAsk: onlyAdds, Status: http.StatusCreated,
		Description: "Say what Servera makes of a folder, without making anything. The body is the folder as a .tar.gz or a .zip (at most 1 GiB), or JSON that names a repository. " +
			"The plan and the folder are kept for an hour. Files with secrets, installed packages and build output are left out of what is kept, and named in plan.left; " +
			"of a .env only the names of its variables are used. With a project, or when the folder was dropped before, update says which services a new version would go to.",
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
}

type storedPlan struct {
	ID      uuid.UUID
	Plan    plan.Plan
	Source  planSource
	Result  []byte
	Expires time.Time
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
	for key, to := range map[string]**uuid.UUID{"project": &in.ProjectID, "environment": &in.EnvironmentID, "workspace": &in.WorkspaceID} {
		if v := q.Get(key); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, key+" is not an id")
				return
			}
			*to = &id
		}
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

	select {
	case planSlots <- struct{}{}:
		defer func() { <-planSlots }()
	case <-r.Context().Done():
		return
	}
	made, err := s.makePlan(r.Context(), id, raw, in.Name, &src)
	if err != nil {
		_ = os.Remove(s.planFile(id))
		s.refusePlan(w, r, err)
		return
	}
	out := planResponse{ID: id, ExpiresAt: time.Now().Add(planLife), Plan: *made, Databases: []planChoice{}, Address: s.baseDomain() != ""}
	if src.Repo == "" {
		if out.Update, err = s.updateOf(r, p, env, ws, made); err != nil {
			_ = os.Remove(s.planFile(id))
			s.fail(w, err)
			return
		}
	}
	src.Update = out.Update
	if p != nil {
		if out.Databases, err = s.databasesFor(r.Context(), p.ID, made); err != nil {
			_ = os.Remove(s.planFile(id))
			s.fail(w, err)
			return
		}
	}
	gone, err := s.store.CreatePlan(r.Context(), storedPlan{ID: id, Plan: *made, Source: src, Expires: out.ExpiresAt}, principal(r.Context()).UserID)
	if err != nil {
		_ = os.Remove(s.planFile(id))
		s.fail(w, err)
		return
	}
	for _, old := range gone {
		_ = os.Remove(s.planFile(old))
	}
	writeJSON(w, http.StatusCreated, out)
}

var errPlanSpace = errors.New("the server's disk is too full for this folder")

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
	n, err := io.Copy(f, io.LimitReader(body, archive.MaxPacked+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case errors.Is(err, syscall.ENOSPC):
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
	err = folder.Write(ctx, io.MultiWriter(out, h), also)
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

// updateOf finds the services an earlier drop of the same folder made: in the project it was dropped
// on, or, when it was dropped where a new project would be made, in the project of its name.
func (s *Server) updateOf(r *http.Request, p *Project, env *Environment, ws uuid.UUID, made *plan.Plan) (*planUpdate, error) {
	ctx := r.Context()
	if len(made.Apps) == 0 {
		return nil, nil
	}
	if p == nil {
		found, err := s.store.ProjectOfFolder(ctx, ws, model.Slugify(made.Name))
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
	taken := map[uuid.UUID]bool{}
	for _, a := range made.Apps {
		if a.Image != "" {
			continue
		}
		for _, sv := range uploaded {
			if !taken[sv.ID] && sv.RootDir == a.RootDir && (sv.Slug == model.Slugify(a.Name) || strings.EqualFold(sv.Name, a.Name)) {
				u.Services[a.Name], taken[sv.ID] = sv.ID, true
				break
			}
		}
	}
	if len(u.Services) == 0 {
		return nil, nil
	}
	if made.Compose != "" {
		// A stack gets a new version only when nothing in its file is new: what is there cannot be
		// told apart from what would have to be made.
		all, err := s.store.ListServices(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range made.Apps {
			if _, ok := u.Services[a.Name]; !ok && !slices.ContainsFunc(all, func(sv Service) bool { return strings.EqualFold(sv.Name, a.Name) || sv.Slug == model.Slugify(a.Name) }) {
				return nil, nil
			}
		}
		for _, d := range made.Databases {
			if !slices.ContainsFunc(all, func(sv Service) bool { return sv.Kind == "database" && sameEngine(sv.Template, d.Kind) }) {
				return nil, nil
			}
		}
		return u, nil
	}
	have, err := s.variablesOf(ctx, env.ID, u.Services)
	if err != nil {
		return nil, err
	}
	for _, v := range made.Variables {
		if v.From == plan.FromPerson && !v.Optional && slices.ContainsFunc(v.Apps, func(a string) bool { return !have[a][v.Name] }) {
			u.Ask = append(u.Ask, v.Name)
		}
	}
	return u, nil
}

// variablesOf lists the names of the variables each app already sees: its own and the shared ones.
func (s *Server) variablesOf(ctx context.Context, envID uuid.UUID, services map[string]uuid.UUID) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	shared, err := s.store.ListVariables(ctx, envID, nil, false)
	if err != nil {
		return nil, err
	}
	for app, id := range services {
		out[app] = map[string]bool{}
		own, err := s.store.ListVariables(ctx, envID, &id, false)
		if err != nil {
			return nil, err
		}
		for _, v := range append(own, shared...) {
			out[app][v.Key] = true
		}
	}
	return out, nil
}

// ---- store --------------------------------------------------------------------------------------

// CreatePlan keeps a plan, and drops the person's oldest beyond the few that are kept.
func (s *Store) CreatePlan(ctx context.Context, p storedPlan, userID uuid.UUID) (gone []uuid.UUID, err error) {
	made, err := json.Marshal(p.Plan)
	if err != nil {
		return nil, err
	}
	src, err := json.Marshal(p.Source)
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plans (id,user_id,plan,source,expires_at) VALUES ($1,$2,$3,$4,$5)`, p.ID, userID, made, src, p.Expires); err != nil {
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
// apply waits here, and then sees what the first one made.
func (s *Store) LockPlan(ctx context.Context, id, userID uuid.UUID) (storedPlan, error) {
	p := storedPlan{ID: id}
	var made, src []byte
	err := s.db.QueryRow(ctx, `SELECT plan,source,result,expires_at FROM plans WHERE id=$1 AND user_id=$2 AND expires_at>now() FOR UPDATE`, id, userID).
		Scan(&made, &src, &p.Result, &p.Expires)
	if err != nil {
		return p, mapErr(err)
	}
	return p, errors.Join(json.Unmarshal(made, &p.Plan), json.Unmarshal(src, &p.Source))
}

func (s *Store) SetPlanResult(ctx context.Context, id uuid.UUID, result []byte) error {
	_, err := s.db.Exec(ctx, `UPDATE plans SET result=$2 WHERE id=$1`, id, result)
	return err
}

// uploadedService is an app that runs what was sent to it, not a repository or an image.
type uploadedService struct {
	ID      uuid.UUID
	Name    string
	Slug    string
	RootDir string
}

const isUploaded = `sv.deleted_at IS NULL AND sv.kind='app' AND coalesce(i.config->'source'->>'type','')=''
	AND EXISTS (SELECT 1 FROM deployments d WHERE d.service_id=sv.id AND coalesce(d.source->>'upload','')<>'')`

func (s *Store) UploadedServices(ctx context.Context, projectID, envID uuid.UUID) ([]uploadedService, error) {
	rows, err := s.db.Query(ctx, `SELECT sv.id, sv.name, sv.slug, coalesce(i.config->'source'->>'rootDir','') FROM services sv
		JOIN service_instances i ON i.service_id=sv.id AND i.environment_id=$2 WHERE sv.project_id=$1 AND `+isUploaded+` ORDER BY sv.created_at`, projectID, envID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[uploadedService])
}

// ProjectOfFolder is the workspace's project that an earlier drop of the folder made.
func (s *Store) ProjectOfFolder(ctx context.Context, ws uuid.UUID, slug string) (Project, error) {
	return scanProject(s.db.QueryRow(ctx, `SELECT `+projectCols+` FROM projects WHERE workspace_id=$1 AND slug=$2 AND deleted_at IS NULL
		AND EXISTS (SELECT 1 FROM services sv JOIN service_instances i ON i.service_id=sv.id WHERE sv.project_id=projects.id AND `+isUploaded+`)`, ws, slug))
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
