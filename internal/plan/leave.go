package plan

import (
	_ "embed"
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// What stays behind of a folder: what is installed or built again on the server, what git keeps,
// and secrets. leave.json is the one list of it; the dashboard packs by the same file
// (scripts/sync-plan.sh copies it).

// Why something stayed behind.
const (
	WhySecret    = "secret"    // a file made to hold passwords or keys
	WhyInstalled = "installed" // node_modules, .venv: installed again while it builds
	WhyBuilt     = "built"     // .next, target: made again by the build
	WhyHistory   = "history"   // .git
	WhyIgnored   = "ignored"   // the folder's own .gitignore says so
	WhyLink      = "link"      // it leads out of the folder
	WhyName      = "name"      // its name cannot be written safely
	WhyJunk      = "junk"      // .DS_Store: never worth a word
)

//go:embed leave.json
var leaveJSON []byte

type leaveRules struct {
	Folders map[string]string `json:"folders"`
	Beside  map[string]struct {
		Why   string   `json:"why"`
		Files []string `json:"files"`
	} `json:"beside"`
	Holds   map[string]string `json:"holds"`
	Junk    []string          `json:"junk"`
	Secret  []string          `json:"secret"`
	Open    []string          `json:"open"`
	Private struct {
		Start string   `json:"start"` // a file that begins so is a key, whatever it is called
		Files []string `json:"files"` // in these one may stand anywhere
		Marks []string `json:"marks"`
	} `json:"private"`

	start *regexp.Regexp
	marks []*regexp.Regexp
}

var leave = func() (r leaveRules) {
	if err := json.Unmarshal(leaveJSON, &r); err != nil {
		panic("plan: leave.json: " + err.Error())
	}
	r.start = regexp.MustCompile(r.Private.Start)
	for _, m := range r.Private.Marks {
		r.marks = append(r.marks, regexp.MustCompile(m))
	}
	return r
}()

// matches reports whether a file fits one of the patterns, whatever its case: a computer that does
// not tell .ENV from .env keeps the same secrets in both. A pattern with a slash names the folder too.
func matches(patterns []string, file string) bool {
	file = strings.ToLower(file)
	name := path.Base(file)
	in := path.Base(path.Dir(file)) + "/" + name
	for _, p := range patterns {
		of := name
		if strings.Contains(p, "/") {
			of = in
		}
		if ok, _ := path.Match(strings.ToLower(p), of); ok {
			return true
		}
	}
	return false
}

// FolderLeft says why a folder never travels, by its name alone; empty when it may.
func FolderLeft(dir string) string {
	base := path.Base(dir)
	if why := leave.Folders[base]; why != "" {
		return why
	}
	if parent := path.Base(path.Dir(dir)); parent != "." && parent != "/" {
		return leave.Folders[parent+"/"+base]
	}
	return ""
}

// Holds says why a folder with this file in it stays behind (pyvenv.cfg: a Python environment).
func Holds(file string) string { return leave.Holds[path.Base(file)] }

// BesideLeft says why a folder stays behind next to these files (target beside a Cargo.toml).
func BesideLeft(dir string, siblings []string) string {
	rule, ok := leave.Beside[path.Base(dir)]
	if !ok {
		return ""
	}
	for _, s := range siblings {
		if matches(rule.Files, path.Base(s)) {
			return rule.Why
		}
	}
	return ""
}

// FileLeft says why a file stays behind by its name; empty when it travels.
func FileLeft(file string) string {
	// A name that only looks like another one: ".env " or ".env." is .env on some systems.
	name := strings.TrimRight(file, ". ")
	switch {
	case matches(leave.Junk, name):
		return WhyJunk
	case matches(leave.Open, name):
		return ""
	case matches(leave.Secret, name):
		return WhySecret
	}
	return ""
}

// KeyStart is how much of a file StartsAsKey wants to see.
const KeyStart = 256

// StartsAsKey reports whether a file is a private key, by how it begins: people call them deploy_key
// and prod.txt.
func StartsAsKey(data []byte) bool { return leave.start.Match(data[:min(len(data), KeyStart)]) }

// MayHoldKey reports whether a file's content decides if it is a secret: a .pem is a certificate or
// a private key.
func MayHoldKey(file string) bool { return matches(leave.Private.Files, path.Base(file)) }

// HoldsKey reports whether the content of such a file is a private key or an access token.
func HoldsKey(data []byte) bool {
	for _, re := range leave.marks {
		if re.Match(data) {
			return true
		}
	}
	return false
}
