package cli

import (
	"strings"
	"testing"
)

// A name that several services answer to is never taken for one of them, unless it is all that service has.
func TestPickService(t *testing.T) {
	list := func(pairs ...string) []CanvasService {
		out := make([]CanvasService, len(pairs)/2)
		for i := range out {
			out[i].Service.ID, out[i].Service.Name, out[i].Service.Slug = "id-"+pairs[2*i+1], pairs[2*i], pairs[2*i+1]
		}
		return out
	}
	for _, c := range []struct {
		services []CanvasService
		ref      string
		want     string // a slug, or a part of the refusal after "!"
	}{
		{list("api", "api", "Postgres", "postgres-2"), "postgres", "postgres-2"},
		{list("two", "one", "two", "two", "two", "two-2"), "TWO", "two"},
		{list("two", "one", "two", "two-2"), "two", "!one (called two), two-2 (called two)"},
		{list("old", "web", "web", "web-2"), "web", "!id-web (called old), web-2 (called web)"},
		{list("old", "web", "web", "web-2"), "id-web", "web"},
		{list("api", "api"), "web", ""},
	} {
		s, err := pickService(c.services, c.ref)
		got := ""
		if s != nil {
			got = s.Service.Slug
		}
		if says, refused := strings.CutPrefix(c.want, "!"); refused {
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("%s: %q, %v; want a refusal with %q", c.ref, got, err, says)
			}
		} else if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.ref, got, err, c.want)
		}
	}
}
