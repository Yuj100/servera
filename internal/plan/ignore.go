package plan

import (
	"path"
	"regexp"
	"strings"
)

// Ignore is a folder's .gitignore files: which paths git would not have. The rules are git's: the
// last line that fits decides, "!" takes a path back, a pattern with a slash in it counts from its
// own folder, and nothing inside an ignored folder can be taken back.
type Ignore struct {
	// AnyCase is for a computer whose git takes upper and lower case for the same, as on a Mac and on
	// Windows: a line keeps a file back in either. The server tells them apart, so "!" takes back only
	// what is written the same. It is set before Add.
	AnyCase bool

	rules   []ignoreRule
	folders map[string]bool // what Leaves has said of the folders so far
}

type ignoreRule struct {
	base    string // the folder the file is in, "" for the root
	re      *regexp.Regexp
	loose   *regexp.Regexp // re in any case; both are asked, as "[!a]" fits "A" only where case counts
	end     string         // instead of re, for "*.log": how the name ends
	name    string         // instead of re, for "dist" and "/dist": the name, or the path when it is anchored
	whole   bool
	anyCase bool
	back    bool // "!pattern"
	dirOnly bool // "pattern/"
}

// Add reads one ignore file; file is its path in the folder ("web/.gitignore"). Files must be added
// from the outermost folder inwards.
func (ig *Ignore) Add(file, content string) {
	ig.folders = nil
	base := path.Dir(file)
	if base == "." {
		base = ""
	}
	for _, line := range strings.Split(strings.TrimPrefix(content, "\xef\xbb\xbf"), "\n") {
		if r, ok := ignoreLine(strings.TrimSuffix(line, "\r")); ok {
			r.base = base
			if ig.AnyCase && !r.back {
				if r.anyCase = true; r.re != nil {
					r.loose = regexp.MustCompile("(?i)" + r.re.String())
				}
			}
			ig.rules = append(ig.rules, r)
		}
	}
}

func ignoreLine(line string) (ignoreRule, bool) {
	// Spaces at the end do not count, unless the last one is written "\ ".
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
		line = line[:len(line)-1]
	}
	var r ignoreRule
	switch {
	case line == "" || strings.HasPrefix(line, "#"):
		return r, false
	case strings.HasPrefix(line, "!"):
		r.back, line = true, line[1:]
	case strings.HasPrefix(line, `\#`), strings.HasPrefix(line, `\!`):
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly, line = true, strings.TrimRight(line, "/")
	}
	if line == "" {
		return r, false
	}
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	// Most lines are a name or an ending: comparing those is a hundred times faster than a pattern,
	// and a folder may have as many files as lines.
	switch rest := strings.TrimPrefix(line, "*"); {
	case !strings.ContainsAny(line, `*?[\`):
		r.name, r.whole = line, anchored
		return r, true
	case !anchored && !strings.ContainsAny(rest, `*?[\`):
		r.end = rest
		return r, true
	}
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(line); i++ {
		switch c := line[i]; c {
		case '*':
			if !strings.HasPrefix(line[i:], "**") {
				b.WriteString("[^/]*")
				continue
			}
			before := i == 0 || line[i-1] == '/'
			i++
			switch {
			case before && i+1 < len(line) && line[i+1] == '/': // "**/x" and "a/**/b"
				b.WriteString("(?:.*/)?")
				i++
			case before && i+1 == len(line): // "a/**"
				b.WriteString(".+")
			default:
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(line[i+1:], ']')
			if end < 1 {
				b.WriteString(`\[`)
				continue
			}
			set := line[i+1 : i+1+end]
			if set[0] == '!' {
				set = "^" + set[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(set, `\`, `\\`) + "]")
			i += end + 1
		case '\\':
			if i+1 < len(line) {
				i++
				b.WriteString(regexp.QuoteMeta(line[i : i+1]))
			}
		default:
			b.WriteString(regexp.QuoteMeta(line[i : i+1]))
		}
	}
	re, err := regexp.Compile(b.String() + "$")
	if err != nil { // a class git would not read either
		return r, false
	}
	r.re = re
	return r, true
}

func (r *ignoreRule) fits(p string) bool {
	same := func(a, b string) bool { return a == b || r.anyCase && strings.EqualFold(a, b) }
	switch {
	case r.re != nil:
		return r.re.MatchString(p) || r.loose != nil && r.loose.MatchString(p)
	case r.name == "":
		return len(p) >= len(r.end) && same(p[len(p)-len(r.end):], r.end)
	case r.whole || len(p) <= len(r.name):
		return same(p, r.name)
	}
	at := len(p) - len(r.name)
	return p[at-1] == '/' && same(p[at:], r.name)
}

// Rules is how many there are.
func (ig *Ignore) Rules() int { return len(ig.rules) }

// Has reports whether the path itself is ignored; what is above it is the caller's to ask first.
func (ig *Ignore) Has(p string, dir bool) bool {
	for i := len(ig.rules) - 1; i >= 0; i-- {
		r := &ig.rules[i]
		rel := p
		if r.base != "" {
			if !strings.HasPrefix(p, r.base+"/") {
				continue
			}
			rel = p[len(r.base)+1:]
		}
		if (!r.dirOnly || dir) && r.fits(rel) {
			return !r.back
		}
	}
	return false
}

// Leaves reports whether a file is ignored, by a rule of its own or of a folder above it.
func (ig *Ignore) Leaves(file string) bool {
	if len(ig.rules) == 0 {
		return false
	}
	return ig.below(dirOf(file)) || ig.Has(file, false)
}

// below reports whether what is in a folder is ignored with it.
func (ig *Ignore) below(dir string) bool {
	if dir == "" {
		return false
	}
	is, known := ig.folders[dir]
	if !known {
		is = ig.below(dirOf(dir)) || ig.Has(dir, true)
		if ig.folders == nil {
			ig.folders = map[string]bool{}
		}
		ig.folders[dir] = is
	}
	return is
}
