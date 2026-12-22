// Package archive reads a folder that somebody packed, a tar.gz or a zip, and writes it again as
// only what a build needs (ADR 0106). Nothing in it is trusted and nothing is ever unpacked: a first
// pass reads names, sizes and the few files that say what the folder is, and a second one copies the
// files that stay into a new archive.
package archive

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/servera-build/servera/internal/plan"
)

// ErrRefused wraps what is wrong with an archive itself, in words for the person who sent it.
var ErrRefused = errors.New("this archive cannot be used")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, a...))
}

// Limits of what is read. MaxPacked is for whoever receives the archive.
const (
	MaxPacked   = 1 << 30
	maxKept     = 2 << 30 // unpacked, of what stays
	maxRead     = 6 << 30 // unpacked, with what is left behind
	maxFiles    = 100_000
	maxEntries  = 1_000_000 // node_modules counts here, and nowhere else
	maxDepth    = 32        // folders in each other, of what stays
	maxDeep     = 128       // and of what is left behind: node_modules in node_modules
	maxName     = 1024
	maxNames    = 128 << 20 // all names and links together, which are held in memory
	maxRules    = 5000      // lines of all its .gitignore files
	maxRatio    = 200       // how many bytes one may become
	freeRatio   = 64 << 20  // below which nobody asks
	maxZipIndex = 32 << 20
	maxListed   = 100 // things left behind for one reason that are listed one by one
)

// entry is one thing in an archive.
type entry struct {
	path string
	kind byte // tar's: TypeReg, TypeDir, TypeSymlink, TypeLink
	link string
	size int64
	exec bool
	time time.Time
}

// Folder is what an archive holds.
type Folder struct {
	// Name is the folder everything lay in, when there was one around it.
	Name string
	Tree *plan.Tree
	Left []plan.Left

	file   *os.File
	wrap   string // the folder around everything, with its slash
	around int    // how many such folders there may be, one in the other
	keep   map[string]entry
	Bytes  int64
}

// Read looks at an archive. The file is read twice and stays the caller's; it must not change
// between Read and Write.
func Read(ctx context.Context, file *os.File) (*Folder, error) { return read(ctx, file, maxDepth) }

// ReadRepository looks at a repository as its host packs it: in one folder, and what lies in that
// folder is the repository, however little it is.
func ReadRepository(ctx context.Context, file *os.File) (*Folder, error) { return read(ctx, file, 1) }

func read(ctx context.Context, file *os.File, around int) (*Folder, error) {
	f := &Folder{file: file, around: around, keep: map[string]entry{}}
	r := &reader{ctx: ctx, seen: map[string]entry{}, data: map[string][]byte{}}
	if err := walk(ctx, file, r.visit); err != nil {
		return nil, err
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	return f, r.settle(f)
}

type reader struct {
	ctx     context.Context
	seen    map[string]entry
	order   []string
	data    map[string][]byte
	held    int
	names   int
	keys    map[string]bool // files that hold a private key
	badName map[string]int
	hard    []string
	left    map[string]*plan.Left
	reasons map[string]int
}

// visit takes one entry of the first pass.
func (r *reader) visit(e entry, body io.Reader) error {
	name, err := clean(e.path)
	if err != nil {
		return err
	}
	if name == "" {
		return nil
	}
	if len(r.seen) >= maxEntries {
		return refuse("it has more than %d files", maxEntries)
	}
	old, twice := r.seen[name]
	if twice && (old.kind != tar.TypeDir || e.kind != tar.TypeDir) {
		return refuse("it has two files called %s", show(name))
	}
	switch e.kind {
	case tar.TypeReg, tar.TypeDir, tar.TypeSymlink, tar.TypeLink:
	default:
		return refuse("%s is a device or a pipe, not a file", show(name))
	}
	if len(e.link) > maxName {
		e.link = "" // leads nowhere: it stays behind
	}
	if r.names += len(name) + len(e.link); r.names > maxNames {
		return refuse("the names of its files are too long")
	}
	e.path = name
	r.seen[name] = e
	if !twice {
		r.order = append(r.order, name)
	}
	if e.kind != tar.TypeReg {
		return nil
	}
	if e.size > 1<<20 { // no key, and nothing the planner reads
		return nil
	}
	want, private := plan.Reads(name, e.size), plan.MayHoldKey(name)
	data, err := io.ReadAll(io.LimitReader(body, plan.KeyStart))
	if err != nil {
		return err
	}
	key := plan.StartsAsKey(data)
	if !key && (want || private) {
		rest, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		data = append(data, rest...)
		key = private && plan.HoldsKey(data)
	}
	if key {
		if r.keys == nil {
			r.keys = map[string]bool{}
		}
		r.keys[name] = true
		return nil
	}
	if want && utf8.Valid(data) && !bytes.ContainsRune(data, 0) && r.held+len(data) <= plan.MaxReadAll {
		r.held += len(data)
		r.data[name] = data
	}
	return nil
}

// clean makes a name of an archive the path of a file in a folder. A name that leads out of the
// folder is no mistake of a packing program: the whole archive is refused.
func clean(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", refuse("a name in it is broken")
	}
	slashed := strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(slashed, "/") || drive.MatchString(slashed) {
		return "", refuse("%s is not inside the folder", show(name))
	}
	if slices.Contains(strings.Split(slashed, "/"), "..") {
		return "", refuse("%s is not inside the folder", show(name))
	}
	slashed = path.Clean(slashed)
	if slashed == "." {
		return "", nil
	}
	if len(slashed) > maxName {
		return "", refuse("the name of %s is longer than %d characters", show(slashed), maxName)
	}
	if strings.Count(slashed, "/") > maxDeep {
		return "", refuse("%s is more than %d folders deep", show(slashed), maxDeep)
	}
	return slashed, nil
}

var drive = regexp.MustCompile(`^[A-Za-z]:`)

// show is a name as it may be printed.
func show(name string) string {
	name = strings.Map(func(c rune) rune {
		if !unicode.IsPrint(c) || c == utf8.RuneError {
			return '?'
		}
		return c
	}, name)
	if r := []rune(name); len(r) > 80 {
		return string(r[:40]) + "…" + string(r[len(r)-39:])
	}
	return name
}

// readable reports whether a name can be written into a build and read on a screen: no control
// characters, none that turn the direction of the text, none that is no text.
func readable(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if len(part) > 255 {
			return false
		}
	}
	return !strings.ContainsFunc(name, func(c rune) bool {
		return unicode.IsControl(c) || unicode.Is(unicode.Bidi_Control, c) || c == 0x200b || c == 0xfeff
	})
}

// check refuses an archive whose names contradict each other: a file that is also a folder, or a
// file below a link, where it would be written to wherever the link leads.
func (r *reader) check() error {
	fine := map[string]bool{}
	for _, name := range r.order {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		for dir := path.Dir(name); dir != "." && !fine[dir]; dir = path.Dir(dir) {
			fine[dir] = true
			above, ok := r.seen[dir]
			if !ok {
				continue
			}
			switch above.kind {
			case tar.TypeDir:
			case tar.TypeSymlink, tar.TypeLink:
				return refuse("%s lies below a link", show(name))
			default:
				return refuse("%s is a file and a folder", show(dir))
			}
		}
	}
	return nil
}

// settle decides what stays and what is left behind.
func (r *reader) settle(f *Folder) error {
	r.left, r.reasons = map[string]*plan.Left{}, map[string]int{}
	files := map[string][]string{} // names of the files in each folder
	for _, name := range r.order {
		if r.seen[name].kind != tar.TypeDir {
			files[parent(name)] = append(files[parent(name)], path.Base(name))
		}
	}
	// Folders first: what is in one that stays behind is not looked at.
	gone := map[string]string{"": ""}
	var why func(dir string) string // the topmost folder that stays behind, "" for none
	reason := map[string]string{}
	why = func(dir string) string {
		if top, ok := gone[dir]; ok {
			return top
		}
		top := why(parent(dir))
		if top == "" {
			w := plan.FolderLeft(dir)
			if w == "" {
				w = plan.BesideLeft(dir, files[parent(dir)])
			}
			for _, n := range files[dir] {
				if w == "" {
					w = plan.Holds(n)
				}
			}
			if w != "" {
				top, reason[dir] = dir, w
			}
		}
		gone[dir] = top
		return top
	}
	var stay []string
	for _, name := range r.order {
		e := r.seen[name]
		if e.kind == tar.TypeDir {
			continue
		}
		if top := why(parent(name)); top != "" {
			r.leave(top, reason[top], true)
			continue
		}
		stay = append(stay, name)
	}
	// The ignore files that travel, the outer ones first.
	var ignore plan.Ignore
	var lists []string
	for _, name := range stay {
		if base := path.Base(name); (base == ".gitignore" || base == ".serveraignore") && r.seen[name].kind == tar.TypeReg {
			if r.data[name] == nil && r.seen[name].size > 0 { // too large to be read: what it names would travel
				return refuse("its .gitignore files have more than %d lines", maxRules)
			}
			lists = append(lists, name)
		}
	}
	sort.Slice(lists, func(i, j int) bool {
		if a, b := strings.Count(lists[i], "/"), strings.Count(lists[j], "/"); a != b {
			return a < b
		}
		return lists[i] < lists[j]
	})
	for _, name := range lists {
		if ignore.Add(name, string(r.data[name])); ignore.Rules() > maxRules {
			return refuse("its .gitignore files have more than %d lines", maxRules)
		}
	}
	var tree []plan.File
	for _, name := range stay {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		e := r.seen[name]
		w := plan.FileLeft(name)
		switch {
		case !readable(name):
			w = plan.WhyName
		case w == plan.WhyJunk:
			continue
		case w == "" && r.keys[name]:
			w = plan.WhySecret
		case w == "" && e.kind == tar.TypeLink:
			w = plan.WhyLink
		case w == "" && e.kind == tar.TypeSymlink && !inside(name, e.link):
			w = plan.WhyLink
		case w == "" && ignore.Leaves(name):
			w = plan.WhyIgnored
		}
		if w == plan.WhySecret && plan.IsEnv(path.Base(name)) {
			// Its names say what the app needs; its values stay out, whoever sent them.
			names := plan.NamesOnly(string(r.data[name]))
			tree = append(tree, plan.File{Path: name, Data: []byte(names)})
			if names == string(r.data[name]) {
				continue // it came without values: it never left the computer
			}
		}
		if w != "" {
			r.leave(name, w, false)
			continue
		}
		if strings.Count(name, "/") >= maxDepth {
			return refuse("%s is more than %d folders deep", show(name), maxDepth)
		}
		if len(f.keep) >= maxFiles {
			return refuse("it has more than %d files, without what is installed or built", maxFiles)
		}
		if f.Bytes += e.size; f.Bytes > maxKept {
			return refuse("it is larger than %d GB, without what is installed or built", maxKept>>30)
		}
		f.keep[name] = e
		tree = append(tree, plan.File{Path: name, Size: e.size, Data: r.data[name]})
	}
	f.unwrap(tree)
	tree = slices.DeleteFunc(tree, func(file plan.File) bool {
		e := f.keep[f.wrap+file.Path]
		if e.kind != tar.TypeSymlink || inside(file.Path, e.link) {
			return false
		}
		delete(f.keep, f.wrap+file.Path) // it leads to the folder that was around everything
		r.leave(f.wrap+file.Path, plan.WhyLink, false)
		return true
	})
	f.Tree = plan.NewTree(tree)
	for _, l := range r.left {
		l.Path = strings.TrimPrefix(l.Path, f.wrap)
		f.Left = append(f.Left, *l)
	}
	sort.Slice(f.Left, func(i, j int) bool {
		a, b := f.Left[i], f.Left[j]
		if a.Why != b.Why {
			return whyOrder(a.Why) < whyOrder(b.Why)
		}
		return a.Path < b.Path
	})
	return r.ctx.Err()
}

func whyOrder(w string) int {
	return slices.Index([]string{plan.WhySecret, plan.WhyLink, plan.WhyName, plan.WhyIgnored, plan.WhyInstalled, plan.WhyBuilt, plan.WhyHistory, plan.WhyJunk}, w)
}

// leave notes what stayed behind: a folder once with its number of files, the hundredth thing of a
// kind together with those after it.
func (r *reader) leave(name, why string, folder bool) {
	if why == plan.WhyJunk {
		return
	}
	l := r.left[name]
	if l == nil {
		if r.reasons[why]++; r.reasons[why] > maxListed {
			name = "\x00" + why
			if l = r.left[name]; l == nil {
				l = &plan.Left{Why: why}
				r.left[name] = l
			}
			l.Files++
			return
		}
		l = &plan.Left{Path: name, Why: why}
		r.left[name] = l
	}
	if folder {
		l.Files++
	}
}

func parent(name string) string {
	if d := path.Dir(name); d != "." {
		return d
	}
	return ""
}

// inside reports whether a link stays in the folder: it climbs only at its beginning, and not
// higher than where it lies.
func inside(name, to string) bool {
	if to == "" || strings.HasPrefix(to, "/") || strings.ContainsAny(to, "\\\x00") || drive.MatchString(to) || !readable(to) {
		return false
	}
	up, down := 0, false
	for _, part := range strings.Split(to, "/") {
		switch part {
		case "..":
			if down {
				return false
			}
			up++
		case "", ".":
		default:
			down = true
		}
	}
	return up <= strings.Count(name, "/")
}

// plain are folder names that say nothing about the project in them.
var plain = map[string]bool{"src": true, "source": true, "public": true, "dist": true, "build": true, "app": true, "apps": true, "www": true, "site": true, "code": true, "untitled folder": true, "new folder": true}

// unwrap takes away the folders around everything: a packed folder has one, and somebody may have
// dropped the folder above the one they meant.
func (f *Folder) unwrap(tree []plan.File) {
	for range f.around {
		top := ""
		for i, file := range tree {
			first, rest, ok := strings.Cut(strings.TrimPrefix(file.Path, f.wrap), "/")
			if !ok || rest == "" || i > 0 && first != top {
				top = ""
				break
			}
			top = first
		}
		if top == "" {
			break
		}
		f.wrap += top + "/"
		if !plain[strings.ToLower(top)] {
			f.Name = top
		}
	}
	for i := range tree {
		tree[i].Path = strings.TrimPrefix(tree[i].Path, f.wrap)
	}
}

// Write writes the folder as a tar.gz with only what stays in it. also adds a file once more under
// another name.
func (f *Folder) Write(ctx context.Context, to io.Writer, also map[string]string) error {
	zw, _ := gzip.NewWriterLevel(to, gzip.BestSpeed)
	tw := tar.NewWriter(zw)
	twins := map[string]string{}
	for name, of := range also {
		twins[f.wrap+of] = name
	}
	left := len(f.keep)
	err := walk(ctx, f.file, func(e entry, body io.Reader) error {
		name, err := clean(e.path)
		if err != nil {
			return err
		}
		if e.kind == tar.TypeDir {
			return nil
		}
		was, ok := f.keep[name]
		if !ok {
			return nil
		}
		if was.size != e.size || was.kind != e.kind || was.link != e.link {
			return errors.New("the archive changed while it was read")
		}
		left--
		return f.put(tw, strings.TrimPrefix(name, f.wrap), twins[name], e, body)
	})
	if err != nil {
		return err
	}
	if left != 0 {
		return errors.New("the archive changed while it was read")
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}

func (f *Folder) put(tw *tar.Writer, name, twin string, e entry, body io.Reader) error {
	h := &tar.Header{Name: name, Mode: 0o644, ModTime: sane(e.time), Typeflag: tar.TypeReg, Size: e.size, Format: tar.FormatPAX}
	if e.kind == tar.TypeSymlink {
		h.Typeflag, h.Linkname, h.Size, h.Mode = tar.TypeSymlink, e.link, 0, 0o777
		return tw.WriteHeader(h)
	}
	// A browser and a zip from Windows know nothing of files that can be run.
	r := bufio.NewReader(body)
	if start, _ := r.Peek(2); e.exec || string(start) == "#!" {
		h.Mode = 0o755
	}
	var copied bytes.Buffer
	from := io.Reader(r)
	if twin != "" && e.size <= 8<<20 {
		from = io.TeeReader(r, &copied)
	}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if _, err := io.Copy(tw, from); err != nil {
		return err
	}
	if copied.Len() == 0 {
		return nil
	}
	h.Name = twin
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err := tw.Write(copied.Bytes())
	return err
}

// sane keeps the time of a file unless it is one that tools stumble over.
func sane(t time.Time) time.Time {
	if t.Year() < 1980 || t.After(time.Now().Add(24*time.Hour)) {
		return time.Now().Truncate(time.Second)
	}
	return t.Truncate(time.Second)
}

// walk goes through an archive once and gives every entry with its content.
func walk(ctx context.Context, file *os.File, visit func(entry, io.Reader) error) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	magic := make([]byte, 4)
	n, _ := io.ReadFull(file, magic)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch {
	case n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b:
		return walkTar(ctx, file, info.Size(), visit)
	case n == 4 && (string(magic) == "PK\x03\x04" || string(magic) == "PK\x05\x06"):
		return walkZip(ctx, file, info.Size(), visit)
	case n == 0:
		return refuse("it is empty")
	}
	return refuse("send the folder as a .zip or a .tar.gz")
}

// meter counts what comes out of a compressed stream against what went in.
type meter struct {
	ctx    context.Context
	r      io.Reader
	packed int64
	out    int64
}

func (m *meter) Read(p []byte) (int, error) {
	if err := m.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := m.r.Read(p)
	m.out += int64(n)
	if m.out > maxRead {
		return n, refuse("it is larger than %d GB unpacked", maxRead>>30)
	}
	if m.out > freeRatio && m.out/max(m.packed, 1) > maxRatio {
		return n, refuse("it unpacks to more than it can be")
	}
	return n, err
}

// broken says that an archive ends early or is damaged; what Servera itself found stays as it is.
func broken(err error) error {
	if err == nil || errors.Is(err, ErrRefused) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return refuse("it is damaged or incomplete")
}

func walkTar(ctx context.Context, file *os.File, size int64, visit func(entry, io.Reader) error) error {
	zr, err := gzip.NewReader(bufio.NewReaderSize(file, 1<<16))
	if err != nil {
		return broken(err)
	}
	m := &meter{ctx: ctx, r: zr, packed: size}
	tr := tar.NewReader(m)
	for n := 0; ; n++ {
		h, err := tr.Next()
		if err == io.EOF {
			// What follows the end of the archive belongs to its checksum.
			if _, err := io.Copy(io.Discard, m); err != nil {
				return broken(err)
			}
			return nil
		}
		if err != nil {
			return broken(err)
		}
		if n > maxEntries {
			return refuse("it has more than %d files", maxEntries)
		}
		kind := h.Typeflag
		if kind == tar.TypeXGlobalHeader {
			continue // git archive writes the commit there
		}
		if kind == tar.TypeRegA || kind == tar.TypeCont || kind == tar.TypeGNUSparse { //nolint:staticcheck
			kind = tar.TypeReg
		}
		e := entry{path: h.Name, kind: kind, link: h.Linkname, size: h.Size, exec: h.Mode&0o111 != 0, time: h.ModTime}
		if err := visit(e, tr); err != nil {
			return passed(err)
		}
	}
}

// passed keeps an error of the visitor, and names one of the archive under it as what it is.
func passed(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrAlgorithm) {
		return broken(err)
	}
	var corrupt flate.CorruptInputError
	var internal flate.InternalError
	if errors.As(err, &corrupt) || errors.As(err, &internal) {
		return broken(err)
	}
	return err
}

// index gives a zip's reader only so much to read: a zip may be nothing but its list of files, and
// that list is held in memory.
type index struct {
	r    io.ReaderAt
	left int64
}

func (x *index) ReadAt(p []byte, at int64) (int, error) {
	if x.left -= int64(len(p)); x.left < 0 {
		return 0, refuse("it lists too many files")
	}
	return x.r.ReadAt(p, at)
}

func walkZip(ctx context.Context, file *os.File, size int64, visit func(entry, io.Reader) error) error {
	x := &index{r: file, left: maxZipIndex}
	zr, err := zip.NewReader(x, size)
	if x.left < 0 {
		return refuse("it lists too many files")
	}
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) { // names are checked here
		return broken(err)
	}
	x.left = 1 << 62
	if len(zr.File) > maxEntries {
		return refuse("it has more than %d files", maxEntries)
	}
	var packed, unpacked uint64
	for _, f := range zr.File {
		if f.Flags&1 != 0 {
			return refuse("it has a password")
		}
		// Files that share the same bytes are how a small zip becomes a huge one.
		if packed += f.CompressedSize64; packed > uint64(size) {
			return refuse("its files overlap")
		}
		if unpacked += min(f.UncompressedSize64, maxRead+1); unpacked > maxRead {
			return refuse("it is larger than %d GB unpacked", maxRead>>30)
		}
	}
	if unpacked > freeRatio && unpacked/uint64(max(size, 1)) > maxRatio {
		return refuse("it unpacks to more than it can be")
	}
	m := &meter{ctx: ctx, packed: size}
	for _, f := range zr.File {
		mode := f.Mode()
		e := entry{path: f.Name, kind: tar.TypeReg, size: int64(f.UncompressedSize64), exec: mode&0o111 != 0 && f.CreatorVersion>>8 != 0, time: f.Modified}
		switch {
		case mode.IsDir() || strings.HasSuffix(f.Name, "/") || strings.HasSuffix(f.Name, `\`):
			e.kind, e.size = tar.TypeDir, 0
			if err := visit(e, bytes.NewReader(nil)); err != nil {
				return passed(err)
			}
			continue
		case mode&os.ModeSymlink == 0 && !mode.IsRegular():
			return refuse("%s is a device or a pipe, not a file", show(f.Name))
		}
		body, err := f.Open()
		if err != nil {
			return broken(err)
		}
		m.r = body
		if mode&os.ModeSymlink != 0 {
			to, err := io.ReadAll(io.LimitReader(m, maxName+1))
			if err != nil {
				body.Close()
				return broken(err)
			}
			e.kind, e.link, e.size = tar.TypeSymlink, string(to), 0
			err = visit(e, bytes.NewReader(nil))
			body.Close()
			if err != nil {
				return passed(err)
			}
			continue
		}
		// The size in the list may lie; what is read may not be more than it says.
		exact := &exactly{r: m, left: e.size}
		err = visit(e, exact)
		body.Close()
		if err != nil {
			return passed(err)
		}
	}
	return nil
}

// exactly gives as many bytes as a zip's list says a file has: one that is longer or shorter is no
// file of a packing program.
type exactly struct {
	r    io.Reader
	left int64
}

func (x *exactly) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	if x.left -= int64(n); x.left < 0 {
		return 0, refuse("a file in it is larger than it says")
	}
	if err == io.EOF && x.left != 0 {
		return n, refuse("a file in it is smaller than it says")
	}
	return n, err
}
