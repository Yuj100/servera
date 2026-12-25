package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The permission "own-variables" (ADR 0129): an extension adds variables of its own to the services of its
// projects, such as the address errors are sent to. A service gets them with its next deployment, under
// everything that is there already (envResolverSealed). They are kept apart from the variables people set:
// nobody edits one by mistake, a preview does not take them along, and they leave with the extension.
//
// They are no change that waits for a deployment. Nobody here made it, a list of twenty services "with
// changes to deploy" would be the extension's doing, and what it needs a person for it can say on its page:
// GET /variables tells it which services have it. The service's variables show what is not live yet.

var extensionVariablesRoutes = []extensionRoute{
	{Method: http.MethodGet, Path: "/variables", Permission: mayOwnVariables, Handler: (*Server).extensionVariablesList},
	{Method: http.MethodPut, Path: "/variables/{service}/{environment}/{name}", Permission: mayOwnVariables, Handler: (*Server).putExtensionVariable},
	{Method: http.MethodDelete, Path: "/variables/{service}/{environment}/{name}", Permission: mayOwnVariables, Handler: (*Server).deleteExtensionVariable},
}

type extensionVariable struct {
	Extension     uuid.UUID
	ExtensionName string
	Service       uuid.UUID
	Environment   uuid.UUID
	Key           string
	value         string
}

// givenTo says whether a service gets variables of extensions: databases and buckets never do.
func (extensionVariable) givenTo(sv Service) bool {
	return sv.Kind != "database" && sv.Kind != "bucket"
}

func extensionVariableAAD(service, env uuid.UUID, key string) []byte {
	return slices.Concat([]byte("extension"), service[:], env[:], []byte(key))
}

// extensionVariables are those the services of an environment get, by service: of extensions that may
// still, and under no name that a person has given a value since.
func (s *Store) extensionVariables(ctx context.Context, env uuid.UUID) (map[uuid.UUID][]extensionVariable, error) {
	all, err := s.extensionVariablesWhere(ctx, `x.environment_id = $1 AND e.state = 'installed' AND '`+mayOwnVariables+`' = ANY(e.permissions)
		AND EXISTS (SELECT 1 FROM extension_projects ep JOIN services sv ON sv.project_id = ep.project_id WHERE ep.extension_id = e.id AND sv.id = x.service_id)
		AND NOT EXISTS (SELECT 1 FROM variables v WHERE v.environment_id = x.environment_id AND (v.service_id IS NULL OR v.service_id = x.service_id) AND v.key = x.key)`, env)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]extensionVariable{}
	for _, v := range all {
		out[v.Service] = append(out[v.Service], v)
	}
	return out, nil
}

func (s *Store) extensionVariablesWhere(ctx context.Context, where string, args ...any) ([]extensionVariable, error) {
	rows, err := s.db.Query(ctx, `SELECT e.id, e.name, x.service_id, x.environment_id, x.key, x.value_enc
		FROM extension_variables x JOIN extensions e ON e.id = x.extension_id WHERE `+where+` ORDER BY x.service_id, x.environment_id, x.key`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (extensionVariable, error) {
		var v extensionVariable
		var enc []byte
		if err := r.Scan(&v.Extension, &v.ExtensionName, &v.Service, &v.Environment, &v.Key, &enc); err != nil {
			return v, err
		}
		plain, err := s.box.Open(enc, extensionVariableAAD(v.Service, v.Environment, v.Key))
		v.value = string(plain)
		return v, err
	})
}

// extensionVariablesNow says for each variable whether the running deployment has it with this value, with
// one query for all of them.
func (s *Store) extensionVariablesNow(ctx context.Context, of []extensionVariable) ([]bool, error) {
	type place struct{ service, env uuid.UUID }
	at := map[place][]int{}
	services, envs := []uuid.UUID{}, []uuid.UUID{}
	for i, v := range of {
		p := place{v.Service, v.Environment}
		if at[p] == nil {
			services, envs = append(services, v.Service), append(envs, v.Environment)
		}
		at[p] = append(at[p], i)
	}
	rows, err := s.db.Query(ctx, `SELECT p.service, p.env, d.id, d.env_enc FROM unnest($1::uuid[], $2::uuid[]) p(service, env)
		CROSS JOIN LATERAL (SELECT id, env_enc FROM deployments WHERE service_id = p.service AND environment_id = p.env AND status = ANY($3)
			ORDER BY created_at DESC LIMIT 1) d`, services, envs, currentStatuses())
	if err != nil {
		return nil, err
	}
	live := make([]bool, len(of))
	var p place
	var dep uuid.UUID
	var enc []byte
	_, err = pgx.ForEachRow(rows, []any{&p.service, &p.env, &dep, &enc}, func() error {
		env, err := s.openEnv(dep, enc)
		for _, i := range at[p] {
			have, ok := env[of[i].Key]
			live[i] = ok && have == of[i].value
		}
		return err
	})
	return live, err
}

// ---- what people see -----------------------------------------------------------------

type serviceExtensionVariable struct {
	Key         string    `json:"key"`
	Extension   string    `json:"extension" description:"The extension's name."`
	ExtensionID uuid.UUID `json:"extensionId"`
	Live        bool      `json:"live" description:"Whether the running deployment has it already."`
}

func (s *Server) extensionVariablesOf(ctx context.Context, sv Service, env uuid.UUID) ([]serviceExtensionVariable, error) {
	added, err := s.store.extensionVariables(ctx, env)
	if err != nil {
		return nil, err
	}
	live, err := s.store.extensionVariablesNow(ctx, added[sv.ID])
	if err != nil {
		return nil, err
	}
	out := []serviceExtensionVariable{}
	for i, v := range added[sv.ID] {
		out = append(out, serviceExtensionVariable{Key: v.Key, Extension: v.ExtensionName, ExtensionID: v.Extension, Live: live[i]})
	}
	return out, nil
}

// ---- what the extension calls --------------------------------------------------------

type extensionVariableRow struct {
	Service     uuid.UUID `json:"service"`
	Environment uuid.UUID `json:"environment"`
	Name        string    `json:"name"`
	Live        bool      `json:"live"`
}

// GET /variables
func (s *Server) extensionVariablesList(w http.ResponseWriter, r *http.Request, e *extension) {
	ctx := r.Context()
	own, err := s.store.extensionVariablesWhere(ctx, `e.id = $1 AND EXISTS (SELECT 1 FROM `+seenByExtension+`
		WHERE sv.id = x.service_id AND en.id = x.environment_id AND sv.deleted_at IS NULL)`, e.ID)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	live, err := s.store.extensionVariablesNow(ctx, own)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	out := []extensionVariableRow{}
	for i, v := range own {
		out = append(out, extensionVariableRow{Service: v.Service, Environment: v.Environment, Name: v.Key, Live: live[i]})
	}
	writeJSON(w, http.StatusOK, out)
}

// Why a variable is not taken: codes that stay.
const (
	variableTaken    = "taken"
	variableDatabase = "database"
	variableNotYours = "not-yours"
)

type variableRefused struct{ code, why string }

func (v variableRefused) Error() string { return v.why }

// notForExtensions are names that change how a program runs or what Servera says to it, whatever a
// person agreed to.
var notForExtensions = regexp.MustCompile(`(?i)^(SERVERA_.*|RAILWAY_.*|PORT)$`)

// extensionVariablePlace reads the service and environment of a path, if the extension sees them.
func (s *Server) extensionVariablePlace(r *http.Request, e *extension) (sv Service, env uuid.UUID, system bool, err error) {
	id, err := uuidParam(r, "service")
	if err != nil {
		return sv, env, false, err
	}
	if env, err = uuidParam(r, "environment"); err != nil {
		return sv, env, false, err
	}
	if err := s.store.db.QueryRow(r.Context(), `SELECT w.system FROM `+seenByExtension+`
		JOIN service_instances i ON i.service_id = sv.id AND i.environment_id = en.id JOIN workspaces w ON w.id = p.workspace_id
		WHERE sv.id = $2 AND en.id = $3 AND sv.deleted_at IS NULL`, e.ID, id, env).Scan(&system); err != nil {
		return sv, env, false, mapErr(err)
	}
	sv, err = s.store.GetService(r.Context(), id)
	return sv, env, system, err
}

// PUT /variables/{service}/{environment}/{name}
func (s *Server) putExtensionVariable(w http.ResponseWriter, r *http.Request, e *extension) {
	ctx, key := r.Context(), chi.URLParam(r, "name")
	sv, env, system, err := s.extensionVariablePlace(r, e)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	var in struct {
		Value *string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil || in.Value == nil {
		s.failExtension(w, validationError{errors.New("Give the value as {\"value\": \"…\"}")})
		return
	}
	if len(*in.Value) > 64*1024 {
		s.failExtension(w, validationError{errors.New("The value is larger than 64 KiB")})
		return
	}
	refuse := func(code, why string) {
		s.failExtension(w, &extensionError{Status: http.StatusConflict, Code: code, Message: why})
	}
	switch {
	case system:
		refuse(variableNotYours, "This service belongs to an extension")
		return
	case sv.Kind == "database":
		refuse(variableDatabase, sv.Name+" is a database: extensions add nothing to those")
		return
	case !slices.Contains(e.VariableNames, key):
		refuse(variableNotYours, key+" is not among the variables of your manifest")
		return
	case !varKeyRe.MatchString(key), notForExtensions.MatchString(key), runsFromVariables.MatchString(key), !(extensionVariable{}).givenTo(sv):
		refuse(variableNotYours, key+" is not for extensions to set here")
		return
	}
	resolve, err := s.envResolverSealed(ctx, sv.ProjectID, env)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	given, _, _ := resolve(sv.ID, nil)
	changes, place := s.extensions.line(e.ID).changes, sv.ID.String()+env.String()+key
	changed, err := s.store.saveExtensionVariable(ctx, e.ID, sv, env, key, *in.Value, func(ours bool) error {
		if _, has := given[key]; has && !ours {
			return variableRefused{variableTaken, sv.Name + " has a variable " + key + " already"}
		}
		if !changes.allow(place) {
			return errVariableTooOften
		}
		return nil
	})
	var no variableRefused
	if errors.As(err, &no) {
		refuse(no.code, no.why)
		return
	}
	if errors.Is(err, errVariableTooOften) {
		s.tooMany(w, changes.wait(place), "At most %d changes of a variable an hour", extensionChanges)
		return
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	if changed {
		s.extensionVariableChanged(ctx, e, sv, env, key, false)
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveExtensionVariable writes it, unless the name is taken. provided is asked whether Servera gives the
// service one of this name, and told whether the extension has it already.
func (s *Store) saveExtensionVariable(ctx context.Context, extension uuid.UUID, sv Service, env uuid.UUID, key, value string, provided func(ours bool) error) (changed bool, err error) {
	err = s.tx(ctx, func(tx pgx.Tx) error {
		// The variables a person saves take the same turn.
		if err := holdReferences(ctx, tx, sv.ProjectID); err != nil {
			return err
		}
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM extensions WHERE id = $1 FOR SHARE`, extension).Scan(&state); err != nil {
			return mapErr(err)
		}
		if state != "installed" {
			return variableRefused{"leaving", "The extension is being removed"}
		}
		// Asked again now that it is held: a project that was taken away meanwhile took its variables along.
		var sees bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+seenByExtension+` WHERE sv.id = $2 AND en.id = $3 AND sv.deleted_at IS NULL)`, extension, sv.ID, env).Scan(&sees); err != nil {
			return err
		}
		if !sees {
			return ErrNotFound
		}
		var set bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM variables WHERE environment_id = $1 AND (service_id IS NULL OR service_id = $2) AND key = $3)`, env, sv.ID, key).Scan(&set); err != nil {
			return err
		}
		if set {
			return variableRefused{variableTaken, sv.Name + " has a variable " + key + " already"}
		}
		var whose uuid.UUID
		var enc []byte
		err := tx.QueryRow(ctx, `SELECT extension_id, value_enc FROM extension_variables WHERE service_id = $1 AND environment_id = $2 AND key = $3 FOR UPDATE`, sv.ID, env, key).Scan(&whose, &enc)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && whose != extension {
			return variableRefused{variableTaken, "Another extension gives " + sv.Name + " " + key}
		}
		aad := extensionVariableAAD(sv.ID, env, key)
		if err == nil {
			if have, err := s.box.Open(enc, aad); err == nil && string(have) == value {
				return nil
			}
		}
		if err := provided(err == nil); err != nil {
			return err
		}
		changed = true
		_, err = tx.Exec(ctx, `INSERT INTO extension_variables (extension_id, service_id, environment_id, key, value_enc) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (service_id, environment_id, key) DO UPDATE SET value_enc = excluded.value_enc, updated_at = now()`, extension, sv.ID, env, key, s.box.Seal([]byte(value), aad))
		return err
	})
	return changed && err == nil, err
}

// DELETE /variables/{service}/{environment}/{name}
func (s *Server) deleteExtensionVariable(w http.ResponseWriter, r *http.Request, e *extension) {
	ctx, key := r.Context(), chi.URLParam(r, "name")
	sv, env, _, err := s.extensionVariablePlace(r, e)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	tag, err := s.store.db.Exec(ctx, `DELETE FROM extension_variables WHERE extension_id = $1 AND service_id = $2 AND environment_id = $3 AND key = $4`, e.ID, sv.ID, env, key)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	if tag.RowsAffected() > 0 { // one that is gone already is as it should be
		s.extensionVariableChanged(ctx, e, sv, env, key, true)
	}
	w.WriteHeader(http.StatusNoContent)
}

// extensionVariableChanged writes it down where people look for who changed what, and tells open screens.
func (s *Server) extensionVariableChanged(ctx context.Context, e *extension, sv Service, env uuid.UUID, key string, removed bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	s.store.Audit(ctx, s.store.projectWorkspace(ctx, sv.ProjectID), nil, "system", "extension.variables", "service", &sv.ID,
		map[string]any{"extension": e.Name, "environment": env, "key": key, "removed": removed})
	s.publishChange(ctx, &sv.ProjectID, nil, "service", extensionVariablesChanged, &sv.ID)
}

const extensionVariablesChanged = "extension.variables"

var errVariableTooOften = errors.New("the value of this variable changes too often")

// extensionVariablesLive tells extensions that a deployment with their variables, or without one it had,
// runs now.
func (s *Server) extensionVariablesLive(ctx context.Context, dep Deployment) {
	rows, err := s.store.db.Query(ctx, `SELECT DISTINCT extension_id FROM extension_variables WHERE service_id = $1 AND environment_id = $2`, dep.ServiceID, dep.EnvironmentID)
	if err != nil {
		s.log.Warn("tell extensions about their variables", "err", err)
		return
	}
	told, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		s.log.Warn("tell extensions about their variables", "err", fmt.Errorf("read them: %w", err))
		return
	}
	for _, id := range told {
		s.extensionChanged(ctx, id, topicVariables)
	}
}
