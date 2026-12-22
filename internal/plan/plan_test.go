package plan

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/compose"
)

var update = flag.Bool("update", false, "write the plans of the samples again: read every one of them before you commit")

// offered is what the database templates offer, near enough to read a Compose file.
var offered = map[string][]string{Postgres: {"18", "17", "16"}, MySQL: {"8.4"}, MariaDB: {"12"}, Redis: {"9"}, Mongo: {"8"}, "redis": {"8"}}

func options() Options {
	return Options{Compose: compose.Options{Offered: func(t string) []string { return offered[t] }}}
}

// sample reads a folder of testdata as a dropped one. A few names are written differently there, so
// that git and other tools leave them alone.
func sample(t testing.TB, name string) *Tree {
	t.Helper()
	dir := filepath.Join("testdata", name)
	var files []File
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == ".gitkeep" {
			return err
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		f := File{Path: strings.ReplaceAll(filepath.ToSlash(rel), "dot-", "."), Size: int64(len(data))}
		if Reads(f.Path, f.Size) {
			f.Data = data
		}
		files = append(files, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewTree(files)
}

// written is a plan as a person would write it down.
func (p *Plan) text() string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	line("%s: %s", p.Kind, strings.TrimSpace(p.Name+" "+map[bool]string{true: "(" + p.Summary + ")"}[p.Summary != ""]))
	if p.Problem != "" {
		line("  %s", p.Problem)
	}
	for _, a := range p.Apps {
		at := a.Dir
		if at == "" {
			at = "."
		}
		what := a.Builder
		if a.Image != "" {
			what = a.Image
		}
		line("\napp %s: %s, %s in %s", a.Name, a.Stack, what, at)
		detail := func(name, value string) {
			if value != "" {
				line("  %s: %s", name, value)
			}
		}
		if a.RootDir != a.Dir {
			detail("built in", map[bool]string{true: "."}[a.RootDir == ""]+a.RootDir)
		}
		detail("Dockerfile", a.Dockerfile)
		detail("pages in", a.StaticDir)
		detail("front page", a.Page)
		detail("build", a.BuildCommand)
		detail("before", a.PreDeploy)
		detail("start", a.Start)
		if a.Port != 0 {
			detail("port", fmt.Sprint(a.Port))
		}
		detail("volume", a.Volume)
		keys := make([]string, 0, len(a.Env))
		for k := range a.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			detail("with "+k, a.Env[k])
		}
		if !a.Answers {
			line("  no address")
		}
		if a.AskStart {
			line("  asks how it starts")
		}
	}
	if len(p.Databases)+len(p.Variables) > 0 {
		line("")
	}
	for _, d := range p.Databases {
		where := ""
		if d.Elsewhere {
			where = " (the .env names one elsewhere)"
		}
		line("database %s for %s%s", d.Name, strings.Join(d.Apps, ", "), where)
	}
	for _, v := range p.Variables {
		what := v.From
		if v.From == FromPerson {
			what = "asked"
			if v.Optional {
				what = "optional"
			}
		}
		if v.Of != "" {
			what += " " + v.Of
		}
		if v.Value != "" {
			what += " " + v.Value
		}
		if v.Own {
			what += " (has one in .env)"
		}
		if v.Hint != "" {
			what += fmt.Sprintf(" %q", v.Hint)
		}
		for_ := ""
		if len(p.Apps) > 1 {
			for_ = " for " + strings.Join(v.Apps, ", ")
		}
		line("%s: %s%s", v.Name, what, for_)
	}
	for _, n := range p.Notes {
		line("note: %s", n)
	}
	return b.String()
}

// Every folder in testdata is a sample, and the file beside it is the plan it must give.
func TestSamples(t *testing.T) {
	dirs, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == "fuzz" {
			continue
		}
		n++
		t.Run(d.Name(), func(t *testing.T) {
			got := Make(d.Name(), sample(t, d.Name()), options()).text()
			file := filepath.Join("testdata", d.Name()+".plan")
			if *update {
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the plan of %s\n--- is\n%s\n--- should be\n%s", d.Name(), got, want)
			}
		})
	}
	if n < 40 {
		t.Errorf("%d samples: there should be at least 40", n)
	}
}
