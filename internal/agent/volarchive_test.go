package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestVolumeArchiveRoundTrip(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "uploads", "2026"), 0o750))
	must(os.WriteFile(filepath.Join(src, "uploads", "2026", "a.png"), []byte("png-bytes"), 0o640))
	must(os.WriteFile(filepath.Join(src, "app.db"), bytes.Repeat([]byte("x"), 100_000), 0o600))
	must(os.Symlink("uploads/2026/a.png", filepath.Join(src, "latest.png")))
	var buf, errOut bytes.Buffer
	must(VolumeArchiveMain(src, &buf, &errOut))
	sum, err := parseArchiveSummary("some warning\n" + errOut.String())
	must(err)
	if sum.Files != 2 || sum.Bytes != 100_009 || len(sum.Changed) != 0 {
		t.Fatalf("summary %+v", sum)
	}

	dst := t.TempDir()
	must(os.WriteFile(filepath.Join(dst, "stale.txt"), []byte("old"), 0o600))
	must(VolumeExtractMain(dst, &buf))
	if _, err := os.Stat(filepath.Join(dst, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("the volume was not emptied before the restore")
	}
	got, err := os.ReadFile(filepath.Join(dst, "uploads", "2026", "a.png"))
	if err != nil || string(got) != "png-bytes" {
		t.Fatalf("file %q %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "app.db")); fi == nil || fi.Mode().Perm() != 0o600 || fi.Size() != 100_000 {
		t.Fatalf("app.db %+v", fi)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "uploads")); fi == nil || fi.Mode().Perm() != 0o750 {
		t.Fatalf("directory mode %+v", fi)
	}
	if l, err := os.Readlink(filepath.Join(dst, "latest.png")); err != nil || l != "uploads/2026/a.png" {
		t.Fatalf("symlink %q %v", l, err)
	}
}

// A crafted archive cannot write outside the volume.
func TestVolumeExtractRefusesEscapes(t *testing.T) {
	archive := func(entries ...tar.Header) *bytes.Buffer {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for _, h := range entries {
			h := h
			if h.Typeflag == tar.TypeReg {
				h.Size = 1
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg {
				_, _ = tw.Write([]byte("x"))
			}
		}
		tw.Close()
		gz.Close()
		return &buf
	}
	outside := t.TempDir()
	cases := map[string]*bytes.Buffer{
		"dot-dot":  archive(tar.Header{Name: "../escaped", Typeflag: tar.TypeReg, Mode: 0o644}),
		"absolute": archive(tar.Header{Name: filepath.Join(outside, "escaped"), Typeflag: tar.TypeReg, Mode: 0o644}),
		"device":   archive(tar.Header{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o644}),
	}
	for name, a := range cases {
		dir := t.TempDir()
		if err := VolumeExtractMain(dir, a); err == nil {
			t.Errorf("%s: extracted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped")); err == nil {
		t.Fatal("a file was written outside the volume")
	}
	// A symlink to outside, then a file through it: symlinks are made last, so the file lands in
	// a real directory inside the volume, and the link is only a link.
	dir := t.TempDir()
	err := VolumeExtractMain(dir, archive(
		tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: outside},
		tar.Header{Name: "link/escaped", Typeflag: tar.TypeReg, Mode: 0o644},
	))
	if _, serr := os.Stat(filepath.Join(outside, "escaped")); serr == nil {
		t.Fatal("a file was written through a symlink")
	}
	if err == nil {
		t.Fatal("an archive with a file and a symlink at the same place was extracted")
	}
}

// Restored into a volume that nothing used yet, the folder is whose it was: a program that is not root
// makes no file in root's.
func TestVolumeArchiveKeepsWhoseItIs(t *testing.T) {
	const uid = 1234
	root := os.Geteuid() == 0
	volume := func(mode os.FileMode, owner int) string {
		dir := t.TempDir()
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if root {
			if err := os.Chown(dir, owner, owner); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	is := func(when, dir string, mode os.FileMode, owner uint32) {
		t.Helper()
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if sys := fi.Sys().(*syscall.Stat_t); fi.Mode().Perm() != mode || root && (sys.Uid != owner || sys.Gid != owner) {
			t.Errorf("%s: %o of %d:%d", when, fi.Mode().Perm(), sys.Uid, sys.Gid)
		}
	}
	restore := func(from, to string) {
		t.Helper()
		var buf, errOut bytes.Buffer
		if err := VolumeArchiveMain(from, &buf, &errOut); err != nil {
			t.Fatal(err)
		}
		if err := VolumeExtractMain(to, &buf); err != nil {
			t.Fatal(err)
		}
	}
	mine, fresh := volume(0o700, uid), volume(0o755, 0)
	plant(t, mine, map[string]string{"a": "a"})
	restore(mine, fresh)
	is("into a new volume", fresh, 0o700, uid)

	// What was moved before this was kept is root's by mistake: that does not take a folder from its owner.
	if root {
		restore(volume(0o755, 0), mine)
		is("root's into a program's", mine, 0o700, uid)
	}
}

// tree is every file under dir with what it holds, and every folder.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		raw, err := os.ReadFile(p)
		out[rel] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func plant(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A restore that fails leaves the volume as it was, and one that was broken off while the backup took
// its place is ended by the next.
func TestVolumeExtractKeepsWhatWasThere(t *testing.T) {
	before := map[string]string{"orders.db": "the orders", "uploads/a.png": "a"}
	after := map[string]string{"orders.db": "older orders", "uploads/b.png": strings.Repeat("b", 300_000)}
	src := t.TempDir()
	plant(t, src, after)
	var buf, sum bytes.Buffer
	if err := VolumeArchiveMain(src, &buf, &sum); err != nil {
		t.Fatal(err)
	}
	whole := buf.Bytes()
	damaged := bytes.Clone(whole)
	damaged[len(damaged)-6] ^= 0xff // the checksum at its end
	was, want := func() map[string]string { d := t.TempDir(); plant(t, d, before); return tree(t, d) }(), tree(t, src)
	for name, archive := range map[string][]byte{"empty": nil, "not one": []byte("hello"), "cut early": whole[:40], "cut late": whole[:len(whole)-30], "damaged": damaged} {
		dir := t.TempDir()
		plant(t, dir, before)
		if err := VolumeExtractMain(dir, bytes.NewReader(archive)); err == nil {
			t.Errorf("%s: extracted", name)
		}
		if got := tree(t, dir); !maps.Equal(got, was) {
			t.Errorf("%s: the volume holds %v", name, slices.Sorted(maps.Keys(got)))
		}
	}
	// As a power cut leaves it at each step of the exchange.
	for name, at := range map[string]struct{ here, whole, old, replaced map[string]string }{
		"nothing moved":     {here: before, whole: after},
		"some moved away":   {here: map[string]string{"uploads/a.png": "a"}, whole: after, old: map[string]string{"orders.db": "the orders"}},
		"some put in place": {here: map[string]string{"orders.db": "older orders"}, whole: map[string]string{"uploads/b.png": after["uploads/b.png"]}, replaced: before},
	} {
		dir := t.TempDir()
		for sub, files := range map[string]map[string]string{"": at.here, restoreDir + "/whole": at.whole, restoreDir + "/old": at.old, restoreDir + "/replaced": at.replaced} {
			plant(t, filepath.Join(dir, sub), files)
		}
		if err := settleRestore(dir); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := tree(t, dir); !maps.Equal(got, want) {
			t.Errorf("%s: the volume holds %v", name, slices.Sorted(maps.Keys(got)))
		}
	}
	// What a restore left is not part of the next backup.
	dir := t.TempDir()
	plant(t, dir, after)
	plant(t, filepath.Join(dir, restoreDir, "new"), before)
	buf.Reset()
	if err := VolumeArchiveMain(dir, &buf, &sum); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "backup")
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if need, err := archiveNeeds(file); err != nil || need != (4+8+4+300)<<10 {
		t.Errorf("needs %d (%v)", need, err)
	}
	if err := VolumeExtractMain(dir, &buf); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, dir); !maps.Equal(got, want) {
		t.Errorf("after a restore: %v", slices.Sorted(maps.Keys(got)))
	}
}

func TestDfFree(t *testing.T) {
	if free, ok := dfFree("Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/vda1 61202244 1200 5000 1% /data\n"); !ok || free != 5000<<10 {
		t.Errorf("%d %v", free, ok)
	}
	if _, ok := dfFree("df: /data: can't find mount point"); ok {
		t.Error("read a size out of an error")
	}
}

func TestDumpBinlogPosition(t *testing.T) {
	for stderr, want := range map[string]string{
		"-- CHANGE REPLICATION SOURCE TO SOURCE_LOG_FILE='binlog.000002', SOURCE_LOG_POS=686;\n": "binlog.000002@686",
		"warning\n-- CHANGE MASTER TO MASTER_LOG_FILE='binlog.000014', MASTER_LOG_POS=715;\n":    "binlog.000014@715",
		"": "@0",
	} {
		f, p := dumpBinlogPosition(stderr)
		if got := f + "@" + strconv.FormatInt(p, 10); got != want {
			t.Errorf("%q: got %s, want %s", stderr, got, want)
		}
	}
}
