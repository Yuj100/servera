package server

import (
	"context"
	"strings"
	"testing"
)

// A generated domain is <service>-<project>, with -<environment> outside the main one; a service
// named as its project gets <project> alone (a project made from one repository).
func TestGeneratedHost(t *testing.T) {
	s := &Server{cfg: Config{BaseDomain: "apps.example.com"}}
	p := Project{Slug: "shop"}
	prod := Environment{Slug: "production"}
	stage := Environment{Slug: "staging"}
	for _, c := range []struct {
		service string
		env     Environment
		main    bool
		want    string
	}{
		{"api", prod, true, "api-shop.apps.example.com"},
		{"shop", prod, true, "shop.apps.example.com"},
		{"shop", stage, false, "shop-staging.apps.example.com"},
		{"api", stage, false, "api-shop-staging.apps.example.com"},
	} {
		if got := s.generatedHost(context.Background(), Service{Slug: c.service}, p, c.env, c.main); got != c.want {
			t.Errorf("%s in %s: %s, want %s", c.service, c.env.Slug, got, c.want)
		}
	}
	// One that was renamed is called by its present name, one whose slug only got a number is not.
	for _, c := range []struct{ name, slug, service, want string }{
		{"Store", "shop", "api", "api-store"},
		{"Store", "shop", "shop", "store"},
		{"Store", "shop", "store", "store"},
		{"Shop", "shop-2", "api", "api-shop-2"},
		{"商店", "shop", "api", "api-shop"},
		{"s3", "s3", "s3", "s3-s3"}, // s3.<apps domain> is the storage gateway's
	} {
		got := s.generatedHost(context.Background(), Service{Slug: c.service}, Project{Name: c.name, Slug: c.slug}, prod, true)
		if got != c.want+".apps.example.com" {
			t.Errorf("%s in %s (%s): %s, want %s", c.service, c.name, c.slug, got, c.want)
		}
	}
	long := strings.Repeat("a", 40)
	got := s.generatedHost(context.Background(), Service{Slug: long}, Project{Slug: long + "b"}, prod, true)
	if label := strings.TrimSuffix(got, ".apps.example.com"); len(label) > 63 || strings.HasSuffix(label, "-") {
		t.Errorf("a long name is cut to a valid label: %q", label)
	}
}
