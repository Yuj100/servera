package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// The home is the server Servera itself runs on, and it can move (ADR 0115). What every agent keeps
// for that is here: which home is the valid one, and the mesh, which leads to it.

const homeTermFile = "home-term.json"

type homeTerm struct {
	Term  int64     `json:"term"`
	Proof string    `json:"proof,omitempty"` // that home's signature, shown to every control plane
	At    time.Time `json:"at"`
}

func readHomeTerm(dataDir string) (homeTerm, error) {
	var t homeTerm
	b, err := os.ReadFile(filepath.Join(dataDir, homeTermFile))
	if errors.Is(err, os.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, fmt.Errorf("%s: %w", homeTermFile, err)
	}
	return t, nil
}

// acceptHome decides whether the control plane that said term is still the installation's home. A
// higher term than before is remembered before anything of it is followed, and it starts over: its
// revisions come from another machine's clock and say nothing about the old home's.
func (a *Agent) acceptHome(term int64, proof string) error {
	known, err := readHomeTerm(a.cfg.DataDir)
	if err != nil {
		return err
	}
	if term < known.Term {
		return fmt.Errorf("this control plane is an old copy: Servera moved to another server (term %d, this one says %d)", known.Term, term)
	}
	if term == known.Term {
		return nil
	}
	if err := writeJSONSynced(filepath.Join(a.cfg.DataDir, homeTermFile), homeTerm{Term: term, Proof: proof, At: time.Now().UTC()}); err != nil {
		return fmt.Errorf("remember which home is valid: %w", err)
	}
	a.desiredMu.Lock()
	if a.desired != nil {
		old := *a.desired
		old.Revision = 0
		a.desired = &old
	}
	a.applied = 0
	a.desiredMu.Unlock()
	a.urls.mu.Lock()
	a.urls.lastRev = 0
	a.urls.mu.Unlock()
	return nil
}

// The last mesh this server was given is kept on disk and set up again when the agent starts. A
// server that restarted while the control plane was away came back without its connections to the
// others until then, and a server that joins a home nobody can reach (ADR 0115) has no other way to
// it: its installer writes this file.

const meshFile = "mesh/last.json"

type keptMesh struct {
	Mesh     protocol.Mesh      `json:"mesh"`
	Networks []protocol.Network `json:"networks,omitempty"`
}

func (a *Agent) keepMesh(m protocol.Mesh, networks []protocol.Network) {
	k := keptMesh{Mesh: m, Networks: networks}
	b, err := json.Marshal(k)
	if err != nil || bytes.Equal(b, a.meshKept) {
		return
	}
	if err := writeJSONSynced(filepath.Join(a.cfg.DataDir, meshFile), k); err != nil {
		a.log.Warn("keep the mesh for the next start", "err", err)
		return
	}
	a.meshKept = b
}

// restoreMesh sets up the mesh as it was last. It never holds the agent up for long: the control
// plane sends the current one with its first state.
func (a *Agent) restoreMesh(ctx context.Context) {
	b, err := os.ReadFile(filepath.Join(a.cfg.DataDir, meshFile))
	if err != nil {
		return
	}
	var k keptMesh
	if err := json.Unmarshal(b, &k); err != nil || k.Mesh.Address == "" {
		a.log.Warn("the kept mesh is not readable", "err", err)
		return
	}
	mctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := a.runtime.applyMesh(mctx, a.cfg.AgentImage, a.meshPrivate, k.Mesh, k.Networks); err != nil {
		a.log.Warn("set up the mesh as it was", "err", err)
		return
	}
	a.meshKept = b
	a.log.Info("the mesh is set up as it was", "peers", len(k.Mesh.Peers))
}

// ---- a former home's door -------------------------------------------------------------------

const formerDoorName = "servera-former-door"

// RunFormerDoor passes connections from the installation's servers on to the home of today.
func RunFormerDoor(ctx context.Context, listen []string, target string, log *slog.Logger) error {
	f := &home.Forward{Dial: home.DialTo(target), Allow: netip.MustParsePrefix(MeshRange), Log: log}
	var wg sync.WaitGroup
	for _, a := range listen {
		wg.Go(func() {
			g := f
			if strings.HasPrefix(a, "127.") {
				// This computer's own door to the dashboard: only programs on it reach this address.
				g = &home.Forward{Dial: f.Dial, Log: log}
			}
			for ctx.Err() == nil {
				ln, err := net.Listen("tcp", a)
				if err == nil {
					log.Info("this server was the home once; passing connections on", "at", a, "to", target)
					err = g.Serve(ctx, ln)
				}
				if err != nil {
					log.Warn("a former home's door", "at", a, "err", err)
				}
				_ = pause(ctx, 2*time.Second)
			}
		})
	}
	wg.Wait()
	return nil
}

// applyFormerDoor runs that door while the desired state names a home, and not while this server is
// the home itself or still passes on through its old control plane.
func (r *Runtime) applyFormerDoor(ctx context.Context, image, target string, mesh *protocol.Mesh) error {
	insp, err := r.docker.ContainerInspect(ctx, formerDoorName, client.ContainerInspectOptions{})
	there := err == nil
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	drop := func() error {
		if !there {
			return nil
		}
		_, err := r.docker.ContainerRemove(ctx, formerDoorName, client.ContainerRemoveOptions{Force: true})
		return err
	}
	if target == "" || mesh == nil {
		return drop()
	}
	if _, err := r.docker.ContainerInspect(ctx, "servera-home-door", client.ContainerInspectOptions{}); err == nil {
		return drop()
	}
	if _, err := r.docker.ContainerInspect(ctx, receiverName, client.ContainerInspectOptions{}); err == nil && !there {
		return nil // this server is becoming the home again, and the receiver has closed this door for it
	}
	addr, _, _ := strings.Cut(mesh.Address, "/")
	args := []string{"home-door", "--listen", fmt.Sprintf("%s:%d,127.0.0.1:8080", addr, protocol.HomeDoorPort), "--target", target}
	sum := sha256.Sum256([]byte(image + "\x00" + strings.Join(args, "\x00")))
	hash := hex.EncodeToString(sum[:8])
	if there && insp.Container.State != nil && insp.Container.State.Running && insp.Container.Config.Labels[LabelConfigHash] == hash {
		return nil
	}
	if err := drop(); err != nil {
		return err
	}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:   formerDoorName,
		Image:  image,
		Config: &container.Config{Cmd: args, Labels: map[string]string{LabelManaged: "true", LabelKind: "system", LabelConfigHash: hash}},
		HostConfig: &container.HostConfig{
			NetworkMode:    "host",
			RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyAlways},
			ReadonlyRootfs: true,
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges"},
		},
	})
	if err != nil {
		return err
	}
	_, err = r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{})
	return err
}
