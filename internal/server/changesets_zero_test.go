package server

import (
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Zero is a value of its own for some settings: no overlap, and a function that stops when nobody
// calls it. Setting one is a change, and putting it back takes it away again.
func TestZeroIsAChange(t *testing.T) {
	none := 0
	base := model.ServiceConfig{}
	base.Deploy.Replicas = 1
	overlap, scale := base, base
	overlap.Deploy.OverlapSeconds = &none
	scale.Deploy.Scale = &model.ScaleConfig{MaxInstances: 5}

	for _, c := range []struct {
		name      string
		from, now model.ServiceConfig
		want      []string // path, from and to of each change
	}{
		{"no overlap", base, overlap, []string{"deploy.overlapSeconds", "null", "0"}},
		{"the usual overlap again", overlap, base, []string{"deploy.overlapSeconds", "0", "null"}},
		{"scale to zero", base, scale, []string{"deploy.scale.maxInstances", "null", "5", "deploy.scale.minInstances", "null", "0"}},
		{"always on again", scale, base, []string{"deploy.scale.maxInstances", "5", "null", "deploy.scale.minInstances", "0", "null"}},
	} {
		var got []string
		for _, ch := range settingChanges(c.from, c.now) {
			got = append(got, ch.Path, string(ch.From), string(ch.To))
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				break
			}
		}
		// Each change put back leaves nothing to deploy.
		out := c.now
		for i := 0; i < len(c.want); i += 3 {
			var err error
			if out, err = restoreSetting(out, c.from, c.want[i]); err != nil {
				t.Fatal(err)
			}
		}
		if left := settingChanges(c.from, out); len(left) != 0 {
			t.Errorf("%s: still differs once put back: %+v", c.name, left)
		}
	}

	// Its limit alone goes back to the usual one: the function still scales to zero.
	out, err := restoreSetting(scale, base, "deploy.scale.maxInstances")
	if err != nil || out.Deploy.Scale == nil || out.Deploy.Scale.MaxInstances != 0 {
		t.Errorf("putting the limit back: %v %+v", err, out.Deploy.Scale)
	}
}
