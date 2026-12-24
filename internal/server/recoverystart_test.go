package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

func TestWindowStart(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	base := func(daysAgo float64, took time.Duration) Backup {
		at := now.Add(-time.Duration(daysAgo * 24 * float64(time.Hour)))
		end := at.Add(took)
		return Backup{CreatedAt: at, FinishedAt: &end}
	}
	if windowStart(nil, 7, now) != nil {
		t.Fatal("nothing to start from")
	}
	// Recovery reaches times after a base backup ended, not from when it began.
	young := []Backup{base(2, 20*time.Minute), base(1, 0)}
	if got := windowStart(young, 7, now); !got.Equal(young[0].ended()) {
		t.Fatalf("a young archive starts at %v", got)
	}
	old := []Backup{base(10, 0), base(9, 0), base(8, 0), base(7, time.Hour), base(1, 0)}
	if got := windowStart(old, 7, now); !got.Equal(old[2].ended()) {
		t.Fatalf("the window starts at %v, want the newest that ended before it", got)
	}
}

// What a database can really go back to: not to times before its archive was last turned on, nor
// from a server it left, unless a copy is kept elsewhere.
func TestBaseBackupsOfUse(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx, svc, env := t.Context(), f.service.ID, f.deployment.EnvironmentID
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := store.db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const on = `{"deploy":{"startCommand":"exec docker-entrypoint.sh postgres -c archive_mode=on"}}`
	exec(`UPDATE deployments SET config=$2::jsonb, live_at=now() - interval '5 days' WHERE id=$1`, f.deployment.ID, on)
	take := func(daysAgo int, node *uuid.UUID, offsite string) Backup {
		t.Helper()
		b, err := store.CreateBackup(ctx, svc, env, "base", "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.FinishBackup(ctx, b.ID, "succeeded", "", "x", "abc", 10); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE backups SET created_at=now() - make_interval(days => $2), finished_at=now() - make_interval(days => $2, mins => -10), node_id=$3, offsite_status=$4 WHERE id=$1`,
			b.ID, daysAgo, node, offsite)
		return b
	}
	bases := func(elsewhere bool) []uuid.UUID {
		t.Helper()
		list, err := store.baseBackups(ctx, svc, env, elsewhere)
		if err != nil {
			t.Fatal(err)
		}
		ids := []uuid.UUID{}
		for _, b := range list {
			ids = append(ids, b.ID)
		}
		return ids
	}
	same := func(what string, got []uuid.UUID, want ...Backup) {
		t.Helper()
		ok := len(got) == len(want)
		for i := 0; ok && i < len(want); i++ {
			ok = got[i] == want[i].ID
		}
		if !ok {
			t.Fatalf("%s: got %d of them, want %d", what, len(got), len(want))
		}
	}
	other, err := store.CreateNode(ctx, "left-server", []byte("another-unused-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	here := f.deployment.NodeID
	oldest := take(9, here, "none")
	left := take(4, &other.ID, "none")
	copied := take(3, &other.ID, "uploaded")
	newest := take(1, here, "none")
	same("nothing kept elsewhere", bases(false), oldest, newest)
	same("with copies elsewhere", bases(true), oldest, copied, newest)

	// It ran without an archive until two days ago: what was taken before has no log to replay. The end
	// of such a deployment is noted an hour early.
	exec(`INSERT INTO deployments (id,service_id,environment_id,node_id,status,trigger,config,source,created_at,live_at,finished_at)
		SELECT gen_random_uuid(),service_id,environment_id,node_id,'removed','manual','{"deploy":{}}',source,now() - interval '8 days',now() - interval '8 days',now() - interval '49 hours' FROM deployments WHERE id=$1`, f.deployment.ID)
	exec(`UPDATE deployments SET live_at=now() - interval '48 hours' WHERE id=$1`, f.deployment.ID)
	before := take(2, here, "none")
	exec(`UPDATE backups SET created_at=now() - interval '2 days 30 minutes', finished_at=now() - interval '2 days 20 minutes' WHERE id=$1`, before.ID)
	same("after the archive was off", bases(true), newest)
	_ = left

	s := &Server{store: store}
	if _, err := s.baseFor(ctx, svc, env, time.Now().Add(-24*time.Hour)); !errors.Is(err, errNoBase) {
		t.Fatalf("a moment while the base backup was still being taken: %v", err)
	}
	if b, err := s.baseFor(ctx, svc, env, time.Now().Add(-23*time.Hour)); err != nil || b.ID != newest.ID {
		t.Fatalf("a moment after it: %v, %v", b.ID, err)
	}
	if at := s.pitrEarliest(ctx, svc, env, 7); at == nil {
		t.Fatal("it reaches back to the newest base backup")
	}
	// A part of the archive after it is lost: from there no moment up to now can be reached.
	s.wholeSince.Store(svc.String()+"/"+env.String(), time.Now().Add(-2*time.Hour))
	if _, err := s.baseFor(ctx, svc, env, time.Now()); !errors.Is(err, errNoBase) || s.pitrEarliest(ctx, svc, env, 7) != nil {
		t.Fatalf("before a gap: %v", err)
	}
	s.wholeSince.Store(svc.String()+"/"+env.String(), time.Now().Add(-48*time.Hour))
	if b, err := s.baseFor(ctx, svc, env, time.Now()); err != nil || b.ID != newest.ID {
		t.Fatalf("after a gap: %v, %v", b.ID, err)
	}
	// Archiving is off now: nothing can be recovered.
	exec(`UPDATE deployments SET config='{"deploy":{}}' WHERE id=$1`, f.deployment.ID)
	same("while the archive is off", bases(true))
}

// A server that does not answer says nothing about a database's binary log: it stays on.
func TestBinlogStaysOnWhenCopyingFails(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	s := &Server{store: store, hub: newHub(nil)}
	ctx, svc, env := t.Context(), f.service.ID, f.deployment.EnvironmentID
	for _, on := range []bool{false, true} {
		if _, err := store.db.Exec(ctx, `INSERT INTO binlog_shipping (service_id, environment_id, enabled) VALUES ($1,$2,$3)
			ON CONFLICT (service_id, environment_id) DO UPDATE SET enabled=$3`, svc, env, on); err != nil {
			t.Fatal(err)
		}
		if _, err := s.shipBinlogsOf(ctx, svc, env, *f.deployment.NodeID, "db", nil, false); !errors.Is(err, ErrNodeOffline) {
			t.Fatalf("the server is offline: %v", err)
		}
		if r := s.mysqlRecovery(ctx, svc, env); r.Enabled != on || r.Error == "" {
			t.Fatalf("was on: %v, now %+v", on, r)
		}
	}
}

// The minute's round and the table census begin at the same moment: two that copy the same file fail, and
// a loss would be missed.
func TestBinlogIsCopiedOnceAtATime(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	var mu sync.Mutex
	var asked []string
	copying := false
	fakeAgent(t, f.s, *f.deployment.NodeID, func(_ string, payload json.RawMessage) (any, error) {
		var req protocol.BinlogShipRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		mu.Lock()
		busy, n := copying, len(asked)+1
		copying, asked = true, append(asked, req.LastFile)
		mu.Unlock()
		if busy {
			return protocol.BinlogShipResult{Enabled: true, Error: "file exists"}, nil
		}
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		copying = false
		mu.Unlock()
		return protocol.BinlogShipResult{Enabled: true, Files: []protocol.BinlogFile{{Name: fmt.Sprintf("binlog.%06d", n)}}}, nil
	})
	var all sync.WaitGroup
	for range 3 {
		all.Go(func() {
			if _, err := f.s.shipBinlogsOf(t.Context(), f.service.ID, f.env.ID, *f.deployment.NodeID, "db", nil, true); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if want := []string{"", "binlog.000001", "binlog.000002"}; !slices.Equal(asked, want) {
		t.Errorf("each goes on where the one before it ended: %q", asked)
	}
}
