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

// A backup or a restore that somebody asked for can take hours: the answer says at once what to ask
// after, it is made to its end whoever leaves, and how it ended is on record.
func TestBackupsAndRestoresOutliveTheirRequest(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.exec(t, `UPDATE services SET kind='database', template='postgres' WHERE id=$1`, f.service.ID)
	ctx, ask := t.Context(), f.signedIn(t)
	of := "/services/" + f.service.ID.String()
	in := "?environment=" + f.env.ID.String()
	asked, goOn := make(chan string, 1), make(chan error)
	answeringAgent(t, f.s.hub, *f.deployment.NodeID, nil, func(kind string) (any, error) {
		switch kind {
		case protocol.RequestBackup, protocol.RequestRestore:
			asked <- kind
			return protocol.BackupResult{Location: "x", SHA256: "abc", SizeBytes: 7}, <-goOn
		case protocol.RequestImportDB:
			return protocol.ImportDBResult{Counts: []protocol.ImportCount{{Name: "orders", Source: 5, Target: 5}}}, <-goOn
		}
		return nil, nil
	})
	state := func(id string) (b Backup) {
		var list []Backup
		if err := json.Unmarshal(ask(ctx, http.MethodGet, of+"/backups"+in, "").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		for _, b := range list {
			if b.ID.String() == id {
				return b
			}
		}
		t.Fatalf("%s is not listed: %+v", id, list)
		return b
	}
	end := func(id, want string) Backup {
		t.Helper()
		for range 200 {
			if b := state(id); b.Status == want {
				return b
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("the backup is %+v, not %s", state(id), want)
		return Backup{}
	}

	w := ask(ctx, http.MethodPost, of+"/backups"+in, "")
	var begun struct{ Backups []string }
	if err := json.Unmarshal(w.Body.Bytes(), &begun); err != nil || w.Code != http.StatusAccepted || len(begun.Backups) != 1 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	<-asked
	if b := state(begun.Backups[0]); b.Status != "running" {
		t.Errorf("while it is made: %+v", b)
	}
	goOn <- nil
	made := end(begun.Backups[0], "succeeded")

	// Who waits and leaves takes nothing along.
	left, leave := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ask(left, http.MethodPost, of+"/backups"+in+"&wait=true", "")
	}()
	<-asked
	leave()
	goOn <- nil
	<-done
	var broken int
	f.one(t, &broken, `SELECT count(*) FROM backups WHERE status<>'succeeded'`)
	if broken != 0 {
		t.Errorf("%d backups were broken off with their request", broken)
	}

	restore := func() *RestoreState {
		var r recoveryInfo
		if err := json.Unmarshal(ask(ctx, http.MethodGet, of+"/recovery"+in, "").Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r.Restore
	}
	path := "/backups/" + made.ID.String() + "/restore?wait=false"
	w = ask(ctx, http.MethodPost, path, "")
	var started restoreStarted
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || w.Code != http.StatusAccepted || started.ServiceID != f.service.ID || started.EnvironmentID != f.env.ID {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if st := restore(); st == nil || st.FinishedAt != nil {
		t.Errorf("while it runs: %+v", st)
	}
	if w := ask(ctx, http.MethodPost, path, ""); w.Code != http.StatusConflict {
		t.Errorf("a second one at once: %d %s", w.Code, w.Body)
	}
	if kind := <-asked; kind != protocol.RequestBackup {
		t.Errorf("what is there now is backed up first, not %s", kind)
	}
	goOn <- nil
	<-asked
	goOn <- errors.New("the file is damaged")
	for range 200 {
		if restore().FinishedAt != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := restore(); st.FinishedAt == nil || st.Error != "the file is damaged" {
		t.Errorf("how it ended: %+v", st)
	}

	// So is an import, and what it copied is told where it is followed.
	w = ask(ctx, http.MethodPost, of+"/import-data"+in+"&wait=false", `{"sourceUrl":"postgres://u:p@db.example.com/shop"}`)
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || w.Code != http.StatusAccepted || started.ServiceID != f.service.ID {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	<-asked // what is there now is backed up first
	goOn <- nil
	goOn <- nil
	for range 200 {
		if restore().FinishedAt != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := restore(); st.Kind != "import" || st.Error != "" || st.FinishedAt == nil || st.Imported == nil || len(st.Imported.Counts) != 1 || st.Imported.Counts[0].Target != 5 {
		t.Errorf("how the import ended: %+v", st)
	}

	// Without a server nothing begins, and that is the answer.
	f.exec(t, `UPDATE deployments SET status='removed' WHERE service_id=$1`, f.service.ID)
	if w := ask(ctx, http.MethodPost, of+"/backups"+in, ""); w.Code != http.StatusConflict {
		t.Errorf("not running: %d %s", w.Code, w.Body)
	}
}
