package archive

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
)

// Changed says in a few words what is different in one archive from another: "server.js changed",
// "3 files changed". It is empty when nothing is.
func Changed(ctx context.Context, was, now *os.File) (string, error) {
	before, _, err := sums(ctx, was)
	if err != nil {
		return "", err
	}
	after, names, err := sums(ctx, now)
	if err != nil {
		return "", err
	}
	type change struct{ from, to [sha256.Size]byte }
	seen := map[change]bool{}
	count, one := 0, ""
	note := func(name, what string) { count, one = count+1, show(path.Base(name))+" "+what }
	for _, name := range names {
		c := change{to: after[name]}
		var had bool
		c.from, had = before[name]
		switch {
		case !had:
			note(name, "added")
		case c.from != c.to:
			// A page that is also the front page (Folder.Write) is one file to whoever changed it.
			if name == "index.html" && seen[c] {
				continue
			}
			seen[c] = true
			note(name, "changed")
		}
	}
	for name := range before {
		if _, still := after[name]; !still {
			note(name, "deleted")
		}
	}
	if count > 1 {
		return fmt.Sprintf("%d files changed", count), nil
	}
	return one, nil
}

// sums are the files of an archive with a sum of what is in each, and their names in its order.
func sums(ctx context.Context, file *os.File) (map[string][sha256.Size]byte, []string, error) {
	out, names, held := map[string][sha256.Size]byte{}, []string{}, 0
	err := walk(ctx, file, func(e entry, body io.Reader) error {
		if e.kind != tar.TypeReg && e.kind != tar.TypeSymlink && e.kind != tar.TypeLink {
			return nil
		}
		name, err := clean(e.path)
		if err != nil {
			return err
		}
		if held += len(name); held > maxNames || len(names) >= maxFiles {
			return refuse("it has too many files")
		}
		h := sha256.New()
		// Not whether it can be run: a browser does not know, and the next version may come from a terminal.
		fmt.Fprintf(h, "%c %q\n", e.kind, e.link)
		if _, err := io.Copy(h, body); err != nil {
			return err
		}
		if _, twice := out[name]; !twice {
			names = append(names, name)
		}
		out[name] = [sha256.Size]byte(h.Sum(nil))
		return nil
	})
	return out, names, err
}
