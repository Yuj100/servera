package plan

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"reflect"
	"testing"
)

// The dashboard packs a folder by the same rules (web/src/lib/pack.ts). Its tests read the answers
// that lie here, and these write them with -update.
func TestSharedWithTheDashboard(t *testing.T) {
	type beside struct {
		Folder string   `json:"folder"`
		Files  []string `json:"files"`
		Why    string   `json:"why"`
	}
	type ignore struct {
		Files map[string]string `json:"files"`
		Paths map[string]bool   `json:"paths"`
	}
	type values struct {
		Env string            `json:"env"`
		Is  map[string]string `json:"is"`
	}
	var v struct {
		Files   map[string]string `json:"files"`
		Folders map[string]string `json:"folders"`
		Beside  []beside          `json:"beside"`
		Keys    map[string]bool   `json:"keys"`
		Starts  map[string]bool   `json:"starts"`
		Ignore  []ignore          `json:"ignore"`
		Env     map[string]string `json:"env"`
		Values  []values          `json:"values"`
	}
	raw, err := os.ReadFile("vectors.json")
	if err != nil || json.Unmarshal(raw, &v) != nil {
		t.Fatalf("vectors.json: %v", err)
	}
	for f := range v.Files {
		v.Files[f] = FileLeft(f)
	}
	for f := range v.Folders {
		v.Folders[f] = FolderLeft(f)
	}
	for i, b := range v.Beside {
		v.Beside[i].Why = BesideLeft(b.Folder, b.Files)
	}
	for k := range v.Keys {
		v.Keys[k] = HoldsKey([]byte(k))
	}
	for k := range v.Starts {
		v.Starts[k] = StartsAsKey([]byte(k))
	}
	for _, c := range v.Ignore {
		var ig Ignore
		ig.Add(".gitignore", c.Files[".gitignore"])
		for f, content := range c.Files {
			if path.Dir(f) != "." {
				ig.Add(f, content)
			}
		}
		for p := range c.Paths {
			c.Paths[p] = ig.Leaves(p)
		}
	}
	for in := range v.Env {
		v.Env[in] = NamesOnly(in)
	}
	for i := range v.Values {
		v.Values[i].Is = EnvValues(v.Values[i].Env)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile("vectors.json", out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var was, is any
	_ = json.Unmarshal(raw, &was)
	_ = json.Unmarshal(out.Bytes(), &is)
	if !reflect.DeepEqual(was, is) {
		t.Errorf("vectors.json says something else: run go test ./internal/plan -update, and mend web/src/lib/pack.ts")
	}
	theirs, err := os.ReadFile("../../web/src/lib/leave.json")
	if err != nil || !bytes.Equal(theirs, leaveJSON) {
		t.Errorf("web/src/lib/leave.json is not leave.json: run scripts/sync-plan.sh (%v)", err)
	}
}
