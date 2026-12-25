package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Build servers (ADR 0120): a service that asks for one is built on a server an administrator made one,
// or on one that an extension added (extension_builds.go), and the image is copied to the server the service
// runs on.

// buildServerPoll is how often a build that waits for a build server looks again.
var buildServerPoll = 3 * time.Second

// buildServers knows what is being built on which build server, and what waits for a place.
type buildServers struct {
	mu     sync.Mutex
	builds map[uuid.UUID]map[uuid.UUID]time.Time // since when, by server and deployment
	waits  map[uuid.UUID]buildWait               // by deployment
	// Of extensions (ADR 0133): the servers that get no more builds, and why one adds none, by deployment.
	retired map[uuid.UUID]bool
	refused map[uuid.UUID]map[uuid.UUID]string
}

type buildWait struct {
	since   time.Time // when the deployment was made: the oldest is next
	servers []uuid.UUID
}

func (w buildWait) before(o buildWait) bool { return w.since.Before(o.since) }

// take gives a deployment a place on the least busy of the servers that has one free which nobody older
// waits for. Without one it waits, until it takes one or leaves.
func (b *buildServers) take(dep Deployment, servers []uuid.UUID, places int) (uuid.UUID, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	me := buildWait{dep.CreatedAt, servers}
	delete(b.waits, dep.ID)
	var best uuid.UUID
	found := false
	for _, id := range servers {
		if b.retired[id] {
			continue
		}
		busy := len(b.builds[id])
		older := 0
		for _, w := range b.waits {
			if w.before(me) && slices.Contains(w.servers, id) {
				older++
			}
		}
		if busy+older < places && (!found || busy < len(b.builds[best])) {
			best, found = id, true
		}
	}
	if !found {
		b.waitLocked(dep.ID, me)
		return best, false
	}
	if b.builds == nil {
		b.builds = map[uuid.UUID]map[uuid.UUID]time.Time{}
	}
	if b.builds[best] == nil {
		b.builds[best] = map[uuid.UUID]time.Time{}
	}
	b.builds[best][dep.ID] = time.Now()
	return best, true
}

func (b *buildServers) waitLocked(deployment uuid.UUID, w buildWait) {
	if b.waits == nil {
		b.waits = map[uuid.UUID]buildWait{}
	}
	b.waits[deployment] = w
}

// leave ends a deployment's wait.
func (b *buildServers) leave(deployment uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.waits, deployment)
	delete(b.refused, deployment)
}

// release gives a place back; once it is given back this does nothing.
func (b *buildServers) release(server, deployment uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.builds[server], deployment)
	if len(b.builds[server]) == 0 {
		delete(b.builds, server)
	}
}

// on are the deployments a server builds for others now, and since when.
func (b *buildServers) on(server uuid.UUID) map[uuid.UUID]time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.builds[server])
}

// buildsUpload reports whether a build server is building this upload: it may read no other.
func (s *Server) buildsUpload(ctx context.Context, server, upload uuid.UUID) bool {
	for id := range s.builders.on(server) {
		if dep, err := s.store.GetDeployment(ctx, id); err == nil && dep.Source.Upload == upload.String() {
			return true
		}
	}
	return false
}

// build makes a deployment's image and leaves it on home, the server the service runs on: built there, or
// on the build server the deployment has a place on.
func (d *deployer) build(ctx context.Context, dep Deployment, home uuid.UUID, builder *Node, req protocol.BuildRequest) (protocol.BuildResult, error) {
	var res protocol.BuildResult
	on := home
	if builder != nil {
		on = builder.ID
	}
	err := d.srv.hub.RequestOK(ctx, on, protocol.RequestBuild, req, func(lines []protocol.LogLine) {
		out := make([]LogLine, len(lines))
		for i, l := range lines {
			out[i] = LogLine{TS: l.TS, Stream: "build", Line: l.Line}
		}
		_ = d.srv.store.AppendLogs(context.Background(), dep.ID, "build", out)
	}, &res)
	if err != nil {
		if on != home && noRoom(err) {
			d.logf(dep.ID, "build", "%s", err)
			err = fmt.Errorf("the disk of %s is full. Make room on it, then deploy again", builder.Name)
			if builder.Extension != nil {
				err = fmt.Errorf("the disk of the build server %s is full: choose a larger kind on the page of its extension, then deploy again", builder.Name)
			}
		} else if on != home && cutOff(err) && ctx.Err() == nil {
			err = fmt.Errorf("%s: %w", builder.Name, err)
		}
		return res, err
	}
	// The name that was asked for, whatever the server says: it could name another service's build.
	dep.Image, res.Image = req.Image, req.Image
	// Built a second time, after a restart of Servera, it has the name of the first.
	if err := d.srv.store.ForgetImages(ctx, dep.ID); err != nil {
		return res, err
	}
	if on == home {
		return res, nil
	}
	if builder.Extension == nil {
		d.srv.builders.release(on, dep.ID)
	} else {
		defer d.srv.leaveBuilder(*builder, dep.ID) // not before the copy: it may be deleted once nothing builds on it
	}
	if err := d.srv.store.RecordImage(ctx, dep.ID, on, 0); err != nil {
		return res, err
	}
	return res, d.bringImage(ctx, dep, *builder, home)
}

// bringImage copies a deployment's image from its build server to home. A server that is away for a moment
// is waited for: the build is not thrown away for it.
func (d *deployer) bringImage(ctx context.Context, dep Deployment, builder Node, home uuid.UUID) error {
	s := d.srv
	to, err := s.store.GetNode(ctx, home)
	if err != nil {
		return err
	}
	says := d.saysWhile(ctx, dep)
	defer says("")
	for deadline := time.Now().Add(placementWait); ; {
		here, there := s.hub.Online(home), s.hub.Online(builder.ID)
		err = errors.New("it is offline")
		if there {
			err = errors.New("the server it runs on is offline")
		}
		if here && there {
			says("Copying the image to " + to.Name)
			if err = s.ensureImageOn(ctx, dep, home); err == nil {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if _, gone := s.store.GetNode(ctx, builder.ID); errors.Is(gone, ErrNotFound) {
			return fmt.Errorf("copy the image from %s: it was removed. Deploy again", builder.Name)
		}
		if here && there && !cutOff(err) && s.hub.Online(builder.ID) && s.hub.Online(home) || time.Now().After(deadline) {
			return fmt.Errorf("copy the image from %s: %s", builder.Name, err) // not %w: its build is not started over
		}
		says(waitingForServer)
		if err := d.pauseBuild(ctx, dep); err != nil {
			return err
		}
	}
}

// buildServer gives a deployment a place on a build server for home, the oldest first, and starts the clock
// of its build. The caller releases the place. A build server that is away is waited for as the service's
// own server is (placeWaiting), and so is an extension that may add one.
func (d *deployer) buildServer(ctx context.Context, dep Deployment, project, home uuid.UUID) (Node, error) {
	s := d.srv
	says := d.saysWhile(ctx, dep)
	waits := false // and the extensions were told
	deadline := time.Now().Add(placementWait)
	defer func() {
		s.builders.leave(dep.ID)
		if waits {
			s.extensionsSeeing(context.WithoutCancel(ctx), project, topicBuilds)
		}
	}()
	wait := func(detail string) {
		says(detail)
		if !waits {
			waits = true
			deadline = time.Now().Add(placementWait) // whoever is told has the whole time
			s.extensionsSeeing(ctx, project, topicBuilds)
		}
	}
	came := false // an extension added a server meanwhile
	for {
		p, err := s.buildServersFor(ctx, project, home, dep.Config.Build.Builder == model.BuilderStatic)
		over := time.Now().After(deadline) && !bringsBack(dep)
		came = came || p.starting != ""
		late := came && p.late != ""
		switch {
		case err != nil:
			return Node{}, err
		case len(p.servers) == 0 && len(p.helpers) > 0:
			why, refused := s.builders.refusedBy(dep.ID, p.helpers)
			switch {
			case p.starting != "":
				deadline = time.Now().Add(placementWait) // it has a time of its own (extensionServerStarts)
				s.builders.wait(dep, p.coming)
				wait(waitingForBuildServerOf + p.starting)
			case !refused && (bringsBack(dep) || !over && !late):
				s.builders.wait(dep, nil)
				wait(waitingForBuildServerOf + p.helpers[0].Name)
			case p.away && !over: // one of their own may come back
				s.builders.wait(dep, nil)
				wait(waitingForServer)
			case refused:
				return Node{}, errors.New(why)
			case late:
				return Node{}, fmt.Errorf("the build server of %s did not connect within %d minutes", p.late, int(extensionServerStarts.Minutes()))
			default:
				return Node{}, fmt.Errorf("%s did not add a build server within %d minutes", p.helpers[0].Name, int(placementWait.Minutes()))
			}
		case len(p.servers) == 0 && (!p.away || over):
			return Node{}, errors.New(p.why)
		case len(p.servers) == 0:
			s.builders.leave(dep.ID)
			if waits { // an extension hears of it again once there is a server to build it for
				waits = false
				s.extensionsSeeing(ctx, project, topicBuilds)
			}
			says(waitingForServer)
		case s.held(): // the home is about to move: it waits on there
			says(waitingForBuildServer)
		default:
			deadline = time.Now().Add(placementWait)
			id, ok := s.builders.take(dep, p.servers, maxConcurrentBuilds)
			if !ok {
				wait(waitingForBuildServer)
				break
			}
			n, err := s.store.GetNode(ctx, id)
			if err == nil {
				if building, dbErr := s.store.StartBuild(ctx, dep.ID); dbErr != nil {
					err = dbErr
				} else if !building {
					err = errOver // deleted or cancelled while it waited
				}
			}
			if err != nil {
				s.builders.release(id, dep.ID)
				if errors.Is(err, ErrNotFound) {
					continue // removed just now
				}
				return Node{}, err
			}
			d.logf(dep.ID, "build", "Building on %s", n.Name)
			return n, nil
		}
		if err := d.pauseBuild(ctx, dep); err != nil {
			return Node{}, err
		}
	}
}

// saysWhile returns what says on a deployment, and in its log, what it is doing meanwhile; "" ends it.
func (d *deployer) saysWhile(ctx context.Context, dep Deployment) func(string) {
	said := ""
	return func(detail string) {
		if detail == said {
			return
		}
		said = detail
		_, _ = d.srv.store.SetProgressDetail(context.WithoutCancel(ctx), dep.ID, StatusBuilding, detail)
		if detail != "" {
			d.logf(dep.ID, "build", "%s", detail)
		}
	}
}

// pauseBuild waits a moment; errOver when the deployment has its end meanwhile. Deleting its service ends
// it without a word to whoever waits here.
func (d *deployer) pauseBuild(ctx context.Context, dep Deployment) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(buildServerPoll):
	}
	if cur, err := d.srv.store.GetDeployment(ctx, dep.ID); errors.Is(err, ErrNotFound) || err == nil && cur.Status != StatusBuilding {
		return errOver
	}
	return nil
}

// buildPlaces is where a build for a server can go.
type buildPlaces struct {
	servers []uuid.UUID // that can build now
	why     string      // what is wrong, when there is none
	away    bool        // whether waiting may mend it
	// Of extensions (ADR 0133): those that may add one for this project, the name of the one whose server is
	// starting, and of the one whose server never came.
	helpers        []extensionHelper
	starting, late string
	coming         []uuid.UUID // the servers that are starting
}

// buildServersFor are the build servers that can build for home now, what a project builds.
func (s *Server) buildServersFor(ctx context.Context, project, home uuid.UUID, static bool) (p buildPlaces, err error) {
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return p, err
	}
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.ID == home })
	if i < 0 {
		return buildPlaces{why: "the server this service ran on was removed: deploy again"}, nil
	}
	to := nodes[i]
	if to.BuildServer { // the service is still on it: nothing to copy
		return buildPlaces{servers: []uuid.UUID{home}}, nil
	}
	helpers, added, err := s.extensionBuilders(ctx, project)
	if err != nil {
		return p, err
	}
	nodes = append(nodes, added...)
	var servers []uuid.UUID
	var why string
	away := false
	others := false // of another processor
	for _, n := range nodes {
		switch {
		case !n.BuildServer || s.hub.witness(n.ID):
		case !sameArch(n, to): // an image runs on the processor it was built for (ADR 0089)
			others = true
		case n.Extension != nil && !s.canBuildFor(n, to, static): // the extension's business, and no reason to give a person
			if i := slices.IndexFunc(helpers, func(h extensionHelper) bool { return h.ID == *n.Extension }); time.Since(n.CreatedAt) < extensionServerStarts {
				p.starting, p.coming = helpers[i].Name, append(p.coming, n.ID)
			} else if n.LastSeenAt == nil {
				p.late = helpers[i].Name
			}
		case !s.hub.Online(n.ID):
			away = true
		case !s.hub.hasFeature(n.ID, protocol.FeatureImageCopy) || static && !s.hub.hasFeature(n.ID, protocol.FeatureStaticBuild):
			why = n.Name + " needs an update before it can build for other servers: update Servera on it (Settings → Updates → Update Servers), then deploy again"
		case n.MeshIndex == nil || to.MeshIndex == nil:
			why = fmt.Sprintf("%s does not reach %s: they have no private network yet", n.Name, to.Name)
		default:
			if ok, known := s.meshWay(n, to, time.Now()); !ok && known {
				why = noMesh(n, to)
				continue
			}
			servers = append(servers, n.ID)
		}
	}
	switch {
	case !s.hub.Online(home):
		return buildPlaces{away: true, why: "server offline: " + to.Name + ", the server this service runs on, is offline"}, nil
	case (len(servers) > 0 || away || why != "" || len(helpers) > 0) && !s.hub.hasFeature(home, protocol.FeatureImageNames):
		return buildPlaces{why: "this server's agent is older than build servers: update Servera on it (Settings → Updates → Update Servers), then deploy again"}, nil
	case len(servers) > 0:
		return buildPlaces{servers: servers}, nil
	case why != "":
	case away:
		why = "no build server is online: deploy again when one is back"
	case others:
		why = fmt.Sprintf("no build server has the processor of %s (%s): turn off Build on a build server, or add one that has it", to.Name, nodeArch(to))
	default:
		why = "there is no build server: turn off Build on a build server, or make a server one in Servers"
	}
	p.away, p.why = away, why
	if to.MeshIndex != nil { // or no server that is added could send it the image
		p.helpers = helpers
	}
	return p, nil
}

// canBuildFor says whether an extension's server is ready to build for another now.
func (s *Server) canBuildFor(n, to Node, static bool) bool {
	if !s.hub.Online(n.ID) || n.MeshIndex == nil || !s.hub.hasFeature(n.ID, protocol.FeatureImageCopy) || static && !s.hub.hasFeature(n.ID, protocol.FeatureStaticBuild) {
		return false
	}
	ok, _ := s.meshWay(n, to, time.Now())
	return ok
}

// cannotBuild says why a server cannot be made a build server, or "" when it can.
func (s *Server) cannotBuild(ctx context.Context, n Node, nodes []Node) string {
	switch {
	case s.isControlPlaneNode(ctx, n.ID):
		return "Servera itself runs on " + n.Name + ": choose another server for builds"
	case s.hub.witness(n.ID):
		return n.Name + " only votes on automatic takeover: choose another server for builds"
	case !slices.ContainsFunc(nodes, func(o Node) bool { return o.ID != n.ID && sameArch(n, o) }):
		return fmt.Sprintf("%s is %s, and none of your other servers is: it cannot build for them", n.Name, nodeArch(n))
	}
	return ""
}

// buildsFor names the services that are set to build on a build server.
func (s *Store) buildsFor(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT sv.name FROM service_instances si
		JOIN services sv ON sv.id=si.service_id AND sv.deleted_at IS NULL
		JOIN environments e ON e.id=si.environment_id AND e.deleted_at IS NULL
		WHERE si.config->'build'->>'buildServer'='true' AND coalesce(si.config->'source'->>'type','') IN ('repo','') ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
