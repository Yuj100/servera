package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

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
	if len(rows) != 1 || rows[0].Title != "The last deployment of web was held back" || rows[0].Rank != needWaiting ||
		rows[0].Detail != "/checkout answers 500 on the new version. Visitors still have the version before." ||
		rows[0].Action.Label != "See Why" || rows[0].Action.DeploymentID == nil || *rows[0].Action.DeploymentID != f.new.ID {
		t.Errorf("rows %+v", rows)
	}

	// When the version that serves crashes, that is what is wrong, and the words are its own.
	f.exec(t, `UPDATE deployments SET status='crashed', status_detail='exit code 137' WHERE id=$1`, f.old.ID) // as its server says it
	states, err = f.s.instanceStates(ctx, &f.project.ID)
	if err != nil || states[0].State != (ServiceState{Is: isDown}) || states[0].Reason != "exit code 137" || *states[0].DeploymentID != f.old.ID {
		t.Errorf("after a crash: %+v %v", states, err)
	}
}

// The row of a failed deployment says why, and what became of the version before: a worker has no visitors.
func TestTheRowOfAFailedDeployment(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.s.platform = newPlatformMonitor()
	for _, c := range []struct{ detail, address, want string }{
		{"deployment failed: container was killed: out of memory", "", "It ran out of memory. Visitors still have the version before."},
		{"exit status 0x7f: {}", "", "Visitors still have the version before."},
		{"deployment failed: container was killed: out of memory", "DELETE FROM domains", "It ran out of memory. The version before still runs."},
	} {
		if f.exec(t, `UPDATE deployments SET status='failed', status_detail=$2, finished_at=now() WHERE id=$1`, f.new.ID, c.detail); c.address != "" {
			f.exec(t, c.address)
		}
		if err := f.s.collectNeeds(t.Context()); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(f.s.needs.latest().rows, func(n Need) bool { return strings.HasPrefix(n.ID, "deploy-failed:") })
		if i < 0 || f.s.needs.latest().rows[i].Detail != c.want {
			t.Errorf("%s: %+v, want %q", c.detail, f.s.needs.latest().rows, c.want)
		}
	}
}

// A secret that everybody can read stays a row for as long as it is so, and nobody has said that it is meant to be.
func TestSecretsThatAreShown(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.old.ID) // the first deployment: nothing to compare with
	asked := make(chan protocol.CheckPagesRequest, 1)
	f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		asked <- req
		return protocol.CheckPagesResult{Pages: []protocol.CheckedPage{{Path: "/"}}, Leaks: []protocol.Leak{{Name: "A_KEY", Path: "/.env"}, {Name: "B_KEY", Path: "/app.js"}}}, nil
	})
	if _, is := f.watch(t); is.Status != StatusActive {
		t.Fatalf("%s (%s)", is.Status, is.StatusDetail)
	}
	if req := <-asked; req.Old != nil || req.New.Container != workloadName("web", f.new.ID, 0) {
		t.Errorf("asked %+v", req)
	}
	f.s.platform = newPlatformMonitor()
	rows := func() []Need {
		t.Helper()
		if err := f.s.collectNeeds(t.Context()); err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(slices.Clone(f.s.needs.latest().rows), func(n Need) bool { return !strings.HasPrefix(n.ID, "secret:") })
	}
	for deadline := time.Now().Add(10 * time.Second); len(rows()) == 0 && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	got := rows()
	if len(got) != 1 || got[0].Title != "web shows everybody a secret" || got[0].Detail != "A_KEY can be read in /.env, and 1 more." || *got[0].Action.DeploymentID != f.new.ID {
		t.Fatalf("rows %+v", got)
	}
	card := func() []Attention { // its card on the map, and its page
		t.Helper()
		list, _, _, err := f.s.environmentServices(t.Context(), f.project, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(list[0].Attention, func(a Attention) bool { return a.Kind != "secret" })
	}
	if a := card(); len(a) != 1 || a[0].Detail != got[0].Detail || a[0].Target != f.new.ID.String() || a[0].Broken || a[0].Idea {
		t.Errorf("card %+v", a)
	}
	if n := slices.IndexFunc(f.s.needs.latest().rows, func(n Need) bool { return strings.HasPrefix(n.ID, "attention-secret") }); n >= 0 {
		t.Error("the list says it twice")
	}
	if log := f.log(t); !strings.Contains(log, "warning: A_KEY can be read in /.env. Replace it") {
		t.Errorf("log:\n%s", log)
	}
	path := "/services/" + f.service.ID.String() + "/public-variables"
	f.call(t, http.MethodPost, path, map[string]any{"name": "A_KEY"})
	if got = rows(); len(got) != 1 || got[0].Detail != "B_KEY can be read in /app.js." {
		t.Errorf("one is meant to be public: %+v", got)
	}
	f.call(t, http.MethodPost, path, map[string]any{"name": "B_KEY"})
	if got = rows(); len(got) != 0 || len(card()) != 0 {
		t.Errorf("both are: %+v, card %+v", got, card())
	}
}
