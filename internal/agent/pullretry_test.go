package agent

import (
	"errors"
	"strings"
	"testing"
)

func TestTransientPullError(t *testing.T) {
	for _, c := range []struct {
		err  string
		want bool
	}{
		// What CI met on lscr.io while pulling several images at once.
		{"error from registry: retry-after: 973.284µs, allowed: 44000/minute", true},
		{"toomanyrequests: You have reached your pull rate limit.", true},
		{"received unexpected HTTP status: 503 Service Unavailable", true},
		{"Get \"https://registry-1.docker.io/v2/\": net/http: TLS handshake timeout", true},
		{"read tcp 10.0.0.2:41234->1.2.3.4:443: read: connection reset by peer", true},
		{"manifest for library/postgres:99 not found: manifest unknown", false},
		{"pull access denied for example/private, repository does not exist or may require 'docker login'", false},
		{"unauthorized: authentication required", false},
		{"no matching manifest for linux/arm64/v8 in the manifest list entries", false},
	} {
		if got := transientPullError(errors.New(c.err)); got != c.want {
			t.Errorf("%q: transient = %v, want %v", c.err, got, c.want)
		}
	}
}

// A name that does not resolve is final for an app's image (a misspelled registry) but passes for
// Servera's own (the laptop's network coming back), as on a MacBook Pro after its upgrade began.
func TestLookupFailures(t *testing.T) {
	macbook := errors.New(`failed to resolve reference "ghcr.io/servera-build/servera-agent@sha256:9a24": failed to do request: ` +
		`Head "https://ghcr.io/v2/servera-build/servera-agent/manifests/sha256:9a24": dial tcp: lookup ghcr.io on 127.0.0.53:53: no such host`)
	if transientPullError(macbook) {
		t.Error("an app's pull should not wait out a name that does not resolve")
	}
	if !lookupFailed(macbook) {
		t.Error("the MacBook's error is a failed lookup")
	}
	if lookupFailed(errors.New("manifest unknown")) {
		t.Error("a missing tag is no failed lookup")
	}
	err := pullError("ghcr.io/servera-build/servera-agent@sha256:9a24", false, macbook)
	if !strings.Contains(err.Error(), "could not look up ghcr.io") || !strings.Contains(err.Error(), "network or DNS") {
		t.Errorf("got %v", err)
	}
	if got := registryHost("nginx:1"); got != "docker.io" {
		t.Errorf("registryHost(nginx:1) = %q", got)
	}
}
