package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestStartWith(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		command, args, entrypoint, arguments []string
	}{
		{"the image's own", nil, nil, nil, nil},
		{"a start command gets a shell", []string{"npm start"}, nil, []string{"/bin/sh", "-c"}, []string{"npm start"}},
		{"arguments run as they are", nil, []string{"/app", "$HOME", "two words"}, []string{"/app", "$HOME", "two words"}, nil},
	} {
		cfg := &container.Config{}
		startWith(cfg, tc.command, tc.args)
		if !slices.Equal(cfg.Entrypoint, tc.entrypoint) || !slices.Equal(cfg.Cmd, tc.arguments) {
			t.Errorf("%s: %q %q", tc.name, cfg.Entrypoint, cfg.Cmd)
		}
	}
	// s6-overlay's /init is PID 1, also behind an entrypoint that hands over to it.
	r := &Runtime{}
	for args, init := range map[string]bool{"/init run": true, "/entrypoint.sh /init": true, "/app": false, "/app /init run": false} {
		if r.imageIsInit(t.Context(), "x", nil, strings.Fields(args)) != init {
			t.Errorf("%s: an init is not %v", args, init)
		}
	}
}
