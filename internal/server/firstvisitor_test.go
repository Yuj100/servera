package server

import (
	"slices"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

func TestHeldDetail(t *testing.T) {
	broken := func(path string, after int) CheckedPage {
		return CheckedPage{Path: path, Before: 200, After: after, Broken: true}
	}
	fine := CheckedPage{Path: "/", Before: 200, After: 200}
	for name, c := range map[string]struct {
		check DeploymentCheck
		want  string
	}{
		"nothing wrong": {DeploymentCheck{Pages: []CheckedPage{fine, {Path: "/old", Before: 200, After: 404, Note: "Not found now."}},
			Leaks: []CheckedLeak{{Name: "API_KEY", Path: "/app.js", Before: true}}}, ""},
		"one page": {DeploymentCheck{Pages: []CheckedPage{fine, broken("/checkout", 500)}},
			"Not switched: /checkout answers 500 on the new version. Visitors still have the version before."},
		"no answer": {DeploymentCheck{Pages: []CheckedPage{broken("/checkout", 0)}},
			"Not switched: /checkout answers nothing on the new version. Visitors still have the version before."},
		"two pages": {DeploymentCheck{Pages: []CheckedPage{broken("/checkout", 500), broken("/cart", 0)}},
			"Not switched: /checkout answers 500 on the new version, and /cart answers nothing. Visitors still have the version before."},
		"many pages": {DeploymentCheck{Pages: []CheckedPage{broken("/", 502), broken("/a", 500), broken("/b", 500), broken("/c", 500)}},
			"Not switched: / answers 502 on the new version, and 3 other pages are broken too. Visitors still have the version before."},
		"at another address": {DeploymentCheck{Pages: []CheckedPage{{Host: "admin.example.com", Path: "/users", Before: 200, After: 500, Broken: true}}},
			"Not switched: admin.example.com/users answers 500 on the new version. Visitors still have the version before."},
		"a secret": {DeploymentCheck{Pages: []CheckedPage{fine}, Leaks: []CheckedLeak{{Name: "STRIPE_SECRET_KEY", Path: "/assets/app.js"}}},
			"Not switched: STRIPE_SECRET_KEY can be read in /assets/app.js. Visitors still have the version before."},
		"two secrets in one file": {DeploymentCheck{Leaks: []CheckedLeak{{Name: "A_KEY", Path: "/.env"}, {Name: "B_KEY", Path: "/.env"}}},
			"Not switched: A_KEY and B_KEY can be read in /.env. Visitors still have the version before."},
		"two secrets in two files": {DeploymentCheck{Leaks: []CheckedLeak{{Name: "A_KEY", Path: "/.env"}, {Name: "B_KEY", Path: "/app.js"}}},
			"Not switched: A_KEY can be read in /.env, and B_KEY in /app.js. Visitors still have the version before."},
		"many secrets": {DeploymentCheck{Leaks: []CheckedLeak{{Name: "A_KEY", Path: "/.env"}, {Name: "B_KEY", Path: "/app.js"}, {Name: "C_KEY", Path: "/"}}},
			"Not switched: A_KEY can be read in /.env, and 2 other secrets can be read too. Visitors still have the version before."},
		"the code": {DeploymentCheck{Leaks: []CheckedLeak{{Name: ".git", Path: "/.git/config"}}},
			"Not switched: the source code can be read in /.git. Visitors still have the version before."},
		"both": {DeploymentCheck{Pages: []CheckedPage{broken("/checkout", 500)}, Leaks: []CheckedLeak{{Name: "A_KEY", Path: "/app.js"}}},
			"Not switched: /checkout answers 500 on the new version; A_KEY can be read in /app.js. Visitors still have the version before."},
	} {
		if c.want == "" {
			if got := c.check.finding(); got != "" {
				t.Errorf("%s: %q holds a deployment", name, got)
			}
		} else if got := c.check.heldDetail(); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

func TestPublicDetail(t *testing.T) {
	broken := []CheckedPage{{Path: "/a", Before: 200, After: 500, Broken: true}}
	leaks := []CheckedLeak{{Name: "A_KEY", Path: "/app.js"}}
	for want, c := range map[string]DeploymentCheck{
		"Not switched: /a answers 500 on the new version":                                    {Pages: broken},
		"Not switched: a secret can be read by everybody":                                    {Leaks: leaks},
		"Not switched: /a answers 500 on the new version; a secret can be read by everybody": {Pages: broken, Leaks: leaks},
	} {
		if got := c.publicDetail(); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestCheckSummary(t *testing.T) {
	page := func(path string, before, after int, note string) CheckedPage {
		return CheckedPage{Path: path, Before: before, After: after, Note: note}
	}
	for want, c := range map[string]DeploymentCheck{
		"Opened / on both versions: the same":       {Result: checkPassed, Pages: []CheckedPage{page("/", 200, 200, "")}},
		"Opened / on both versions":                 {Result: checkHeld, Pages: []CheckedPage{page("/", 200, 200, "")}, Leaks: []CheckedLeak{{Name: "A", Path: "/"}}},
		"Opened 2 pages on both versions: the same": {Result: checkPassed, Pages: []CheckedPage{page("/", 200, 200, ""), page("/a", 404, 404, "")}},
		"Opened 2 pages on both versions: /a not found now": {Result: checkPassed, Pages: []CheckedPage{page("/", 200, 200, ""),
			page("/a", 200, 404, "Not found now.")}},
		"Opened 2 pages on both versions: /a answers 500, 200 before": {Result: checkHeld, Pages: []CheckedPage{page("/", 200, 200, ""),
			{Path: "/a", Before: 200, After: 500, Broken: true}}},
		"Opened 6 pages on both versions: /a not found now; /b not found now; /c not found now; /d not found now; 1 more differ": {Result: checkPassed, Pages: []CheckedPage{
			page("/", 200, 200, ""), page("/a", 200, 404, "Not found now."), page("/b", 200, 404, "Not found now."),
			page("/c", 200, 404, "Not found now."), page("/d", 200, 404, "Not found now."), page("/e", 200, 404, "Not found now.")}},
		"Pages not compared for want of time.": {Result: checkHeld, Pages: []CheckedPage{page("/", 0, 200, "Not compared: the version before took too long.")},
			Leaks: []CheckedLeak{{Name: "A", Path: "/app.js"}}},
		"Opened 1 page on both versions: / answers nothing, 200 before. Not compared for want of time: 2": {Result: checkHeld, Pages: []CheckedPage{
			{Path: "/", Before: 200, Broken: true}, page("/a", 200, 0, "Not compared: there was no time left."), page("/b", 0, 200, "Not compared: the version before took too long.")}},
		"Pages not checked. It took longer than 30 seconds.": {Result: checkSkipped, Why: "It took longer than 30 seconds."},
		uncheckedWhy: {Result: checkSkipped, Why: uncheckedWhy},
	} {
		if got := c.summary(); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

// What is opened: the front page of the busiest address, then today's pages by visits, then older ones.
func TestChoosePages(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	port := 9000
	hosts := []visitHost{{name: "shop.example.com", scheme: "https", old: 8080, new: 3000}, {name: "*.example.com", scheme: "https", old: 8080, new: 3000},
		{name: "admin.example.com", scheme: "http", old: port, new: port}}
	count := func(host, path string, opened int, ago time.Duration) protocol.PageCount {
		return protocol.PageCount{Host: host, Path: path, Opened: opened, SeenAt: now.Add(-ago)}
	}
	paths := func(pages []protocol.CheckPage) (out []string) {
		for _, p := range pages {
			out = append(out, p.Host+p.Path)
		}
		return out
	}

	pages, main := choosePages(hosts, nil, now)
	if want := []string{"shop.example.com/"}; main != "shop.example.com" || !slices.Equal(paths(pages), want) {
		t.Errorf("nobody came yet: %s, %v", main, paths(pages))
	}
	if pages, _ := choosePages([]visitHost{{name: "*.example.com"}}, nil, now); len(pages) != 0 {
		t.Errorf("a wildcard alone has no address to open: %v", paths(pages))
	}

	counts := []protocol.PageCount{
		count("shop.example.com", "/", 90, time.Hour), count("shop.example.com", "/cart", 40, time.Hour), count("shop.example.com", "/about", 5, 2*time.Hour),
		count("shop.example.com", "/last-week", 500, 5*24*time.Hour),
		count("blue.example.com", "/cart", 30, time.Hour),         // the same page of the same service, under another name
		count("admin.example.com", "/cart", 6, time.Hour),         // another port: another page
		count("elsewhere.test", "/cart", 1000, time.Hour),         // no longer a domain of the service
		count("shop.example.com", "/logout", 70, time.Hour),       // counted by an agent from before a rule
		count("a.b.example.com", "/deep", 70, time.Hour),          // a wildcard covers one label
		count("shop.example.com", "/reset?token=1", 9, time.Hour), // never with a query
	}
	pages, main = choosePages(hosts, counts, now)
	want := []string{"shop.example.com/", "shop.example.com/cart", "admin.example.com/cart", "shop.example.com/about", "shop.example.com/last-week"}
	if main != "shop.example.com" || !slices.Equal(paths(pages), want) {
		t.Errorf("main %s, pages\n got %v\nwant %v", main, paths(pages), want)
	}
	if p := pages[2]; p.OldPort != port || p.NewPort != port || p.Scheme != "http" {
		t.Errorf("the port and scheme of its own domain: %+v", p)
	}
	if p := pages[1]; p.OldPort != 8080 || p.NewPort != 3000 || p.Scheme != "https" {
		t.Errorf("each version's own port: %+v", p)
	}

	// Under a wildcard the busiest name people used stands for it.
	if pages, main = choosePages(hosts[1:2], counts, now); main != "shop.example.com" || pages[0].Host != "shop.example.com" || pages[0].Path != "/" {
		t.Errorf("wildcard: %s, %v", main, paths(pages))
	}

	counts = nil
	for i := range 40 {
		counts = append(counts, count("shop.example.com", "/p"+string(rune('a'+i%26))+string(rune('a'+i/26)), 100-i, time.Hour))
	}
	if pages, _ = choosePages(hosts, counts, now); len(pages) != 10 || pages[0].Path != "/" || pages[9].Path != "/pia" {
		t.Errorf("ten in all, the front page first: %v", paths(pages))
	}
}

// The check of new versions is on when nothing is said, so for that one switch false is a value.
func TestPageCheckSwitch(t *testing.T) {
	on, off := true, false
	set := func(v *bool) (c model.ServiceConfig) { c.Deploy.PageCheck = v; return c }
	if len(settingChanges(set(nil), set(&on))) != 0 || configSections(set(nil))["deploy"] != configSections(set(&on))["deploy"] {
		t.Error("saying that it is on is a change")
	}
	got := settingChanges(set(nil), set(&off))
	if len(got) != 1 || got[0].Path != "deploy.pageCheck" || string(got[0].From) != "null" || string(got[0].To) != "false" {
		t.Errorf("turned off: %+v", got)
	}
	if configSections(set(nil))["deploy"] == configSections(set(&off))["deploy"] {
		t.Error("turning it off is no change")
	}
	if got = settingChanges(set(&off), set(nil)); len(got) != 1 || string(got[0].From) != "false" || string(got[0].To) != "null" {
		t.Errorf("turned on again: %+v", got)
	}
	back, err := restoreSetting(set(nil), set(&off), "deploy.pageCheck")
	if err != nil || back.Deploy.ChecksPages() {
		t.Errorf("discarding turns it off again: %+v %v", back.Deploy.PageCheck, err)
	}
}

func TestMarkdownText(t *testing.T) {
	if got, want := markdownText("/[x](https://e.test)_a_@b"), `/\[x\](https://e.test)\_a\_&#64;b`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
