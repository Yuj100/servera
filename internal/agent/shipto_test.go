package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// What was shipped to one storage is shipped again to the next one, and only then.
func TestShippedWALFollowsToAnotherStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wal archive")
	run := func(to string) {
		t.Helper()
		if out, err := exec.Command("sh", "-c", shipToScript, "sh", dir, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	put := func(names ...string) {
		t.Helper()
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	expect := func(when string, waiting, shipped []string) {
		t.Helper()
		for sub, want := range map[string][]string{".": waiting, ".shipped": shipped} {
			got := []string{}
			entries, err := os.ReadDir(filepath.Join(dir, sub))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Name()[0] != '.' {
					got = append(got, e.Name())
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s holds %v, want %v", when, sub, got, want)
			}
		}
	}
	one, two, three := "000000010000000000000001.gz", "000000010000000000000002", "00000002.history"

	run("a") // the archive does not exist yet
	// Shipped by a version that did not note where: it is not known to be anywhere else.
	put(filepath.Join(".shipped", one), filepath.Join(".shipped", three), two)
	if err := os.Remove(filepath.Join(dir, ".shipped", ".to")); err != nil {
		t.Fatal(err)
	}
	run("a")
	expect("the first note", []string{two}, []string{one, three})
	run("a")
	expect("the same storage", []string{two}, []string{one, three})
	put(three) // archived again meanwhile: the newer one stays
	run("b")
	expect("another storage", []string{one, two, three}, []string{three})
	run("b")
	expect("then nothing more", []string{one, two, three}, []string{three})
}
