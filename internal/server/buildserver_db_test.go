package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/words"
)

// buildServerFixture is an app that builds on a build server, on a server "home". It runs on a schedule, so
// that its deployment is live as soon as its image is there.
type buildServerFixture struct {
	*keptFixture
	app  Service
	home uuid.UUID

	mu      sync.Mutex
	asked   []string                // "home build", "builder image_send", …
	builds  []protocol.BuildRequest // what they were asked to build
	hold    chan struct{}           // builds wait until it is closed
	failed  error                   // what the build ends with
	answers string                  // the image the build server says it made, instead of the one asked for
	onBuilt func()                  // called before a build is over
}

func newBuildServerFixture(t *testing.T) *buildServerFixture {
	t.Helper()
	f := &buildServerFixture{keptFixture: newKeptFixture(t)}
	poll, wait := buildServerPoll, placementWait
	buildServerPoll = 10 * time.Millisecond
	t.Cleanup(func() { buildServerPoll, placementWait = poll, wait })
	f.one(t, &f.home, `SELECT node_id FROM deployments WHERE id=$1`, f.deployment.ID)
	f.exec(t, `UPDATE nodes SET name='home' WHERE id=$1`, f.home)
	f.s.cfg.BootstrapNodeName, f.s.cfg.DataDir = "home", t.TempDir()
	f.s.github = newGHClient(f.s)
	f.join(t, f.home, "home")
	var err error
	if f.app, err = f.store.CreateService(t.Context(), NewService{ProjectID: f.project.ID, Name: "api", Kind: "app"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetInstanceNode(t.Context(), f.app.ID, f.env.ID, f.home); err != nil {
		t.Fatal(err)
	}
	return f
}

// join connects a server's agent, on the private network.
func (f *buildServerFixture) join(t *testing.T, node uuid.UUID, name string) {
	t.Helper()
	if _, err := f.store.SetNodeMesh(context.Background(), node, "key-"+node.String(), "203.0.113.9:51820"); err != nil {
		t.Fatal(err)
	}
	fakeAgent(t, f.s, node, func(kind string, payload json.RawMessage) (any, error) {
		f.mu.Lock()
		f.asked = append(f.asked, name+" "+kind)
		hold, failed, answers, onBuilt := f.hold, f.failed, f.answers, f.onBuilt
		var req protocol.BuildRequest
		if kind == protocol.RequestBuild {
			_ = json.Unmarshal(payload, &req)
			f.builds = append(f.builds, req)
		}
		f.mu.Unlock()
		if kind != protocol.RequestBuild {
			return protocol.VolumeTransferResult{SHA256: "same", Bytes: 5}, nil
		}
		if hold != nil {
			<-hold
		}
		if onBuilt != nil {
			onBuilt()
		}
		if answers == "" {
			answers = req.Image
		}
		return protocol.BuildResult{Image: answers}, failed
	})
	f.s.hub.mu.Lock()
	f.s.hub.agents[node].features = append(f.s.hub.agents[node].features, protocol.FeatureImageCopy, protocol.FeatureImageNames, protocol.FeatureStaticBuild)
	f.s.hub.mu.Unlock()
}

// away takes a server's connection.
func (f *buildServerFixture) away(node uuid.UUID) {
	f.s.hub.mu.Lock()
	delete(f.s.hub.agents, node)
	f.s.hub.mu.Unlock()
}

// lacks takes a feature from a server's agent, as an older one has it.
func (f *buildServerFixture) lacks(node uuid.UUID, feature string) {
	f.s.hub.mu.Lock()
	ac := f.s.hub.agents[node]
	ac.features = slices.DeleteFunc(ac.features, func(s string) bool { return s == feature })
	f.s.hub.mu.Unlock()
}

// server adds one, connected.
func (f *buildServerFixture) server(t *testing.T, name string) uuid.UUID {
	t.Helper()
	n, err := f.store.CreateNode(t.Context(), name, hashToken(name), true)
	if err != nil {
		t.Fatal(err)
	}
	f.join(t, n.ID, name)
	return n.ID
}

func (f *buildServerFixture) builder(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := f.server(t, name)
	if err := f.store.SetNodeBuildServer(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	return id
}

// deployment is one more of the app, of an upload of its own, taken off the queue.
func (f *buildServerFixture) deploy(t *testing.T) Deployment {
	t.Helper()
	cfg := model.ServiceConfig{Build: model.BuildConfig{BuildServer: true}, Deploy: model.DeployConfig{CronSchedule: "0 0 1 1 *"}}
	dep := Deployment{ServiceID: f.app.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: cfg, Source: DeploymentSource{Upload: ids.New().String(), Message: "v"}}
	if err := f.store.CreateDeployment(t.Context(), &dep); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetDeploymentStatus(t.Context(), dep.ID, StatusBuilding, ""); err != nil {
		t.Fatal(err)
	}
	return f.now(t, dep)
}

func (f *buildServerFixture) now(t *testing.T, dep Deployment) Deployment {
	t.Helper()
	cur, err := f.store.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

// run takes a deployment to its end.
func (f *buildServerFixture) run(t *testing.T, dep Deployment) Deployment {
	t.Helper()
	d := f.s.deployer
	d.process(context.Background(), dep, &buildSlot{d: d})
	return f.now(t, dep)
}

// begin does it in the background.
func (f *buildServerFixture) begin(t *testing.T, dep Deployment) (done chan struct{}) {
	done = make(chan struct{})
	go func() {
		defer close(done)
		d := f.s.deployer
		d.process(context.Background(), dep, &buildSlot{d: d})
	}()
	t.Cleanup(func() {
		f.s.deployer.cancel(dep.ID)
		<-done
	})
	return done
}

// said is what the agents were asked for.
func (f *buildServerFixture) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.asked, ", ")
}

func (f *buildServerFixture) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

func (f *buildServerFixture) says(t *testing.T, dep Deployment, detail string) {
	t.Helper()
	soon(t, "the deployment says "+detail, func() bool { return f.now(t, dep).StatusDetail == detail })
}

func (f *buildServerFixture) log(t *testing.T, dep Deployment) string {
	t.Helper()
	var all string
	f.one(t, &all, `SELECT coalesce(string_agg(line, E'\n' ORDER BY seq),'') FROM deployment_logs WHERE deployment_id=$1`, dep.ID)
	return all
}

func TestBuildOnABuildServer(t *testing.T) {
	f := newBuildServerFixture(t)
	f.builder(t, "builder")
	dep := f.run(t, f.deploy(t))
	if dep.Status != StatusActive || dep.NodeID == nil || *dep.NodeID != f.home {
		t.Fatalf("it is %s (%s) on %v", dep.Status, dep.StatusDetail, dep.NodeID)
	}
	if asked := f.said(); !strings.HasPrefix(asked, "builder build, ") || strings.Contains(asked, "home build") ||
		!strings.Contains(asked, "builder image_send") || !strings.Contains(asked, "home image_receive") {
		t.Errorf("asked: %s", asked)
	}
	if holders, err := f.store.ImageHolders(t.Context(), dep.ID); err != nil || len(holders) != 2 {
		t.Errorf("the image is on %v (%v), want both servers", holders, err)
	}
	if log := f.log(t, dep); !strings.Contains(log, "Building on builder\nCopying the image to home") {
		t.Errorf("log:\n%s", log)
	}
	f.set(func() { f.failed = errors.New("build failed: exit code 1") })
	if dep := f.run(t, f.deploy(t)); dep.Status != StatusFailed || dep.StatusDetail != "build failed: exit code 1" {
		t.Errorf("a failed build: %s, %s", dep.Status, dep.StatusDetail)
	}
	// The disk that is full is not the one of the service's server.
	f.set(func() { f.failed = errors.New("write /x: no space left on device") })
	if dep := f.run(t, f.deploy(t)); dep.StatusDetail != "the disk of builder is full. Make room on it, then deploy again" {
		t.Errorf("a full disk: %s", dep.StatusDetail)
	}
	if n := len(f.s.builders.builds) + len(f.s.builders.waits); n != 0 {
		t.Errorf("%d places or waits are left", n)
	}
	if strings.Contains(f.said(), "home build") {
		t.Error("it was built on the service's server")
	}
}

// A build server that is away is waited for, as the service's own server is, and what waiting cannot change
// ends at once.
func TestBuildServerAway(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.builder(t, "builder")
	f.away(builder)
	dep := f.deploy(t)
	done := f.begin(t, dep)
	f.says(t, dep, waitingForServer)
	if n, err := f.store.DeploysInProgress(t.Context()); err != nil || n != 0 {
		t.Errorf("%d in progress, %v: a restart of Servera breaks nothing of it", n, err)
	}
	if waits, err := f.s.wouldBreak(t.Context()); err != nil || len(waits) != 0 {
		t.Errorf("the home waits for %v (%v)", waits, err)
	}
	f.join(t, builder, "builder")
	<-done
	if dep := f.now(t, dep); dep.Status != StatusActive {
		t.Errorf("once it is back: %s, %s", dep.Status, dep.StatusDetail)
	}

	f.away(builder)
	placementWait = 30 * time.Millisecond
	if dep := f.run(t, f.deploy(t)); dep.Status != StatusFailed || dep.StatusDetail != "no build server is online: deploy again when one is back" {
		t.Errorf("one that stays away: %s, %s", dep.Status, dep.StatusDetail)
	}
	placementWait = time.Hour
	f.exec(t, `UPDATE nodes SET capacity='{"arch":"arm64"}' WHERE id=$1`, builder)
	f.exec(t, `UPDATE nodes SET capacity='{"arch":"amd64"}' WHERE id=$1`, f.home)
	if dep := f.run(t, f.deploy(t)); !strings.HasPrefix(dep.StatusDetail, "no build server has the processor of home (amd64)") {
		t.Errorf("another processor, also while it is away: %s", dep.StatusDetail)
	}
	if err := f.store.SetNodeSchedulable(t.Context(), builder, true); err != nil {
		t.Fatal(err)
	}
	if dep := f.run(t, f.deploy(t)); !strings.HasPrefix(dep.StatusDetail, "there is no build server") {
		t.Errorf("none any more: %s", dep.StatusDetail)
	}
	if strings.Contains(f.said(), "home build") {
		t.Error("it was built on the service's server")
	}
}

// What is wrong with a build server that is online is said of it.
func TestWhyABuildServerCannotBuild(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.builder(t, "builder")
	why := func(static bool) string {
		t.Helper()
		p, err := f.s.buildServersFor(t.Context(), f.project.ID, f.home, static)
		if err != nil || p.away || (len(p.servers) > 0) != (p.why == "") {
			t.Errorf("%+v, %v", p, err)
		}
		return p.why
	}
	if w := why(true); w != "" {
		t.Errorf("a good one: %s", w)
	}
	f.lacks(builder, protocol.FeatureStaticBuild)
	if w := why(false); w != "" {
		t.Errorf("one from before the static builder builds the rest: %s", w)
	}
	if w := why(true); !strings.HasPrefix(w, "builder needs an update before it can build") {
		t.Errorf("one from before the static builder: %s", w)
	}
	second := f.builder(t, "second")
	if p, _ := f.s.buildServersFor(t.Context(), f.project.ID, f.home, true); !slices.Equal(p.servers, []uuid.UUID{second}) {
		t.Errorf("the other one can: %v", p.servers)
	}
	// The two have no private network: that is known before the build, not after it.
	var key string
	f.one(t, &key, `SELECT wg_public_key FROM nodes WHERE id=$1`, f.home)
	f.s.hub.mu.Lock()
	st := f.s.hub.status[second]
	st.MeshHandshakes = map[string]int64{key: 0}
	f.s.hub.status[second] = st
	f.s.hub.mu.Unlock()
	f.away(builder)
	f.exec(t, `UPDATE nodes SET build_server=false WHERE id=$1`, builder)
	if w := why(false); w != "second does not reach home: the firewall of home has to let in UDP 51820" {
		t.Errorf("no private network: %s", w)
	}
	f.lacks(f.home, protocol.FeatureImageNames)
	if w := why(false); !strings.HasPrefix(w, "this server's agent is older than build servers") {
		t.Errorf("a server that loads whatever it is sent: %s", w)
	}
	f.s.hub.mu.Lock()
	f.s.hub.agents[second].witness = true
	f.s.hub.mu.Unlock()
	if w := why(false); !strings.HasPrefix(w, "there is no build server") {
		t.Errorf("a witness: %s", w)
	}
}

// Two builds at once on a server. The third waits its turn, and its clock and the word that it is built
// begin with its place.
func TestBuildServerPlaces(t *testing.T) {
	f := newBuildServerFixture(t)
	f.builder(t, "builder")
	f.hold = make(chan struct{})
	var deps []Deployment
	var done []chan struct{}
	for range 3 {
		// Each of its own service: a newer one of the same would end the older.
		sv, err := f.store.CreateService(t.Context(), NewService{ProjectID: f.project.ID, Name: "api-" + ids.New().String(), Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.SetInstanceNode(t.Context(), sv.ID, f.env.ID, f.home); err != nil {
			t.Fatal(err)
		}
		f.app = sv
		deps = append(deps, f.deploy(t))
	}
	for i, dep := range deps {
		done = append(done, f.begin(t, dep))
		if i < 2 {
			soon(t, "a build", func() bool { return strings.Count(f.said(), "builder build") == i+1 })
		}
	}
	f.says(t, deps[2], waitingForBuildServer)
	if waits, _ := f.s.wouldBreak(t.Context()); len(waits) != 2 {
		t.Errorf("the home waits for %v, want the two that build", waits)
	}
	contents, err := f.s.nodeContents(t.Context(), *f.placeOf(t, "builder"))
	if err != nil || len(contents.Building) != 2 || contents.Building[0].DeploymentID != deps[0].ID {
		t.Errorf("it builds %+v (%v)", contents.Building, err)
	}
	waited := *f.now(t, deps[2]).BuildStartedAt
	if n := strings.Count(f.said(), "builder build"); n != 2 {
		t.Errorf("%d builds at once, want 2", n)
	}
	close(f.hold)
	for i := range done {
		<-done[i]
		if dep := f.now(t, deps[i]); dep.Status != StatusActive {
			t.Errorf("%d: %s, %s", i, dep.Status, dep.StatusDetail)
		}
	}
	if !f.now(t, deps[2]).BuildStartedAt.After(waited) {
		t.Error("the wait counts as its build")
	}
}

func (f *buildServerFixture) placeOf(t *testing.T, name string) *uuid.UUID {
	t.Helper()
	n, err := f.store.NodeByName(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return &n.ID
}

// The oldest is next, on any server it can use; one that waits for another server does not hold it up.
func TestBuildServerOldestFirst(t *testing.T) {
	var b buildServers
	x, y := uuid.New(), uuid.New()
	dep := func(age int) Deployment { return Deployment{ID: uuid.New(), CreatedAt: time.Unix(int64(1000-age), 0)} }
	one, two := dep(9), dep(8)
	for _, d := range []Deployment{one, two} {
		if on, ok := b.take(d, []uuid.UUID{x}, 2); !ok || on != x {
			t.Fatal("a free place is not given")
		}
	}
	third, fourth := dep(3), dep(2)
	for _, d := range []Deployment{fourth, third} {
		if _, ok := b.take(d, []uuid.UUID{x}, 2); ok {
			t.Fatal("a third place")
		}
	}
	if on, ok := b.take(dep(1), []uuid.UUID{y, x}, 2); !ok || on != y {
		t.Error("the youngest does not get the free server the others cannot use")
	}
	b.release(x, one.ID)
	b.release(x, one.ID) // twice gives back one
	if _, ok := b.take(fourth, []uuid.UUID{x}, 2); ok {
		t.Error("the younger one goes first")
	}
	if _, ok := b.take(third, []uuid.UUID{x}, 2); !ok {
		t.Error("the oldest does not get the place")
	}
	b.release(x, two.ID)
	if _, ok := b.take(fourth, []uuid.UUID{x}, 2); !ok || len(b.waits) != 0 {
		t.Errorf("the next one does not get its place; %d wait", len(b.waits))
	}
}

// Builds that wait for a server that is coming keep their turn on it, whichever looks first.
func TestBuildServerOldestFirstOnANewOne(t *testing.T) {
	var b buildServers
	x := uuid.New()
	dep := func(age int) Deployment { return Deployment{ID: uuid.New(), CreatedAt: time.Unix(int64(1000-age), 0)} }
	b.wait(dep(9), nil) // for another processor: it holds no place here
	first, second, third := dep(3), dep(2), dep(1)
	for _, d := range []Deployment{third, first, second} {
		b.wait(d, []uuid.UUID{x})
	}
	if _, ok := b.take(third, []uuid.UUID{x}, 2); ok {
		t.Error("the youngest goes first")
	}
	for _, d := range []Deployment{second, first} {
		if _, ok := b.take(d, []uuid.UUID{x}, 2); !ok {
			t.Error("one of the two oldest does not get its place")
		}
	}
}

// Deleted or cancelled while it waits, it is not sent anywhere.
func TestDeletedWhileItWaitsForABuildServer(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.builder(t, "builder")
	for range maxConcurrentBuilds {
		f.s.builders.take(Deployment{ID: uuid.New()}, []uuid.UUID{builder}, maxConcurrentBuilds)
	}
	dep := f.deploy(t)
	done := f.begin(t, dep)
	f.says(t, dep, waitingForBuildServer)
	f.exec(t, `UPDATE deployments SET status='removed', status_detail='deleted' WHERE id=$1`, dep.ID)
	<-done
	for id := range f.s.builders.on(builder) {
		f.s.builders.release(builder, id)
	}
	if asked := f.said(); asked != "" || f.now(t, dep).StatusDetail != "deleted" {
		t.Errorf("asked %q; it says %q", asked, f.now(t, dep).StatusDetail)
	}
	if len(f.s.builders.waits) != 0 {
		t.Error("it still waits")
	}
}

// Servera restarts after the copy: the build it makes again has the name of the first, and is copied again.
func TestBuiltTwiceIsCopiedTwice(t *testing.T) {
	f := newBuildServerFixture(t)
	f.builder(t, "builder")
	dep := f.deploy(t)
	f.run(t, dep)
	f.exec(t, `UPDATE deployments SET status='building' WHERE id=$1`, dep.ID)
	f.run(t, dep)
	if n := strings.Count(f.said(), "home image_receive"); n != 2 {
		t.Errorf("%d copies of two builds: %s", n, f.said())
	}
}

// The service's own server goes away while its image is built elsewhere: the build is not thrown away.
func TestHomeAwayDuringTheBuild(t *testing.T) {
	f := newBuildServerFixture(t)
	f.builder(t, "builder")
	f.set(func() { f.onBuilt = func() { f.away(f.home) } })
	dep := f.deploy(t)
	done := f.begin(t, dep)
	f.says(t, dep, waitingForServer)
	if len(f.s.builders.on(*f.placeOf(t, "builder"))) != 0 {
		t.Error("it holds its place while it waits")
	}
	f.join(t, f.home, "home")
	<-done
	if dep := f.now(t, dep); dep.Status != StatusActive || strings.Count(f.said(), "builder build") != 1 {
		t.Errorf("%s, %s; asked %s", dep.Status, dep.StatusDetail, f.said())
	}
	placementWait = 30 * time.Millisecond
	if dep := f.run(t, f.deploy(t)); dep.StatusDetail != "copy the image from builder: the server it runs on is offline" {
		t.Errorf("one that stays away: %s, %s", dep.Status, dep.StatusDetail)
	}
	// A build server that is removed takes the image with it: there is nothing to wait for.
	placementWait = time.Hour
	f.join(t, f.home, "home")
	builder := *f.placeOf(t, "builder")
	f.set(func() { f.onBuilt = func() { f.away(f.home) } })
	dep = f.deploy(t)
	done = f.begin(t, dep)
	f.says(t, dep, waitingForServer)
	f.away(builder)
	if err := f.store.DeleteNode(t.Context(), builder); err != nil {
		t.Fatal(err)
	}
	<-done
	if dep := f.now(t, dep); dep.Status != StatusFailed || dep.StatusDetail != "copy the image from builder: it was removed. Deploy again" {
		t.Errorf("a build server that was removed: %s, %s", dep.Status, dep.StatusDetail)
	}
}

// A build server that was taken over names another service's build, or an image from outside.
func TestBuildServerNamesAnotherImage(t *testing.T) {
	f := newBuildServerFixture(t)
	f.builder(t, "builder")
	for _, name := range []string{"servera/" + f.service.ID.String() + ":" + f.deployment.ID.String(), "evil.example/x:latest"} {
		f.set(func() { f.answers, f.asked = name, nil })
		dep := f.run(t, f.deploy(t))
		if want := "servera/" + f.app.ID.String() + ":" + dep.ID.String(); dep.Image != want {
			t.Errorf("told %s, it runs %s", name, dep.Image)
		}
		if !strings.Contains(f.said(), "home image_receive") {
			t.Errorf("nothing was copied: %s", f.said())
		}
	}
}

// The image on a build server is no spare where another server that takes work can keep one.
func TestSpareBesideABuildServer(t *testing.T) {
	f := newBuildServerFixture(t)
	builder := f.builder(t, "builder")
	dep := f.deploy(t)
	dep.Image = "servera/" + f.app.ID.String() + ":" + dep.ID.String()
	for _, id := range []uuid.UUID{builder, f.home} {
		if err := f.store.RecordImage(t.Context(), dep.ID, id, 0); err != nil {
			t.Fatal(err)
		}
	}
	f.s.keepSpareImage(dep)
	if f.said() != "" {
		t.Errorf("with one server for apps: %s", f.said())
	}
	second := f.server(t, "app2")
	f.s.keepSpareImage(dep)
	if holders, err := f.store.ImageHolders(t.Context(), dep.ID); err != nil || !slices.Contains(holders, second) || !strings.Contains(f.said(), "home image_send") {
		t.Errorf("held by %v (%v): %s", holders, err, f.said())
	}
	f.set(func() { f.asked = nil })
	f.server(t, "app3")
	f.s.keepSpareImage(dep)
	if f.said() != "" {
		t.Errorf("a third copy: %s", f.said())
	}
}

// An upload is read by the server that builds it, and by no other: not the one its service runs on either.
func TestBuildServerReadsItsUpload(t *testing.T) {
	f := newBuildServerFixture(t)
	f.exec(t, `UPDATE nodes SET token_hash=$2 WHERE id=$1`, f.home, hashToken("home"))
	builder := f.builder(t, "builder")
	f.builder(t, "idle")
	dep := f.deploy(t)
	f.exec(t, `UPDATE deployments SET node_id=$2 WHERE id=$1`, dep.ID, f.home)
	if err := os.MkdirAll(f.s.uploadDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.s.uploadDir(), dep.Source.Upload+".tar.gz"), []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	reads := func(server, upload string) bool {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/agent/uploads/"+upload, nil)
		r.Header.Set("Authorization", "Bearer "+server)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w.Code == http.StatusOK && w.Body.String() == "source"
	}
	if reads("builder", dep.Source.Upload) {
		t.Error("a build server reads an upload before it builds it")
	}
	if _, ok := f.s.builders.take(dep, []uuid.UUID{builder}, 1); !ok {
		t.Fatal("no place")
	}
	f.exec(t, `UPDATE nodes SET build_server=false WHERE id=$1`, builder) // the build that runs goes on
	for server, want := range map[string]bool{"builder": true, "idle": false, "home": false} {
		if got := reads(server, dep.Source.Upload); got != want {
			t.Errorf("%s reads the upload: %v", server, got)
		}
	}
	if reads("builder", ids.New().String()) {
		t.Error("a build server reads another upload")
	}
	f.s.builders.release(builder, dep.ID)
	f.exec(t, `UPDATE deployments SET config=config #- '{build,buildServer}' WHERE id=$1`, dep.ID)
	if !reads("home", dep.Source.Upload) || reads("builder", dep.Source.Upload) {
		t.Error("without the setting its own server builds it")
	}
}

// People read a title, not the raw sentence.
func TestBuildServerFailuresHaveWords(t *testing.T) {
	for raw, title := range map[string]string{
		"there is no build server: turn off Build on a build server, or make a server one in Servers":                       "There is no build server",
		"no build server is online: deploy again when one is back":                                                          "No build server is online",
		"no build server has the processor of home (amd64): turn off Build on a build server, or add one that has it":       "No build server fits home",
		"builder needs an update before it can build for other servers: update Servera on it (Settings), then deploy again": "The build server needs an update first",
		"builder does not reach home: the firewall of home has to let in UDP 51820":                                         "builder does not reach home",
		"copy the image from builder: the server it runs on is offline":                                                     "The image could not be copied from builder",
		"the disk of builder is full. Make room on it, then deploy again":                                                   "The disk of builder is full",
	} {
		if got := words.Why(raw).Title; got != title {
			t.Errorf("%s: %q, want %q", raw, got, title)
		}
	}
}

func TestMarkABuildServer(t *testing.T) {
	s, small, big, ask := twoServers(t)
	update := (*Server).updateNode
	if code, body := ask(update, big.ID, `{"buildServer":true}`); code != http.StatusConflict || !strings.Contains(body, "Servera itself runs on big") {
		t.Errorf("the home: %d %s", code, body)
	}
	if code, body := ask(update, small.ID, `{"buildServer":true,"schedulable":true}`); code != http.StatusUnprocessableEntity {
		t.Errorf("both: %d %s", code, body)
	}
	for id, arch := range map[uuid.UUID]string{small.ID: "arm64", big.ID: "amd64"} {
		if _, err := s.store.db.Exec(t.Context(), `UPDATE nodes SET capacity=jsonb_build_object('arch', $2::text) WHERE id=$1`, id, arch); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := ask(update, small.ID, `{"buildServer":true}`); code != http.StatusConflict || !strings.Contains(body, "small is arm64") {
		t.Errorf("a processor nobody else has: %d %s", code, body)
	}
	if _, err := s.store.db.Exec(t.Context(), `UPDATE nodes SET capacity='{}'`); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetSetting(t.Context(), settingHomeMove, homeMoveRecord{HomeMove: HomeMove{State: homeMoveRunning, ToID: small.ID}}); err != nil {
		t.Fatal(err)
	}
	if code, body := ask(update, small.ID, `{"buildServer":true}`); code != http.StatusConflict || !strings.Contains(body, "Servera is moving to small") {
		t.Errorf("the next home: %d %s", code, body)
	}
	if err := s.store.SetSetting(t.Context(), settingHomeMove, homeMoveRecord{HomeMove: HomeMove{State: homeMoveDone, ToID: small.ID}}); err != nil {
		t.Fatal(err)
	}
	small.BuildServer = true
	if c, err := s.homeCheck(t.Context(), small); err != nil || !strings.Contains(strings.Join(c.Problems, "\n"), "small is a build server") {
		t.Errorf("the home moves to a build server: %v %v", c.Problems, err)
	}
	for _, c := range []struct {
		body                     string
		buildServer, schedulable bool
		says                     string // in the activity
	}{
		{`{"schedulable":false}`, false, false, `{"schedulable": false}`},
		{`{"buildServer":false}`, false, false, `{"buildServer": false}`}, // it was none: closed for another reason
		{`{"buildServer":true}`, true, false, `{"buildServer": true}`},
		{`{"schedulable":false}`, true, false, `{"schedulable": false}`}, // as emptying it does
		{`{"schedulable":true}`, false, true, `{"buildServer": false, "schedulable": true}`},
		{`{"buildServer":true}`, true, false, `{"buildServer": true}`},
		{`{"buildServer":false}`, false, true, `{"buildServer": false}`},
	} {
		if code, body := ask(update, small.ID, c.body); code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.body, code, body)
		}
		if n, err := s.store.GetNode(t.Context(), small.ID); err != nil || n.BuildServer != c.buildServer || n.Schedulable != c.schedulable {
			t.Errorf("%s: build server %v, schedulable %v, %v", c.body, n.BuildServer, n.Schedulable, err)
		}
		var says string
		if err := s.store.db.QueryRow(t.Context(), `SELECT data::text FROM audit_log WHERE action='node.update' ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&says); err != nil || says != c.says {
			t.Errorf("%s: the activity has %s, %v", c.body, says, err)
		}
	}
}
