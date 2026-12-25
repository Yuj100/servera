package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Image updates (ADR 0029). A deployment of an image runs it by digest; every six hours the
// control plane asks each registry what the tags in use name now. A tag that moved is an update a
// person applies with Update: a deployment of its own (trigger image-update), which for a database
// goes through the checks of ADR 0027. A service with an update window takes it by itself, inside
// the window (ADR 0053).

const imageCheckEvery = 6 * time.Hour

// ImageUpdate is a newer image for the tag a service runs.
type ImageUpdate struct {
	ServiceID      uuid.UUID `json:"serviceId"`
	EnvironmentID  uuid.UUID `json:"environmentId"`
	Image          string    `json:"image"`
	CurrentDigest  string    `json:"currentDigest"`
	LatestDigest   string    `json:"latestDigest"`
	CurrentVersion string    `json:"currentVersion"`
	LatestVersion  string    `json:"latestVersion"`
	FoundAt        time.Time `json:"foundAt"`
}

// imagedDeployment is a running deployment of an image source.
type imagedDeployment struct {
	ServiceID, EnvironmentID uuid.UUID
	WorkspaceID              uuid.UUID
	NodeID                   *uuid.UUID
	Image                    string // tag@digest, or the tag alone for one deployed before digests were recorded
}

// ImagedDeployments are the running deployments of image sources. The image that sends a cron job's
// request is Servera's to change, with a release (ADR 0118), and an extension's changes on its own page,
// where a person agrees to the new one (ADR 0129).
func (s *Store) ImagedDeployments(ctx context.Context) ([]imagedDeployment, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (d.service_id, d.environment_id) d.service_id, d.environment_id, p.workspace_id, d.node_id, d.image
		FROM deployments d
		JOIN services sv ON sv.id = d.service_id AND sv.deleted_at IS NULL AND sv.standby_of IS NULL
		JOIN projects p ON p.id = sv.project_id
		JOIN workspaces w ON w.id = p.workspace_id AND NOT w.system
		JOIN environments e ON e.id = d.environment_id AND e.deleted_at IS NULL
		WHERE d.status `+sqlIn(currentStatuses())+` AND coalesce(d.source->>'image', '') <> '' AND d.image <> ''
		AND coalesce(d.config->'source'->>'type', '') <> 'http'
		ORDER BY d.service_id, d.environment_id, d.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []imagedDeployment
	for rows.Next() {
		var d imagedDeployment
		if err := rows.Scan(&d.ServiceID, &d.EnvironmentID, &d.WorkspaceID, &d.NodeID, &d.Image); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) PutImageUpdate(ctx context.Context, u ImageUpdate) error {
	_, err := s.db.Exec(ctx, `INSERT INTO image_updates (service_id, environment_id, image, current_digest, latest_digest, current_version, latest_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (service_id, environment_id) DO UPDATE SET image = $3, current_digest = $4,
			current_version = $6, latest_version = $7,
			found_at = CASE WHEN image_updates.latest_digest = $5 THEN image_updates.found_at ELSE now() END,
			latest_digest = $5`,
		u.ServiceID, u.EnvironmentID, u.Image, u.CurrentDigest, u.LatestDigest, u.CurrentVersion, u.LatestVersion)
	return err
}

func (s *Store) DeleteImageUpdate(ctx context.Context, serviceID, envID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM image_updates WHERE service_id = $1 AND environment_id = $2`, serviceID, envID)
	return err
}

// ImageUpdates are the updates of a project's services in an environment.
func (s *Store) ImageUpdates(ctx context.Context, projectID, envID uuid.UUID) ([]ImageUpdate, error) {
	rows, err := s.db.Query(ctx, `SELECT u.service_id, u.environment_id, u.image, u.current_digest, u.latest_digest, u.current_version, u.latest_version, u.found_at
		FROM image_updates u JOIN services sv ON sv.id = u.service_id AND sv.deleted_at IS NULL
		WHERE sv.project_id = $1 AND u.environment_id = $2 ORDER BY sv.name`, projectID, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImageUpdate{}
	for rows.Next() {
		var u ImageUpdate
		if err := rows.Scan(&u.ServiceID, &u.EnvironmentID, &u.Image, &u.CurrentDigest, &u.LatestDigest, &u.CurrentVersion, &u.LatestVersion, &u.FoundAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// runImageChecks checks the images in use shortly after start, then every six hours.
func (s *Server) runImageChecks(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := s.checkImages(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("image updates: check failed", "err", err)
			}
			t.Reset(imageCheckEvery)
		}
	}
}

// checkImages asks the registries about every tag in use, once per tag, and records which services
// have an update. It returns how many have one.
func (s *Server) checkImages(ctx context.Context) (int, error) {
	deps, err := s.store.ImagedDeployments(ctx)
	if err != nil {
		return 0, err
	}
	type answer struct {
		digest string
		err    error
	}
	creds, err := s.store.AllRegistryCredentials(ctx)
	if err != nil {
		return 0, err
	}
	// A tag is asked about once per set of credentials: a private image only answers with them, and
	// two workspaces may see different images under one name (ADR 0050).
	latest := map[string]answer{}
	versions := map[string]string{}
	version := func(cred *RegistryCredential, tag, digest string) string {
		key := credKey(cred) + tag + "@" + digest
		if v, ok := versions[key]; ok {
			return v
		}
		vctx, cancel := context.WithTimeout(withRegistryCredential(ctx, cred), 30*time.Second)
		defer cancel()
		v, _ := s.registry.Version(vctx, tag, digest)
		versions[key] = v
		return v
	}
	found := 0
	for _, d := range deps {
		if ctx.Err() != nil {
			return found, ctx.Err()
		}
		tag, current := splitImage(d.Image)
		if s.localImage(tag) || builtImage(tag) {
			continue // built here, in no registry: Servera's upgrade updates the first, a deploy the second
		}
		if current == "" {
			// Deployed before digests were recorded: the node says which image it runs. The
			// deployment keeps its record (changing it would recreate the container).
			if current = s.localDigest(ctx, d.NodeID, tag); current == "" {
				continue
			}
		}
		cred := credentialFor(creds[d.WorkspaceID], tag)
		a, ok := latest[credKey(cred)+tag]
		if !ok {
			dctx, cancel := context.WithTimeout(withRegistryCredential(ctx, cred), 30*time.Second)
			a.digest, a.err = s.registry.Digest(dctx, tag)
			cancel()
			latest[credKey(cred)+tag] = a
			if a.err != nil {
				// Usually an image in no registry (built from source, loaded offline), or a private one
				// the workspace has no credentials for.
				s.log.Debug("image updates: could not ask the registry", "image", tag, "err", a.err)
			}
		}
		if a.err != nil {
			continue // a registry that did not answer changes nothing known
		}
		if a.digest == current {
			_ = s.store.DeleteImageUpdate(ctx, d.ServiceID, d.EnvironmentID)
			continue
		}
		u := ImageUpdate{ServiceID: d.ServiceID, EnvironmentID: d.EnvironmentID, Image: tag, CurrentDigest: current,
			LatestDigest: a.digest, CurrentVersion: version(cred, tag, current), LatestVersion: version(cred, tag, a.digest)}
		if err := s.store.PutImageUpdate(ctx, u); err != nil {
			return found, err
		}
		found++
	}
	return found, nil
}

// credKey tells sets of credentials apart in a map key; "" for none.
func credKey(c *RegistryCredential) string {
	if c == nil {
		return ""
	}
	return c.ID.String() + "|"
}

// localDigest asks a node for the registry digest of an image it has; "" when it cannot say (an
// older agent, an image built there).
func (s *Server) localDigest(ctx context.Context, nodeID *uuid.UUID, ref string) string {
	if nodeID == nil {
		return ""
	}
	ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var res protocol.InspectImageResult
	if err := s.hub.RequestOK(ictx, *nodeID, protocol.RequestInspectImage, protocol.InspectImageRequest{Image: ref}, nil, &res); err != nil {
		return ""
	}
	return res.Digest
}

// GET /projects/{projectID}/image-updates?environment=: the services with a newer image.
func (s *Server) listImageUpdates(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	envID, err := envQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	ups, err := s.store.ImageUpdates(r.Context(), p.ID, envID)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []ImageUpdate{}
	for _, u := range ups {
		// What runs now: an update since taken, or a tag changed in settings, is no update.
		dep, err := s.store.ActiveDeployment(r.Context(), u.ServiceID, u.EnvironmentID)
		if err != nil {
			continue
		}
		tag, digest := splitImage(dep.Image)
		if tag != u.Image || digest == u.LatestDigest {
			continue
		}
		if digest != "" && digest != u.CurrentDigest {
			u.CurrentDigest, u.CurrentVersion = digest, ""
		}
		out = append(out, u)
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /services/{serviceID}/image-update?environment=: deploy the newest image of the tag. A
// database restarts on it after the checks of ADR 0027, so it needs an admin, as its other image
// changes do.
func (s *Server) applyImageUpdate(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if sv.Kind == "database" {
		if err := s.authorizeProject(r, sv.ProjectID, "admin"); err != nil {
			s.fail(w, err)
			return
		}
	}
	inst, err := s.store.GetInstance(r.Context(), sv.ID, env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	uid := principal(r.Context()).UserID
	d, err := s.startImageUpdate(r.Context(), sv, env.ID, inst, true, triggerImageUpdate, &uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "service.image_update", "service", &sv.ID, map[string]string{"image": inst.Config.Source.Image})
	writeJSON(w, http.StatusAccepted, d)
}

// The deployments that take a newer image of the tag: by hand (Update), or by the service's update
// window (ADR 0053). A database is restarted on either only after the checks of ADR 0027.
const (
	triggerImageUpdate     = "image-update"
	triggerImageAutoUpdate = "image-auto-update"
)

func isImageUpdate(trigger string) bool {
	return trigger == triggerImageUpdate || trigger == triggerImageAutoUpdate
}

// startImageUpdate deploys the newest image of a service's tag. A digest written in the settings is
// the person's pin: by hand, Update moves it to the newest; movePin false leaves it, and nothing is
// deployed.
func (s *Server) startImageUpdate(ctx context.Context, sv Service, envID uuid.UUID, inst ServiceInstance, movePin bool, trigger string, by *uuid.UUID) (Deployment, error) {
	if inst.Config.Source.Type != model.SourceImage {
		return Deployment{}, validationError{errors.New("the service does not run an image")}
	}
	if tag, digest := splitImage(inst.Config.Source.Image); digest != "" {
		if !movePin {
			return Deployment{}, conflictError{errors.New("the image is pinned to a digest in the settings")}
		}
		ups, err := s.store.ImageUpdates(ctx, sv.ProjectID, envID)
		if err != nil {
			return Deployment{}, err
		}
		moved := false
		for _, u := range ups {
			if u.ServiceID == sv.ID && u.Image == tag {
				if _, err := s.store.ChangeInstanceConfig(ctx, sv.ID, envID, func(cfg *model.ServiceConfig) error {
					cfg.Source.Image = pinImage(tag, u.LatestDigest)
					return nil
				}); err != nil {
					return Deployment{}, err
				}
				moved = true
			}
		}
		if !moved {
			return Deployment{}, conflictError{errors.New("no newer image of " + tag + " is known: the next check looks again")}
		}
	}
	return s.enqueueDeployment(ctx, sv.ID, envID, trigger, by)
}

// ---- automatic updates (ADR 0053) ----------------------------------------------------------------

const autoUpdateEvery = 5 * time.Minute

// runAutoImageUpdates applies, every few minutes, the image updates of services whose update window
// is open.
func (s *Server) runAutoImageUpdates(ctx context.Context) {
	t := time.NewTicker(autoUpdateEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := s.applyDueImageUpdates(ctx, time.Now()); err != nil && ctx.Err() == nil {
				s.log.Warn("automatic image updates", "err", err)
			} else if n > 0 {
				s.log.Info("automatic image updates started", "deployments", n)
			}
		}
	}
}

// applyDueImageUpdates starts a deployment for every known update whose service's window holds now,
// once per newer image: a deployment of it that fails (or a database check that refuses it) is not
// tried again until the tag moves on, and its failure goes out as any failed deployment's does.
func (s *Server) applyDueImageUpdates(ctx context.Context, now time.Time) (int, error) {
	ups, err := s.store.untriedImageUpdates(ctx)
	if err != nil {
		return 0, err
	}
	started := 0
	for _, u := range ups {
		inst, err := s.store.GetInstance(ctx, u.ServiceID, u.EnvironmentID)
		if err != nil {
			continue
		}
		w := inst.Config.Source.AutoUpdate
		if w == nil || !w.Contains(now) || inst.Config.Source.Type != model.SourceImage {
			continue
		}
		if tag, _ := splitImage(inst.Config.Source.Image); tag != u.Image {
			continue // the tag was changed in the settings since the check
		}
		dep, err := s.store.ActiveDeployment(ctx, u.ServiceID, u.EnvironmentID)
		if err != nil {
			continue
		}
		if _, digest := splitImage(dep.Image); digest == u.LatestDigest {
			continue // taken already
		}
		sv, err := s.store.GetService(ctx, u.ServiceID)
		if err != nil {
			continue
		}
		if err := s.store.markImageUpdateTried(ctx, u); err != nil {
			return started, err
		}
		d, err := s.startImageUpdate(ctx, sv, u.EnvironmentID, inst, false, triggerImageAutoUpdate, nil)
		if err != nil {
			s.log.Info("automatic image update not started", "service", sv.Name, "err", err)
			continue
		}
		s.store.AppendLogs(ctx, d.ID, "build", []LogLine{{TS: time.Now(), Stream: "build", //nolint:errcheck
			Line: fmt.Sprintf("Updating %s to its newest image, in the service's update window", u.Image)}})
		started++
	}
	return started, nil
}

// untriedImageUpdates are the known updates the automatic updater has not tried yet.
func (s *Store) untriedImageUpdates(ctx context.Context) ([]ImageUpdate, error) {
	rows, err := s.db.Query(ctx, `SELECT u.service_id, u.environment_id, u.image, u.current_digest, u.latest_digest, u.current_version, u.latest_version, u.found_at
		FROM image_updates u JOIN services sv ON sv.id = u.service_id AND sv.deleted_at IS NULL
		WHERE u.auto_tried <> u.latest_digest`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImageUpdate
	for rows.Next() {
		var u ImageUpdate
		if err := rows.Scan(&u.ServiceID, &u.EnvironmentID, &u.Image, &u.CurrentDigest, &u.LatestDigest, &u.CurrentVersion, &u.LatestVersion, &u.FoundAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) markImageUpdateTried(ctx context.Context, u ImageUpdate) error {
	_, err := s.db.Exec(ctx, `UPDATE image_updates SET auto_tried = $3 WHERE service_id = $1 AND environment_id = $2`, u.ServiceID, u.EnvironmentID, u.LatestDigest)
	return err
}

type checkImagesResponse struct {
	Updates int `json:"updates"`
}

// POST /image-updates/check: check every image now (installation admins).
func (s *Server) checkImagesNow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	n, err := s.checkImages(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, checkImagesResponse{Updates: n})
}
