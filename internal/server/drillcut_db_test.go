package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// A test restore that was broken off tested nothing: it is not listed as one that failed, nobody is told
// that the backup could not be restored, and the next look finds it due again.
func TestDrillCutIsTriedAgain(t *testing.T) {
	grace := orphanGrace
	orphanGrace = 150 * time.Millisecond
	t.Cleanup(func() { orphanGrace = grace })
	for _, tc := range []struct {
		name   string
		first  protocol.Result // what the first one comes to
		stays  bool
		failed bool
	}{
		{name: "the connection drops"},
		{name: "the agent restarts", first: protocol.Result{Error: protocol.AgentRestarted}, stays: true},
		{name: "the backup is broken", first: protocol.Result{Error: "exit 1: invalid page"}, stays: true, failed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeptFixture(t)
			a := newCutAgent(t, f)
			ctx := t.Context()
			if _, err := f.store.ChangeInstanceConfig(ctx, f.service.ID, f.env.ID, func(cfg *model.ServiceConfig) error {
				cfg.Backup.Schedule = "0 3 * * *"
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			b, err := f.store.CreateBackup(ctx, f.service.ID, f.env.ID, "logical", "schedule")
			if err != nil {
				t.Fatal(err)
			}
			if err := f.store.SetBackupRunning(ctx, b.ID, *f.deployment.NodeID); err != nil {
				t.Fatal(err)
			}
			if err := f.store.FinishBackup(ctx, b.ID, "succeeded", "", "x", "abc", 10); err != nil {
				t.Fatal(err)
			}
			asked := make(chan bool, 9)
			tests := func() []RestoreDrill {
				ds, err := f.store.ListDrills(ctx, f.service.ID, f.env.ID, 10)
				if err != nil {
					t.Fatal(err)
				}
				return ds
			}
			a.answer = func(_ *cutAgent, req protocol.Request) (protocol.Result, bool) {
				if req.Kind != protocol.RequestRestoreDrill {
					return protocol.Result{OK: true}, true
				}
				asked <- true
				if len(asked) == 1 {
					return tc.first, tc.stays
				}
				data, _ := json.Marshal(protocol.RestoreDrillResult{Source: "local", Tables: 3})
				return protocol.Result{OK: true, Data: data}, true
			}
			a.connect()
			f.s.scheduleDrills(ctx)
			a.until("it was asked for", func() bool { return len(asked) == 1 })
			a.until("it ended", func() bool {
				_, busy := drillLocks.Load(f.service.ID.String() + "/" + f.env.ID.String())
				return !busy
			})
			if tc.failed {
				if ds := tests(); len(ds) != 1 || ds[0].Status != "failed" {
					t.Errorf("a backup that cannot be restored: %+v", ds)
				}
				a.until("it is told", func() bool { return a.said() != "" })
				return
			}
			if ds := tests(); len(ds) != 0 {
				t.Errorf("nothing was tested, and listed is %+v", ds)
			}
			if !tc.stays {
				// Nobody can test it now, and who asks is told so.
				rec := httptest.NewRecorder()
				token, hash := newToken(tokenPrefix)
				if _, err := f.store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/services/"+f.service.ID.String()+"/backups/drills?environment="+f.env.ID.String(), nil)
				req.Header.Set("Authorization", "Bearer "+token)
				f.mux.ServeHTTP(rec, req)
				if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "is offline") {
					t.Errorf("asked for one meanwhile: %d %s", rec.Code, rec.Body)
				}
				a.connect()
			}
			f.s.scheduleDrills(ctx)
			a.until("it was tested", func() bool { ds := tests(); return len(ds) == 1 && ds[0].Status == "succeeded" })
			time.Sleep(200 * time.Millisecond)
			if a.said() != "" {
				t.Errorf("told: %q", a.said())
			}
		})
	}
}
