package agent

import (
	"context"
	"slices"
	"time"

	"github.com/moby/moby/client"
)

// watchSystemRestarts joins a system container (the edge) to every environment network as soon
// as it starts again. A recreated or restarted container starts on its own network only, and the
// edge then cannot reach a single workload: requests to every domain wait until the next
// reconcile (up to 30 s), or, during an upgrade, until the new control plane has pushed its state
// (7 s on staging, rc.19 to rc.20). The networks are those of the last desired state, so this
// needs no control plane.
func (a *Agent) watchSystemRestarts(ctx context.Context) {
	// The agent is one of them, but never sees its own start: a new agent applies its state anyway.
	watched := a.cfg.SystemContainers
	if len(watched) == 0 {
		return
	}
	filters := client.Filters{}.Add("type", "container").Add("event", "start")
	for _, n := range watched {
		filters = filters.Add("container", n)
	}
	for ctx.Err() == nil {
		sub, cancel := context.WithCancel(ctx)
		res := a.runtime.docker.Events(sub, client.EventsListOptions{Filters: filters})
	stream:
		for {
			select {
			case <-ctx.Done():
				cancel()
				return
			case m := <-res.Messages:
				name := m.Actor.Attributes["name"]
				if !slices.Contains(watched, name) {
					continue
				}
				a.desiredMu.Lock()
				ds := a.desired
				a.desiredMu.Unlock()
				if ds == nil {
					continue
				}
				jctx, jcancel := context.WithTimeout(ctx, time.Minute)
				if err := a.runtime.joinSystem(jctx, *ds, []string{name}); err != nil {
					a.log.Warn("join a restarted system container to its networks", "container", name, "err", err)
				} else {
					a.log.Info("joined a restarted system container to its networks", "container", name, "networks", len(ds.Networks))
				}
				jcancel()
			case err := <-res.Err:
				if ctx.Err() == nil {
					a.log.Warn("watch system containers", "err", err)
				}
				break stream
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
