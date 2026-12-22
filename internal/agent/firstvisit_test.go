package agent

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// A made-up key, in two pieces so that nobody's scanner takes it for real.
const madeUpKey = "sk_" + "live_51MadeUpForThisTest00aBcD"

// These tests run in a bubble with its own clock (testing/synctest), over connections in memory: the visit
// keeps its real times, and a test of twenty seconds takes none.

type site map[string]http.HandlerFunc

func says(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func file(contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		fmt.Fprint(w, body)
	}
}

func leads(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}
}

func after(d time.Duration, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(d):
			h(w, r)
		case <-r.Context().Done():
		}
	}
}

// nothing takes the request and hangs up.
func nothing(w http.ResponseWriter, _ *http.Request) {
	if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
		c.Close()
	}
}

// times answers with first for the first n requests, then with then.
func times(n int32, first, then http.HandlerFunc) http.HandlerFunc {
	var seen atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if seen.Add(1) <= n {
			first(w, r)
			return
		}
		then(w, r)
	}
}

// memory is a listener whose connections never leave the process.
type memory struct {
	conns chan net.Conn
	done  chan struct{}
}

func (m memory) Accept() (net.Conn, error) {
	select {
	case c := <-m.conns:
		return c, nil
	case <-m.done:
		return nil, net.ErrClosed
	}
}
func (m memory) Close() error   { close(m.done); return nil }
func (m memory) Addr() net.Addr { return &net.TCPAddr{} }

func (m memory) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	here, there := net.Pipe()
	select {
	case m.conns <- there:
		return here, nil
	case <-m.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func serve(t *testing.T, s site) *visited {
	t.Helper()
	at := memory{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := s[r.URL.Path]; h != nil {
			h(w, r)
			return
		}
		says(404, "Not found")(w, r)
	})}
	go func() { _ = srv.Serve(at) }()
	v := newVisited("192.0.2.80")
	v.client.Transport.(*http.Transport).DialContext = at.dial
	t.Cleanup(func() { srv.Close() })
	return v
}

func visitOf(t *testing.T, old, new site, env map[string]string, paths ...string) *visit {
	t.Helper()
	v := &visit{old: serve(t, old), new: serve(t, new), pace: firstVisitPace}
	v.old.patience, v.new.env = v.pace.slow, env
	for _, p := range paths {
		v.pages = append(v.pages, protocol.CheckPage{Scheme: "https", Host: "shop.example.com", Path: p, OldPort: 8080, NewPort: 8080})
	}
	return v
}

func bubble(t *testing.T, title string, f func(t *testing.T)) {
	t.Run(title, func(t *testing.T) { synctest.Test(t, f) })
}

func (v *visit) must(t *testing.T) protocol.CheckPagesResult {
	t.Helper()
	res, err := v.run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestFirstVisit(t *testing.T) {
	ok := says(200, "<h1>Shop</h1>")
	for _, c := range []struct {
		title         string
		old, new      http.HandlerFunc
		before, after int
		broken        bool
		note          string
		takes         time.Duration // seconds, about
	}{
		{"the same", ok, ok, 200, 200, false, "", 0},
		{"throws", ok, says(500, "TypeError"), 200, 500, true, "", 20},
		{"throws where a sign-in was asked for", leads("/login"), says(500, ""), 302, 500, true, "", 20},
		{"throws where there was no page", says(404, ""), says(500, ""), 404, 500, true, "", 20},
		{"throws after a while", ok, after(8*time.Second, says(500, "")), 200, 500, true, "", 22},
		{"hangs up", ok, nothing, 200, 0, true, "", 20},
		{"never answers", ok, after(time.Minute, ok), 200, 0, true, "", 20},
		{"is not ready for good", ok, says(503, ""), 200, 503, true, "", 20},
		{"was not ready yet", ok, times(3, says(503, ""), ok), 200, 200, false, "Answered 503 at first.", 6},
		{"errors until what it needs is there", ok, times(5, says(500, ""), ok), 200, 200, false, "Answered 500 at first.", 15},
		{"hung up at first", ok, times(2, nothing, ok), 200, 200, false, "Did not answer at first.", 3},
		{"works at the very end", ok, times(6, says(500, ""), ok), 200, 200, false, "Works again.", 20},
		{"broken before too", says(500, ""), says(500, ""), 500, 500, false, "Does not work on the version before either.", 0},
		{"broken before too, now and then", times(1, ok, says(500, "")), says(500, ""), 500, 500, false, "Does not work on the version before either.", 20},
		{"works now", says(500, ""), ok, 500, 200, false, "", 0},
		{"gone", ok, says(404, ""), 200, 404, false, "Not found now.", 0},
		{"closed", ok, says(403, ""), 200, 403, false, "Not open to everyone now.", 0},
		{"refuses", ok, says(429, ""), 200, 429, false, "Answers 429 now.", 0},
		{"another way of saying no", says(404, ""), says(410, ""), 404, 410, false, "Answers 410 now, 404 before.", 0},
		{"leads elsewhere", ok, leads("https://shop.example.com/login?next=%2F"), 200, 302, false, "Leads to /login now.", 0},
		{"leads to another place", leads("/a"), leads("https://example.net"), 302, 302, false, "Leads to example.net/ now, to /a before.", 0},
		{"leads to a new random place every time", leads("/s/0a1b2c3d4e5f60718293"), leads("/s/9f8e7d6c5b4a39281706"), 302, 302, false, "", 0},
		{"slow in both", after(time.Minute, ok), after(time.Minute, ok), 0, 0, false, "Not compared: the version before took too long.", 8},
		{"slower now", ok, after(12*time.Second, ok), 200, 200, false, "", 12},
		{"slow before", after(time.Minute, ok), ok, 0, 200, false, "Not compared: the version before took too long.", 5},
		{"slow before, broken now", after(time.Minute, ok), says(500, ""), 0, 500, false, "Not compared: the version before took too long.", 5},
	} {
		bubble(t, c.title, func(t *testing.T) {
			start := time.Now()
			got := visitOf(t, site{"/": ok, "/page": c.old}, site{"/": ok, "/page": c.new}, nil, "/", "/page").must(t)
			if d := time.Since(start).Round(time.Second); d != c.takes*time.Second {
				t.Errorf("took %v, want %d s", d, c.takes)
			}
			if p := got.Pages[0]; p.Path != "/" || p.Before != 200 || p.After != 200 || p.Broken || p.Note != "" {
				t.Errorf("the page beside it: %+v", p)
			}
			if p := got.Pages[1]; p.Path != "/page" || p.Before != c.before || p.After != c.after || p.Broken != c.broken || p.Note != c.note {
				t.Errorf("got %+v", p)
			}
			if len(got.Leaks) > 0 {
				t.Errorf("leaks: %+v", got.Leaks)
			}
		})
	}
}

// A page that asks its own public address for something reaches the version before: when that fails, it is
// not the new version's fault. Whoever else is refused at that time is not taken for the page.
func TestFirstVisitOfAPageThatAsksItself(t *testing.T) {
	for _, c := range []struct {
		title        string
		asks, others bool // the page asks for /api/new; a visitor does too
		broken       bool
	}{
		{"it does", true, false, false},
		{"it does not", false, false, true},
		{"a visitor asks for the same", true, true, true},
		{"only a visitor asks", false, true, true},
	} {
		bubble(t, c.title, func(t *testing.T) {
			var mu sync.Mutex
			var log []protocol.HTTPLogEntry
			refuse := func(path string) {
				mu.Lock()
				log = append(log, protocol.HTTPLogEntry{TS: time.Now(), Path: path, Status: 404})
				mu.Unlock()
			}
			ok := says(200, "")
			v := visitOf(t, site{"/": ok}, site{"/": func(w http.ResponseWriter, r *http.Request) {
				if c.asks {
					refuse("/api/new?at=" + time.Now().Format(time.RFC3339Nano))
				}
				says(500, "")(w, r)
			}}, nil, "/")
			v.refused = func(time.Time) []protocol.HTTPLogEntry {
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(log)
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			go func() {
				for tick := time.NewTicker(1700 * time.Millisecond); ; {
					select {
					case <-tick.C:
						refuse("/wp-login.php")
						if c.others {
							refuse("/api/new")
						}
					case <-ctx.Done():
						return
					}
				}
			}()
			p := v.must(t).Pages[0]
			if p.Broken != c.broken || !p.Broken && p.Note != "Answers 500, but asks its own address for /api/new, and that still leads to the version before." {
				t.Errorf("%+v", p)
			}
		})
	}
}

// A page is opened as the edge would for a first visitor, and the app can tell who asks.
func TestFirstVisitAsks(t *testing.T) { synctest.Test(t, testFirstVisitAsks) }

func testFirstVisitAsks(t *testing.T) {
	var asked atomic.Pointer[http.Request]
	h := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a%20b" || r.URL.Path == "/a b" {
			asked.Store(r.Clone(context.Background()))
			w.Header().Set("Set-Cookie", "session=1")
		}
		says(200, "")(w, r)
	}
	visitOf(t, site{"/a b": h}, site{"/a b": h}, nil, "/a%20b", "/a%20b").must(t)
	r := asked.Load()
	if r == nil || r.Host != "shop.example.com" || r.RequestURI != "/a%20b" || r.UserAgent() != "Servera-Check" || r.Header.Get("Cookie") != "" ||
		r.Header.Get("X-Forwarded-For") != "192.0.2.1" || r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-Host") != "shop.example.com" {
		t.Errorf("asked with %+v", r)
	}
}

func TestFirstVisitOfAGoodDeployIsShort(t *testing.T) { synctest.Test(t, testGoodDeployIsShort) }

func testGoodDeployIsShort(t *testing.T) {
	s := site{}
	var paths []string
	for i := range 10 {
		p := fmt.Sprintf("/%d", i)
		paths = append(paths, p)
		s[p] = after(100*time.Millisecond, says(200, `<script src="/app.js"></script>`))
	}
	s["/app.js"] = after(100*time.Millisecond, file("text/javascript", "1"))
	start := time.Now()
	got := visitOf(t, s, s, map[string]string{"KEY": madeUpKey}, paths...).must(t)
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Errorf("ten pages of 100 ms took %v", d)
	}
	if slices.ContainsFunc(got.Pages, func(p protocol.CheckedPage) bool { return p.After != 200 || p.Before != 200 || p.Note != "" }) {
		t.Errorf("%+v", got.Pages)
	}
}

// The lines are those of the moment in which the broken page was opened by itself.
func TestFirstVisitTellsWhatWasPrinted(t *testing.T) { synctest.Test(t, testWhatWasPrinted) }

func testWhatWasPrinted(t *testing.T) {
	ok := says(200, "")
	v := visitOf(t, site{"/": ok, "/checkout": ok}, site{"/": ok, "/checkout": says(500, "")}, nil, "/", "/checkout")
	var windows []time.Duration
	v.new.log = func(_ context.Context, from, to time.Time) []string {
		windows = append(windows, to.Sub(from))
		return []string{"TypeError: prices is undefined"}
	}
	got := v.must(t)
	if p := got.Pages[1]; !p.Broken || len(p.Lines) != 1 || p.Lines[0] != "TypeError: prices is undefined" || len(got.Pages[0].Lines) != 0 {
		t.Errorf("got %+v", got.Pages)
	}
	if len(windows) != 1 || windows[0] != firstVisitPace.printed {
		t.Errorf("read %v of log", windows)
	}
}

// What the app prints may hold its secrets, whole or beyond where a long line is cut.
func TestFirstVisitHidesSecrets(t *testing.T) { synctest.Test(t, testHidesSecrets) }

func testHidesSecrets(t *testing.T) {
	env := map[string]string{"STRIPE_SECRET_KEY": madeUpKey, "PIN": "4711", "DATABASE_URL": "postgres://app:Xk29vb77qq@db/app"}
	ok := says(200, "")
	v := visitOf(t, site{"/": ok, "/a": ok}, site{"/": says(500, ""), "/a": leads("/x/" + madeUpKey)}, env, "/", "/a")
	v.secrets = []string{"PIN"}
	v.new.log = func(context.Context, time.Time, time.Time) []string {
		return []string{"key " + madeUpKey, "pin=4711", "connect postgres://app:Xk29vb77qq@db/app", strings.Repeat("x", 490) + madeUpKey}
	}
	got := v.must(t)
	want := []string{"key ${STRIPE_SECRET_KEY}", "pin=${PIN}", "connect postgres://••••@db/app", strings.Repeat("x", 490) + "${STRIPE_…"}
	if !slices.Equal(got.Pages[0].Lines, want) {
		t.Errorf("lines %q", got.Pages[0].Lines)
	}
	if note := got.Pages[1].Note; strings.Contains(note, madeUpKey) {
		t.Errorf("note %q", note)
	}
}

// An app with one worker that is slow at first is asked for a few pages at a time, never twice for the
// same one, and is not taken for a broken one.
func TestFirstVisitIsGentle(t *testing.T) {
	bubble(t, "one worker, cold", func(t *testing.T) {
		worker := make(chan struct{}, 1) // a mutex would stop the clock of the bubble
		var open, most atomic.Int32
		warm := map[string]bool{}
		s, now, paths := site{}, site{}, []string{}
		for i := range 6 {
			p := fmt.Sprintf("/%d", i)
			paths, s[p] = append(paths, p), says(200, "")
			now[p] = func(w http.ResponseWriter, r *http.Request) {
				most.Store(max(most.Load(), open.Add(1)))
				defer open.Add(-1)
				worker <- struct{}{}
				defer func() { <-worker }()
				if !warm[p] {
					time.Sleep(4 * time.Second)
					warm[p] = true
				}
				says(200, "")(w, r)
			}
		}
		got := visitOf(t, s, now, nil, paths...).must(t)
		time.Sleep(time.Minute)                       // the worker ends what it had begun
		if n := most.Load(); n > visitPagesAtOnce+2 { // and the two files
			t.Errorf("%d requests at once", n)
		}
		for _, p := range got.Pages {
			if p.Broken || p.After != 200 && p.Note != "Not compared: there was no time left." {
				t.Errorf("%+v", p)
			}
		}
	})
	bubble(t, "the version before says nothing at all", func(t *testing.T) {
		s, stuck, paths := site{}, site{}, []string{}
		for i := range 10 {
			p := fmt.Sprintf("/%d", i)
			paths, s[p], stuck[p] = append(paths, p), says(200, ""), after(time.Hour, says(200, ""))
		}
		start := time.Now()
		got := visitOf(t, stuck, s, nil, paths...).must(t)
		if d := time.Since(start); d > 6*time.Second || slices.ContainsFunc(got.Pages, func(p protocol.CheckedPage) bool { return p.Before != 0 || p.After != 200 || p.Broken }) {
			t.Errorf("after %v: %+v", d, got.Pages)
		}
	})
}

func TestFirstVisitFindsSecrets(t *testing.T) {
	env := map[string]string{"STRIPE_SECRET_KEY": madeUpKey, "SHOP": "Acme"}
	page := says(200, `<title>Acme</title><script type="module" crossorigin src="/assets/app.js?v=1&amp;x=2"></script>`)
	withKey := file("text/javascript", `const a="`+madeUpKey+`";`)
	clean := site{"/": page, "/assets/app.js": file("text/javascript", `const a=1`)}
	with := func(more site) site {
		s := site{"/": page, "/assets/app.js": clean["/assets/app.js"]}
		for p, h := range more {
			s[p] = h
		}
		return s
	}
	dotenv := file("application/octet-stream", "PORT=3000\nDB_PASSWORD=hunter22\n")
	git := file("text/plain", "[core]\n\trepositoryformatversion = 0\n")
	for _, c := range []struct {
		title    string
		old, new site
		public   []string
		want     []protocol.Leak
	}{
		{title: "none", old: clean, new: clean},
		{title: "a key in a script", old: clean, new: with(site{"/assets/app.js": withKey}), want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/assets/app.js"}}},
		{title: "a key in the page", old: clean, new: with(site{"/": says(200, `{"key":"`+madeUpKey+`"}`)}), want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/"}}},
		{title: "a key on a page that says no", old: clean, new: with(site{"/": says(404, madeUpKey)}), want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/"}}},
		{title: "before too, in a script with another name", old: site{"/": says(200, `<script src=/old.js></script>`), "/old.js": withKey}, new: with(site{"/assets/app.js": withKey}),
			want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/assets/app.js", Before: true}}},
		{title: "whether before too cannot be told", old: site{"/": says(200, `<script src=/old.js></script>`), "/old.js": nothing}, new: with(site{"/assets/app.js": withKey}),
			want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/assets/app.js"}}},
		{title: "another value before", old: with(site{"/.env": dotenv}), new: with(site{"/.env": file("text/plain", "DB_PASSWORD=hunter33\n")}), want: []protocol.Leak{{Name: "DB_PASSWORD", Path: "/.env"}}},
		{title: "a key on an error page", old: with(site{"/": says(500, "")}), new: with(site{"/": says(500, madeUpKey)}), want: []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/"}}},
		{title: "meant to be public", old: clean, new: with(site{"/assets/app.js": withKey}), public: []string{"STRIPE_SECRET_KEY"}},
		{title: "a .env", old: clean, new: with(site{"/.env": dotenv}), want: []protocol.Leak{{Name: "DB_PASSWORD", Path: "/.env"}}},
		{title: "a .env sent as a page", old: clean, new: with(site{"/.env": says(200, "DB_PASSWORD=hunter22")}), want: []protocol.Leak{{Name: "DB_PASSWORD", Path: "/.env"}}},
		{title: "a .env before too", old: with(site{"/.env": dotenv}), new: with(site{"/.env": dotenv}), want: []protocol.Leak{{Name: "DB_PASSWORD", Path: "/.env", Before: true}}},
		{title: "a .env with nothing secret", old: clean, new: with(site{"/.env": file("text/plain", "PORT=3000\nNAME=shop\n")})},
		{title: "the page for every address", old: clean, new: with(site{"/.env": page, "/.git/config": page})},
		{title: "the repository", old: clean, new: with(site{"/.git/config": git}), want: []protocol.Leak{{Name: ".git", Path: "/.git/config"}}},
		{title: "the repository, on purpose", old: clean, new: with(site{"/.git/config": git}), public: []string{".git"}},
		{title: "a script of another site", old: clean, new: with(site{"/": says(200, `<script src="https://cdn.example.net/x.js"></script><script src="//cdn.example.net/x.js"></script>`), "/x.js": withKey})},
	} {
		bubble(t, c.title, func(t *testing.T) {
			v := visitOf(t, c.old, c.new, env, "/")
			v.public = c.public
			got := v.must(t)
			if !slices.Equal(got.Leaks, c.want) {
				t.Errorf("found %+v, want %+v", got.Leaks, c.want)
			}
			if got.Pages[0].Broken {
				t.Errorf("a leak breaks no page: %+v", got.Pages[0])
			}
		})
	}
}

// The first deploy has nothing to be compared with, and may show a secret all the same.
func TestFirstVisitWithoutAVersionBefore(t *testing.T) {
	bubble(t, "a secret", func(t *testing.T) {
		v := visitOf(t, nil, site{"/": says(200, madeUpKey)}, map[string]string{"KEY": madeUpKey}, "/")
		v.old = nil
		if got := v.must(t); !slices.Equal(got.Leaks, []protocol.Leak{{Name: "KEY", Path: "/"}}) || got.Pages[0].Broken {
			t.Errorf("%+v", got)
		}
	})
	bubble(t, "never answers", func(t *testing.T) {
		start := time.Now()
		v := visitOf(t, nil, site{"/": after(time.Hour, says(200, ""))}, nil, "/")
		v.old = nil
		if got := v.must(t); len(got.Leaks) > 0 || time.Since(start) > 6*time.Second {
			t.Errorf("%+v after %v", got, time.Since(start))
		}
	})
}

func TestFirstVisitEnds(t *testing.T) {
	hang := after(time.Hour, says(200, ""))
	ok := says(200, "")
	bubble(t, "called off", func(t *testing.T) {
		v := visitOf(t, site{"/": ok}, site{"/": hang}, nil, "/")
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(7*time.Second, cancel)
		start := time.Now()
		if _, err := v.run(ctx); err == nil || time.Since(start) != 7*time.Second {
			t.Errorf("%v after %v", err, time.Since(start))
		}
	})
	bubble(t, "nothing is lost at the end", func(t *testing.T) { // broken, slow and full of files at once
		page := says(200, `<script src="/slow.js"></script>`)
		v := visitOf(t, site{"/": ok, "/slow": ok}, site{"/": page, "/slow": hang, "/slow.js": hang, "/.env": file("text/plain", "STRIPE="+madeUpKey)}, map[string]string{"STRIPE": madeUpKey}, "/", "/slow")
		start := time.Now()
		got := v.must(t)
		if d := time.Since(start); d > firstVisitPace.all || !got.Pages[1].Broken || len(got.Leaks) != 1 {
			t.Errorf("after %v: %+v", d, got)
		}
	})
	bubble(t, "ten that never answer", func(t *testing.T) {
		old, now, paths := site{}, site{}, []string{}
		for i := range 10 {
			p := fmt.Sprintf("/%d", i)
			old[p], now[p], paths = ok, hang, append(paths, p)
		}
		start := time.Now()
		got := visitOf(t, old, now, nil, paths...).must(t)
		if d := time.Since(start); d > firstVisitPace.all || !slices.ContainsFunc(got.Pages, func(p protocol.CheckedPage) bool { return p.Broken }) {
			t.Errorf("after %v: %+v", d, got.Pages)
		}
	})
}

func TestPrintable(t *testing.T) {
	if got := strings.Map(printable, "a\x00b\tc\x1b\u0085d"); got != "ab cd" {
		t.Errorf("%q", got)
	}
}

func TestPageScripts(t *testing.T) {
	p := protocol.CheckPage{Host: "shop.example.com", Path: "/a/b"}
	got := pageScripts(p, []byte(`<script async src="/one.js"></script><SCRIPT SRC='two.js?a=1&amp;b=2'></SCRIPT><script src=https://shop.example.com/three.js></script>
		<script data-src="/no.js"></script><script>var src="/no.js"</script><script src="data:text/javascript,1"></script>
		<link rel="modulepreload" href="/four.js"><link as=script rel=preload href=/five.js><link rel="stylesheet" href="/no.css"><script src="/one.js"></script>
		<!-- <script src="/no.js"></script> --><textarea><script src="/no.js"></script></textarea><script type="application/json" src="/no.js"></script>`))
	if want := []string{"/one.js", "/a/two.js?a=1&b=2", "/three.js", "/four.js", "/five.js"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
