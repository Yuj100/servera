package server

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Arguments that run without a shell stay the list they are, wherever a service's settings go, until somebody
// starts the service another way.
func TestStartArgsStayAList(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	args := []string{"/whoami", "--port", "${{PORT}}", "--name", "it's $HOME"}
	p, env, made := f.made(t, "Listed", NewService{Name: "web", Variables: map[string]string{"PORT": "8080"}, Config: model.ServiceConfig{Deploy: model.DeployConfig{StartArgs: args}}})
	web := made["web"]
	runs := func(when string, sv Service, in Environment, command string, args ...string) {
		t.Helper()
		if d := f.config(t, sv, in).Deploy; d.StartCommand != command || !slices.Equal(d.StartArgs, args) {
			t.Errorf("%s: %q %q", when, d.StartCommand, d.StartArgs)
		}
	}
	save := func(deploy map[string]any) {
		t.Helper()
		f.request(t, f.owner, http.MethodPut, "/services/"+web.ID.String()+"/config?environment="+env.ID.String(),
			map[string]any{"source": map[string]any{"type": "image", "image": "nginx:1.27"}, "deploy": deploy}, nil, http.StatusOK)
	}

	another, production, _ := f.made(t, "Another")
	copied := f.again(t, p, env, another)
	if len(copied) != 1 {
		t.Fatalf("%+v", copied)
	}
	runs("made from a template", copied[0], production, "", args...)

	staging, err := f.store.CreateEnvironment(t.Context(), p.ID, "staging", &env.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs("in a copy of the environment", web, staging, "", args...)

	save(map[string]any{"replicas": 2})
	runs("saved by an app that does not know them", web, env, "", args...)
	save(map[string]any{"startCommand": "/whoami --port $PORT"})
	runs("a start command in their place", web, env, "/whoami --port $PORT")

	sync := map[string]any{"from": staging.ID, "to": env.ID, "services": []map[string]any{{"serviceId": web.ID, "paths": []string{"deploy.startCommand"}}}}
	f.request(t, f.owner, http.MethodPost, "/projects/"+p.ID.String()+"/environments/sync", sync, nil, http.StatusOK)
	runs("copied from another environment", web, env, "", args...)

	save(map[string]any{"startArgs": []string{}})
	runs("taken away", web, env, "")
}

// What Servera deploys itself to keep a service running has the variables its arguments name, also one that was
// removed since, and no other. What a person deploys fails, and says which.
func TestStartArgsOfARepeatedDeployment(t *testing.T) {
	f := newKeptFixture(t)
	a := newCutAgent(t, f)
	a.connect()
	ctx := t.Context()
	for _, trigger := range []string{"restore", "recover", "manual"} {
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: trigger, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.CreateVolume(ctx, f.project.ID, f.env.ID, sv.ID, "data", "/data"); err != nil {
			t.Fatal(err)
		}
		if err := f.store.UpsertVariables(ctx, f.project.ID, f.env.ID, &sv.ID, map[string]string{"KEPT": "new"}, nil); err != nil {
			t.Fatal(err)
		}
		prev := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, NodeID: f.deployment.NodeID, Trigger: "manual", Config: model.ServiceConfig{
			Source: model.SourceConfig{Type: model.SourceImage, Image: "nginx:1"}, Deploy: model.DeployConfig{StartArgs: []string{"/app", "${{KEPT}}", "--key=${{GONE}}"}}}}
		if err := f.store.CreateDeployment(ctx, &prev); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetDeploymentEnv(ctx, prev.ID, map[string]string{"KEPT": "old", "GONE": "was here", "UNUSED": "x"}); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE deployments SET status='active', image='nginx:1', live_at=now() WHERE id=$1`, prev.ID)
		switch trigger {
		case "restore":
			f.exec(t, `UPDATE deployments SET status='removed', status_detail='replaced by a newer deployment' WHERE id=$1`, prev.ID)
			failed := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
			if err := f.store.CreateDeployment(ctx, &failed); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE deployments SET status='failed' WHERE id=$1`, failed.ID)
			f.s.deployer.restorePrevious(ctx, failed)
		default:
			if _, err := f.s.runElsewhere(ctx, prev, *f.deployment.NodeID, nil, trigger); err != nil {
				t.Fatal(err)
			}
		}
		dep, err := f.store.ClaimQueuedDeployment(ctx, true)
		if err != nil || dep.ServiceID != sv.ID || dep.Trigger != trigger {
			t.Fatalf("%s: %+v, %v", trigger, dep, err)
		}
		go f.s.deployer.process(ctx, dep, &buildSlot{d: f.s.deployer})
		soon(t, trigger+" is prepared", func() bool {
			var done bool
			f.one(t, &done, `SELECT env_enc IS NOT NULL OR status='failed' FROM deployments WHERE id=$1`, dep.ID)
			return done
		})
		if dep, err = f.store.GetDeployment(ctx, dep.ID); err != nil {
			t.Fatal(err)
		}
		if trigger == "manual" {
			if dep.Status != StatusFailed || !strings.Contains(dep.StatusDetail, "${{GONE}}, which is not a variable") {
				t.Errorf("%s: %s %q", trigger, dep.Status, dep.StatusDetail)
			}
			continue
		}
		env, err := f.store.DeploymentEnv(ctx, dep.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, unused := env["UNUSED"]; unused || env["KEPT"] != "new" || env["GONE"] != "was here" {
			t.Errorf("%s: %s %q runs with %v", trigger, dep.Status, dep.StatusDetail, slices.Sorted(maps.Keys(env)))
		}
		if args, err := dep.startArgs(env); err != nil || !slices.Equal(args, []string{"/app", "new", "--key=was here"}) {
			t.Errorf("%s: starts with %q, %v", trigger, args, err)
		}
	}
}

// A replica goes only where its arguments run as they are: an older agent would give them to a shell.
func TestReplicasWithStartArgs(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	var nodes []uuid.UUID
	for i, features := range [][]string{{protocol.FeatureImageCopy}, {protocol.FeatureImageCopy}, {protocol.FeatureImageCopy, protocol.FeatureStartArgs}} {
		name := fmt.Sprintf("replicas-%d", i)
		n, err := f.store.CreateNode(ctx, name, hashToken(name), true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.SetNodeMesh(ctx, n.ID, fmt.Sprintf("%043d=", i+1), fmt.Sprintf("192.0.2.%d:51820", i+1)); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, n.ID)
		f.s.hub.mu.Lock()
		f.s.hub.agents[n.ID] = &agentConn{nodeID: n.ID, features: features}
		f.s.hub.mu.Unlock()
	}
	t.Cleanup(func() {
		f.s.hub.mu.Lock()
		defer f.s.hub.mu.Unlock()
		clear(f.s.hub.agents)
	})
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		deploy model.DeployConfig
		older  bool
	}{{model.DeployConfig{Replicas: 3, StartArgs: []string{"/app"}}, false}, {model.DeployConfig{Replicas: 3}, true}} {
		dep := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, NodeID: &nodes[0], Trigger: "manual", Image: "nginx:1", Config: model.ServiceConfig{Deploy: tc.deploy}}
		if err := f.store.CreateDeployment(ctx, &dep); err != nil {
			t.Fatal(err)
		}
		if err := f.s.deployer.spreadReplicas(ctx, &dep, dep.Config, sv, nodes[0], false, false); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(dep.ReplicaNodes, nodes[2]) || slices.Contains(dep.ReplicaNodes, nodes[1]) != tc.older {
			t.Errorf("%q: on %v of %v", tc.deploy.StartArgs, dep.ReplicaNodes, nodes)
		}
	}
}
