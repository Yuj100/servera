package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/extui"
	"github.com/servera-build/servera/internal/ids"
)

// The permission "build-servers" (ADR 0133): an extension sees which builds of its projects wait for a build
// server, and adds servers that build them. Such a server is on the private network, in no list, and gets
// nothing but builds of those projects. When to add one and when to let it go is the extension's business; how
// many there can be is what a person agreed to, and kept here.

var extensionBuildsRoutes = []extensionRoute{
	{Method: http.MethodGet, Path: "/builds", Permission: mayBuildServers, Handler: (*Server).extensionBuilds},
	{Method: http.MethodPut, Path: "/builds/{build}/refusal", Permission: mayBuildServers, Handler: (*Server).refuseExtensionBuild},
	{Method: http.MethodGet, Path: "/build-servers", Permission: mayBuildServers, Handler: (*Server).extensionServers},
	{Method: http.MethodPut, Path: "/build-servers/{key}", Permission: mayBuildServers, Handler: (*Server).putExtensionServer},
	{Method: http.MethodPost, Path: "/build-servers/{key}/retire", Permission: mayBuildServers, Handler: (*Server).retireExtensionServer},
	{Method: http.MethodDelete, Path: "/build-servers/{key}", Permission: mayBuildServers, Handler: (*Server).deleteExtensionServer},
}

// extensionServerStarts is how long builds wait for a server that was added to join.
var extensionServerStarts = 10 * time.Minute

// ExtensionBuildServers is how many build servers an extension may add, which a person chooses.
type ExtensionBuildServers struct {
	Most   int `json:"most" description:"At any time, those that are starting included. 1 to 20."`
	Hourly int `json:"hourly" description:"New ones an hour. 1 to 20."`
}

const extensionServersMost = 20

// buildServersOf are the limits where the permissions have any.
func buildServersOf(permissions []string, l ExtensionBuildServers) *ExtensionBuildServers {
	if !slices.Contains(permissions, mayBuildServers) {
		return nil
	}
	return &l
}

func (l *ExtensionBuildServers) check(permissions []string) error {
	if l == nil {
		return nil
	}
	if !slices.Contains(permissions, mayBuildServers) {
		return validationError{errors.New("it does not add build servers")}
	}
	if l.Most < 1 || l.Hourly < 1 || l.Most > extensionServersMost || l.Hourly > extensionServersMost {
		return validationError{fmt.Errorf("an extension may add 1 to %d build servers", extensionServersMost)}
	}
	return nil
}

// setExtensionBuildServers writes how many it may add.
func (s *Store) setExtensionBuildServers(ctx context.Context, id uuid.UUID, l ExtensionBuildServers) error {
	_, err := s.db.Exec(ctx, `UPDATE extensions SET build_servers=$2, build_servers_hourly=$3 WHERE id=$1`, id, l.Most, l.Hourly)
	return err
}

// takesBuildServers refuses the permission where a server cannot join by itself: one that an extension orders
// has to reach Servera from outside, and its address is not known before it exists.
func (s *Server) takesBuildServers(permissions []string) error {
	if slices.Contains(permissions, mayBuildServers) && s.joinsByCode() {
		return validationError{errors.New("this extension adds build servers, which have to reach Servera from the internet: this installation has no public address of its own")}
	}
	return nil
}

// ---- what the deployer asks ----------------------------------------------------------------------

type extensionHelper struct {
	ID   uuid.UUID
	Name string
}

// extensionBuilders are the extensions that may add build servers for a project, and the servers they have.
func (s *Server) extensionBuilders(ctx context.Context, project uuid.UUID) ([]extensionHelper, []Node, error) {
	rows, err := s.store.db.Query(ctx, `SELECT e.id, e.name FROM extensions e JOIN extension_projects ep ON ep.extension_id=e.id
		WHERE ep.project_id=$1 AND e.state='installed' AND $2 = ANY(e.permissions) ORDER BY e.installed_at, e.id`, project, mayBuildServers)
	if err != nil {
		return nil, nil, err
	}
	helpers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[extensionHelper])
	if err != nil || len(helpers) == 0 {
		return nil, nil, err
	}
	of := make([]uuid.UUID, len(helpers))
	for i, h := range helpers {
		of[i] = h.ID
	}
	nodes, err := s.store.nodesWhere(ctx, `extension_id = ANY($1)`, of)
	return helpers, nodes, err
}

// wait notes a deployment that no server there is now can build, but one that is added may. It keeps its turn
// on those that are coming already.
func (b *buildServers) wait(dep Deployment, coming []uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.waitLocked(dep.ID, buildWait{dep.CreatedAt, coming})
}

func (b *buildServers) waiting() []uuid.UUID {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Collect(maps.Keys(b.waits))
}

// refuse notes why an extension adds no server for a build that waits.
func (b *buildServers) refuse(deployment, extension uuid.UUID, why string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, waits := b.waits[deployment]; !waits {
		return false
	}
	if b.refused == nil {
		b.refused = map[uuid.UUID]map[uuid.UUID]string{}
	}
	if b.refused[deployment] == nil {
		b.refused[deployment] = map[uuid.UUID]string{}
	}
	b.refused[deployment][extension] = why
	return true
}

// refusedBy says whether every extension that could add a server for a build said that it does not, and why.
func (b *buildServers) refusedBy(deployment uuid.UUID, helpers []extensionHelper) (why string, all bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var said []string
	for _, h := range helpers {
		if w, ok := b.refused[deployment][h.ID]; ok {
			said = append(said, h.Name+" adds no build server: "+w)
		}
	}
	return strings.Join(said, "; "), len(said) == len(helpers)
}

// retire keeps new builds off a server. False when it builds, and then nothing changes.
func (b *buildServers) retire(server uuid.UUID) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.builds[server]) > 0 {
		return false
	}
	if b.retired == nil {
		b.retired = map[uuid.UUID]bool{}
	}
	b.retired[server] = true
	return true
}

func (b *buildServers) forgetRetired(server uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.retired, server)
}

// leaveBuilder ends a deployment's build on a server. The extension whose server it is may let it go now.
func (s *Server) leaveBuilder(builder Node, deployment uuid.UUID) {
	if _, there := s.builders.on(builder.ID)[deployment]; there {
		s.builders.release(builder.ID, deployment)
		s.extensionServerChanged(builder)
	}
}

// extensionServerChanged tells an extension that one of its build servers joined, left or has less to do.
func (s *Server) extensionServerChanged(n Node) {
	if n.Extension != nil {
		s.extensionChanged(context.Background(), *n.Extension, topicBuilds)
	}
}

// ---- the builds that wait ------------------------------------------------------------------------

type extensionBuild struct {
	ID          uuid.UUID            `json:"id"`
	Service     uuid.UUID            `json:"service"`
	Name        string               `json:"name"`
	Project     extensionProject     `json:"project"`
	Environment extensionEnvironment `json:"environment"`
	Arch        string               `json:"arch"` // of the server the service runs on
	CreatedAt   time.Time            `json:"createdAt"`
}

// GET /builds
func (s *Server) extensionBuilds(w http.ResponseWriter, r *http.Request, e *extension) {
	rows, err := s.store.db.Query(r.Context(), `SELECT d.id, sv.id, sv.name, p.id, p.name, en.id, en.name, coalesce(n.capacity->>'arch',''), d.created_at
		FROM `+seenByExtension+` JOIN deployments d ON d.service_id = sv.id AND d.environment_id = en.id LEFT JOIN nodes n ON n.id = d.node_id
		WHERE d.id = ANY($2) AND d.status = $3 AND sv.deleted_at IS NULL ORDER BY d.created_at, d.id`, e.ID, s.builders.waiting(), StatusBuilding)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	out, err := pgx.AppendRows([]extensionBuild{}, rows, func(r pgx.CollectableRow) (extensionBuild, error) {
		var b extensionBuild
		return b, r.Scan(&b.ID, &b.Service, &b.Name, &b.Project.ID, &b.Project.Name, &b.Environment.ID, &b.Environment.Name, &b.Arch, &b.CreatedAt)
	})
	if err != nil {
		s.failExtension(w, err)
		return
	}
	opening := s.store.openingEnvironments(r.Context())
	for i := range out {
		out[i].Environment.Production = opening[out[i].Project.ID] == out[i].Environment.ID
	}
	writeJSON(w, http.StatusOK, out)
}

// PUT /builds/{build}/refusal: it adds no server for this build, and says why.
func (s *Server) refuseExtensionBuild(w http.ResponseWriter, r *http.Request, e *extension) {
	id, err := uuidParam(r, "build")
	if err != nil {
		s.failExtension(w, err)
		return
	}
	var in struct {
		Why string `json:"why"`
	}
	if err = decode(r, &in); err == nil {
		err = extui.Words("why", in.Why, extensionNeedDetail, true)
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	var seen bool
	err = s.store.db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM `+seenByExtension+`
		JOIN deployments d ON d.service_id = sv.id AND d.environment_id = en.id WHERE d.id = $2 AND sv.deleted_at IS NULL)`, e.ID, id).Scan(&seen)
	if err == nil && (!seen || !s.builders.refuse(id, e.ID, in.Why)) {
		err = ErrNotFound // it waits no more, or it is none of its projects'
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- its build servers ---------------------------------------------------------------------------

type extensionServer struct {
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	State     string    `json:"state"` // starting, ready, away or retired
	Arch      string    `json:"arch"`
	Building  int       `json:"building"`
	Places    int       `json:"places"`
	CreatedAt time.Time `json:"createdAt"`
	// JoinCommand is there until it has joined: what the new server runs as root.
	JoinCommand string `json:"joinCommand,omitempty"`
}

func (s *Server) extensionServerOf(n Node) extensionServer {
	v := extensionServer{Key: n.ExtensionKey, Name: n.Name, State: "away", Arch: nodeArch(n), Building: len(s.builders.on(n.ID)), Places: maxConcurrentBuilds, CreatedAt: n.CreatedAt}
	switch {
	case !n.BuildServer:
		v.State = "retired"
	case n.LastSeenAt == nil:
		v.State = "starting"
	case s.hub.Online(n.ID):
		v.State = "ready"
	}
	return v
}

// GET /build-servers
func (s *Server) extensionServers(w http.ResponseWriter, r *http.Request, e *extension) {
	nodes, err := s.store.nodesWhere(r.Context(), `extension_id=$1`, e.ID)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	out := []extensionServer{}
	for _, n := range nodes {
		out = append(out, s.extensionServerOf(n))
	}
	writeJSON(w, http.StatusOK, out)
}

// tooManyServers says when there may be another one within the hour.
type tooManyServers struct {
	most  int
	after time.Duration
}

func (e tooManyServers) Error() string {
	return fmt.Sprintf("At most %d new build servers an hour", e.most)
}

// PUT /build-servers/{key}: adds a build server, which joins with the command in the answer. Asked again before
// it has joined, it is the same server with a new command, and the one before opens nothing any more.
func (s *Server) putExtensionServer(w http.ResponseWriter, r *http.Request, e *extension) {
	key := chi.URLParam(r, "key")
	var in struct {
		Arch string `json:"arch"`
	}
	err := decode(r, &in)
	switch {
	case err != nil:
	case !extui.PageID(key):
		err = validationError{errors.New("The key is written like the id of a page")}
	case in.Arch != "amd64" && in.Arch != "arm64":
		err = validationError{errors.New("The arch is amd64 or arm64")}
	default:
		err = s.takesBuildServers(e.Permissions) // the installation may have become private since
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	token, hash := newToken("srvnode_")
	n, added, err := s.store.saveExtensionServer(r.Context(), e.ID, key, in.Arch, hash)
	var tooMany tooManyServers
	switch {
	case errors.As(err, &tooMany):
		s.tooMany(w, tooMany.after, "%s", tooMany.Error())
		return
	case errors.Is(err, errExtensionLeaving):
		err = &extensionError{Status: http.StatusConflict, Code: "leaving", Message: "The extension is being removed"}
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	v, status := s.extensionServerOf(n), http.StatusOK
	if n.LastSeenAt == nil {
		v.JoinCommand = s.joinCommand(n, token)
	}
	if added {
		status = http.StatusCreated
		s.store.Audit(context.WithoutCancel(r.Context()), nil, nil, "system", "extension.server.add", "extension", &e.ID, map[string]any{"name": e.Name, "server": n.Name})
	}
	writeJSON(w, status, v)
}

// saveExtensionServer adds a build server of an extension, or gives one that has not joined yet a new token.
func (s *Store) saveExtensionServer(ctx context.Context, extension uuid.UUID, key, arch string, tokenHash []byte) (n Node, added bool, err error) {
	err = s.tx(ctx, func(tx pgx.Tx) error {
		var state string // held, so that two calls do not both find room for the last one
		var allowed bool // an update may have taken it away since the call began
		var may ExtensionBuildServers
		if err := tx.QueryRow(ctx, `SELECT state, $2 = ANY(permissions), build_servers, build_servers_hourly FROM extensions WHERE id=$1 FOR UPDATE`,
			extension, mayBuildServers).Scan(&state, &allowed, &may.Most, &may.Hourly); err != nil {
			return mapErr(err)
		}
		if !allowed {
			return notPermitted(mayBuildServers)
		}
		n, err = scanNode(tx.QueryRow(ctx, `UPDATE nodes SET token_hash=CASE WHEN last_seen_at IS NULL THEN $3 ELSE token_hash END
			WHERE extension_id=$1 AND extension_key=$2 RETURNING `+nodeCols, extension, key, tokenHash))
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if state != "installed" {
			return errExtensionLeaving
		}
		var have, lately int
		var left float64
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM nodes WHERE extension_id=$1), count(*), coalesce(extract(epoch FROM min(at) + interval '1 hour' - now()), 0)::float8
			FROM (SELECT at FROM extension_servers_added WHERE extension_id=$1 AND at > now() - interval '1 hour' ORDER BY at DESC LIMIT $2) x`, extension, may.Hourly).Scan(&have, &lately, &left); err != nil {
			return err
		}
		if have >= may.Most {
			return &extensionError{Status: http.StatusConflict, Code: "full", Message: fmt.Sprintf("It may have at most %d build servers at a time", may.Most)}
		}
		if lately >= may.Hourly {
			return tooManyServers{may.Hourly, time.Duration(left * float64(time.Second))}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM extension_servers_added WHERE extension_id=$1 AND at <= now() - interval '1 hour'`, extension); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO extension_servers_added (extension_id) VALUES ($1)`, extension); err != nil {
			return err
		}
		added = true
		n, err = scanNode(tx.QueryRow(ctx, `INSERT INTO nodes (id, name, token_hash, schedulable, build_server, extension_id, extension_key, capacity)
			VALUES ($1,$2,$3,false,true,$4,$5,jsonb_build_object('arch',$6::text)) RETURNING `+nodeCols,
			ids.New(), "build-"+strings.ToLower(rand.Text()[:10]), tokenHash, extension, key, arch))
		return err
	})
	return n, added && err == nil, err
}

var errServerBuilds = &extensionError{Status: http.StatusConflict, Code: "building", Message: "It builds something, or its image is still being copied"}

// extensionServerFor is the one a path names. ErrNotFound when it has none of this name.
func (s *Server) extensionServerFor(r *http.Request, e *extension) (Node, error) {
	nodes, err := s.store.nodesWhere(r.Context(), `extension_id=$1 AND extension_key=$2`, e.ID, chi.URLParam(r, "key"))
	if err == nil && len(nodes) == 0 {
		err = ErrNotFound
	}
	return slices.Concat(nodes, []Node{{}})[0], err
}

// POST /build-servers/{key}/retire: it gets no more builds, so that it can be deleted where it was ordered
// without a build beginning on it meanwhile.
func (s *Server) retireExtensionServer(w http.ResponseWriter, r *http.Request, e *extension) {
	n, err := s.extensionServerFor(r, e)
	if err == nil && n.BuildServer {
		if !s.builders.retire(n.ID) {
			err = errServerBuilds
		} else if err = s.store.SetNodeBuildServer(context.WithoutCancel(r.Context()), n.ID, false); err != nil {
			s.builders.forgetRetired(n.ID)
		}
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /build-servers/{key}: Servera forgets it.
func (s *Server) deleteExtensionServer(w http.ResponseWriter, r *http.Request, e *extension) {
	n, err := s.extensionServerFor(r, e)
	switch {
	case errors.Is(err, ErrNotFound):
		w.WriteHeader(http.StatusNoContent)
		return
	case err == nil && !s.builders.retire(n.ID):
		err = errServerBuilds
	case err == nil:
		ctx := context.WithoutCancel(r.Context())
		if err = s.store.DeleteNode(ctx, n.ID); err != nil {
			s.builders.forgetRetired(n.ID)
			break
		}
		s.store.Audit(ctx, nil, nil, "system", "extension.server.remove", "extension", &e.ID, map[string]any{"name": e.Name, "server": n.Name})
		s.extensionServersGone(ctx, []Node{n})
		s.publishExtension(e.ID, "extension.state") // what is left of one that is leaving
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// extensionServersGone takes servers that were forgotten off the private network.
func (s *Server) extensionServersGone(ctx context.Context, nodes []Node) {
	for _, n := range nodes {
		s.builders.forgetRetired(n.ID)
		s.hub.Disconnect(n.ID, "build server removed")
	}
	if len(nodes) > 0 {
		s.hub.PushAll(ctx)
	}
}

// extensionServersLeft names the build servers an extension still has, for whoever removes it.
func (s *Store) extensionServersLeft(ctx context.Context, id uuid.UUID) ([]string, error) {
	nodes, err := s.nodesWhere(ctx, `extension_id=$1`, id)
	return serversLeft(nodes), err
}

func serversLeft(nodes []Node) (out []string) {
	for _, n := range nodes {
		out = append(out, fmt.Sprintf("The build server %s, which may cost money where it was ordered until it is deleted there", cmp.Or(n.Name, n.ExtensionKey)))
	}
	return out
}
