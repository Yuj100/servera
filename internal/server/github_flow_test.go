package server

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A trip through GitHub comes back to the page it started from, once, within the hour.
func TestGitHubFlowReturnsWhereItStarted(t *testing.T) {
	c := &ghClient{states: map[string]githubFlow{}}
	start := c.newFlow("new", uuid.Nil)
	f, ok := c.takeFlow(start)
	if !ok || githubReturn(f.returnTo, "installed") != "/new?github=installed" {
		t.Fatalf("the flow from /new returns to %q (ok=%v)", githubReturn(f.returnTo, "installed"), ok)
	}
	if _, ok := c.takeFlow(start); ok {
		t.Fatal("a state was good twice")
	}
	settings := c.newFlow("settings", uuid.Nil)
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
	old := c.newFlow("new", uuid.Nil)
	c.states[old] = githubFlow{at: time.Now().Add(-2 * time.Hour), returnTo: "new"}
	if _, ok := c.takeFlow(old); ok {
		t.Fatal("an expired state was accepted")
	}
}

// GitHub refuses a manifest that asks for an account's permission, and then no new installation can
// connect GitHub at all.
func TestGitHubManifestAsksForNoAccountPermission(t *testing.T) {
	account := []string{
		"blocking", "codespaces_user_secrets", "copilot_messages", "email_addresses", "emails", "followers", "gists",
		"git_ssh_keys", "gpg_keys", "interaction_limits", "keys", "plan", "profile", "ssh_signing_keys", "starring", "watching",
	}
	for _, name := range account {
		if _, ok := githubAppPermissions[name]; ok {
			t.Errorf("the manifest asks for %s, which GitHub takes only in the app's settings", name)
		}
	}
	if githubAppPermissions["contents"] != "read" || githubAppPermissions["metadata"] != "read" {
		t.Error("without contents and metadata, no repository can be deployed")
	}
}
