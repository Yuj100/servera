package server

import (
	"testing"
	"time"
)

// What Docker says of a container that is gone reads as what it means, in what was recorded before too.
func TestBackupFailureInWords(t *testing.T) {
	t.Parallel()
	const want = "the database was not running on its server"
	for why, says := range map[string]string{
		"Error response from daemon: No such container: srv-postgres-1":              want,
		"backup: Error response from daemon: container 3f2a is not running":          want,
		"Error response from daemon: Container 3f2a is restarting, wait until it is": want,
		"no space left on device": "no space left on device",
		"":                        "",
	} {
		if got := backupFailure(why); got != says {
			t.Errorf("%q says %q, want %q", why, got, says)
		}
	}
	f := newKeptFixture(t)
	b, err := f.store.CreateBackup(t.Context(), f.service.ID, f.env.ID, "logical", "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.FinishBackup(t.Context(), b.ID, "failed", "Error response from daemon: No such container: srv-postgres-1", "", "", 0); err != nil {
		t.Fatal(err)
	}
	if b, err = f.store.GetBackup(t.Context(), b.ID); err != nil || b.StatusDetail != want {
		t.Errorf("%q %v", b.StatusDetail, err)
	}
}

// A database whose server is lost has nothing to take over from without a standby, and says no such thing.
func TestLostWithoutStandby(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	f.s.hub.started = time.Now().Add(-time.Hour) // its server has not connected since
	target := &dbTarget{sv: f.service, env: f.env, dep: f.deployment, engine: "postgres"}
	if st := f.s.standbyStatus(t.Context(), target); st.State != "none" || st.PrimaryLost {
		t.Errorf("without a standby: %+v", st)
	}
	sb, err := f.store.CreateService(t.Context(), NewService{ProjectID: f.project.ID, Name: "Postgres standby", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE services SET standby_of=$2 WHERE id=$1`, sb.ID, f.service.ID)
	if st := f.s.standbyStatus(t.Context(), target); st.State == "none" || !st.PrimaryLost {
		t.Errorf("with a standby: %+v", st)
	}
}
