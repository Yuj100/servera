package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Moves that cannot fail halfway (ADR 0089). A database moved to a server that could not run its
// image stopped, had its data copied, and then failed to start there, with nothing to bring it
// back: an image only its old server had (Servera's own, on an installation once built from
// source), or one built for another processor (a Mac beside a VPS, ADR 0088). Now the target is
// asked first, a database of Servera's own image takes this release's build of it when that is what
// the target can run, and a move whose service fails to start on the target goes back by itself.

// nodeArch is the processor a server reported ("amd64", "arm64"); "" before its first report.
func nodeArch(n Node) string {
	if n.Capacity == nil || len(n.Capacity.RawMessage) == 0 {
		return ""
	}
	var c nodeCapacitySchema
	if json.Unmarshal(n.Capacity.RawMessage, &c) != nil {
		return ""
	}
	return c.Arch
}

// sameArch reports whether two servers run the same kind of processor; one not known yet counts as
// the same, as before servers reported it.
func sameArch(a, b Node) bool {
	x, y := nodeArch(a), nodeArch(b)
	return x == "" || y == "" || x == y
}

// probeImage asks a server to get an image (pulling it, unless it is pinned and already there) and
// say whether it can run it, before anything depends on it. Nil when it can.
func (s *Server) probeImage(ctx context.Context, sv Service, node Node, ref string) error {
	ref = model.NamedImage(ref)
	auth, _ := s.pullAuthFor(ctx, s.workspaceOfService(ctx, sv.ID), ref)
	copies, err := s.imageCopies(ctx, sv.ID, askedBy(ctx), ref)
	if err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	var res protocol.InspectImageResult
	if err := s.hub.RequestOK(pctx, node.ID, protocol.RequestInspectImage,
		protocol.InspectImageRequest{Image: ref, ServiceID: sv.ID.String(), Pull: !strings.Contains(ref, "@"), PullAuth: auth, Copies: copies}, nil, &res); err != nil {
		return err
	}
	// Agents before v0.1.0-rc.33 do not check the processor themselves.
	if a, n := res.Architecture, nodeArch(node); a != "" && n != "" && a != n {
		return fmt.Errorf("%s is built for %s processors, and %s's is %s", imageName(ref), a, node.Name, n)
	}
	return nil
}

// moveImage checks, before a move stops anything, that the target can run what the service runs.
// A database on an image of Servera's own that the target cannot get (built on one server of an
// installation once built from source, or for another processor) moves onto this release's build
// of the same major instead, when the target can run that: update is then the image its settings
// take. An image Servera built from the service's code is copied to a server of the same
// processor, or built again there, so it needs no check.
func (s *Server) moveImage(ctx context.Context, sv Service, envID uuid.UUID, inst ServiceInstance, target Node) (update string, err error) {
	if inst.Config.Source.Type != model.SourceImage {
		return "", nil
	}
	ref := inst.Config.Source.Image
	if dep, err := s.store.ActiveDeployment(ctx, sv.ID, envID); err == nil && dep.Image != "" && imageName(dep.Image) == imageName(ref) {
		ref = dep.Image // the exact image it runs
	}
	if ref == "" || builtImage(imageName(ref)) {
		return "", nil
	}
	probe := s.probeImage(ctx, sv, target, ref)
	if probe == nil {
		return "", nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if newer := s.newerPostgresBuild(ref); newer != "" && engineOf(sv.Template) == "postgres" {
		if err := s.probeImage(ctx, sv, target, newer); err == nil {
			return newer, nil
		}
	}
	if name := imageName(ref); strings.HasPrefix(name, "servera/") && !builtImage(name) {
		// Servera's own image of an installation built from source: only the servers it was built
		// on have it, and nothing can fetch it.
		return "", fmt.Errorf("%s does not have %s, an image of Servera's own that only the servers it was built on have, "+
			"so nothing was moved. Update the database to this release's image (its Settings), then move it", target.Name, name)
	}
	return "", fmt.Errorf("%s cannot run this service's image, so nothing was moved: %w", target.Name, probe)
}

// takeUpdatedImage makes a database's settings name this release's build of its image, as
// Settings → Update does; the move's deployment then runs it.
func (s *Server) takeUpdatedImage(ctx context.Context, sv Service, envID uuid.UUID, image string, by *uuid.UUID) error {
	if _, err := s.store.ChangeInstanceConfig(ctx, sv.ID, envID, func(cfg *model.ServiceConfig) error {
		cfg.Source = model.SourceConfig{Type: model.SourceImage, Image: image}
		return nil
	}); err != nil {
		return err
	}
	var ws *uuid.UUID
	if p, err := s.store.GetProject(ctx, sv.ProjectID); err == nil {
		ws = &p.WorkspaceID
	}
	kind := "system"
	if by != nil {
		kind = "user"
	}
	s.store.Audit(ctx, ws, by, kind, "database.update_image", "service", &sv.ID, map[string]string{"image": image, "reason": "move"})
	return nil
}

// MoveBackable reports whether a volume can go back to the server it moved from without a copy:
// that server still holds the copy it left (the volume cleaner clears moved_from_node once it is
// gone), and nothing has run on the volume's server since the move, so that copy is current.
func (s *Store) MoveBackable(ctx context.Context, volumeID, back uuid.UUID) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT v.moved_from_node = $2 AND v.node_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM deployments d
			WHERE d.service_id = v.service_id AND d.environment_id = v.environment_id AND d.node_id = v.node_id
			  AND d.live_at IS NOT NULL AND d.live_at >= COALESCE(v.moved_at, '-infinity'))
		FROM volumes v WHERE v.id = $1`, volumeID, back).Scan(&ok)
	return ok, err
}

// LeftByFailedMove reports whether a server may hold a partial copy of a volume that an earlier move
// there left: that move began and never went live, and the volume has not lived there since. The
// copy a move brings then replaces it; anything else found there is refused, not deleted.
func (s *Store) LeftByFailedMove(ctx context.Context, volumeID, target, move uuid.UUID) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT v.node_id <> $2
		   AND EXISTS (SELECT 1 FROM deployments d WHERE d.service_id = v.service_id AND d.environment_id = v.environment_id
		                 AND d.node_id = $2 AND d.trigger = 'move' AND d.live_at IS NULL AND d.id <> $3
		                 AND d.created_at > COALESCE(v.moved_at, '-infinity'))
		   AND NOT EXISTS (SELECT 1 FROM deployments d WHERE d.service_id = v.service_id AND d.environment_id = v.environment_id
		                 AND d.node_id = $2 AND d.live_at IS NOT NULL)
		FROM volumes v WHERE v.id = $1`, volumeID, target, move).Scan(&ok)
	return ok, err
}

// PointVolumeBack puts a volume and its service back on the server it moved from, whose copy is
// current (MoveBackable); the copy on the server it leaves is the one the volume cleaner removes.
// False when the volume moved meanwhile.
func (s *Store) PointVolumeBack(ctx context.Context, volumeID, serviceID, envID, back, from uuid.UUID) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `UPDATE volumes SET node_id = $2, moved_from_node = $3, moved_at = now()
		WHERE id = $1 AND node_id = $3 AND moved_from_node = $2`, volumeID, back, from)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE service_instances SET node_id = $3 WHERE service_id = $1 AND environment_id = $2`,
		serviceID, envID, back); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// returnVolume brings a service whose move did not start back to the server it moved from, on the
// data that server kept, and deploys it there. why says what happened, for its deployment's log.
func (s *Server) returnVolume(ctx context.Context, sv Service, envID uuid.UUID, vol Volume, back, from Node, by *uuid.UUID, why string) error {
	ok, err := s.store.MoveBackable(ctx, vol.ID, back.ID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("it ran on " + from.Name + " since it moved, so " + back.Name + "'s copy of its data is not current")
	}
	if !s.hub.Online(back.ID) {
		return errors.New(back.Name + " is offline")
	}
	moved, err := s.store.PointVolumeBack(ctx, vol.ID, sv.ID, envID, back.ID, from.ID)
	if err != nil {
		return err
	}
	if !moved {
		return errors.New("the volume moved meanwhile")
	}
	dep, err := s.enqueueDeployment(ctx, sv.ID, envID, "move-rollback", by)
	if err != nil {
		return err
	}
	s.log.Info("move undone", "service", sv.Name, "back", back.Name, "from", from.Name)
	s.deployer.logf(dep.ID, "build", "%s; it runs on %s again, on the data it had there", why, back.Name)
	return nil
}

// watchMove follows a move's deployment and, when it fails on the target before the service ran
// there, takes the service back to the server it came from (its data there is as it was when it
// stopped). It stops watching when the deployment goes live, or another one replaces it.
func (s *Server) watchMove(sv Service, envID uuid.UUID, vol Volume, source, target Node, depID uuid.UUID, by *uuid.UUID) {
	ctx := context.Background()
	deadline := time.Now().Add(3 * time.Hour)
	for time.Now().Before(deadline) {
		time.Sleep(5 * time.Second)
		dep, err := s.store.GetDeployment(ctx, depID)
		if err != nil {
			return
		}
		switch dep.Status {
		case StatusActive:
			return
		case StatusFailed:
			why := "The move to " + target.Name + " failed"
			if dep.StatusDetail != "" {
				why += " (" + dep.StatusDetail + ")"
			}
			if err := s.returnVolume(ctx, sv, envID, vol, source, target, by, why); err != nil {
				s.log.Warn("move: could not go back", "service", sv.Name, "err", err)
				s.deployer.logf(depID, "build", "Could not go back to %s on its own: %v. Move it back in its Settings → Scale → Server.", source.Name, err)
			}
			return
		case StatusRemoved, StatusCancelled:
			return
		}
	}
}

// chosenNode is the server a person picked for new services to run on (ADR 0091). A server the
// administrator took out of placement stays out of it for everyone else (ADR 0042).
func (s *Server) chosenNode(r *http.Request, id uuid.UUID) (Node, error) {
	n, err := s.store.GetNode(r.Context(), id)
	if err != nil || n.Extension != nil {
		return n, validationError{errors.New("no such server")}
	}
	if !n.Schedulable && !s.isInstanceAdmin(r) {
		return n, conflictError{errors.New(n.Name + " takes no new services right now; pick another server")}
	}
	return n, nil
}

// placeOn makes a new service run on a server in every environment of its project, from its first
// deployment: the deployer places a service where its instance says (placeService).
func (s *Server) placeOn(ctx context.Context, projectID, serviceID, nodeID uuid.UUID) error {
	envs, err := s.store.ListEnvironments(ctx, projectID)
	if err != nil {
		return err
	}
	for _, e := range envs {
		if err := s.store.SetInstanceNode(ctx, serviceID, e.ID, nodeID); err != nil {
			return err
		}
	}
	return nil
}
