package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/plan"
)

// item is one thing to pack.
type item struct {
	name, body, link string
	kind             byte
	mode             int64
}

func tarOf(t testing.TB, items ...item) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for _, i := range items {
		if i.kind == 0 {
			i.kind = tar.TypeReg
		}
		if i.mode == 0 {
			i.mode = 0o644
		}
		h := &tar.Header{Name: i.name, Typeflag: i.kind, Mode: i.mode, Size: int64(len(i.body)), Linkname: i.link, ModTime: time.Now()}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, i.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zipOf(t testing.TB, items ...item) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, i := range items {
		h := &zip.FileHeader{Name: i.name, Method: zip.Deflate, Modified: time.Now()}
		body := i.body
		if i.kind == tar.TypeSymlink {
			h.SetMode(os.ModeSymlink | 0o777)
			body = i.link
		} else if i.mode != 0 {
			h.SetMode(os.FileMode(i.mode))
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func open(t testing.TB, data []byte) *os.File {
	t.Helper()
	name := filepath.Join(t.TempDir(), "folder")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// names writes the clean archive and lists what is in it.
func names(t testing.TB, f *Folder, also map[string]string) (out []string, bodies map[string]string) {
	t.Helper()
	var b bytes.Buffer
	if err := f.Write(context.Background(), &b, also); err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	bodies = map[string]string{}
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if err == io.EOF {
			slices.Sort(out)
			return out, bodies
		}
		if err != nil {
			t.Fatal(err)
		}
		name := h.Name
		if h.Mode&0o111 != 0 && h.Typeflag == tar.TypeReg {
			name += " (runs)"
		}
		if h.Typeflag == tar.TypeSymlink {
			name += " -> " + h.Linkname
		}
		body, _ := io.ReadAll(tr)
		out, bodies[h.Name] = append(out, name), string(body)
	}
}

func left(f *Folder) (out []string) {
	for _, l := range f.Left {
		out = append(out, l.Why+" "+l.Path)
	}
	return out
}

const privateKey = "-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"

func TestWhatStaysAndWhatIsLeft(t *testing.T) {
	items := []item{
		{name: "shop/package.json", body: `{"scripts":{"start":"node ."}}`},
		{name: "shop/index.js", body: "1"},
		{name: "shop/run.sh", body: "#!/bin/sh\n"},
		{name: "shop/tool", body: "x", mode: 0o755},
		{name: "shop/.env", body: "KEY=very-secret\nPORT=3000\n"},
		{name: "shop/.env.example", body: "KEY=\n"},
		{name: "shop/config/server.pem", body: privateKey},
		{name: "shop/config/deploy", body: privateKey},
		{name: "shop/config/key.js", body: "const begin = '" + privateKey + "'"},
		{name: "shop/config/ca.pem", body: "-----BEGIN CERTIFICATE-----\n"},
		{name: "shop/.npmrc", body: "//registry.npmjs.org/:_authToken=npm_abc\n"},
		{name: "shop/node_modules/a/index.js", body: "2"},
		{name: "shop/node_modules/b/index.js", body: "3"},
		{name: "shop/.git/config", body: "4"},
		{name: "shop/crates/x/Cargo.toml", body: "[package]"},
		{name: "shop/crates/x/target/debug/x", body: "5"},
		{name: "shop/docs/target/keep.md", body: "6"},
		{name: "shop/env/pyvenv.cfg", body: "7"},
		{name: "shop/env/lib/a.py", body: "8"},
		{name: "shop/.gitignore", body: "*.log\n/dist/\n!keep.log\n"},
		{name: "shop/a.log", body: "9"},
		{name: "shop/keep.log", body: "10"},
		{name: "shop/dist/app.js", body: "11"},
		{name: "shop/web/dist/app.js", body: "12"},
		{name: "shop/.DS_Store", body: "13"},
		{name: "shop/link", link: "docs/target", kind: tar.TypeSymlink},
		{name: "shop/out", link: "../../etc/passwd", kind: tar.TypeSymlink},
		{name: "shop/up/over", link: "a/../../../x", kind: tar.TypeSymlink},
		{name: "shop/\u202efdp.exe", body: "14"},
	}
	stays := []string{".env.example", ".gitignore", "config/ca.pem", "config/key.js", "crates/x/Cargo.toml", "docs/target/keep.md", "index.js", "keep.log", "link -> docs/target", "package.json", "run.sh (runs)", "tool (runs)", "web/dist/app.js"}
	leaves := []string{"secret .env", "secret .npmrc", "secret config/deploy", "secret config/server.pem", "link out", "link up/over", "name \u202efdp.exe", "ignored a.log", "ignored dist/app.js", "installed env", "installed node_modules", "built crates/x/target", "history .git"}
	for kind, data := range map[string][]byte{"tar": tarOf(t, items...), "zip": zipOf(t, items...)} {
		t.Run(kind, func(t *testing.T) {
			f, err := Read(context.Background(), open(t, data))
			if err != nil {
				t.Fatal(err)
			}
			if f.Name != "shop" {
				t.Errorf("its name is %q", f.Name)
			}
			if got, _ := names(t, f, nil); !slices.Equal(got, stays) {
				t.Errorf("stays\n%s\nshould be\n%s", strings.Join(got, "\n"), strings.Join(stays, "\n"))
			}
			if got := left(f); !slices.Equal(got, leaves) {
				t.Errorf("left behind\n%s\nshould be\n%s", strings.Join(got, "\n"), strings.Join(leaves, "\n"))
			}
			for _, l := range f.Left {
				if l.Path == "node_modules" && l.Files != 2 {
					t.Errorf("node_modules had 2 files, not %d", l.Files)
				}
			}
			if env := f.Tree.Text(".env"); env != "KEY=[kept]\nPORT=3000\n" {
				t.Errorf("of the .env stays %q", env)
			}
		})
	}
}

// A client that has already taken the values out sends the names: nothing was left on the server.
func TestNamesOfAnEnvFileAreNoSecret(t *testing.T) {
	f, err := Read(context.Background(), open(t, tarOf(t, item{name: "index.html"}, item{name: ".env", body: plan.NamesOnly("KEY=secret\nURL=http://localhost:3000\n")})))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Left) != 0 {
		t.Errorf("left behind: %v", left(f))
	}
	if got, _ := names(t, f, nil); !slices.Equal(got, []string{"index.html"}) {
		t.Errorf("the archive has %v", got)
	}
}

func TestUnwrap(t *testing.T) {
	for _, c := range []struct {
		names []string
		name  string
		first string
	}{
		{[]string{"a.txt"}, "", "a.txt"},
		{[]string{"shop-main/package.json", "shop-main/src/a.js"}, "shop-main", "package.json"},
		{[]string{"Projects/shop/package.json"}, "shop", "package.json"},
		{[]string{"dist/index.html"}, "", "index.html"},
		{[]string{"apps/web/package.json", "apps/api/package.json"}, "", "api/package.json"},
		{[]string{"shop/package.json", "README.md"}, "", "README.md"},
		{[]string{"shop/node_modules/x.js", "shop/a.js", "__MACOSX/shop/._a.js"}, "shop", "a.js"},
	} {
		var items []item
		for _, n := range c.names {
			items = append(items, item{name: n, body: "x"})
		}
		f, err := Read(context.Background(), open(t, zipOf(t, items...)))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := names(t, f, nil)
		if f.Name != c.name || got[0] != c.first {
			t.Errorf("%v: called %q and begins with %s, should be %q and %s", c.names, f.Name, got[0], c.name, c.first)
		}
	}
}

func TestThePageIsAlsoTheFrontPage(t *testing.T) {
	f, err := Read(context.Background(), open(t, tarOf(t, item{name: "me/resume.html", body: "<h1>Me</h1>"})))
	if err != nil {
		t.Fatal(err)
	}
	got, bodies := names(t, f, map[string]string{"index.html": "resume.html"})
	if !slices.Equal(got, []string{"index.html", "resume.html"}) || bodies["index.html"] != "<h1>Me</h1>" {
		t.Errorf("the archive has %v", bodies)
	}
}

func TestHostileArchivesAreRefused(t *testing.T) {
	big := strings.Repeat("0", 80<<20)
	overlap := zipOf(t, item{name: "a", body: strings.Repeat("a", 4096)})
	for name, c := range map[string]struct {
		data []byte
		says string
	}{
		"empty":              {nil, "it is empty"},
		"not an archive":     {[]byte("hello there"), "as a .zip or a .tar.gz"},
		"cut off":            {tarOf(t, item{name: "a", body: strings.Repeat("abc", 9000)})[:60], "damaged or incomplete"},
		"cut off zip":        {zipOf(t, item{name: "a", body: "abc"})[:40], "damaged or incomplete"},
		"leads out":          {tarOf(t, item{name: "../../etc/cron.d/x"}), "is not inside the folder"},
		"leads out later":    {tarOf(t, item{name: "a/b/../../../x"}), "is not inside the folder"},
		"whole path":         {tarOf(t, item{name: "/etc/passwd"}), "is not inside the folder"},
		"windows path":       {zipOf(t, item{name: `C:\Windows\x`}), "is not inside the folder"},
		"windows way out":    {zipOf(t, item{name: `..\..\x`}), "is not inside the folder"},
		"zip leads out":      {zipOf(t, item{name: "../x"}), "is not inside the folder"},
		"device":             {tarOf(t, item{name: "null", kind: tar.TypeChar}), "a device or a pipe"},
		"pipe":               {tarOf(t, item{name: "p", kind: tar.TypeFifo}), "a device or a pipe"},
		"below a link":       {tarOf(t, item{name: "l", link: "/etc", kind: tar.TypeSymlink}, item{name: "l/passwd", body: "x"}), "lies below a link"},
		"below a link first": {tarOf(t, item{name: "l/passwd", body: "x"}, item{name: "l", link: "/etc", kind: tar.TypeSymlink}), "lies below a link"},
		"twice":              {tarOf(t, item{name: "a", body: "1"}, item{name: "./a", body: "2"}), "two files called a"},
		"file and folder":    {tarOf(t, item{name: "a", body: "1"}, item{name: "a/b", body: "2"}), "a file and a folder"},
		"too deep":           {tarOf(t, item{name: strings.Repeat("d/", 40) + "x"}, item{name: "y"}), "folders deep"},
		"endlessly deep":     {tarOf(t, item{name: strings.Repeat("d/", 100_000) + "x"}, item{name: strings.Repeat("e/", 100_000) + "x"}), "is longer than"},
		"deep, left behind":  {tarOf(t, item{name: "node_modules/" + strings.Repeat("d/", 200) + "x"}), "folders deep"},
		"endless name":       {tarOf(t, item{name: strings.Repeat("n", 1_000_000)}), "is longer than"},
		"endless .gitignore": {tarOf(t, item{name: ".gitignore", body: strings.Repeat("a?\n", 6000)}, item{name: "y"}), ".gitignore files have more than"},
		"large .gitignore":   {tarOf(t, item{name: ".gitignore", body: strings.Repeat("a?\n", 300_000)}, item{name: "y"}), ".gitignore files have more than"},
		"bomb":               {tarOf(t, item{name: "a", body: big}), "more than it can be"},
		"zip bomb":           {zipOf(t, item{name: "a", body: big}), "more than it can be"},
		"password":           {flag(overlap), "it has a password"},
	} {
		t.Run(name, func(t *testing.T) {
			at := time.Now()
			_, err := Read(context.Background(), open(t, c.data))
			if took := time.Since(at); took > 10*time.Second {
				t.Errorf("it took %s", took)
			}
			if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("says %v, should say %q", err, c.says)
			}
		})
	}
}

// flag marks the files of a zip as encrypted, in both places a zip says so.
func flag(data []byte) []byte {
	data = bytes.Clone(data)
	for _, sig := range []struct {
		mark string
		at   int
	}{{"PK\x03\x04", 6}, {"PK\x01\x02", 8}} {
		if i := bytes.Index(data, []byte(sig.mark)); i >= 0 {
			data[i+sig.at] |= 1
		}
	}
	return data
}

// A zip whose list names the same bytes many times is small and unpacks to anything.
func TestOverlappingZipIsRefused(t *testing.T) {
	data := zipOf(t, item{name: "a", body: strings.Repeat("a", 1<<16)})
	at := bytes.Index(data, []byte("PK\x01\x02"))
	end := bytes.Index(data, []byte("PK\x05\x06"))
	record := data[at:end]
	var out bytes.Buffer
	out.Write(data[:at])
	const n = 200
	for i := range n {
		r := bytes.Clone(record)
		r[46] = byte('A' + i%26) // names of one letter: some repeat, which is as bad
		out.Write(r)
	}
	tail := bytes.Clone(data[end:])
	tail[8], tail[10] = n, n
	size := n * len(record)
	tail[12], tail[13], tail[14] = byte(size), byte(size>>8), byte(size>>16)
	out.Write(tail)
	if _, err := Read(context.Background(), open(t, out.Bytes())); !errors.Is(err, ErrRefused) {
		t.Errorf("says %v", err)
	}
}

func TestSizeInAZipMayNotLie(t *testing.T) {
	data := zipOf(t, item{name: "package.json", body: `{"name":"a"}` + strings.Repeat(" ", 200)})
	at := bytes.Index(data, []byte("PK\x01\x02"))
	data[at+24], data[at+25] = 5, 0 // says that it is 5 bytes long
	if _, err := Read(context.Background(), open(t, data)); !errors.Is(err, ErrRefused) {
		t.Errorf("says %v", err)
	}
}

func TestManyThingsLeftAreCounted(t *testing.T) {
	items := []item{{name: ".gitignore", body: "*.tmp\n"}}
	for i := range 250 {
		items = append(items, item{name: strings.Repeat("a", i+1) + ".tmp"})
	}
	f, err := Read(context.Background(), open(t, tarOf(t, items...)))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, l := range f.Left {
		total += max(l.Files, 1)
	}
	if len(f.Left) != maxListed+1 || total != 250 {
		t.Errorf("%d things listed for %d files", len(f.Left), total)
	}
}

// Sixty thousand pictures in the folders of a shop, and the .gitignore of a large project.
func TestManyFilesAndManyIgnoreLines(t *testing.T) {
	var lines strings.Builder
	for i := range 150 {
		fmt.Fprintf(&lines, "folder-%d/\n*.end%d\n", i, i)
	}
	items := []item{{name: ".gitignore", body: lines.String()}}
	for i := range 60_000 {
		items = append(items, item{name: fmt.Sprintf("public/products/%d/large/%d.jpg", i%300, i)})
	}
	file := open(t, tarOf(t, items...))
	at := time.Now()
	f, err := Read(context.Background(), file)
	if err != nil || len(f.keep) != 60_001 {
		t.Fatalf("%v, %d files", err, len(f.keep))
	}
	if took := time.Since(at); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
	stop, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Read(stop, file); !errors.Is(err, context.Canceled) {
		t.Errorf("a reader that is told to stop says %v", err)
	}
}

func TestInside(t *testing.T) {
	for link, want := range map[string]bool{
		"b": true, "../b": true, "./b": true, "x/y": true, "../../b": false, "/etc": false, "": false, "a/../b": false, `..\b`: false, "..": true, "C:/x": false,
	} {
		if got := inside("dir/name", link); got != want {
			t.Errorf("dir/name -> %s: %v", link, got)
		}
	}
}

// Whatever is sent: no crash, and nothing in the clean archive that leads out of the folder, is no
// file, or is a secret.
func FuzzRead(f *testing.F) {
	f.Add(tarOf(f, item{name: "a/package.json", body: "{}"}, item{name: "a/.env", body: "K=v"}, item{name: "a/l", link: "package.json", kind: tar.TypeSymlink}))
	f.Add(zipOf(f, item{name: "a/package.json", body: "{}"}, item{name: "a/id_rsa", body: privateKey}, item{name: "a/l", link: "../x", kind: tar.TypeSymlink}))
	f.Add(tarOf(f, item{name: "../x"}))
	f.Add([]byte("PK\x05\x06" + strings.Repeat("\x00", 18)))
	f.Fuzz(func(t *testing.T, data []byte) {
		folder, err := Read(context.Background(), open(t, data))
		if err != nil {
			return
		}
		plan.Make("x", folder.Tree, plan.Options{})
		var b bytes.Buffer
		if err := folder.Write(context.Background(), &b, nil); err != nil {
			if errors.Is(err, ErrRefused) {
				return
			}
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(&b)
		if err != nil {
			t.Fatal(err)
		}
		for tr := tar.NewReader(zr); ; {
			h, err := tr.Next()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Name == "" || strings.HasPrefix(h.Name, "/") || slices.Contains(strings.Split(h.Name, "/"), "..") || strings.Contains(h.Name, `\`) {
				t.Errorf("%q leads out", h.Name)
			}
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeSymlink {
				t.Errorf("%q is no file", h.Name)
			}
			if h.Typeflag == tar.TypeSymlink && !inside(h.Name, h.Linkname) {
				t.Errorf("%q leads to %q", h.Name, h.Linkname)
			}
			if w := plan.FileLeft(h.Name); w != "" {
				t.Errorf("%q should have stayed (%s)", h.Name, w)
			}
		}
	})
}
