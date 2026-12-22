package server

import (
	"slices"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

func TestSettingChanges(t *testing.T) {
	base := model.ServiceConfig{}
	base.Source.Type, base.Source.Image = model.SourceImage, "nginx:1"
	base.Deploy.Replicas = 1
	base.Deploy.StartCommand = "serve"
	now := base
	now.Deploy.Replicas = 3
	now.Deploy.StartCommand = ""
	now.Build.BuildCommand = "make"
	now.Source.AutoUpdate = &model.UpdateWindow{Days: []int{0}, StartHour: 2, EndHour: 4} // applies without a deploy

	got := settingChanges(base, now)
	want := []struct{ path, from, to string }{
		{"build.buildCommand", "null", `"make"`},
		{"deploy.replicas", "1", "3"},
		{"deploy.startCommand", `"serve"`, "null"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].Path != w.path || string(got[i].From) != w.from || string(got[i].To) != w.to {
			t.Errorf("%d: got %s %s → %s, want %s %s → %s", i, got[i].Path, got[i].From, got[i].To, w.path, w.from, w.to)
		}
	}
	if len(settingChanges(base, base)) != 0 {
		t.Error("equal settings differ")
	}
}

func TestChangedSections(t *testing.T) {
	db, app := Service{Kind: "database", Template: "postgres"}, Service{Kind: "app"}
	off := false
	base := model.ServiceConfig{}
	recovery, replicas, schedule := base, base, base
	recovery.Backup.PITR = &off
	replicas.Deploy.Replicas = 3
	schedule.Backup.Schedule = "0 3 * * *" // the control plane's: applies without a deploy

	for _, c := range []struct {
		name string
		sv   Service
		now  model.ServiceConfig
		want []serviceChangeSection
	}{
		{"nothing", db, base, nil},
		{"a setting", app, replicas, []serviceChangeSection{changeDeploy}},
		{"point-in-time recovery", db, recovery, []serviceChangeSection{changeBackup}},
		{"recovery of what is no database", app, recovery, nil},
		{"a schedule", db, schedule, nil},
	} {
		if got := changedSections(c.sv, c.now, base); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRestoreSetting(t *testing.T) {
	base := model.ServiceConfig{}
	base.Deploy.Replicas = 1
	base.Deploy.StartCommand = "serve"
	cur := base
	cur.Deploy.Replicas = 3
	cur.Deploy.StartCommand = "run"
	cur.Build.BuildCommand = "make"
	cur.Source.AutoUpdate = &model.UpdateWindow{Days: []int{0}, StartHour: 2, EndHour: 4}

	out, err := restoreSetting(cur, base, "deploy.replicas")
	if err != nil {
		t.Fatal(err)
	}
	if out.Deploy.Replicas != 1 || out.Deploy.StartCommand != "run" || out.Build.BuildCommand != "make" || out.Source.AutoUpdate == nil {
		t.Errorf("restoring one setting changed others: %+v", out)
	}
	if out, _ = restoreSetting(out, base, "build.buildCommand"); out.Build.BuildCommand != "" {
		t.Errorf("a setting the deployment did not have stays: %q", out.Build.BuildCommand)
	}
	for _, bad := range []string{"deploy", "variables.X", "backup.schedule"} {
		if _, err := restoreSetting(cur, base, bad); err == nil {
			t.Errorf("%s restored", bad)
		}
	}
}

// The start libraries go back to what runs; an extension that needs no start, and the pooler, stay.
func TestRestoreSection(t *testing.T) {
	base := model.ServiceConfig{Database: &model.DatabaseConfig{Extensions: []string{"vector", "timescaledb"}}}
	cur := model.ServiceConfig{Database: &model.DatabaseConfig{Extensions: []string{"vector", "pg_stat_statements", "postgis"}, Pooling: &model.PoolingConfig{}}}
	out := restoreSection(cur, base, changeDatabase)
	if !slices.Equal(pgPreloads(out), pgPreloads(base)) || !slices.Contains(out.Database.Extensions, "postgis") || out.Database.Pooling == nil {
		t.Errorf("restored %+v", out.Database)
	}
	if !slices.Contains(cur.Database.Extensions, "pg_stat_statements") {
		t.Error("the saved settings were changed in place")
	}
	if out = restoreSection(cur, model.ServiceConfig{}, changeDatabase); len(pgPreloads(out)) != 0 {
		t.Errorf("a deployment without any: %v", out.Database.Extensions)
	}
}
