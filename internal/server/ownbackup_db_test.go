package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// A backup of Servera's own database is made to its end, and is on record, whoever stopped waiting.
func TestOwnBackupOutlivesItsRequest(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, ask := t.Context(), f.signedIn(t)
	const path = "/settings/control-plane-backups"
	if w := ask(ctx, http.MethodPost, path+"?wait=false", ""); w.Code != http.StatusConflict {
		t.Errorf("without a server: %d %s", w.Code, w.Body)
	}
	asked, goOn := make(chan struct{}, 1), make(chan error)
	answeringAgent(t, f.s.hub, *f.deployment.NodeID, nil, func(kind string) (any, error) {
		if kind != protocol.RequestBackup {
			return nil, nil
		}
		asked <- struct{}{}
		return protocol.BackupResult{SizeBytes: 7}, <-goOn
	})
	since := func() *time.Time {
		var o backupOverview
		if err := json.Unmarshal(ask(ctx, http.MethodGet, "/settings/backups/overview", "").Body.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
		return o.OwnBackupSince
	}
	ended := func() []controlPlaneBackup {
		for range 100 {
			if since() == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		var list []controlPlaneBackup
		if err := json.Unmarshal(ask(ctx, http.MethodGet, path, "").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}

	if w := ask(ctx, http.MethodPost, path+"?wait=false", ""); w.Code != http.StatusAccepted {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	<-asked
	if since() == nil {
		t.Error("nothing says that it is being made")
	}
	if w := ask(ctx, http.MethodPost, path, ""); w.Code != http.StatusConflict {
		t.Errorf("a second one at once: %d %s", w.Code, w.Body)
	}
	goOn <- nil
	if list := ended(); len(list) != 1 || list[0].SizeBytes != 7 || !list[0].good() {
		t.Fatalf("on record: %+v", list)
	}

	// Who waits for the answer and leaves takes nothing along, a failure included.
	left, leave := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ask(left, http.MethodPost, path, "")
	}()
	<-asked
	leave()
	goOn <- errors.New("no space left on device")
	<-done
	if list := ended(); len(list) != 2 || list[0].good() || list[0].Error != "no space left on device" {
		t.Errorf("on record: %+v", list)
	}
}
