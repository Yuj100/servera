package server

import (
	"strings"
	"testing"
)

// A server joins with the installation's own version: the installer's default, `latest`, names
// only a stable release, so a pre-release installation's join command failed to pull its agent.
func TestJoinCommandPinsTheVersion(t *testing.T) {
	for _, tc := range []struct {
		version, want string
	}{
		{"v0.1.0-rc.31", " --version v0.1.0-rc.31"},
		{"0.2.0", " --version v0.2.0"},
		{"dev", ""},
		{"1504509", ""},
	} {
		s := &Server{cfg: Config{PublicURL: "https://servera.example.com", Version: tc.version}}
		cmd := s.joinCommand(Node{Public: true}, "tok")
		got := ""
		if i := strings.Index(cmd, " --version "); i >= 0 {
			got = cmd[i:]
		}
		if got != tc.want {
			t.Errorf("version %q: command %q, want it to end in %q", tc.version, cmd, tc.want)
		}
	}
	s := &Server{cfg: Config{PublicURL: "https://servera.example.com", Version: "v0.1.0-rc.31"}}
	if cmd := s.joinCommand(Node{}, "tok"); !strings.HasSuffix(cmd, " --version v0.1.0-rc.31 --no-public-address") {
		t.Errorf("behind a router: %q", cmd)
	}
}

// A server that joins an installation run from a mirror has its agent from there, so that the
// dashboard's upgrades, whose images are the mirror's, reach it (ADR 0117).
func TestJoinCommandNamesTheMirror(t *testing.T) {
	for image, want := range map[string]string{
		"": "",
		"ghcr.io/servera-build/servera-server:v0.2.0":           "",
		"registry.example.com:5000/x/servera-server@sha256:abc": " --registry registry.example.com:5000/x/servera",
		"registry.example.com/servera-server:v0.2.0":            " --registry registry.example.com/servera",
		"localhost:5000/servera-server:v0.2.0":                  "",
		"servera/server:abc":                                    "",
		"registry.example.com/$(x)/servera-server:v0.2.0":       "",
	} {
		s := &Server{cfg: Config{PublicURL: "https://servera.example.com", Version: "v0.2.0", Image: image}}
		if cmd := s.joinCommand(Node{Public: true}, "tok"); !strings.HasSuffix(cmd, " --version v0.2.0"+want) {
			t.Errorf("%s: %q", image, cmd)
		}
		if cmd := s.joinCommandByCode("code"); !strings.HasSuffix(cmd, " --join-code code"+want) {
			t.Errorf("%s: %q", image, cmd)
		}
	}
}
