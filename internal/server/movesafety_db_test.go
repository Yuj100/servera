package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A database moved from a to b that never started on b goes back to a without a copy: a's copy is
// current. Once it has run on b, a's copy is old and it does not (ADR 0089).
func TestMoveBackOnlyWhileTheSourceCopyIsCurrent(t *testing.T) {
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
	pg, err := store.CreateService(ctx, NewService{ProjectID: project.ID, Name: "postgres", Kind: "database", Template: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateNode(ctx, "a", []byte("a-token-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.CreateNode(ctx, "b", []byte("b-token-hash"), false)
	if err != nil {
		t.Fatal(err)
	}
	vol, err := store.CreateVolume(ctx, project.ID, env.ID, pg.ID, "postgres-volume", "/var/lib/postgresql")
	if err != nil {
		t.Fatal(err)
	}
	// It ran on a, then moved to b.
	ran := func(node uuid.UUID, live bool) uuid.UUID {
		t.Helper()
		d := Deployment{ServiceID: pg.ID, EnvironmentID: env.ID, Trigger: "move", NodeID: &node}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if live {
			if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='active', live_at=now() WHERE id=$1`, d.ID); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := store.SetDeploymentStatus(ctx, d.ID, StatusFailed, "pull image: not on this server"); err != nil {
				t.Fatal(err)
			}
		}
		return d.ID
	}
	ran(a.ID, true)
	time.Sleep(10 * time.Millisecond)
	if _, err := store.db.Exec(ctx, `UPDATE volumes SET node_id=$2, moved_from_node=$3, moved_at=now() WHERE id=$1`, vol.ID, b.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetInstanceNode(ctx, pg.ID, env.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	ran(b.ID, false) // the move's deployment failed on b

	if ok, err := store.MoveBackable(ctx, vol.ID, a.ID); err != nil || !ok {
		t.Fatalf("back to a after a failed start on b: %v, %v; want true", ok, err)
	}
	if ok, _ := store.MoveBackable(ctx, vol.ID, b.ID); ok {
		t.Fatal("to b: it is on b, so there is nothing to go back to")
	}
	if moved, err := store.PointVolumeBack(ctx, vol.ID, pg.ID, env.ID, a.ID, b.ID); err != nil || !moved {
		t.Fatalf("PointVolumeBack: %v, %v", moved, err)
	}
	var node, from uuid.UUID
	if err := store.db.QueryRow(ctx, `SELECT node_id, moved_from_node FROM volumes WHERE id=$1`, vol.ID).Scan(&node, &from); err != nil {
		t.Fatal(err)
	}
	if node != a.ID || from != b.ID {
		t.Fatalf("volume on %v, left a copy on %v; want a, and b's copy for the cleaner", node, from)
	}
	inst, err := store.GetInstance(ctx, pg.ID, env.ID)
	if err != nil || inst.NodeID == nil || *inst.NodeID != a.ID {
		t.Fatalf("the service is placed on %v (%v), want a", inst.NodeID, err)
	}
	// Twice is a no-op: it is back already.
	if moved, _ := store.PointVolumeBack(ctx, vol.ID, pg.ID, env.ID, a.ID, b.ID); moved {
		t.Fatal("pointed back twice")
	}

	// Moved to b again, and this time it ran there: a's copy is old now.
	time.Sleep(10 * time.Millisecond)
	if _, err := store.db.Exec(ctx, `UPDATE volumes SET node_id=$2, moved_from_node=$3, moved_at=now() WHERE id=$1`, vol.ID, b.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	ran(b.ID, true)
	if ok, _ := store.MoveBackable(ctx, vol.ID, a.ID); ok {
		t.Fatal("it ran on b since it moved: a's copy is not current")
	}
	// The cleaner removed a's copy: nothing to go back to either.
	if _, err := store.db.Exec(ctx, `UPDATE volumes SET moved_from_node=NULL, moved_at=NULL WHERE id=$1`, vol.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.MoveBackable(ctx, vol.ID, a.ID); ok {
		t.Fatal("a's copy is gone")
	}
}

func TestSameArch(t *testing.T) {
	n := func(arch string) Node {
		if arch == "-" {
			return Node{}
		}
		raw, _ := json.Marshal(map[string]any{"arch": arch, "cpus": 4})
		return Node{Capacity: &nodeCapacity{raw}}
	}
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"amd64", "amd64", true},
		{"arm64", "arm64", true},
		{"amd64", "arm64", false},
		{"arm64", "amd64", false},
		{"-", "arm64", true}, // not reported yet: as before servers reported it
		{"amd64", "", true},
	} {
		if got := sameArch(n(tc.a), n(tc.b)); got != tc.want {
			t.Errorf("sameArch(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	if nodeArch(n("arm64")) != "arm64" || nodeArch(Node{}) != "" {
		t.Error("nodeArch")
	}
}
