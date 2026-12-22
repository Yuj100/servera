package agent

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// keepEdgeConnections has the kernel give the connections that wait at the edge's old listener to its new
// one when a configuration is loaded (ADR 0109): without it the kernel resets them, a few with every
// deploy on a busy server. The setting belongs to the network of the edge's container, where the edge
// itself may not write it, so a container of a moment does it, once for every start of the edge. Kernels
// before 5.14 do not have it.
func (a *Agent) keepEdgeConnections(ctx context.Context) error {
	r := a.runtime
	insp, err := r.docker.ContainerInspect(ctx, edgeContainer, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	edge := insp.Container
	if edge.State == nil || !edge.State.Running {
		return nil
	}
	start := edge.ID + " " + edge.State.StartedAt
	if a.edgeKept == start {
		return nil
	}
	a.edgeKept = start // one try: without it the edge works as it did
	if err := r.ensureImage(ctx, a.cfg.AgentImage); err != nil {
		return err
	}
	const name = "servera-edge-keep"
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:  name,
		Image: a.cfg.AgentImage,
		Config: &container.Config{
			Entrypoint: []string{"sh", "-c", "f=/proc/sys/net/ipv4/tcp_migrate_req; [ ! -e $f ] || echo 1 > $f"},
			Labels:     map[string]string{LabelManaged: "true", LabelKind: "exec"},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: container.NetworkMode("container:" + edge.ID),
			CapDrop:     []string{"ALL"}, CapAdd: []string{"NET_ADMIN"},
			// Docker mounts /proc/sys read-only, and its AppArmor profile keeps it from being written.
			SecurityOpt:   []string{"no-new-privileges:true", "apparmor=unconfined"},
			ReadonlyPaths: []string{},
		},
	})
	if err != nil {
		return err
	}
	defer func() {
		_, _ = r.docker.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true})
	}()
	wait := r.docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return err
	}
	select {
	case err := <-wait.Error:
		return err
	case res := <-wait.Result:
		if res.StatusCode != 0 {
			return fmt.Errorf("it ended with %d", res.StatusCode)
		}
	}
	return nil
}
