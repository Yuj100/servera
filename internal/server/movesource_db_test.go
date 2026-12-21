package server

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// A service with a volume starts on its new server from what it runs: the same image, copied there,
// and the upload it was built from in case it has to be built again. Its deployment had neither, so
// an app dropped as a folder stopped, copied all its data, and only then failed for want of a source.
func TestMoveStartsFromWhatRuns(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	project, env, err := store.CreateProject(ctx, workspace.ID, "Moves", "")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := store.CreateNode(ctx, "a", []byte("a-token-hash"), true)
	b, _ := store.CreateNode(ctx, "b", []byte("b-token-hash"), true)
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	s.hub = newHub(s)

	app, err := store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "ai-app", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := store.GetInstance(ctx, app.ID, env.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.moveDeployment(ctx, app, env.ID, inst); err == nil || !strings.Contains(err.Error(), "upload code") {
		t.Fatalf("a service with nothing to start from: %v; want a refusal before it stops", err)
	}
	// It runs from an upload; its owner then changed a setting without deploying it.
	upload := uuid.NewString()
	live := Deployment{ServiceID: app.ID, EnvironmentID: env.ID, Trigger: "cli", NodeID: &a.ID, Config: inst.Config,
		Source: DeploymentSource{Upload: upload, UploadSHA256: "abc", Message: "First version"}}
	if err := store.CreateDeployment(ctx, &live); err != nil {
		t.Fatal(err)
	}
	image := "servera/" + app.ID.String() + ":" + live.ID.String()
	if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='active', live_at=now(), image=$2 WHERE id=$1`, live.ID, image); err != nil {
		t.Fatal(err)
	}
	inst.Config.Networking.Port = 4321
	d, settings, err := s.moveDeployment(ctx, app, env.ID, inst)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source.Upload != upload || d.Source.UploadSHA256 != "abc" || d.Source.ReuseOf != live.ID.String() {
		t.Errorf("source %+v; want the upload and the image of %s", d.Source, live.ID)
	}
	if d.Config.Networking.Port == 4321 || settings.Networking.Port == 4321 {
		t.Error("the move applied a change nobody deployed")
	}
	// Stopped, it starts from its last upload and its settings as they are.
	if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='removed' WHERE id=$1`, live.ID); err != nil {
		t.Fatal(err)
	}
	if d, _, err = s.moveDeployment(ctx, app, env.ID, inst); err != nil || d.Source.Upload != upload || d.Config.Networking.Port != 4321 {
		t.Errorf("stopped: source %+v, port %d, %v", d.Source, d.Config.Networking.Port, err)
	}

	// A Postgres keeps the start options its extensions need when it takes its settings on the way.
	pg, err := store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "postgres", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	pgInst, _ := store.GetInstance(ctx, pg.ID, env.ID)
	pgInst.Config.Source = model.SourceConfig{Type: model.SourceImage, Image: "ghcr.io/servera-build/servera-postgres:18"}
	pgInst.Config.Deploy.StartCommand = tplCmd
	pgInst.Config.Database = &model.DatabaseConfig{Extensions: []string{"timescaledb"}}
	if err := store.UpdateInstanceConfig(ctx, pg.ID, env.ID, pgInst.Config); err != nil {
		t.Fatal(err)
	}
	want := effectiveConfig(pg, pgInst.Config).Deploy.StartCommand
	if want == pgInst.Config.Deploy.StartCommand {
		t.Fatal("the test needs an extension that changes the start command")
	}
	moving := Deployment{ServiceID: pg.ID, EnvironmentID: env.ID, Trigger: "move", NodeID: &b.ID, Status: StatusMoving, Config: pgInst.Config}
	if err := store.CreateDeployment(ctx, &moving); err != nil {
		t.Fatal(err)
	}
	s.deployer = &deployer{srv: s, wake: make(chan struct{}, 1)}
	if !s.queueMoved(ctx, pg, env.ID, moving) {
		t.Fatal("the move was not queued")
	}
	got, err := store.GetDeployment(ctx, moving.ID)
	if err != nil || got.Status != "queued" || got.Config.Deploy.StartCommand != want {
		t.Errorf("moved Postgres: %s, starts with %q, want %q (%v)", got.Status, got.Config.Deploy.StartCommand, want, err)
	}
	if got.Settings.Deploy.StartCommand != pgInst.Config.Deploy.StartCommand {
		t.Error("the start options show as a pending change of the person's")
	}
}

// What an interrupted move had copied is replaced by the next one; anything else on the target is
// not touched.
func TestLeftByFailedMove(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, workspace, _ := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	project, env, _ := store.CreateProject(ctx, workspace.ID, "Moves", "")
	svc, _ := store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "redis", Kind: "database", Template: "redis"})
	a, _ := store.CreateNode(ctx, "a", []byte("a-token-hash"), true)
	b, _ := store.CreateNode(ctx, "b", []byte("b-token-hash"), true)
	vol, err := store.CreateVolume(ctx, project.ID, env.ID, svc.ID, "data", "/data")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE volumes SET node_id=$2 WHERE id=$1`, vol.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	move := func() uuid.UUID {
		d := Deployment{ServiceID: svc.ID, EnvironmentID: env.ID, Trigger: "move", NodeID: &b.ID, Status: StatusMoving}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	check := func(when string, cur uuid.UUID, want bool) {
		t.Helper()
		if got, err := store.LeftByFailedMove(ctx, vol.ID, b.ID, cur); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", when, got, err, want)
		}
	}
	first := move()
	check("the first move", first, false)
	_ = store.SetDeploymentStatus(ctx, first, StatusFailed, "the copy failed")
	second := move()
	check("after a move that failed", second, true)
	// Once the service has run there, what is there may be real data.
	if _, err := store.db.Exec(ctx, `UPDATE deployments SET live_at=now() WHERE id=$1`, first); err != nil {
		t.Fatal(err)
	}
	check("after it ran there", second, false)
}
