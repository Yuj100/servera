package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

type buildServerFixture struct {
	*keptFixture
	home uuid.UUID

	mu     sync.Mutex
	asked  []string      // "home build", "builder image_send", …
	hold   chan struct{} // builds wait until it is closed
	failed error         // what the build ends with
}

func newBuildServerFixture(t *testing.T) *buildServerFixture {
	t.Helper()
	f := &buildServerFixture{keptFixture: newKeptFixture(t)}
	poll := buildServerPoll
	buildServerPoll = 10 * time.Millisecond
	t.Cleanup(func() { buildServerPoll = poll })
	f.one(t, &f.home, `SELECT node_id FROM deployments WHERE id=$1`, f.deployment.ID)
	f.join(t, f.home, "home")
	return f
}

// join connects a server's agent, on the private network.
func (f *buildServerFixture) join(t *testing.T, node uuid.UUID, name string) {
	if _, err := f.store.SetNodeMesh(t.Context(), node, "key-"+node.String(), "203.0.113.9:51820"); err != nil {
		t.Error(err)
		return
	}
	fakeAgent(t, f.s, node, func(kind string, _ json.RawMessage) (any, error) {
		f.mu.Lock()
		f.asked = append(f.asked, name+" "+kind)
		hold := f.hold
		f.mu.Unlock()
		if kind == protocol.RequestBuild {
			if hold != nil {
				<-hold
			}
			return protocol.BuildResult{Image: "servera/" + f.service.ID.String() + ":" + f.deployment.ID.String()}, f.failed
		}
		return protocol.VolumeTransferResult{SHA256: "same", Bytes: 5}, nil
	})
	f.s.hub.mu.Lock()
	f.s.hub.agents[node].features = append(f.s.hub.agents[node].features, protocol.FeatureImageCopy)
	f.s.hub.mu.Unlock()
}

// own adds a server of one's own that is marked for builds.
func (f *buildServerFixture) own(t *testing.T, name string) uuid.UUID {
	t.Helper()
	n, err := f.store.CreateNode(t.Context(), name, []byte(name), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetNodeBuilder(t.Context(), n.ID, true); err != nil {
		t.Fatal(err)
	}
	f.join(t, n.ID, name)
	return n.ID
}

func (f *buildServerFixture) build(t *testing.T) error {
	t.Helper()
	f.exec(t, `DELETE FROM deployment_images`)
	return f.buildFor(t, f.deployment)
}

func (f *buildServerFixture) buildFor(t *testing.T, dep Deployment) error {
	cfg := model.ServiceConfig{Build: model.BuildConfig{BuildServer: true}}
	_, err := f.s.deployer.build(t.Context(), dep, cfg, f.home, protocol.BuildRequest{})
	return err
}

// deployments are n of the service, the fixture's own first.
func (f *buildServerFixture) deployments(t *testing.T, n int) []Deployment {
	t.Helper()
	deps := []Deployment{f.deployment}
	for len(deps) < n {
		dep := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: f.deployment.Config}
		if err := f.store.CreateDeployment(t.Context(), &dep); err != nil {
			t.Fatal(err)
		}
		deps = append(deps, dep)
	}
	return deps
}

// said is what the agents were asked for.
func (f *buildServerFixture) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.asked, ", ")
}

// until waits for n builds to have begun on servers of that name.
func (f *buildServerFixture) until(t *testing.T, name string, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); strings.Count(f.said(), name+" build") < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("asked %s, want %d builds on %s", f.said(), n, name)
		}
	}
}

func TestBuildOnABuildServer(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.own(t, "builder")
	if err := f.build(t); err != nil {
		t.Fatal(err)
	}
	if asked := f.said(); !strings.HasPrefix(asked, "builder build, ") || strings.Contains(asked, "home build") ||
		!strings.Contains(asked, "builder image_send") || !strings.Contains(asked, "home image_receive") {
		t.Errorf("asked: %s", asked)
	}
	if holders, err := f.store.ImageHolders(t.Context(), f.deployment.ID); err != nil || len(holders) != 2 {
		t.Errorf("the image is on %v (%v), want both servers", holders, err)
	}

	// One that is not online, or no longer marked, is not quietly replaced by the service's server.
	f.failed = errors.New("exit code 1")
	if err := f.build(t); err == nil || !strings.Contains(err.Error(), "exit code 1") {
		t.Errorf("a failed build: %v", err)
	}
	if len(f.s.builders.builds) != 0 {
		t.Errorf("places still taken: %v", f.s.builders.builds)
	}
	f.s.hub.mu.Lock()
	delete(f.s.hub.agents, builder)
	f.s.hub.mu.Unlock()
	if err := f.build(t); err == nil || err.Error() != "no build server is online" {
		t.Errorf("offline: %v", err)
	}
	if err := f.store.SetNodeSchedulable(t.Context(), builder, true); err != nil {
		t.Fatal(err)
	}
	if err := f.build(t); err == nil || !strings.HasPrefix(err.Error(), "there is no build server") {
		t.Errorf("not marked any more: %v", err)
	}
	if strings.Contains(f.said(), "home build") {
		t.Error("it was built on the service's server")
	}
}

func TestBuildServerOfAnotherProcessor(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.own(t, "builder")
	f.exec(t, `UPDATE nodes SET capacity='{"arch":"arm64"}' WHERE id=$1`, builder)
	f.exec(t, `UPDATE nodes SET capacity='{"arch":"amd64"}' WHERE id=$1`, f.home)
	if err := f.build(t); err == nil || !strings.Contains(err.Error(), "amd64") {
		t.Errorf("another processor: %v", err)
	}
}

// Two builds at once on a server; the third waits for a place.
func TestBuildServerPlaces(t *testing.T) {
	f := newBuildServerFixture(t)
	f.own(t, "builder")
	f.hold = make(chan struct{})
	deps := f.deployments(t, 3)
	done := make(chan error, len(deps))
	for _, dep := range deps {
		go func() { done <- f.buildFor(t, dep) }()
	}
	f.until(t, "builder", 2)
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(f.said(), "builder build"); n != 2 {
		t.Errorf("%d builds at once, want 2", n)
	}
	close(f.hold)
	for range deps {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// It reads the upload it builds, and no other.
func TestBuildServerReadsItsUpload(t *testing.T) {
	f := newBuildServerFixture(t)
	id, upload := f.own(t, "builder"), ids.New()
	f.exec(t, `UPDATE deployments SET source=jsonb_build_object('upload', $2::text) WHERE id=$1`, f.deployment.ID, upload.String())
	if f.s.buildsUpload(t.Context(), id, upload) {
		t.Error("an idle build server may read an upload")
	}
	if _, ok := f.s.builders.take(f.deployment.ID, []uuid.UUID{id}, 1); !ok {
		t.Fatal("no place")
	}
	if !f.s.buildsUpload(t.Context(), id, upload) || f.s.buildsUpload(t.Context(), id, ids.New()) {
		t.Error("a build server may read the upload it builds, and only that")
	}
}

func TestMarkABuildServer(t *testing.T) {
	s, small, big, ask := twoServers(t)
	update := (*Server).updateNode
	if code, body := ask(update, big.ID, `{"builder":true}`); code != http.StatusConflict {
		t.Errorf("the home: %d %s", code, body)
	}
	if code, body := ask(update, small.ID, `{"builder":true,"schedulable":true}`); code != http.StatusUnprocessableEntity {
		t.Errorf("both: %d %s", code, body)
	}
	small.Builder = true
	if c, err := s.homeCheck(t.Context(), small); err != nil || !strings.Contains(strings.Join(c.Problems, "\n"), "builds only") {
		t.Errorf("the home moves to a build server: %v %v", c.Problems, err)
	}
	for _, c := range []struct {
		body                 string
		builder, schedulable bool
	}{
		{`{"builder":true}`, true, false},
		{`{"schedulable":false}`, true, false}, // as emptying it does
		{`{"schedulable":true}`, false, true},
		{`{"builder":true}`, true, false},
		{`{"builder":false}`, false, true},
	} {
		if code, body := ask(update, small.ID, c.body); code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.body, code, body)
		}
		if n, err := s.store.GetNode(t.Context(), small.ID); err != nil || n.Builder != c.builder || n.Schedulable != c.schedulable {
			t.Errorf("%s: builder %v, schedulable %v, %v", c.body, n.Builder, n.Schedulable, err)
		}
	}
}
