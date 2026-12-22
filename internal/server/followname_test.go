package server

import (
	"testing"

	"github.com/google/uuid"
)

func TestRenamer(t *testing.T) {
	www := Service{ID: uuid.New(), Name: "shop.example.com", Slug: "shop-example-com"}
	db := Service{ID: uuid.New(), Name: "Postgres", Slug: "postgres"}
	api := Service{ID: uuid.New(), Name: "backend", Slug: "api"}
	for _, c := range []struct{ name, to, value, want string }{
		{"by name", "www", "${{shop.example.com.URL}}/v1", "${{www.URL}}/v1"},
		{"quoted, in other case and with spaces", "www", `${{ "Shop.Example.com".URL }}`, "${{www.URL}}"},
		{"several at once", "www", "${{shop.example.com.A}}${{postgres.B}}${{shop.example.com.C}}", "${{www.A}}${{postgres.B}}${{www.C}}"},
		{"by slug, which stays", "www", "${{shop-example-com.URL}}", "${{shop-example-com.URL}}"},
		{"to a name with spaces and dots", "My shop.net", "${{shop.example.com.URL}}", "${{My shop.net.URL}}"},
		{"to one that cannot be written", "shop {new}", "${{shop.example.com.URL}}", "${{shop-example-com.URL}}"},
		{"to one in quotes", `"shop"`, "${{shop.example.com.URL}}", "${{shop-example-com.URL}}"},
		{"to one that means the shared variables", "Shared", "${{shop.example.com.URL}} ${{shared.URL}}", "${{shop-example-com.URL}} ${{shared.URL}}"},
		{"only another case", "Shop.Example.COM", "${{shop.example.com.URL}}", "${{shop.example.com.URL}}"},
		{"what is no reference", "www", "https://shop.example.com ${shop.example.com.URL}", "https://shop.example.com ${shop.example.com.URL}"},
		{"its own and nobody's", "www", "${{URL}} ${{gone.URL}}", "${{URL}} ${{gone.URL}}"},
	} {
		after := www
		after.Name = c.to
		if got := renamer([]Service{www, db, api}, []Service{after, db, api})(c.value); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// A name that is another's slug: what led to that one goes on doing so, whichever was made first.
	main := api
	main.Name = "main"
	taker := www
	taker.Name = "api"
	for _, order := range [][2][]Service{{{main, www}, {main, taker}}, {{www, main}, {taker, main}}} {
		anew := renamer(order[0], order[1])
		is := servicesByScope(order[1])
		for value, want := range map[string]uuid.UUID{"${{api.URL}}": main.ID, "${{main.URL}}": main.ID, "${{shop.example.com.URL}}": www.ID, "${{shop-example-com.URL}}": www.ID} {
			if got := refRe.FindStringSubmatch(anew(value)); is[refScope(got[1])].ID != want {
				t.Errorf("%s became %s, which leads to %s", value, got[0], is[refScope(got[1])].Name)
			}
		}
	}
}
