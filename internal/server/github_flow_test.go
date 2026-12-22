package server

import (
	"testing"
	"time"
)

// A trip through GitHub comes back to the page it started from, once, within the hour.
func TestGitHubFlowReturnsWhereItStarted(t *testing.T) {
	c := &ghClient{states: map[string]githubFlow{}}
	start := c.newFlow("new")
	f, ok := c.takeFlow(start)
	if !ok || githubReturn(f.returnTo, "installed") != "/new?github=installed" {
		t.Fatalf("the flow from /new returns to %q (ok=%v)", githubReturn(f.returnTo, "installed"), ok)
	}
	if _, ok := c.takeFlow(start); ok {
		t.Fatal("a state was good twice")
	}
	settings := c.newFlow("settings")
	f, _ = c.takeFlow(settings)
	if got := githubReturn(f.returnTo, "error"); got != "/settings/sources?github=error" {
		t.Fatalf("settings flow returns to %q", got)
	}
	// No state (a later change on GitHub) or an unknown one: Settings → Sources.
	if _, ok := c.takeFlow(""); ok {
		t.Fatal("an empty state was accepted")
	}
	if got := githubReturn("", "installed"); got != "/settings/sources?github=installed" {
		t.Fatalf("default return %q", got)
	}
	old := c.newFlow("new")
	c.states[old] = githubFlow{at: time.Now().Add(-2 * time.Hour), returnTo: "new"}
	if _, ok := c.takeFlow(old); ok {
		t.Fatal("an expired state was accepted")
	}
}
