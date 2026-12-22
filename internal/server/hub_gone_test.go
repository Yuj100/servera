package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// After a restart the planner waits for the nodes that were there before it, however long the
// control plane was away, and never for one that had been silent already.
func TestNodesGoneBeforeTheStartAreNotWaitedFor(t *testing.T) {
	h := newHub(nil)
	at := func(d time.Duration) *time.Time { t := time.Now().Add(-d); return &t }
	here, late, dead, fresh := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	h.markGone([]Node{
		{ID: here, LastSeenAt: at(3 * time.Hour)},
		{ID: late, LastSeenAt: at(3*time.Hour + 20*time.Second)},
		{ID: dead, LastSeenAt: at(7 * time.Hour)},
		{ID: fresh},
	})
	for id, want := range map[uuid.UUID]bool{here: true, late: true, dead: false, fresh: true} {
		if got := h.awaitingReport(id); got != want {
			t.Errorf("awaitingReport = %v, want %v", got, want)
		}
	}
	h.status[here] = protocol.NodeStatus{}
	if h.awaitingReport(here) {
		t.Error("still waiting for a node that has reported")
	}
}
