package agent

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

func pageLine(ts time.Time, ip, method, host, uri string, status int, contentType string) []byte {
	return []byte(fmt.Sprintf(`{"ts":%d,"request":{"client_ip":%q,"method":%q,"host":%q,"uri":%q},"status":%d,"resp_headers":{"Content-Type":[%q]}}`,
		ts.Unix(), ip, method, host, uri, status, contentType))
}

func TestPagesPeopleOpen(t *testing.T) {
	a := NewAccessLog("", nil)
	a.SetRoutes([]protocol.Route{{Host: "shop.example.com", ServiceID: "svc", EnvironmentID: "env"}, {Host: "*.example.org", ServiceID: "other", EnvironmentID: "env"}})
	now := time.Now()
	const page = "text/html; charset=utf-8"
	visit := func(uri string, times int, ips ...string) {
		for range times {
			for _, ip := range ips {
				a.ingest(pageLine(now, ip, "GET", "shop.example.com", uri, 200, page))
			}
		}
	}
	three := []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}
	visit("/", 2, three...)
	visit("/checkout?cart=9", 3, three...)
	visit("/reset-by-mail/x", 9, "192.0.2.1", "192.0.2.2")                                           // two people: never told
	visit("/one-household", 9, "2001:db8:1:1::1", "2001:db8:1:1::2", "2001:db8:1:1::3", "192.0.2.1") // two again
	visit("/many", 1, "2001:db8:1:1::1", "2001:db8:1:2::1", "::ffff:192.0.2.1", "192.0.2.1")         // three
	visit("/account/logout", 5, three...)                                                            // does something
	for _, ip := range three {
		a.ingest(pageLine(now, ip, "POST", "shop.example.com", "/buy", 200, page))
		a.ingest(pageLine(now, ip, "GET", "shop.example.com", "/api/cart", 200, "application/json"))
		a.ingest(pageLine(now, ip, "GET", "shop.example.com", "/gone", 404, page))
		a.ingest(pageLine(now, ip, "GET", "shop.example.com", "/old", 302, page))
		a.ingest(pageLine(now, ip, "GET", "shop.example.com", "/never-seen", 304, ""))
		a.ingest(pageLine(now, ip, "GET", "shop.example.com", "/", 304, "")) // the browser has it: opened all the same
		a.ingest(pageLine(now, ip, "GET", "t1.example.org", "/", 200, page))
	}
	got := a.Pages(protocol.PagesRequest{ServiceID: "svc", EnvironmentID: "env"})
	var text []string
	for _, p := range got {
		text = append(text, fmt.Sprintf("%s%s %d", p.Host, p.Path, p.Opened))
	}
	if want := []string{"shop.example.com/ 9", "shop.example.com/checkout 9", "shop.example.com/many 4"}; !slices.Equal(text, want) {
		t.Fatalf("pages: %v, want %v", text, want)
	}
	if all := a.Pages(protocol.PagesRequest{}); len(all) != 4 {
		t.Fatalf("of every service: %+v", all)
	}
	for _, c := range a.pages[accessTarget{"svc", "env"}] {
		if c.known && c.from != nil {
			t.Fatal("addresses are kept no longer than they are needed")
		}
	}
	a.pruneOnce(now.Add(time.Minute).Unix())
	if all := a.Pages(protocol.PagesRequest{}); len(all) != 0 {
		t.Fatalf("after a day without a visit: %+v", all)
	}
}

func TestPageCountOverADay(t *testing.T) {
	start := time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)
	c := &pageCount{}
	for h := range 30 { // two visits every hour, for thirty hours
		c.add(start.Add(time.Duration(h)*time.Hour), "192.0.2.1")
		c.add(start.Add(time.Duration(h)*time.Hour), "192.0.2.1")
	}
	end := start.Add(29 * time.Hour)
	if n := c.opened(end); n != 48 {
		t.Errorf("the last day: %d, want 48", n)
	}
	c.add(end.Add(-2*time.Hour), "192.0.2.1") // a late line counts now
	if n := c.opened(end); n != 49 {
		t.Errorf("with a late line: %d, want 49", n)
	}
	if n := c.opened(end.Add(20 * time.Hour)); n != 9 { // the last four hours, and the late line
		t.Errorf("twenty hours later: %d, want 9", n)
	}
	if n := c.opened(end.Add(60 * time.Hour)); n != 0 {
		t.Errorf("days later: %d", n)
	}
	if !c.seen.Equal(end) {
		t.Errorf("last seen %v", c.seen)
	}
}

func TestPagesMakeRoom(t *testing.T) {
	a := NewAccessLog("", nil)
	a.SetRoutes([]protocol.Route{{Host: "shop.example.com", ServiceID: "svc", EnvironmentID: "env"}})
	now := time.Now()
	for i := range 3 {
		a.ingest(pageLine(now, fmt.Sprintf("192.0.2.%d", i), "GET", "shop.example.com", "/real", 200, "text/html"))
	}
	for i := range 5 * pagesPerService { // somebody trying addresses
		a.ingest(pageLine(now, "192.0.2.9", "GET", "shop.example.com", fmt.Sprintf("/try/%d", i), 200, "text/html"))
	}
	if n := len(a.pages[accessTarget{"svc", "env"}]); n > pagesPerService {
		t.Errorf("%d pages are kept", n)
	}
	if got := a.Pages(protocol.PagesRequest{}); len(got) != 1 || got[0].Path != "/real" {
		t.Errorf("the page people open was forgotten: %+v", got)
	}
}
