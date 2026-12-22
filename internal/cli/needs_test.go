package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestNeedsScreens(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	row := func(title, rank, project string) Need {
		r := Need{Title: title, Rank: rank, ProjectID: project, Where: "Shop", Detail: "Why.", Since: now.Add(-3 * time.Hour)}
		r.Action.Label, r.Action.URL = "See Why", "https://servera.test/x"
		return r
	}
	busy := &Needs{State: "needs", Count: 3, Rows: []Need{row("web is down", "broken", "b"), row("api is down", "broken", "a"), row("The disk of home is almost full", "waiting", "")},
		Facts: []NeedFact{{Text: "2 of 4 services online", At: now, Fresh: true}}}
	fine := &Needs{State: "fine", Facts: []NeedFact{{Text: "All 4 services online", At: now, Fresh: true}, {Text: "All 3 addresses answer", At: now.Add(-8 * time.Minute)}}}

	for name, c := range map[string]struct {
		got  string
		want []string
		not  []string
	}{
		"in a project": {ansi.Strip(needsScreen(busy, "a", now)),
			[]string{"● 3 need you", "2  ● api is down  Shop · 3 hr ago", "     Why.", "3  ● The disk of home", "1 of them in other projects", "servera open 1"}, []string{"web is down", "4 services"}},
		"anywhere else": {ansi.Strip(needsScreen(busy, "", now)), []string{"1  ● web is down"}, []string{"other projects"}},
		"all fine":      {ansi.Strip(needsScreen(fine, "", now)), []string{"● All fine", "✓ All 4 services online  just now", "? All 3 addresses answer  8 min ago"}, []string{"servera open"}},
		"for a script": {needsText(busy, "a", now),
			[]string{"3 need you\n", "- [broken] api is down (Shop), 3 hr ago\n  Why.\n  See Why: https://servera.test/x\n", "\n1 of them in other projects\n"}, []string{"web is down", "4 services"}},
		"fine for a script": {needsText(fine, "", now), []string{"All fine\n- All 4 services online\n", "- All 3 addresses answer (checked 8 min ago)\n"}, nil},
	} {
		for _, w := range c.want {
			if !strings.Contains(c.got, w) {
				t.Errorf("%s: no %q in\n%s", name, w, c.got)
			}
		}
		for _, w := range c.not {
			if strings.Contains(c.got, w) {
				t.Errorf("%s: %q should not be in\n%s", name, w, c.got)
			}
		}
	}
}

// A server from before the state sends a status only; it is said in the same words.
func TestServiceWordFromAnOlderServer(t *testing.T) {
	for status, want := range map[string]string{"": "Not deployed", "active": "Online", "crashed": "Down", "removed": "Stopped", "building": "Building"} {
		s := CanvasService{}
		if status != "" {
			s.Deployment = &Deployment{Status: status}
		}
		if got := s.word().Label; got != want {
			t.Errorf("%q: %q, want %q", status, got, want)
		}
	}
}
