package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// inputs routes Input frames to the interactive request they belong to.
func (a *Agent) inputChannel(id string) chan protocol.Input {
	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	if a.inputs == nil {
		a.inputs = map[string]chan protocol.Input{}
	}
	ch, ok := a.inputs[id]
	if !ok {
		ch = make(chan protocol.Input, 64)
		a.inputs[id] = ch
	}
	return ch
}

func (a *Agent) dropInput(id string) {
	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	delete(a.inputs, id)
}

// terminalEnv is what a program with a terminal gets on top of the container's own environment. Most
// images name no locale, and a shell without one shows a typed "ü" as "\303\274".
func terminalEnv(own []string) []string {
	env := []string{"TERM=xterm-256color"}
	for _, kv := range own {
		name, value, _ := strings.Cut(kv, "=")
		if value != "" && (name == "LANG" || name == "LC_ALL" || name == "LC_CTYPE") {
			return env
		}
	}
	return append(env, "LANG=C.UTF-8")
}

// execTTY runs an interactive command in a workload container. Output is sent as soon as
// it is produced (no batching) so shells feel responsive.
func (a *Agent) execTTY(ctx context.Context, conn *wire.Conn, id string, req protocol.ExecTTYRequest) (*protocol.ExecResult, error) {
	in := a.inputChannel(id)
	defer a.dropInput(id)
	if !strings.HasPrefix(req.Container, "srv-") {
		return nil, errors.New("interactive commands only run in Servera workloads")
	}
	defer a.runtime.gw.hold(req.Container)()
	opts := client.ExecCreateOptions{Cmd: req.Cmd, TTY: req.TTY, AttachStdin: true, AttachStdout: true, AttachStderr: true}
	if req.TTY {
		// Docker rejects a console size for commands without a terminal.
		insp, err := a.docker.ContainerInspect(ctx, req.Container, client.ContainerInspectOptions{})
		if err != nil {
			return nil, err
		}
		var own []string
		if insp.Container.Config != nil {
			own = insp.Container.Config.Env
		}
		opts.Env = terminalEnv(own)
		opts.ConsoleSize = client.ConsoleSize{Height: max(req.Rows, 1), Width: max(req.Cols, 1)}
	}
	ex, err := a.docker.ExecCreate(ctx, req.Container, opts)
	if err != nil {
		return nil, err
	}
	att, err := a.docker.ExecAttach(ctx, ex.ID, client.ExecAttachOptions{TTY: req.TTY})
	if err != nil {
		return nil, err
	}
	defer att.Close()

	send := func(stream string, b []byte) {
		_ = conn.Send(context.WithoutCancel(ctx), protocol.TypeProgress, id, []protocol.LogLine{{TS: time.Now(), Stream: stream, Line: base64.StdEncoding.EncodeToString(b)}})
	}
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		w := writerFunc(func(p []byte) (int, error) { send("b64", p); return len(p), nil })
		if req.TTY {
			_, _ = io.Copy(w, att.Reader)
		} else {
			_, _ = stdcopy.StdCopy(w, writerFunc(func(p []byte) (int, error) { send("b64err", p); return len(p), nil }), att.Reader)
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-outDone:
				return
			case msg := <-in:
				if req.TTY && msg.Cols > 0 && msg.Rows > 0 {
					_, _ = a.docker.ExecResize(ctx, ex.ID, client.ExecResizeOptions{Height: msg.Rows, Width: msg.Cols})
				}
				if len(msg.Data) > 0 {
					if _, err := att.Conn.Write(msg.Data); err != nil {
						return
					}
				}
				if msg.EOF {
					_ = att.CloseWrite()
				}
			}
		}
	}()
	select {
	case <-outDone:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	insp, err := a.docker.ExecInspect(context.WithoutCancel(ctx), ex.ID, client.ExecInspectOptions{})
	if err != nil {
		return nil, err
	}
	return &protocol.ExecResult{ExitCode: insp.ExitCode}, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// RestartDeployment restarts a deployment's containers in place (no rebuild, no new
// deployment), like `railway restart`.
func (r *Runtime) RestartDeployment(ctx context.Context, deploymentID string) error {
	res, err := r.docker.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: client.Filters{}.Add("label", LabelDeployment+"="+deploymentID).Add("label", LabelKind+"=workload"),
	})
	if err != nil {
		return err
	}
	if len(res.Items) == 0 {
		return errors.New("no containers for this deployment on the server")
	}
	timeout := 10
	for _, c := range res.Items {
		if _, err := r.docker.ContainerRestart(ctx, c.ID, client.ContainerRestartOptions{Timeout: &timeout}); err != nil {
			return fmt.Errorf("restart %s: %w", strings.TrimPrefix(c.Names[0], "/"), err)
		}
		name := strings.TrimPrefix(c.Names[0], "/")
		r.mu.Lock()
		if h, ok := r.health[name]; ok {
			h.healthy, h.failed, h.detail = false, false, "restarting"
			if h.cancel != nil {
				h.cancel()
				h.cancel = nil
			}
		}
		r.mu.Unlock()
	}
	return nil
}

func decodeInput(raw json.RawMessage) (protocol.Input, error) {
	var in protocol.Input
	return in, json.Unmarshal(raw, &in)
}
