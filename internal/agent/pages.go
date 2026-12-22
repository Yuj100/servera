package agent

import (
	"cmp"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/servera-build/servera/internal/pagecheck"
	"github.com/servera-build/servera/internal/protocol"
)

// Which pages people open, for the first visit of the next deploy (ADR 0105). Counted from the access log,
// in memory, for the last day.

const (
	pagesPerService = 500 // counted
	pagesTold       = 50  // told, of each service: the ones opened most
	pageVisitors    = 3   // different addresses that must have opened a page
)

type pageKey struct{ host, path string }

type pageCount struct {
	hours [24]int // by hour of the day, the current one last written
	hour  int64   // hours since 1970, of the last visit
	seen  time.Time
	// from are the addresses that opened it, only until there are enough of them: a link meant for one
	// person, such as a password reset, is opened from one or two and never told.
	from  []netip.Prefix
	known bool
}

// add counts a visit. Access log lines may come a little out of order; one from an earlier hour counts
// for the current one.
func (c *pageCount) add(ts time.Time, ip string) {
	c.turn(ts)
	c.hours[c.hour%24]++
	if ts.After(c.seen) {
		c.seen = ts
	}
	if c.known {
		return
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return
	}
	a = a.Unmap().WithZone("")
	bits := a.BitLen()
	if a.Is6() {
		bits = 64 // a household has that many
	}
	p, _ := a.Prefix(bits)
	if !slices.Contains(c.from, p) {
		c.from = append(c.from, p)
	}
	if len(c.from) >= pageVisitors {
		c.known, c.from = true, nil
	}
}

// turn moves on to ts's hour: the hours between had no visits.
func (c *pageCount) turn(ts time.Time) {
	hour := ts.Unix() / 3600
	if hour <= c.hour {
		return
	}
	for h := max(c.hour+1, hour-23); h <= hour; h++ {
		c.hours[h%24] = 0
	}
	c.hour = hour
}

// opened is how often it was opened in the day before now.
func (c *pageCount) opened(now time.Time) int {
	if now.Unix()/3600-c.hour >= 24 {
		return 0
	}
	c.turn(now)
	n := 0
	for _, v := range c.hours {
		n += v
	}
	return n
}

// openedPage is the page a request opened as people do: with GET, answered with HTML. known is set
// for an answer that says the browser has it already, which counts only for a page seen before.
func openedPage(e *caddyEntry) (page string, known bool) {
	if e.Request.Method != http.MethodGet {
		return "", false
	}
	switch {
	case e.Status == http.StatusNotModified:
		return pagecheck.Path(e.Request.URI), true
	case e.Status >= 200 && e.Status < 300 && strings.HasPrefix(strings.ToLower(first(e.RespHeaders, "Content-Type")), "text/html"):
		return pagecheck.Path(e.Request.URI), false
	}
	return "", false
}

func (a *AccessLog) countPageLocked(t accessTarget, k pageKey, known bool, ts time.Time, ip string) {
	pages := a.pages[t]
	c := pages[k]
	if c == nil {
		if known {
			return
		}
		if pages == nil {
			pages = map[pageKey]*pageCount{}
			if a.pages == nil {
				a.pages = map[accessTarget]map[pageKey]*pageCount{}
			}
			a.pages[t] = pages
		}
		if len(pages) >= pagesPerService {
			forgetPages(pages, ts)
		}
		c = &pageCount{}
		pages[k] = c
	}
	c.add(ts, ip)
}

// forgetPages makes room: a tenth of the pages goes, those that few opened first. A site with more pages
// than are counted loses the ones that would not have been told.
func forgetPages(pages map[pageKey]*pageCount, now time.Time) {
	type row struct {
		k      pageKey
		c      *pageCount
		opened int
	}
	rows := make([]row, 0, len(pages))
	for k, c := range pages {
		rows = append(rows, row{k, c, c.opened(now)})
	}
	slices.SortFunc(rows, func(a, b row) int {
		if a.c.known != b.c.known {
			if a.c.known {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(a.opened, b.opened), a.c.seen.Compare(b.c.seen))
	})
	for _, r := range rows[:pagesPerService/10] {
		delete(pages, r.k)
	}
}

func (a *AccessLog) prunePagesLocked(cutoff time.Time) {
	for t, pages := range a.pages {
		for k, c := range pages {
			if c.seen.Before(cutoff) {
				delete(pages, k)
			}
		}
		if len(pages) == 0 {
			delete(a.pages, t)
		}
	}
}

// Pages tells which pages people opened in the last day, of one service or of all, the ones opened
// most first.
func (a *AccessLog) Pages(req protocol.PagesRequest) []protocol.PageCount {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []protocol.PageCount{}
	for t, pages := range a.pages {
		if req.ServiceID != "" && t != (accessTarget{req.ServiceID, req.EnvironmentID}) {
			continue
		}
		var own []protocol.PageCount
		for k, c := range pages {
			if n := c.opened(now); c.known && n > 0 {
				own = append(own, protocol.PageCount{ServiceID: t.service, EnvironmentID: t.env, Host: k.host, Path: k.path, Opened: n, SeenAt: c.seen})
			}
		}
		slices.SortFunc(own, func(a, b protocol.PageCount) int {
			return cmp.Or(cmp.Compare(b.Opened, a.Opened), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Path, b.Path))
		})
		out = append(out, own[:min(len(own), pagesTold)]...)
	}
	return out
}
