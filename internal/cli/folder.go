package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	planner "github.com/servera-build/servera/internal/plan"
	"github.com/servera-build/servera/internal/words"
)

// folder is a directory packed by the planner's rules, as the dashboard packs a dropped one (ADR
// 0106): what is installed, built, ignored or secret stays here, and of an .env only the names go.
type folder struct {
	name    string
	archive []byte
	files   int
	left    []planner.Left
	env     map[string]map[string]string // the values of its .env files, by directory
	read    []planner.File               // what a plan made here reads
}

// The most a folder may hold; the server and the dashboard have the same numbers.
const (
	mostFiles = 100_000
	mostBytes = int64(2) << 30
	mostDepth = 32
)

// packFolder reads dir and packs what an app is made of.
func packFolder(dir string) (*folder, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(abs); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := &folderWriter{f: &folder{name: filepath.Base(abs), env: map[string]map[string]string{}}, tar: tar.NewWriter(gz), ignore: planner.Ignore{AnyCase: runtime.GOOS != "linux"},
		weight: map[string]int64{}, count: map[string]int{}, rank: map[string]int{}}
	if err := w.walk(abs, "", 0); err != nil {
		return nil, err
	}
	if err := errors.Join(w.tar.Close(), gz.Close()); err != nil {
		return nil, err
	}
	w.f.archive = buf.Bytes()
	return w.f, nil
}

type folderWriter struct {
	f      *folder
	tar    *tar.Writer
	ignore planner.Ignore
	bytes  int64
	weight map[string]int64 // by the folder right inside
	count  map[string]int
	rank   map[string]int // which .env a value came from
}

func (w *folderWriter) leave(p, why string) {
	if why != planner.WhyJunk {
		w.f.left = append(w.f.left, planner.Left{Path: p, Why: why})
	}
}

func (w *folderWriter) walk(abs, at string, depth int) error {
	if depth > mostDepth {
		return fmt.Errorf("there are folders within folders more than %d deep in %s", mostDepth, strings.SplitN(at, "/", 2)[0])
	}
	inside, err := os.ReadDir(abs)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range inside {
		if !e.IsDir() {
			names = append(names, e.Name())
			if why := planner.Holds(e.Name()); why != "" && at != "" {
				w.leave(at+"/", why)
				return nil
			}
		}
	}
	for _, name := range []string{".gitignore", ".serveraignore"} {
		if slices.Contains(names, name) {
			if raw, err := os.ReadFile(filepath.Join(abs, name)); err == nil {
				w.ignore.Add(path.Join(at, name), string(raw))
			}
		}
	}
	for _, e := range inside {
		p := path.Join(at, norm.NFC.String(e.Name()))
		full := filepath.Join(abs, e.Name())
		if e.IsDir() {
			why := planner.FolderLeft(p)
			if why == "" {
				why = planner.BesideLeft(p, names)
			}
			if why == "" && w.ignore.Has(p, true) {
				why = planner.WhyIgnored
			}
			if why != "" {
				w.leave(p+"/", why)
			} else if err := w.walk(full, p, depth+1); err != nil {
				return err
			}
			continue
		}
		if err := w.file(full, p, at, e); err != nil {
			return err
		}
	}
	return nil
}

func (w *folderWriter) file(full, p, at string, e fs.DirEntry) error {
	info, err := e.Info()
	if err != nil {
		return nil // it went away while the folder was read
	}
	link := info.Mode()&fs.ModeSymlink != 0
	if !link && !info.Mode().IsRegular() {
		return nil // a socket, a pipe
	}
	why := planner.FileLeft(p)
	small := !link && info.Size() <= 1<<20
	var data []byte
	if small && (planner.IsEnv(p) || path.Base(p) == "master.key" || planner.MayHoldKey(p) || planner.Reads(p, info.Size())) && why != planner.WhyJunk {
		if data, err = os.ReadFile(full); err != nil {
			return err
		}
	}
	switch {
	case data != nil && planner.IsEnv(p):
		for name, value := range planner.EnvValues(string(data)) {
			w.keep(at, path.Base(p), name, value)
		}
		// Its names go with the folder, so that the plan knows them; its values stay.
		if err := w.write(full, p, info, []byte(planner.NamesOnly(string(data))), ""); err != nil {
			return err
		}
	case data != nil && path.Base(p) == "master.key":
		w.keep(strings.TrimSuffix(strings.TrimSuffix(at, "config"), "/"), ".env", "RAILS_MASTER_KEY", strings.TrimSpace(string(data)))
	}
	switch {
	case why != "":
	case w.ignore.Has(p, false):
		why = planner.WhyIgnored
	case data != nil && planner.MayHoldKey(p) && planner.HoldsKey(data):
		why = planner.WhySecret
	case small:
		begins := data
		if begins == nil {
			if begins, err = head(full); err != nil {
				return err
			}
		}
		if planner.StartsAsKey(begins) {
			why = planner.WhySecret
		}
	}
	if why != "" {
		w.leave(p, why)
		return nil
	}
	if link {
		to, err := os.Readlink(full)
		if err != nil {
			return nil
		}
		return w.write(full, p, info, nil, filepath.ToSlash(to))
	}
	return w.write(full, p, info, data, "")
}

// head is how a file begins.
func head(full string) ([]byte, error) {
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, planner.KeyStart))
}

// write puts one file in the archive; without data it is read from the disk.
func (w *folderWriter) write(full, p string, info fs.FileInfo, data []byte, link string) error {
	size := info.Size()
	if data != nil {
		size = int64(len(data))
	}
	h := &tar.Header{Name: p, Typeflag: tar.TypeReg, Size: size, Mode: 0o644, ModTime: info.ModTime()}
	if info.Mode()&0o111 != 0 {
		h.Mode = 0o755
	}
	if link != "" {
		h.Typeflag, h.Linkname, h.Size, size = tar.TypeSymlink, link, 0, 0
	}
	if err := w.weigh(p, size); err != nil {
		return err
	}
	if err := w.tar.WriteHeader(h); err != nil {
		return err
	}
	w.f.files++
	w.f.read = append(w.f.read, planner.File{Path: p, Size: size, Data: data})
	switch {
	case link != "":
		return nil
	case data != nil:
		_, err := w.tar.Write(data)
		return err
	}
	from, err := os.Open(full)
	if err != nil {
		return err
	}
	defer from.Close()
	// Exactly as much as the header says: a log that grows meanwhile is cut, one that shrank is an error.
	if _, err := io.CopyN(w.tar, from, size); err != nil {
		return fmt.Errorf("%s changed while it was read: try again", p)
	}
	return nil
}

// weigh counts a file, and gives up when there is more than an app is made of.
func (w *folderWriter) weigh(p string, size int64) error {
	part, _, inside := strings.Cut(p, "/")
	if !inside {
		part = ""
	}
	w.bytes += size
	w.weight[part] += size
	w.count[part]++
	var most, heaviest string
	switch {
	case w.bytes > mostBytes:
		most = words.Bytes(float64(mostBytes))
		for name, n := range w.weight {
			if heaviest == "" || n > w.weight[heaviest] {
				heaviest = name
			}
		}
	case w.f.files > mostFiles:
		most = "100,000 files"
		for name, n := range w.count {
			if heaviest == "" || n > w.count[heaviest] {
				heaviest = name
			}
		}
	default:
		return nil
	}
	if heaviest != "" {
		heaviest = ", most of it in " + heaviest
	}
	return fmt.Errorf("this folder holds more than %s%s: go to the folder of the app itself, or name what it does not need in a .gitignore", most, heaviest)
}

// envRank: what a later one says goes before; .env.test and .env.development are not for a server.
var envRank = []string{".env", ".env.production", ".env.local", ".env.production.local"}

func (w *folderWriter) keep(at, file, name, value string) {
	rank := slices.Index(envRank, strings.ToLower(file))
	if rank < 0 || value == "" {
		return
	}
	key := at + "\n" + name
	if was, ok := w.rank[key]; ok && was > rank {
		return
	}
	w.rank[key] = rank
	if w.f.env[at] == nil {
		w.f.env[at] = map[string]string{}
	}
	w.f.env[at][name] = value
}

// value is what the folder's own .env says of a variable: the app's directory first, then those
// around it.
func (f *folder) value(p *planner.Plan, v planner.Variable) string {
	dirs := []string{}
	for _, name := range v.Apps {
		for _, a := range p.Apps {
			if a.Name == name {
				dirs = append(dirs, a.Dir)
			}
		}
	}
	if len(dirs) == 0 {
		dirs = []string{""}
	}
	for _, dir := range dirs {
		for {
			if s := f.env[dir][v.Name]; s != "" {
				return s
			}
			if dir == "" {
				break
			}
			if dir = path.Dir(dir); dir == "." {
				dir = ""
			}
		}
	}
	return ""
}

// secrets names the files with secrets that stayed here; an .env whose values are used is not one.
func (f *folder) secrets(used bool) (out []string) {
	for _, l := range f.left {
		if l.Why == planner.WhySecret && (!used || !planner.IsEnv(l.Path)) {
			out = append(out, l.Path)
		}
	}
	return out
}
