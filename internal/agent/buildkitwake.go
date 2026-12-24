package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

const buildkitContainer = "servera-buildkit"

// How often a builder that does not start is tried, and how long it has to answer after its start.
var (
	buildkitTries = 5
	buildkitPause = 2 * time.Second
	buildkitWait  = 30 * time.Second
)

// wakeBuildKit starts the builder's container when it is there and does not run. Docker does not try again
// when a container cannot start as the server comes up, as in the Ubuntu of WSL2 now and then, and a build
// would only find that nobody answers. ready says whether the builder answers.
func (b *Builder) wakeBuildKit(ctx context.Context, ready func(context.Context) error, logf LogFunc) error {
	insp, err := b.Docker.ContainerInspect(ctx, buildkitContainer, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil // it runs in some other way: the build says what it finds
	}
	if err != nil {
		return fmt.Errorf("look at the builder %s: %w", buildkitContainer, err)
	}
	if st := insp.Container.State; st == nil || st.Running {
		return nil
	}
	logf("system", "The builder was stopped, starting it")
	for try := 1; ; try++ {
		if _, err = b.Docker.ContainerStart(ctx, buildkitContainer, client.ContainerStartOptions{}); err == nil {
			break
		}
		if try == buildkitTries {
			return fmt.Errorf("the builder %s does not start on this server: %w", buildkitContainer, err)
		}
		if err := pause(ctx, buildkitPause); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, buildkitWait)
	defer cancel()
	for {
		if err = ready(ctx); err == nil {
			return nil
		}
		if pause(ctx, buildkitPause/10) != nil {
			return fmt.Errorf("the builder %s was started and does not answer: %w", buildkitContainer, err)
		}
	}
}
