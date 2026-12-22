package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// What the rest of Servera says of a service whose last deploy was held back.
func TestHeldBackElsewhere(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.agent(t, "1", withPageCheck, []protocol.PageCount{f.opened("/checkout", 9)}, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[1].After, out.Pages[1].Broken = 500, true
		return out, nil
	})
	if _, is := f.watch(t); is.Status != StatusFailed {
		t.Fatalf("not held back: %s", is.Status)
	}
	const detail = "Not switched: /checkout answers 500 on the new version. Visitors still have the version before."

	// The service serves, and its last deploy was held back: one row that says what is wrong.
	ctx := t.Context()
	states, err := f.s.instanceStates(ctx, &f.project.ID)
	if err != nil || len(states) != 1 || states[0].State != (ServiceState{Is: isOnline, LastFailed: true, LastHeld: true}) || states[0].Reason != detail {
		t.Fatalf("states %+v %v", states, err)
	}
	f.s.platform = newPlatformMonitor()
	if err := f.s.collectNeeds(ctx); err != nil {
		t.Fatal(err)
	}
	rows := slices.DeleteFunc(slices.Clone(f.s.needs.latest().rows), func(n Need) bool { return !strings.HasPrefix(n.ID, "deploy-failed:") })
	if len(rows) != 1 || rows[0].Title != "The last deploy of web was held back" || rows[0].Rank != needWaiting ||
		rows[0].Detail != "/checkout answers 500 on the new version. Visitors still have the version before." ||
		rows[0].Action.Label != "Open" || rows[0].Action.DeploymentID == nil || *rows[0].Action.DeploymentID != f.new.ID {
		t.Errorf("rows %+v", rows)
	}

	// When the version that serves crashes, that is what is wrong, and the words are its own.
	if err := f.s.store.SetDeploymentStatus(ctx, f.old.ID, StatusCrashed, "exit code 137"); err != nil {
		t.Fatal(err)
	}
	states, err = f.s.instanceStates(ctx, &f.project.ID)
	if err != nil || states[0].State != (ServiceState{Is: isDown}) || states[0].Reason != "exit code 137" || *states[0].DeploymentID != f.old.ID {
		t.Errorf("after a crash: %+v %v", states, err)
	}
}
