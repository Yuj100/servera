package catalog

import (
	"regexp"
	"testing"
)

// What ships must name one file and one image exactly: a branch or a tag would call reviewed what
// somebody pushes later.
func TestExtensionsArePinned(t *testing.T) {
	source := regexp.MustCompile(`^https://github\.com/[^/]+/[^/]+/blob/[0-9a-f]{40}/.+$`)
	sum := regexp.MustCompile(`^[0-9a-f]{64}$`)
	image := regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	seen := map[string]bool{}
	for _, e := range Extensions() {
		if e.ID == "" || e.Name == "" || e.About == "" || e.Version == "" || seen[e.ID] {
			t.Errorf("%+v: id, name, about and version are needed, and the id is its own", e)
		}
		seen[e.ID] = true
		if !source.MatchString(e.Source) || !sum.MatchString(e.SHA256) || !image.MatchString(e.Image) {
			t.Errorf("%s is not pinned: %+v", e.ID, e)
		}
	}
}
