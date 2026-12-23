package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// While as many builds run as may, whatever builds nothing still starts: an image, a database, a
// thing put back with its image. A build waits for its place, and gives it up while its server is away.
func TestOnlyBuildsWaitForBuilds(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := f.s.deployer
	elsewhere := false // on a build server
	queue := func(name string, source model.SourceConfig, from DeploymentSource) uuid.UUID {
		t.Helper()
		sv, err := f.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		dep := Deployment{ServiceID: sv.ID, EnvironmentID: f.env.ID, Trigger: "manual", Config: model.ServiceConfig{Source: source, Build: model.BuildConfig{BuildServer: elsewhere}}, Source: from}
		if err := f.store.CreateDeployment(ctx, &dep); err != nil {
			t.Fatal(err)
		}
		var sql bool
		f.one(t, &sql, `SELECT `+buildsSQL+` FROM deployments WHERE id=$1`, dep.ID)
		if sql != dep.builds() {
			t.Errorf("%s: the queue says it builds: %v, the deployer: %v", name, sql, dep.builds())
		}
		return dep.ID
	}
	repo := model.SourceConfig{Type: model.SourceRepo, Repo: "acme/shop"}
	first := queue("repository", repo, DeploymentSource{})
	folder := queue("folder", model.SourceConfig{}, DeploymentSource{Upload: "a"})
	code := queue("function", model.SourceConfig{Type: model.SourceCode}, DeploymentSource{})
	image := queue("image", model.SourceConfig{Type: model.SourceImage, Image: "nginx"}, DeploymentSource{})
	back := queue("put back", repo, DeploymentSource{ReuseOf: f.deployment.ID.String()})
	elsewhere = true
	away := queue("elsewhere", repo, DeploymentSource{})
	awayFolder := queue("folder elsewhere", model.SourceConfig{}, DeploymentSource{Upload: "b"})
	awayCode := queue("function here all the same", model.SourceConfig{Type: model.SourceCode}, DeploymentSource{})
	status := func(id uuid.UUID) string {
		t.Helper()
		var s string
		f.one(t, &s, `SELECT status FROM deployments WHERE id=$1`, id)
		return s
	}

	busy := []*buildSlot{{d: d}, {d: d}}
	for _, b := range busy {
		if !b.take(ctx) {
			t.Fatal("no place for a build")
		}
	}
	for d.startNext(ctx) {
	}
	for id, want := range map[uuid.UUID]string{first: "queued", folder: "queued", code: "queued", image: "building", back: "building",
		away: "building", awayFolder: "building", awayCode: "queued"} {
		if got := status(id); got != want {
			t.Errorf("while two build: %s is %s, want %s", id, got, want)
		}
	}
	// One build ends: the oldest that waits takes its place, and gives it back while no server is there
	// to build it, so that the next can go on.
	busy[0].release()
	deadline := time.Now().Add(10 * time.Second)
	for (status(first) != "building" || status(folder) != "building" || status(code) != "building") && time.Now().Before(deadline) {
		d.startNext(ctx)
		time.Sleep(20 * time.Millisecond)
	}
	for _, id := range []uuid.UUID{first, folder, code} {
		if got := status(id); got != "building" {
			t.Errorf("%s is %s", id, got)
		}
	}
	cancel()
	for deadline := time.Now().Add(5 * time.Second); len(d.builds) > 1 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(d.builds); n != 1 {
		t.Errorf("%d places taken after everything ended, want the one still held", n)
	}
}
