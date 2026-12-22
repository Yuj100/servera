package words

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// files calls each with every file under dir that ends in one of the endings, tests left out.
func files(t *testing.T, dir string, each func(path, text string), endings ...string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		for _, end := range endings {
			if strings.HasSuffix(path, end) && !strings.Contains(path, "_test.") && !strings.Contains(path, ".test.") && !strings.HasSuffix(path, ".gen.ts") {
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				each(strings.TrimPrefix(path, root+"/"), string(b))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// goTexts calls each with every text in the Go code that somebody can read.
func goTexts(t *testing.T, each func(at, text string)) {
	t.Helper()
	fset := token.NewFileSet()
	for _, dir := range []string{"internal", "cmd"} {
		files(t, dir, func(path, src string) {
			f, err := parser.ParseFile(fset, path, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						each(fset.Position(lit.Pos()).String(), s)
					}
				}
				return true
			})
		}, ".go")
	}
}

// A message that sends somebody to "Settings → …" names a place of the dashboard: the panes of
// Settings, of a project's and of a service's settings, and what is in them.
func TestMessagesLeadToPlacesThatExist(t *testing.T) {
	var web strings.Builder
	files(t, "web/src", func(_, text string) { web.WriteString(text) }, ".ts", ".tsx")
	places := map[string]bool{}
	title := regexp.MustCompile(`(?m)^  '?([a-z-]+)'?: (?:\{ title: )?'([^']+)'`)
	for path, least := range map[string]int{
		"web/src/lib/places.ts":                      10,
		"web/src/features/service/settings/panes.ts": 5,
	} {
		found := title.FindAllStringSubmatch(read(t, path), -1)
		for _, m := range found {
			places[m[2]] = true
		}
		if len(found) < least {
			t.Fatalf("%s: only %d panes found: has it changed its shape?", path, len(found))
		}
	}
	// A database's settings are one page: a message names the row.
	row := regexp.MustCompile(`\b(?:title="|name = ')([^"'{]+)["']`)
	for _, dir := range []string{"web/src/features/service/settings", "web/src/features/database"} {
		files(t, dir, func(_, text string) {
			for _, m := range row.FindAllStringSubmatch(text, -1) {
				places[m[1]] = true
			}
		}, ".tsx")
	}
	places["Advanced"] = true
	in := func(name string) bool { // a page, a row or a button of that name
		for _, shape := range []string{`"` + name + `"`, `'` + name + `'`, `>` + name + `<`, "\n" + name} {
			if strings.Contains(web.String(), shape) {
				return true
			}
		}
		return regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(name) + `(\s\{|$)`).MatchString(web.String())
	}
	// A place may go on in the sentence: "Settings → People → Sign-In shows …".
	starts := func(step string) (out []string) {
		all := strings.Fields(step)
		for i := len(all); i > 0; i-- {
			out = append(out, strings.Join(all[:i], " "))
		}
		return out
	}
	steps := regexp.MustCompile(`(→ )?Settings → ([^.,:;()"\n]+)`)
	seen := 0
	goTexts(t, func(at, text string) {
		for _, m := range steps.FindAllStringSubmatch(text, -1) {
			if m[1] != "" { // Railway's or GitLab's own settings
				continue
			}
			seen++
			for i, step := range strings.Split(m[2], " → ") {
				if step = strings.TrimSpace(step); i == 0 {
					ok := false
					for name := range places {
						ok = ok || step == name || strings.HasPrefix(step, name+" ")
					}
					if !ok {
						t.Errorf("%s: %q: there is no Settings → %s", at, text, step)
					}
				} else if step != "Approve a Sign-In" && !slices.ContainsFunc(starts(step), in) { // that one is in the apps only
					t.Errorf("%s: %q: there is no %s", at, text, step)
				}
			}
		}
	})
	if seen < 20 {
		t.Errorf("only %d messages name a place: does the test still find them?", seen)
	}
}

// What nobody is shown (the never list of words.json) is in no message, on no screen and in no guide.
func TestNothingSaysAWordThatIsNeverShown(t *testing.T) {
	var all struct {
		Never map[string]string `json:"never"`
	}
	if err := json.Unmarshal([]byte(read(t, "internal/words/words.json")), &all); err != nil {
		t.Fatal(err)
	}
	delete(all.Never, "about")
	if len(all.Never) < 5 {
		t.Fatalf("only %d words are never shown", len(all.Never))
	}
	// A path of the API, the name of a field or an event are not prose, nor is a guide's code.
	code := regexp.MustCompile("`[^`]*`|json:\"[^\"]*\"|[a-z.]+\\.cutover[a-z.]*|\\S*/\\S*")
	shown := regexp.MustCompile("[^\\[]'([^'\\n]+)'|\"([^\"\\n]+)\"|`([^`]+)`|>([^<>{}]+)<")
	comments := regexp.MustCompile(`(?m)(?s:/\*.*?\*/)|^\s*//.*$`)
	for word, instead := range all.Never {
		loose := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(word) + `s?\b`)
		exact := regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `s?\b`)
		wrong := func(at, text string) { t.Errorf("%s: %q: it is %q", at, text, instead) }
		goTexts(t, func(at, text string) {
			if loose.MatchString(code.ReplaceAllString(text, "")) {
				wrong(at, text)
			}
		})
		files(t, "web/src", func(at, src string) {
			for _, m := range shown.FindAllStringSubmatch(comments.ReplaceAllString(src, ""), -1) {
				if text := m[1] + m[2] + m[3] + m[4]; exact.MatchString(text) {
					wrong(at, text)
				}
			}
		}, ".ts", ".tsx")
		files(t, "docs/guides", func(at, src string) {
			for _, line := range strings.Split(src, "\n") {
				if loose.MatchString(code.ReplaceAllString(line, "")) {
					wrong(at, line)
				}
			}
		}, ".md")
	}
}
