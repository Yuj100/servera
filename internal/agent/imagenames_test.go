package agent

import (
	"archive/tar"
	"bytes"
	"strings"
	"testing"
)

type tarEntry struct {
	name, content string
	link          string // a symbolic link to there
}

func tarOf(t *testing.T, entries ...tarEntry) *bytes.Reader {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.content)), Typeflag: tar.TypeReg}
		if e.link != "" {
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b.Bytes())
}

// Docker takes every name an archive has: a copied image brings its own and no other.
func TestCopiedImageBringsOnlyItsOwnName(t *testing.T) {
	const own, agent = "servera/a:b", "ghcr.io/servera-build/servera-agent:v1"
	tags := func(names ...string) string {
		return `[{"Config":"blobs/sha256/c","RepoTags":["` + strings.Join(names, `","`) + `"],"Layers":[]}]`
	}
	index := func(annotations string) string {
		return `{"schemaVersion":2,"manifests":[{"digest":"sha256:d","annotations":{` + annotations + `}}]}`
	}
	good := tarEntry{name: "manifest.json", content: tags(own)}
	layer := tarEntry{name: "blobs/sha256/c", content: strings.Repeat("x", 2000)}
	for name, c := range map[string]struct {
		archive []tarEntry
		says    string // "" for one that is loaded
	}{
		"as docker save writes it":        {[]tarEntry{layer, {name: "index.json", content: index(`"io.containerd.image.name":"docker.io/servera/a:b","org.opencontainers.image.ref.name":"b"`)}, good}, ""},
		"without an OCI layout":           {[]tarEntry{layer, good}, ""},
		"a second tag":                    {[]tarEntry{{name: "manifest.json", content: tags(own, agent)}}, agent},
		"another service's build":         {[]tarEntry{{name: "manifest.json", content: tags("servera/c:d")}}, "servera/c:d"},
		"a name for containerd's store":   {[]tarEntry{good, {name: "index.json", content: index(`"io.containerd.image.name":"` + agent + `"`)}}, agent},
		"a name where the tag belongs":    {[]tarEntry{good, {name: "index.json", content: index(`"org.opencontainers.image.ref.name":"` + agent + `"`)}}, agent},
		"a second list":                   {[]tarEntry{good, {name: "./manifest.json", content: tags(agent)}}, agent},
		"a list through a linked folder":  {[]tarEntry{good, {name: "d", link: "."}, {name: "d/manifest.json", content: tags(agent)}}, agent},
		"a list that is a link":           {[]tarEntry{good, {name: "manifest.json", link: "blobs/sha256/c"}}, "not a plain file"},
		"no name":                         {[]tarEntry{{name: "manifest.json", content: `[{"RepoTags":null}]`}}, "no name"},
		"an older kind of list":           {[]tarEntry{{name: "repositories", content: `{"servera/a":{"b":"c"}}`}}, "no name"},
		"only a name for the other store": {[]tarEntry{{name: "index.json", content: index(`"io.containerd.image.name":"docker.io/servera/a:b"`)}}, "no name"},
		"not a list":                      {[]tarEntry{{name: "manifest.json", content: "{"}}, "manifest.json"},
	} {
		err := onlyNamed(tarOf(t, c.archive...), own)
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}
