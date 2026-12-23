package server

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// A deployment that the restart of its server's agent broke off, as an upgrade does, goes back in the
// queue without anybody being told of a failure. A second time it fails: its build may be the reason.
func TestDeployStartsOverWhenTheAgentRestarts(t *testing.T) {
	f := newKeptFixture(t)
	a := newCutAgent(t, f)
	ctx := t.Context()
	a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
		if req.Kind == protocol.RequestInspectImage {
			return protocol.Result{Error: protocol.AgentRestarted}, true
		}
		return protocol.Result{OK: true}, true
	}
	a.connect()
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	dep := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual",
		Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "nginx:1"}}}
	if err := f.store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	for _, want := range []DeploymentStatus{StatusQueued, StatusFailed} {
		claimed, err := f.store.ClaimQueuedDeployment(ctx, true)
		if err != nil || claimed.ID != dep.ID {
			t.Fatalf("%+v %v", claimed, err)
		}
		f.s.deployer.process(ctx, claimed, &buildSlot{d: f.s.deployer})
		if cur, err := f.store.GetDeployment(ctx, dep.ID); err != nil || cur.Status != want {
			t.Fatalf("%s %q, want %s (%v)", cur.Status, cur.StatusDetail, want, err)
		}
	}
	if len(f.s.deployer.again) != 0 {
		t.Errorf("remembers %v", f.s.deployer.again)
	}
}

// upgrade.sh does the same for what it broke off under a control plane that does not.
func TestTheUpgradeStartsDeploysOver(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile("../../scripts/upgrade.sh")
	if err != nil {
		t.Fatal(err)
	}
	building := regexp.MustCompile(`"(SELECT string_agg[^"]+)"`).FindSubmatch(script)
	over := regexp.MustCompile(`"(UPDATE deployments [^"]+)"`).FindSubmatch(script)
	if building == nil || over == nil {
		t.Fatal("upgrade.sh does not ask")
	}
	f := newKeptFixture(t)
	ctx := t.Context()
	made := func(name string) (dep Deployment) {
		t.Helper()
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		dep = Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
		if err := f.store.CreateDeployment(ctx, &dep); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetDeploymentStatus(ctx, dep.ID, StatusBuilding, ""); err != nil {
			t.Fatal(err)
		}
		return dep
	}
	broken, away, wrong, followed := made("broken"), made("away"), made("wrong"), made("followed")
	var ids string
	f.one(t, &ids, string(building[1]))
	for _, d := range []Deployment{broken, away, wrong, followed} {
		if !strings.Contains(ids, fmt.Sprintf("'%s'", d.ID)) {
			t.Fatalf("%s is not among %s", d.ID, ids)
		}
	}
	for id, why := range map[uuid.UUID]string{broken.ID: "pull image: the agent restarted", away.ID: "the server is offline", wrong.ID: "no such image", followed.ID: "the agent restarted"} {
		if _, err := f.store.FailDeployment(ctx, id, why); err != nil {
			t.Fatal(err)
		}
	}
	newer := Deployment{ServiceID: followed.ServiceID, EnvironmentID: f.env.ID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &newer); err != nil {
		t.Fatal(err)
	}
	f.exec(t, strings.ReplaceAll(string(over[1]), "$BUILDING", ids))
	for id, want := range map[uuid.UUID]DeploymentStatus{broken.ID: StatusQueued, away.ID: StatusQueued, wrong.ID: StatusFailed, followed.ID: StatusFailed} {
		if cur, err := f.store.GetDeployment(ctx, id); err != nil || cur.Status != want || want == StatusQueued && cur.FinishedAt != nil {
			t.Errorf("%s %q, want %s (%v)", cur.Status, cur.StatusDetail, want, err)
		}
	}
}

// The public port of a service with one of Servera's names, from before those were refused, leads to it:
// nothing answers to the bare name but Servera's own container.
func TestTCPProxyOfAServiceWithServerasName(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	for slug, want := range map[string]string{"servera-db": "servera-db.servera.internal:5432", "postgres": "postgres:5432"} {
		sv := f.service
		sv.Slug = slug
		got, err := f.s.planTCPProxies(t.Context(), []planDeployment{{Deployment: f.deployment, service: sv}}, *f.deployment.NodeID)
		if err != nil || len(got) != 1 || got[0].Target != want {
			t.Errorf("%s: %+v %v", slug, got, err)
		}
	}
}
