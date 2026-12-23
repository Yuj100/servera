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

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Build servers (ADR 0120): a service that asks for one is built on a server an administrator marked for
// builds, and the image is copied to the server the service runs on.

// buildServerPoll is how often a build that waits for a place looks for one.
var buildServerPoll = 3 * time.Second

// buildServers knows what is being built on which build server.
type buildServers struct {
	mu     sync.Mutex
	builds map[uuid.UUID]map[uuid.UUID]bool // deployments, by server
}

// take gives a deployment a place on the least busy of the servers that has one free.
func (b *buildServers) take(deployment uuid.UUID, servers []uuid.UUID, places int) (uuid.UUID, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var best uuid.UUID
	found := false
	for _, id := range servers {
		if n := len(b.builds[id]); n < places && (!found || n < len(b.builds[best])) {
			best, found = id, true
		}
	}
	if found {
		b.put(best, deployment)
	}
	return best, found
}

// put notes a build on a server. The caller holds the lock.
func (b *buildServers) put(server, deployment uuid.UUID) {
	if b.builds == nil {
		b.builds = map[uuid.UUID]map[uuid.UUID]bool{}
	}
	if b.builds[server] == nil {
		b.builds[server] = map[uuid.UUID]bool{}
	}
	b.builds[server][deployment] = true
}

func (b *buildServers) release(server, deployment uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.builds[server], deployment)
	if len(b.builds[server]) == 0 {
		delete(b.builds, server)
	}
}

// buildsUpload reports whether a build server is building this upload: it may read no other.
func (s *Server) buildsUpload(ctx context.Context, server, upload uuid.UUID) bool {
	s.builders.mu.Lock()
	building := slices.Collect(maps.Keys(s.builders.builds[server]))
	s.builders.mu.Unlock()
	for _, id := range building {
		if dep, err := s.store.GetDeployment(ctx, id); err == nil && dep.Source.Upload == upload.String() {
			return true
		}
	}
	return false
}

// build makes a deployment's image and leaves it on home, the server the service runs on: built there,
// or on a build server when the service asks for one.
func (d *deployer) build(ctx context.Context, dep Deployment, cfg model.ServiceConfig, home uuid.UUID, req protocol.BuildRequest) (protocol.BuildResult, error) {
	var res protocol.BuildResult
	on := home
	if cfg.Build.BuildServer {
		server, err := d.buildServer(ctx, dep, home)
		if err != nil {
			return res, err
		}
		defer d.srv.builders.release(server, dep.ID)
		on = server
	}
	err := d.srv.hub.RequestOK(ctx, on, protocol.RequestBuild, req, func(lines []protocol.LogLine) {
		out := make([]LogLine, len(lines))
		for i, l := range lines {
			out[i] = LogLine{TS: l.TS, Stream: "build", Line: l.Line}
		}
		_ = d.srv.store.AppendLogs(context.Background(), dep.ID, "build", out)
	}, &res)
	if err != nil || on == home {
		return res, err
	}
	d.logf(dep.ID, "build", "Copying the image to the server it runs on")
	dep.Image = res.Image
	// It stays on the build server as well, where it counts as the copy that outlives this one (ADR 0031).
	if err := d.srv.store.RecordImage(ctx, dep.ID, on, 0); err != nil {
		return res, err
	}
	if err := d.srv.ensureImageOn(ctx, dep, home); err != nil {
		return res, fmt.Errorf("copy the image from the build server: %w", err)
	}
	return res, nil
}

// buildServer gives a deployment a place on a build server, once one is free. The caller releases it.
func (d *deployer) buildServer(ctx context.Context, dep Deployment, home uuid.UUID) (uuid.UUID, error) {
	s := d.srv
	waiting := false
	for {
		servers, why, err := s.usableBuildServers(ctx, home)
		if err != nil {
			return uuid.Nil, err
		}
		if why != "" {
			return uuid.Nil, errors.New(why)
		}
		if id, ok := s.builders.take(dep.ID, servers, maxConcurrentBuilds); ok {
			if n, err := s.store.GetNode(ctx, id); err == nil {
				d.logf(dep.ID, "build", "Building on %s", n.Name)
			}
			return id, nil
		}
		if !waiting {
			waiting = true
			defer d.waitsForBuildServer(ctx, dep)()
		}
		if err := pause(ctx, buildServerPoll); err != nil {
			return uuid.Nil, err
		}
	}
}

// waitsForBuildServer says on the deployment that all places are taken, until what it returns is called.
func (d *deployer) waitsForBuildServer(ctx context.Context, dep Deployment) (done func()) {
	const detail = "Waiting for a place on a build server"
	_, _ = d.srv.store.SetProgressDetail(ctx, dep.ID, StatusBuilding, detail)
	d.logf(dep.ID, "build", detail)
	return func() { _, _ = d.srv.store.SetProgressDetail(context.WithoutCancel(ctx), dep.ID, StatusBuilding, "") }
}

// usableBuildServers are the marked servers that can build for home now, or why there is none.
func (s *Server) usableBuildServers(ctx context.Context, home uuid.UUID) (servers []uuid.UUID, why string, err error) {
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return nil, "", err
	}
	homeNode, homeCopies := s.copyableNode(ctx, home)
	marked, online := 0, 0
	for _, n := range nodes {
		if !n.Builder {
			continue
		}
		marked++
		if n.ID == home { // the service is still on it: nothing to copy
			return []uuid.UUID{home}, "", nil
		}
		if _, ok := s.copyableNode(ctx, n.ID); !ok {
			continue
		}
		online++
		if homeCopies && sameArch(n, homeNode) {
			servers = append(servers, n.ID)
		}
	}
	switch {
	case len(servers) > 0:
		return servers, "", nil
	case marked == 0:
		why = "there is no build server: an administrator marks one with Use for Builds Only in Servers, or turn off Build on a build server"
	case !homeCopies:
		why = "no build server can be used: the server this service runs on is offline, or its agent is too old to take an image from another server"
	case online == 0:
		why = "no build server is online"
	default: // an image runs on the processor it was built for (ADR 0089)
		why = fmt.Sprintf("no build server has the processor of %s (%s), where this service runs", homeNode.Name, nodeArch(homeNode))
	}
	return nil, why, nil
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
