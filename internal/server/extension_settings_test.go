package server

import (
	"errors"
	"maps"
	"testing"

	"github.com/servera-build/servera/internal/extfile"
)

// A group of settings is filled in as a whole, or not at all.
func TestSettingGroups(t *testing.T) {
	f := &extfile.File{Settings: []extfile.Setting{{Name: "A_ID", Group: "A"}, {Name: "A_KEY", Group: "A", Secret: true}, {Name: "B_KEY", Group: "B", Secret: true}}}
	have := map[string]string{"A_ID": "me", "A_KEY": "hush"}
	for name, c := range map[string]struct{ have, given, wrong map[string]string }{
		"none":           {},
		"one of two":     {given: map[string]string{"A_ID": "me"}, wrong: map[string]string{"A_KEY": "Required"}},
		"one is there":   {have: have},
		"another":        {have: have, given: map[string]string{"B_KEY": "too"}},
		"half taken out": {have: have, given: map[string]string{"A_KEY": ""}, wrong: map[string]string{"A_KEY": "Required"}},
		"taken out":      {have: have, given: map[string]string{"A_ID": "", "A_KEY": "", "B_KEY": "too"}},
	} {
		_, err := settingValues(f, c.have, c.given)
		var refused *settingsRefused
		if errors.As(err, &refused); (err != nil) != (c.wrong != nil) || err != nil && !maps.Equal(refused.Fields, c.wrong) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]struct {
		have map[string]string
		out  bool
	}{
		"filled in":           {map[string]string{"A_ID": "me"}, false},
		"taken out":           {map[string]string{"A_ID": ""}, true},
		"not in this version": {map[string]string{"B_KEY": "x"}, false}, // its values from before come back
	} {
		if tookOut(f, "A", c.have) != c.out {
			t.Error(name)
		}
	}
}
