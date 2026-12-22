package agent

import (
	"slices"
	"testing"
)

func TestTerminalEnv(t *testing.T) {
	plain := []string{"TERM=xterm-256color"}
	utf8 := []string{"TERM=xterm-256color", "LANG=C.UTF-8"}
	for _, c := range []struct {
		name string
		own  []string
		want []string
	}{
		{"an image without a locale", []string{"PATH=/bin", "LANGUAGE=en"}, utf8},
		{"an empty one", []string{"LANG="}, utf8},
		{"the image's own", []string{"LANG=tr_TR.UTF-8"}, plain},
		{"one for everything", []string{"LC_ALL=C"}, plain},
	} {
		if got := terminalEnv(c.own); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
