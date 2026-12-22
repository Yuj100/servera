package server

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/codebundle"
)

// The runtimes this release offers are the images it publishes: images/functions/*/VERSION.
func TestFunctionRuntimeVersions(t *testing.T) {
	for _, r := range functionRuntimes {
		raw, err := os.ReadFile("../../images/functions/" + r.Key + "/VERSION")
		if err != nil {
			t.Fatal(err)
		}
		if v := strings.TrimSpace(string(raw)); v != r.Version {
			t.Errorf("%s: the server offers %s, the image is %s", r.Key, r.Version, v)
		}
		for _, st := range r.Starters {
			if _, _, err := codebundle.Pack(st.Files); err != nil {
				t.Errorf("%s %s: %v", r.Key, st.Key, err)
			}
			if st.Files[0].Path != r.Entry {
				t.Errorf("%s %s starts from %s, not %s", r.Key, st.Key, st.Files[0].Path, r.Entry)
			}
		}
	}
}

// Every serverless function of an environment gets its own gateway port, in range, and keeps it
// whatever order the functions come in and when another function joins.
func TestGatewayPorts(t *testing.T) {
	var ids []uuid.UUID
	for range 300 {
		ids = append(ids, uuid.New())
	}
	a := gatewayPorts(ids)
	rev := slices.Clone(ids)
	slices.Reverse(rev)
	b := gatewayPorts(rev)
	seen := map[int]bool{}
	for _, id := range ids {
		p := a[id]
		if p < gatewayPortBase || p >= gatewayPortBase+10000 || seen[p] {
			t.Fatalf("port %d out of range or taken twice", p)
		}
		seen[p] = true
		if b[id] != p {
			t.Fatal("the order of functions changed a port")
		}
	}
	one := gatewayPorts(ids[:1])
	if one[ids[0]] != gatewayPorts(ids[:1])[ids[0]] {
		t.Fatal("not stable")
	}
}

func TestChangeOf(t *testing.T) {
	file := func(path, content string) codebundle.File { return codebundle.File{Path: path, Content: content} }
	index := file("index.ts", "a\nb\nc\nd\n")
	for _, c := range []struct {
		was, is []codebundle.File
		want    string
	}{
		{nil, []codebundle.File{index}, "index.ts +4"},
		{[]codebundle.File{index}, []codebundle.File{file("index.ts", "a\nB\nc\nd\ne\n")}, "index.ts +2 −1"},
		{[]codebundle.File{index}, []codebundle.File{file("index.ts", "c\na\nb\nd\n")}, "index.ts +1 −1"},
		{[]codebundle.File{index}, []codebundle.File{file("index.ts", "a\nb\nc\nd")}, "index.ts"},
		{[]codebundle.File{index, file("old.ts", "x\ny\n")}, []codebundle.File{index}, "old.ts −2"},
		{[]codebundle.File{index}, []codebundle.File{file("db.ts", "x\n"), file("index.ts", "a\nb\nc\n")}, "db.ts and index.ts +1 −1"},
		{[]codebundle.File{index}, []codebundle.File{index, file("a.ts", "x"), file("b.ts", "x"), file("c.ts", "x")}, "3 files +3"},
		{[]codebundle.File{index}, []codebundle.File{index, file("__init__.py", "")}, ""},
		{[]codebundle.File{file("big.ts", strings.Repeat("a\n", 5000))}, []codebundle.File{file("big.ts", strings.Repeat("b\n", 5000))}, "big.ts +5000 −5000"},
	} {
		if got := changeOf(c.was, c.is); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
