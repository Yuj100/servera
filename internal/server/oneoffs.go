package server

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/google/uuid"
)

// oneOffEnvs counts the one-off commands that need their environment's network on a node, with the
// addresses of its services, before anything else of the environment runs there.
type oneOffEnvs struct {
	mu sync.Mutex
	n  map[uuid.UUID]map[uuid.UUID]int // node → environment → commands
}

func (o *oneOffEnvs) add(nodeID, envID uuid.UUID, by int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.n == nil {
		o.n = map[uuid.UUID]map[uuid.UUID]int{}
	}
	if o.n[nodeID] == nil {
		o.n[nodeID] = map[uuid.UUID]int{}
	}
	if o.n[nodeID][envID] += by; o.n[nodeID][envID] <= 0 {
		delete(o.n[nodeID], envID)
	}
}

func (o *oneOffEnvs) byNode() map[uuid.UUID][]uuid.UUID {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[uuid.UUID][]uuid.UUID{}
	for node, envs := range o.n {
		out[node] = slices.Collect(maps.Keys(envs))
	}
	return out
}

// bringEnvironment has a node hold an environment's network, with the addresses of its services, until
// done is called. The agent starts no command in it before that is in place.
func (s *Server) bringEnvironment(ctx context.Context, nodeID, envID uuid.UUID) (done func()) {
	s.oneOffs.add(nodeID, envID, 1)
	s.announceEnvironment(ctx, nodeID, envID)
	return sync.OnceFunc(func() { s.oneOffs.add(nodeID, envID, -1) })
}

// announceEnvironment tells every node that an environment is on this one now: this one what is in it,
// and the others to let it in. Its subnet is settled first, as they are told at the same time.
func (s *Server) announceEnvironment(ctx context.Context, nodeID, envID uuid.UUID) {
	s.envSubnet(ctx, nodeID, envID)
	s.hub.PushAll(ctx)
}
