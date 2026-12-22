package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// From when on a MySQL database can be brought back to any second: the oldest dump whose log is whole
// up to now, and none from before an import, which the log does not hold.
func TestMySQLWindow(t *testing.T) {
	f := newKeptFixture(t)
	ctx, svc, env := t.Context(), f.service.ID, f.env.ID
	dump := func(hours int, status string) uuid.UUID {
		t.Helper()
		b, err := f.store.CreateBackup(ctx, svc, env, "logical", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE backups SET status=$2, created_at=now() - make_interval(hours => $3), finished_at=now() - make_interval(hours => $3) WHERE id=$1`, b.ID, status, hours)
		return b.ID
	}
	at := func(id uuid.UUID, file int) {
		t.Helper()
		if err := f.store.SetBackupBinlog(ctx, id, fmt.Sprintf("binlog.%06d", file), 4); err != nil {
			t.Fatal(err)
		}
	}
	shipped := func(files ...int) {
		for _, n := range files {
			f.exec(t, `INSERT INTO binlog_files (service_id, environment_id, name, node_id, location, size_bytes, sha256) VALUES ($1,$2,$3,$4,'x',1,'x')`,
				svc, env, fmt.Sprintf("binlog.%06d", n), *f.deployment.NodeID)
		}
	}
	hours := func(when string, want int) {
		t.Helper()
		got := f.s.mysqlRecovery(ctx, svc, env).Earliest
		if want == 0 {
			if got != nil {
				t.Errorf("%s: from %v, want none", when, got)
			}
		} else if got == nil || time.Since(*got).Round(time.Hour) != time.Duration(want)*time.Hour {
			t.Errorf("%s: from %v, want %d hours ago", when, got, want)
		}
	}
	hours("nothing yet", 0)
	at(dump(30, "succeeded"), 2)
	hours("nothing shipped yet", 30)
	shipped(2, 3, 5, 9, 10, 11)
	hours("a file is missing after it", 0)
	at(dump(20, "succeeded"), 5)
	at(dump(9, "succeeded"), 9)
	at(dump(4, "succeeded"), 11)
	at(dump(1, "succeeded"), 12) // the file it begins in is still being written
	hours("the log is whole from the third on", 9)

	during := dump(1, "running")
	f.s.binlogStartsAnew(ctx, svc, env)
	hours("after an import", 0)
	at(during, 12)
	f.exec(t, `UPDATE backups SET status='succeeded' WHERE id=$1`, during)
	hours("a dump that was made during the import", 0)
	at(dump(1, "succeeded"), 12)
	hours("the first dump after it", 1)
}
