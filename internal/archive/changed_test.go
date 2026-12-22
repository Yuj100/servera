package archive

import (
	"archive/tar"
	"context"
	"testing"
)

func TestWhatChanged(t *testing.T) {
	was := []item{{name: "server.js", body: "1"}, {name: "src/a.js", body: "a"}, {name: "now", link: "src", kind: tar.TypeSymlink}}
	for name, c := range map[string]struct {
		now  []item
		want string
	}{
		"nothing":                {was, ""},
		"another order and mode": {[]item{was[2], was[1], {name: "./server.js", body: "1", mode: 0o755}}, ""},
		"one file":               {[]item{{name: "server.js", body: "2"}, was[1], was[2]}, "server.js changed"},
		"one in a folder":        {[]item{was[0], {name: "src/a.js", body: "b"}, was[2]}, "a.js changed"},
		"a link":                 {[]item{was[0], was[1], {name: "now", link: "lib", kind: tar.TypeSymlink}}, "now changed"},
		"one more":               {append([]item{{name: "b.js"}}, was...), "b.js added"},
		"two more, both empty":   {append([]item{{name: "b.js"}, {name: "c.js"}}, was...), "2 files changed"},
		"one less":               {was[1:], "server.js deleted"},
		"another name":           {[]item{{name: "index.js", body: "1"}, was[1], was[2]}, "2 files changed"},
		"an unprintable name":    {append([]item{{name: "a\nb"}}, was...), "a?b added"},
	} {
		got, err := Changed(context.Background(), open(t, tarOf(t, was...)), open(t, tarOf(t, c.now...)))
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
}

// The dashboard and the CLI send a lone page once more as index.html: whoever changed it changed one file.
func TestAPageThatIsAlsoTheFrontPageChangesOnce(t *testing.T) {
	page := func(body string) []item {
		return []item{{name: "resume.html", body: body}, {name: "index.html", body: body}}
	}
	if got, err := Changed(context.Background(), open(t, tarOf(t, page("1")...)), open(t, tarOf(t, page("2")...))); err != nil || got != "resume.html changed" {
		t.Errorf("%q %v", got, err)
	}
	alike := func(body string) []item {
		return []item{{name: "a/x.json", body: body}, {name: "b/x.json", body: body}}
	}
	if got, err := Changed(context.Background(), open(t, tarOf(t, alike("1")...)), open(t, tarOf(t, alike("2")...))); err != nil || got != "2 files changed" {
		t.Errorf("two files that are alike: %q %v", got, err)
	}
	if _, err := Changed(context.Background(), open(t, []byte("no archive")), open(t, tarOf(t, page("2")...))); err == nil {
		t.Error("what cannot be read has no changes")
	}
}
