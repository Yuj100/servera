package agent

import (
	"errors"
	"strings"
	"testing"
)

func TestPullErrorNamesAMissingProcessorBuild(t *testing.T) {
	err := pullError("mattermost/mattermost-team-edition:12.2.0", false,
		errors.New("Error response from daemon: no matching manifest for linux/arm64/v8 in the manifest list entries"))
	if !strings.Contains(err.Error(), "has no build for this server's processor") {
		t.Fatalf("got %v", err)
	}
	other := pullError("nginx:1", false, errors.New("connection reset by peer"))
	if other.Error() != "pull nginx:1: connection reset by peer" {
		t.Fatalf("got %v", other)
	}
}

// A refused pull says what to do, and whether the saved credentials were the ones refused.
func TestPullErrorExplainsARefusedPull(t *testing.T) {
	cases := []struct {
		msg     string
		private bool
		want    string
	}{
		{"Error response from daemon: pull access denied for acme/api, repository does not exist or may require 'docker login'", false, "is private or does not exist"},
		{"Error response from daemon: Head \"https://ghcr.io/v2/acme/api/manifests/1\": unauthorized", false, "add the registry's credentials"},
		{"Error response from daemon: Head \"https://ghcr.io/v2/acme/api/manifests/1\": denied: denied", true, "refused the saved credentials"},
	}
	for _, tc := range cases {
		err := pullError("ghcr.io/acme/api:1", tc.private, errors.New(tc.msg))
		if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "Settings → Sources") {
			t.Errorf("%q (private %v): got %v", tc.msg, tc.private, err)
		}
		if !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("the daemon's answer is lost: %v", err)
		}
	}
}

// A tag that is not there and a registry that has had enough are neither private nor broken: each says what it is.
func TestPullErrorTellsAMissingTagFromALimit(t *testing.T) {
	for msg, want := range map[string]string{
		"Error response from daemon: manifest for traefik/whoami:v9.99 not found: manifest unknown: manifest unknown":                                        "there is no image traefik/whoami:v9.99 (",
		`failed to resolve reference "docker.io/traefik/whoami:v9.99": docker.io/traefik/whoami:v9.99: not found`:                                            "there is no image traefik/whoami:v9.99 (",
		"toomanyrequests: You have reached your unauthenticated pull rate limit. https://www.docker.com/increase-rate-limit":                                 "Docker Hub limits how often images can be pulled",
		"pull access denied for traefik/whoami, repository does not exist or may require 'docker login': denied: requested access to the resource is denied": "is private or does not exist",
	} {
		if err := pullError("traefik/whoami:v9.99", false, errors.New(msg)); !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v", msg, err)
		}
	}
}
