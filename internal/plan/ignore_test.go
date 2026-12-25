package plan

import (
	"slices"
	"testing"
)

// Git on a Mac and on Windows would never have shown these, so the person counts on them staying.
func TestIgnoreInAnyCase(t *testing.T) {
	all := []string{"secrets.json", "Secrets.json", "a/key.pem", "dump-1.SQL", "xA", "readme.md", "web/private/a", "README.md", "xa", "a/secrets.json", "my-secrets.json", "private"}
	for _, c := range []struct {
		anyCase bool
		want    []string
	}{{true, all[:7]}, {false, []string{"Secrets.json", "xA", "readme.md"}}} {
		ig := Ignore{AnyCase: c.anyCase}
		ig.Add(".gitignore", "/Secrets.json\nPrivate/\n*.PEM\nDump-?.sql\nx[!a]\n*.md\n!README.md\n")
		var got []string
		for _, p := range all {
			if ig.Leaves(p) {
				got = append(got, p)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("any case %v: %q, want %q", c.anyCase, got, c.want)
		}
	}
}
