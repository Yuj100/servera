package plan

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// File is one file of the folder. Data is its content when Reads asked for it, nil otherwise.
type File struct {
	Path string // from the folder, with "/" between
	Size int64
	Data []byte
}

// Tree is a folder as the planner sees it: every file that travels, and the content of the few that
// say what it is.
type Tree struct {
	files map[string]*File
	names []string // sorted
	dirs  map[string][]string
}

// NewTree makes a tree of files; a path given twice keeps the last.
func NewTree(files []File) *Tree {
	t := &Tree{files: make(map[string]*File, len(files)), dirs: map[string][]string{}}
	for i := range files {
		t.files[files[i].Path] = &files[i]
	}
	seen := map[string]bool{}
	for p := range t.files {
		t.names = append(t.names, p)
		for d := p; d != ""; {
			parent := dirOf(d)
			if seen[d] {
				break
			}
			seen[d] = true
			t.dirs[parent] = append(t.dirs[parent], path.Base(d))
			d = parent
		}
	}
	sort.Strings(t.names)
	for d := range t.dirs {
		sort.Strings(t.dirs[d])
	}
	return t
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

func join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func (t *Tree) Has(p string) bool { return t.files[p] != nil }

// HasDir reports whether anything is in a folder.
func (t *Tree) HasDir(d string) bool { return len(t.dirs[d]) > 0 }

// In lists what a folder holds, files and folders, by name.
func (t *Tree) In(dir string) []string { return t.dirs[dir] }

// Folders lists the folders directly in one.
func (t *Tree) Folders(dir string) (out []string) {
	for _, n := range t.dirs[dir] {
		if !t.Has(join(dir, n)) {
			out = append(out, n)
		}
	}
	return out
}

func (t *Tree) Text(p string) string {
	if f := t.files[p]; f != nil {
		return strings.TrimPrefix(string(f.Data), "\xef\xbb\xbf")
	}
	return ""
}

// First is the first of these files that a folder has, "" for none.
func (t *Tree) First(dir string, names ...string) string {
	for _, n := range names {
		if t.Has(join(dir, n)) {
			return n
		}
	}
	return ""
}

// Named lists the files of a folder whose names fit a pattern.
func (t *Tree) Named(dir, pattern string) (out []string) {
	for _, n := range t.dirs[dir] {
		if ok, _ := path.Match(pattern, n); ok && t.Has(join(dir, n)) {
			out = append(out, n)
		}
	}
	return out
}

// Under lists every file below a folder.
func (t *Tree) Under(dir string) []string {
	if dir == "" {
		return t.names
	}
	from, _ := slices.BinarySearch(t.names, dir+"/")
	to := from
	for to < len(t.names) && strings.HasPrefix(t.names[to], dir+"/") {
		to++
	}
	return t.names[from:to]
}

// Files and Bytes say how large the folder is.
func (t *Tree) Files() int { return len(t.names) }
func (t *Tree) Bytes() (n int64) {
	for _, f := range t.files {
		n += f.Size
	}
	return n
}

// Sub is the tree of a folder in it, as if that folder had been given.
func (t *Tree) Sub(dir string) *Tree {
	if dir == "" {
		return t
	}
	var files []File
	for _, p := range t.Under(dir) {
		f := *t.files[p]
		f.Path = p[len(dir)+1:]
		files = append(files, f)
	}
	return NewTree(files)
}

// Limits of what the planner reads.
const (
	maxRead   = 512 << 10 // one file that says what the folder is
	maxSource = 192 << 10 // one source file
	// MaxReadAll is how much of a folder the planner holds at once.
	MaxReadAll = 24 << 20
)

var readNames = []string{
	"package.json", "requirements*.txt", "pyproject.toml", "pipfile", "gemfile", "composer.json", "go.mod", "go.work",
	"cargo.toml", "pom.xml", "build.gradle", "build.gradle.kts", "*.csproj", "deno.json", "deno.jsonc", "mix.exs",
	"procfile", "staticfile", "pnpm-workspace.yaml", "lerna.json", "nx.json", "turbo.json", "angular.json", "project.json",
	"dockerfile", "dockerfile.*", "*.dockerfile", "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
	"*.prisma", "drizzle.config.*", "database.yml", ".gitignore", ".serveraignore", ".dockerignore", "railway.json", "railway.toml",
	"appsettings.json", "application.properties", "application.yml", "application.yaml", "alembic.ini", "hugo.toml", "_config.yml", "mkdocs.yml",
}

var sourceExts = map[string]bool{".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".mts": true, ".cts": true, ".jsx": true, ".tsx": true,
	".py": true, ".rb": true, ".ru": true, ".go": true, ".php": true, ".rs": true, ".java": true, ".kt": true, ".cs": true, ".ex": true, ".exs": true,
	".svelte": true, ".vue": true, ".astro": true}

// Reads reports whether the planner wants a file's content: what says how the folder is built, what
// names its variables, and its source files.
func Reads(file string, size int64) bool {
	name := path.Base(file)
	if matches(readNames, name) || isExample(name) || IsEnv(name) {
		return size <= maxRead
	}
	return size <= maxSource && sourceExts[strings.ToLower(path.Ext(name))]
}

// IsEnv reports whether a file is a dotenv file with values in it. Only the names in it are ever
// read, and the file itself stays behind.
func IsEnv(name string) bool {
	name = strings.ToLower(path.Base(name))
	return (name == ".env" || strings.HasPrefix(name, ".env.")) && !matches(leave.Open, name)
}

func isExample(name string) bool {
	return matches([]string{".env.example", ".env.sample", ".env.template", ".env.dist", ".env.defaults", ".env.*.example", "example.env", "sample.env", "env.example", ".env.example.*"}, name)
}

// strip removes the comments and trailing commas that hand-written JSON often has.
var (
	jsonLineComment  = regexp.MustCompile(`(?m)^\s*//.*$`)
	jsonBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	jsonTrailing     = regexp.MustCompile(`,(\s*[}\]])`)
)

// JSON reads a file as JSON, and again without comments and trailing commas when that fails.
func (t *Tree) JSON(p string, v any) error {
	raw := []byte(t.Text(p))
	err := json.Unmarshal(raw, v)
	if err == nil {
		return nil
	}
	loose := jsonTrailing.ReplaceAll(jsonLineComment.ReplaceAll(jsonBlockComment.ReplaceAll(raw, nil), nil), []byte("$1"))
	if json.Unmarshal(loose, v) == nil {
		return nil
	}
	return err
}
