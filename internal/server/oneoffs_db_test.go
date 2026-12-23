package server

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// On a node where nothing else of its environment runs, a cron job and a pre-deploy command find the
// environment's services by name, and the other nodes let them in: a database can be on another one.
func TestEnvironmentOfOneOffs(t *testing.T) {
	f := newVisitFixture(t)
	ctx := t.Context()
	if _, err := f.s.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "db", Kind: "app",
		Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "postgres:18"}}}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='failed' WHERE id = ANY($1)`, []any{f.old.ID, f.new.ID})
	oneOffAgent(t, f, []string{protocol.FeatureAddresses, protocol.FeatureExecWaits}, protocol.ExecResult{})
	has := func() (network, db bool) {
		t.Helper()
		ds, err := f.s.desiredState(ctx, f.node.ID)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(ds.Networks, func(n protocol.Network) bool { return n.Name == networkName(f.env.ID) }),
			slices.ContainsFunc(ds.Addresses, func(a protocol.Address) bool {
				return a.Network == networkName(f.env.ID) && slices.Contains(a.Aliases, "db.servera.internal")
			})
	}
	if network, db := has(); network || db {
		t.Fatalf("with nothing there: network %t, db %t", network, db)
	}

	done := f.s.bringEnvironment(ctx, f.node.ID, f.env.ID)
	also := f.s.bringEnvironment(ctx, f.node.ID, f.env.ID)
	done()
	done()
	if network, db := has(); !network || !db {
		t.Errorf("for a pre-deploy command: network %t, db %t", network, db)
	}
	also()
	if network, db := has(); network || db {
		t.Errorf("once it is over: network %t, db %t", network, db)
	}

	cfg := f.old.Config
	cfg.Deploy.CronSchedule = "0 * * * *"
	raw, _ := json.Marshal(cfg)
	f.exec(t, `UPDATE deployments SET status='active', image='shop:1', config=$2 WHERE id=$1`, f.old.ID, raw)
	if network, db := has(); !network || !db {
		t.Errorf("for a cron job: network %t, db %t", network, db)
	}
}
