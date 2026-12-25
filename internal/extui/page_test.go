package extui

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var update = flag.Bool("update", false, "write the views and outlines of testdata/pages again")

type someNames struct{}

func id(s string) *uuid.UUID { u := uuid.MustParse("0198c1d2-7a10-7c3e-9b1f-2f6f0f3f1" + s); return &u }

func (someNames) Service(is uuid.UUID) (string, ViewPlace, bool) {
	return "storefront", ViewPlace{ProjectID: id("b01"), EnvironmentID: id("d01"), ServiceID: &is}, is == *id("a01")
}
func (someNames) Project(is uuid.UUID) (string, ViewPlace, bool) {
	return "Shop", ViewPlace{ProjectID: &is}, is == *id("b01")
}
func (someNames) Deployment(is uuid.UUID) (ViewPlace, bool) {
	return ViewPlace{ProjectID: id("b01"), EnvironmentID: id("d01"), ServiceID: id("a01"), DeploymentID: &is}, is == *id("c01")
}

var rules = Rules{Links: []string{"status.example.com"}}

func TestExamplePages(t *testing.T) {
	files, _ := filepath.Glob("testdata/pages/*.page.json")
	if len(files) < 7 {
		t.Fatal("the examples are gone")
	}
	for _, file := range files {
		base := strings.TrimSuffix(file, ".page.json")
		// home.errors is the page "home" of the extension Errors.
		name, extension, _ := strings.Cut(filepath.Base(base), ".")
		if name != "home" {
			name, extension = filepath.Base(base), "errors"
		}
		t.Run(filepath.Base(base), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			p, err := Parse(name, raw, rules)
			if err != nil {
				t.Fatal(err)
			}
			// What is stored reads back as the same page.
			again, _ := json.Marshal(p)
			p2, err := Parse(name, again, rules)
			if err != nil {
				t.Fatalf("its own JSON is refused: %v\n%s", err, again)
			}
			if twice, _ := json.Marshal(p2); string(twice) != string(again) {
				t.Errorf("changes when stored:\n%s\n%s", again, twice)
			}
			v := Compile(name, strings.ToUpper(extension[:1])+extension[1:], p, someNames{}, Level)
			view, _ := json.MarshalIndent(v, "", "  ")
			for ext, got := range map[string]string{".view.json": string(view) + "\n", ".outline.txt": Outline(v)} {
				if *update {
					if err := os.WriteFile(base+ext, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if want, _ := os.ReadFile(base + ext); string(want) != got {
					t.Errorf("%s%s differs; go test ./internal/extui -update writes it, scripts/sync-words.sh copies it\n%s", base, ext, got)
				}
			}
		})
	}
}

func TestRefusedPages(t *testing.T) {
	row := func(s string) string { return `{"blocks":[{"id":"r","kind":"rows","rows":[` + s + `]}]}` }
	act := func(s string) string { return `{"main":"a","blocks":[],"actions":{"a":` + s + `}}` }
	for _, c := range []struct{ page, path, says string }{
		{`{"blocks":[],"html":"<b>"}`, "", `unknown field "html"`},
		{`{"blocks":[]} {}`, "", "after the end"},
		{`{"title":"x","blocks":[]}`, "title", "the extension's own page"},
		{`{"state":{"is":"green","text":"x"},"blocks":[]}`, "state.is", "fine, working"},
		{`{"blocks":[{"id":"r","kind":"rows","colour":"red"}]}`, "blocks[0]", `unknown field "colour"`},
		{`{"blocks":[{"id":"r","kind":"banner"}]}`, "blocks[0].kind", "no kind of block"},
		{`{"blocks":[{"id":"r","kind":"rows","lines":["x"]}]}`, "blocks[0]", "does not have"},
		{`{"blocks":[{"id":"r","kind":"rows"},{"id":"r","kind":"rows"}]}`, "blocks[1].id", "same"},
		{row(`{"id":"1","title":"x","icon":"bell"}`), "blocks[0].rows[0]", `unknown field "icon"`},
		{row(`{"id":"1","title":"x\u202ey"}`), "blocks[0].rows[0].title", "plain text"},
		{row(`{"id":"1","title":"x\u061cy"}`), "blocks[0].rows[0].title", "plain text"},
		{row(`{"id":"1","title":" "}`), "blocks[0].rows[0].title", "must say something"},
		{row(`{"id":"1","title":"\u200b\u2060"}`), "blocks[0].rows[0].title", "must say something"},
		{row(`{"id":"1","title":"\u3164"}`), "blocks[0].rows[0].title", "must say something"},
		{row(`{"id":"1","title":"x","value":{"uptime":101}}`), "blocks[0].rows[0]", "at most 100"},
		{row(`{"id":"1","title":"x","value":{"count":1,"bytes":2}}`), "blocks[0].rows[0]", "exactly one"},
		{row(`{"id":"1","title":"x","value":{"money":1}}`), "blocks[0].rows[0]", "currency"},
		{row(`{"id":"1","title":"x","opens":{"link":"https://evil.example"}}`), "blocks[0].rows[0].opens.link", "not among"},
		{row(`{"id":"1","title":"x","opens":{"link":"javascript:alert(1)"}}`), "blocks[0].rows[0].opens.link", "https"},
		{row(`{"id":"1","title":"x","opens":{"link":"https://status.example.com@evil.example/"}}`), "blocks[0].rows[0].opens.link", "https"},
		{row(`{"id":"1","title":"x","opens":{}}`), "blocks[0].rows[0].opens", "exactly one"},
		{row(`{"id":"1","title":"x","press":"nope"}`), "blocks[0].rows[0].press", "no action"},
		{act(`{"label":"Delete","danger":true}`), "actions.a", "confirm"},
		{act(`{"label":"Go…"}`), "actions.a.label", "without the dots"},
		{act(`{"label":"Go","fields":[{"id":"p","kind":"password","label":"Password"}]}`), "actions.a.fields[0].kind", "must be one of"},
		{act(`{"label":"Go","fields":[{"id":"p","kind":"choice","label":"Which"}]}`), "actions.a.fields[0].options", "needs 1"},
		{`{"blocks":[],"actions":{"a":{"label":"Go"}}}`, "actions.a", "no button"},
		{`{"blocks":[{"id":"c","kind":"chart","title":"x","unit":"count","from":"2026-12-25T12:00:00Z","step":60,"series":[{"name":"a","values":[1]},{"name":"b","values":[1,2]}]}]}`, "blocks[0].series[1].values", "as many"},
	} {
		_, err := Parse("home", []byte(c.page), rules)
		var p *Problem
		if !errors.As(err, &p) || p.Path != c.path || !strings.Contains(p.Says, c.says) {
			t.Errorf("%s\n got %v\nwant %s: …%s…", c.page, err, c.path, c.says)
		}
	}
	if _, err := Parse("home", []byte(`{"blocks":[{"id":"l","kind":"log","lines":["`+strings.Repeat("x", MaxPage)+`"]}]}`), rules); err == nil {
		t.Error("a page over the limit is taken")
	}
}

func TestNumbers(t *testing.T) {
	for in, want := range map[string]string{
		`{"uptime":100}`: "100%", `{"uptime":99.999}`: "99.99%", `{"uptime":99.98}`: "99.98%", `{"uptime":99.5}`: "99.50%",
		`{"percent":48.2}`: "48%", `{"bytes":1536}`: "1.5 KB", `{"count":14310}`: "14,310", `{"seconds":0.31}`: "310 ms", `{"seconds":90}`: "1 min 30 s",
		`{"money":9,"currency":"EUR"}`: "€9", `{"money":-1234.5,"currency":"USD"}`: "-$1,234.50", `{"money":3,"currency":"SEK"}`: "3 SEK",
	} {
		var v Value
		if err := json.Unmarshal([]byte(in), &v); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := number(v); got != want {
			t.Errorf("%s is said as %s, want %s", in, got, want)
		}
	}
}

// A press counts for the button the person saw: not for another under the same name, and still when only
// the row's state has moved.
func TestSeen(t *testing.T) {
	page := func(label, title, state string) *Page {
		p, err := Parse("home", []byte(`{"blocks":[{"id":"b","kind":"rows","rows":[{"id":"1","title":"`+title+`","state":"`+state+`","press":"go"}]}],"actions":{"go":{"label":"`+label+`"}}}`), rules)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	was := Seen(page("Keep", "web", "fine"), "go", "b", "1")
	if was == "" || was != Seen(page("Keep", "web", "broken"), "go", "b", "1") {
		t.Error("a press fails because the state moved")
	}
	for _, p := range []*Page{page("Remove", "web", "fine"), page("Keep", "api", "fine")} {
		if Seen(p, "go", "b", "1") == was {
			t.Error("a press counts for a button that says something else")
		}
	}
	for _, c := range [][3]string{{"go", "", ""}, {"go", "b", ""}, {"go", "b", "2"}, {"go", "x", "1"}, {"stop", "b", "1"}} {
		if Seen(page("Keep", "web", "fine"), c[0], c[1], c[2]) != "" {
			t.Errorf("there is no button at %v", c)
		}
	}
}

func TestInput(t *testing.T) {
	raw, _ := os.ReadFile("testdata/pages/home.status.page.json")
	p, err := Parse("home", raw, rules)
	if err != nil {
		t.Fatal(err)
	}
	a := p.Actions["announce"]
	out, wrong := a.Input(map[string]any{"title": "Slow", "minutes": 10.0})
	if len(wrong) > 0 || out["title"] != "Slow" || out["tell"] != false || out["text"] != nil {
		t.Errorf("got %v, %v", out, wrong)
	}
	_, wrong = a.Input(map[string]any{"title": " ", "minutes": 1.0, "tell": "yes", "more": 1})
	if wrong["title"] != "Required" || wrong["minutes"] != "At least 5" || wrong["tell"] == "" || wrong["more"] == "" {
		t.Errorf("got %v", wrong)
	}
}

func TestLowering(t *testing.T) {
	for kind, l := range lowerings {
		if l.level <= 1 || l.level > Level {
			t.Errorf("%s has the level %d", kind, l.level)
		}
	}
}

func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob("testdata/pages/*.page.json")
	for _, file := range files {
		raw, _ := os.ReadFile(file)
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, name := range []string{"home", "other"} {
			p, err := Parse(name, b, rules)
			if err != nil {
				continue
			}
			stored, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			// It may grow over the limit by being written differently, but never becomes another page.
			if p2, err := Parse(name, stored, rules); err == nil {
				v, _ := json.Marshal(Compile(name, "X", p, someNames{}, Level))
				if v2, _ := json.Marshal(Compile(name, "X", p2, someNames{}, Level)); string(v) != string(v2) {
					t.Fatalf("another page after storing:\n%s\n%s", v, v2)
				}
			} else if len(stored) <= MaxPage {
				t.Fatalf("stored page is refused: %v\n%s", err, stored)
			}
		}
	})
}
