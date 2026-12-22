package words

import (
	"maps"
	"regexp"
	"testing"
)

// The dashboard and the command line name a trigger alike.
func TestTriggersAreTheDashboards(t *testing.T) {
	pair := regexp.MustCompile(`(?m)^\s+'?([a-z-]+)'?: '([^']+)',$`)
	in := func(path, name string) map[string]string {
		t.Helper()
		table := regexp.MustCompile(`(?s)` + name + `: Record<string, string> = \{(.*?)\n\s*\}`).FindStringSubmatch(read(t, path))
		if table == nil {
			t.Fatalf("%s has no %s", path, name)
		}
		out := map[string]string{}
		for _, m := range pair.FindAllStringSubmatch(table[1], -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	if web := in("web/src/lib/triggers.ts", "names"); !maps.Equal(web, triggers) {
		t.Errorf("deployments: the dashboard says %v, this %v", web, triggers)
	}
	web := in("web/src/features/backups/words.ts", "TRIGGERS")
	web["schedule"] = backups["schedule"] // the dashboard leaves it out: it is what a backup is
	if !maps.Equal(web, backups) {
		t.Errorf("backups: the dashboard says %v, this %v", web, backups)
	}
}

func TestStates(t *testing.T) {
	for s, want := range map[string]string{"active": "Live", "succeeded": "Done", "ok": "Fine", "somethingNew": "SomethingNew", "": ""} {
		if got := State(s).Label; got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}
