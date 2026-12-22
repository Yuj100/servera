package agent

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/pagecheck"
	"github.com/servera-build/servera/internal/protocol"
)

// The first visit of a deploy (ADR 0105): the pages people open, opened on the version that serves and on
// the one that is about to, and compared. It decides nothing about the deploy; it says what it saw.

// visitPace are a visit's times. Tests shorten them.
type visitPace struct {
	tries    []time.Duration // when a page that did not answer well is opened again, counted from its first try
	sure     int             // an error seen this often in a row is one
	patience time.Duration   // how long a page may not be ready (no answer, 502 to 504) before that is an error too
	slow     time.Duration   // when neither version has answered, the page is not compared
	settle   time.Duration   // once a page is broken for certain, how long the others may still take
	reading  time.Duration   // how long reading the pages' scripts may go on after the pages
	all      time.Duration   // the end, whatever is still open
	printed  time.Duration   // how long an app may take to print what went wrong after it answered
}

var firstVisitPace = visitPace{
	tries: []time.Duration{0, 2 * time.Second, 5 * time.Second, 9 * time.Second, 13 * time.Second, 17 * time.Second},
	sure:  3, patience: 20 * time.Second, slow: 3 * time.Second, settle: 2 * time.Second,
	reading: 4 * time.Second, all: 25 * time.Second, printed: 300 * time.Millisecond,
}

const (
	visitAtOnce    = 4       // pages opened at a time: an app may have one worker, and visitors
	visitPageBytes = 1 << 20 // read of a page
	visitFileBytes = 4 << 20 // read of a script
	visitAllBytes  = 8 << 20 // read of all scripts of a version
	visitScripts   = 80
	visitLogPages  = 3  // broken pages whose log lines are fetched
	visitLogLines  = 20 // lines of each
	// visitFrom stands for the visitor's address: one that is nobody's (RFC 5737).
	visitFrom  = "192.0.2.1"
	visitAgent = "Servera-Check"
)

// visited is one version of the service.
type visited struct {
	ip     string
	env    map[string]string
	client *http.Client
	log    func(ctx context.Context, from, to time.Time) []string
}

func newVisited(ip string) *visited {
	return &visited{ip: ip, client: &http.Client{
		// Straight to the container: no proxy of the agent's own surroundings, every request on a connection
		// of its own (Go quietly repeats one that fails on a used connection), uncompressed unless the app insists.
		Transport:     &http.Transport{DisableCompression: true, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// answer is what a version said to one request.
type answer struct {
	status  int    // 0: nothing
	leadsTo string // a redirect's target, without its query
	took    time.Duration
	html    bool
	body    []byte
}

func (a answer) broken() bool { return a.status == 0 || a.status >= 500 }

// unready answers may only mean that the app is still getting ready, or something in front of it.
func (a answer) unready() bool {
	return a.status == 0 || a.status >= http.StatusBadGateway && a.status <= http.StatusGatewayTimeout
}

// open asks for a path as the edge would for a visitor who comes for the first time: no cookies, the site's
// own name, and who asks.
func (v *visited) open(ctx context.Context, p protocol.CheckPage, port int, path string, limit int64) answer {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(v.ip, strconv.Itoa(port))+path, nil)
	if err != nil {
		return answer{}
	}
	req.Host = p.Host
	for k, val := range map[string]string{
		"User-Agent": visitAgent, "Accept": "text/html,application/xhtml+xml,*/*;q=0.8",
		"X-Forwarded-For": visitFrom, "X-Forwarded-Proto": p.Scheme, "X-Forwarded-Host": p.Host, "X-Request-Id": ids.New().String(),
	} {
		req.Header.Set(k, val)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return answer{took: time.Since(start)}
	}
	defer resp.Body.Close()
	a := answer{status: resp.StatusCode, html: strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/html")}
	if loc := resp.Header.Get("Location"); loc != "" && a.status >= 300 && a.status < 400 {
		a.leadsTo = leadsTo(p.Host, path, loc)
	}
	// A page may never end (a stream of events): its beginning is enough.
	stop := time.AfterFunc(2*time.Second, cancel)
	defer stop.Stop()
	var body io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		if z, err := gzip.NewReader(resp.Body); err == nil {
			body = z
		}
	}
	a.body, _ = io.ReadAll(io.LimitReader(body, limit))
	a.took = time.Since(start)
	return a
}

// leadsTo is a redirect's target as a person would say it: its path on the same site, with its host on another.
func leadsTo(host, path, location string) string {
	base := &url.URL{Scheme: "http", Host: host, Path: path}
	u, err := base.Parse(location)
	if err != nil {
		return location
	}
	to := u.EscapedPath()
	if to == "" {
		to = "/"
	}
	if !strings.EqualFold(u.Hostname(), hostOnly(host)) {
		return u.Hostname() + to
	}
	return to
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// visit opens the pages of one deploy.
type visit struct {
	old, new *visited
	pages    []protocol.CheckPage
	secrets  []string // names the control plane says are secret
	public   []string // names meant to be public
	pace     visitPace
}

func (v *visit) run(parent context.Context) (protocol.CheckPagesResult, error) {
	begin := time.Now()
	ctx, cancel := context.WithTimeout(parent, v.pace.all)
	defer cancel()
	secrets := pagecheck.Secrets(v.new.env, v.secrets, v.public)
	look := newLook(v.new, func(p protocol.CheckPage) int { return p.NewPort }, secrets, v.public)

	// The pages, a few at a time. Once one is broken for certain the deploy will not go on, and the others
	// need not be waited for.
	pageCtx, enough := context.WithCancel(ctx)
	defer enough()
	out := protocol.CheckPagesResult{Pages: make([]protocol.CheckedPage, len(v.pages))}
	turns := make(chan struct{}, visitAtOnce)
	var pages sync.WaitGroup
	for i, p := range v.pages {
		pages.Add(1)
		go func() {
			defer pages.Done()
			turns <- struct{}{}
			next := sync.OnceFunc(func() { <-turns })
			defer next()
			res, now := v.compare(pageCtx, p, time.Duration(i)*v.pace.slow/40, next)
			out.Pages[i] = res
			if res.Broken {
				time.AfterFunc(v.pace.settle, enough)
			}
			if !now.broken() {
				look.page(ctx, p, now)
			}
		}()
	}
	if len(v.pages) > 0 {
		look.files(ctx, v.pages[0])
	}
	pages.Wait()
	if parent.Err() != nil {
		return out, parent.Err()
	}
	out.Leaks, _ = look.done(v.pace.reading)
	v.shownBefore(parent, out.Leaks, secrets)
	v.addLines(parent, &out, begin)
	return out, parent.Err()
}

// compare opens a page on both versions until it is clear how the new one answers, and returns that
// answer too. A page is broken only when the version before answers it and the new one does not, however
// often both are asked. early is called once the page needs no more hurry.
func (v *visit) compare(ctx context.Context, p protocol.CheckPage, shift time.Duration, early func()) (protocol.CheckedPage, answer) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, v.pace.patience)
	defer cancel()
	type said struct {
		old bool
		answer
	}
	answers := make(chan said, 2*len(v.pace.tries))
	start := time.Now()
	asked := 0
	next := time.NewTimer(0)
	defer next.Stop()
	slow := time.NewTimer(v.pace.slow)
	defer slow.Stop()

	var before, after, failed *answer // failed: how the new version answered first, when that was no good
	olds, errs, late, over := 0, 0, false, false
	for {
		select {
		case <-next.C:
			asked++
			for _, old := range []bool{true, false} {
				go func() {
					if old {
						answers <- said{true, v.old.open(ctx, p, p.OldPort, p.Path, visitPageBytes)}
					} else {
						answers <- said{false, v.new.open(ctx, p, p.NewPort, p.Path, visitPageBytes)}
					}
				}()
			}
			if asked < len(v.pace.tries) {
				next.Reset(time.Until(start.Add(v.pace.tries[asked] + shift)))
			}
		case a := <-answers:
			switch {
			case ctx.Err() != nil: // cut off by us: not an answer
			case a.old:
				olds++
				if before == nil || a.broken() {
					before = &a.answer
				}
			case after == nil || after.broken():
				after = &a.answer
				if a.broken() && failed == nil {
					failed = after
				}
				if a.broken() && !a.unready() {
					errs++
				}
			}
		case <-slow.C:
			late = true
			early()
		case <-ctx.Done():
			over = true
		}

		res := protocol.CheckedPage{Path: p.Path}
		if before != nil {
			res.Before = before.status
		}
		if after != nil {
			res.After, res.MS = after.status, after.took.Milliseconds()
		}
		switch {
		case after != nil && !after.broken():
			next.Stop()
			switch {
			case before != nil:
				res.Note = difference(*before, *after)
			case late || over:
				res.Note = "The version before took too long to compare."
			default:
				continue // the version before may still answer
			}
			if failed != nil && failed.status > 0 {
				res.Note = fmt.Sprintf("Answered %d at first.", failed.status)
			} else if failed != nil {
				res.Note = "Did not answer at first."
			}
			return res, *after
		case before != nil && before.broken() && (after != nil || late || over):
			res.Note = "Does not work on the version before either."
			return res, answer{}
		case before != nil && errs >= v.pace.sure && olds >= v.pace.sure:
			res.Broken = true
			return res, answer{}
		case before == nil && after == nil && late:
			res.Note = "Takes too long to compare."
			return res, answer{}
		case over && parent.Err() == nil && before != nil && asked >= v.pace.sure:
			res.Broken = true // not ready, or silent, all this time
			return res, answer{}
		case over:
			res.Note = "There was no time left to compare it."
			return res, answer{}
		}
		if after != nil {
			early()
		}
	}
}

// difference says what a person would want to know about two answers that both work.
func difference(before, after answer) string {
	was, is := before.status, after.status
	redirect := func(s int) bool { return s >= 300 && s < 400 }
	switch {
	case before.broken():
		return ""
	case redirect(is) && after.leadsTo != "" && after.leadsTo != before.leadsTo && plain(after.leadsTo) && plain(before.leadsTo):
		if redirect(was) {
			return fmt.Sprintf("Leads to %s now, to %s before.", after.leadsTo, before.leadsTo)
		}
		return fmt.Sprintf("Leads to %s now.", after.leadsTo)
	case is < 400 || was >= 400 && was == is:
		return ""
	case was >= 400: // two ways of saying no
		return fmt.Sprintf("Answers %d now, %d before.", is, was)
	case is == http.StatusNotFound || is == http.StatusGone:
		return "Not found now."
	case is == http.StatusUnauthorized || is == http.StatusForbidden:
		return "Not open to everyone now."
	}
	return fmt.Sprintf("Answers %d now.", is)
}

// plain reports whether a redirect's target is a name, not a new random one every time.
func plain(to string) bool {
	if to == "" {
		return true
	}
	_, path, _ := strings.Cut(to, "/")
	return pagecheck.Path("/"+path) != ""
}

// addLines fetches what the app printed while its broken pages were opened. A page that answers with an
// error is opened once more by itself, so that the lines are that page's; one that answers now is not
// broken after all.
func (v *visit) addLines(ctx context.Context, out *protocol.CheckPagesResult, begin time.Time) {
	if v.new.log == nil {
		return
	}
	left := visitLogPages
	for i := range out.Pages {
		page := &out.Pages[i]
		if !page.Broken || left == 0 {
			continue
		}
		left--
		from, to := begin, time.Now()
		if page.After != 0 {
			from = time.Now()
			alone, cancel := context.WithTimeout(ctx, v.pace.slow/2)
			a := v.new.open(alone, v.pages[i], v.pages[i].NewPort, v.pages[i].Path, visitPageBytes)
			cancel()
			if !a.broken() {
				page.Note = fmt.Sprintf("Answered %d several times, then %d.", page.After, a.status)
				page.Broken, page.After, page.MS = false, a.status, a.took.Milliseconds()
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(v.pace.printed):
			}
			to = time.Now()
		}
		lines := v.new.log(ctx, from, to)
		if len(lines) == 0 && page.After != 0 {
			lines = v.new.log(ctx, begin, to) // it was printed the first time only
		}
		page.Lines = lines[max(0, len(lines)-visitLogLines):]
	}
}

// ---- what everybody can read ----------------------------------------------------------

// look reads a version's pages, the scripts they load from the same site and the two files that must
// never be served, and looks for secrets in them.
type look struct {
	v       *visited
	port    func(protocol.CheckPage) int
	secrets []pagecheck.Secret
	public  []string

	wg     sync.WaitGroup
	turns  chan struct{}
	mu     sync.Mutex
	stop   bool
	seen   map[string]bool
	left   int64 // bytes of scripts that may still be read
	missed bool  // something could not be read
	leaks  []protocol.Leak
}

func newLook(v *visited, port func(protocol.CheckPage) int, secrets []pagecheck.Secret, public []string) *look {
	return &look{v: v, port: port, secrets: secrets, public: public, turns: make(chan struct{}, visitAtOnce), seen: map[string]bool{}, left: visitAllBytes}
}

// miss notes that something could not be read.
func (l *look) miss() {
	l.mu.Lock()
	l.missed = true
	l.mu.Unlock()
}

func (l *look) found(name, path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop || slices.ContainsFunc(l.leaks, func(k protocol.Leak) bool { return k.Name == name }) {
		return // once is enough to know
	}
	l.leaks = append(l.leaks, protocol.Leak{Name: name, Path: path})
}

func (l *look) read(path string, text []byte) {
	for _, s := range l.secrets {
		if s.In(text) {
			l.found(s.Name, path)
		}
	}
}

// page looks through a page that was opened, and through its scripts.
func (l *look) page(ctx context.Context, p protocol.CheckPage, a answer) {
	l.read(p.Path, a.body)
	if !a.html || len(l.secrets) == 0 {
		return
	}
	for _, src := range pageScripts(p, a.body) {
		l.mu.Lock()
		again := l.stop || l.seen[src] || len(l.seen) >= visitScripts
		l.seen[src] = true
		l.mu.Unlock()
		if again {
			continue
		}
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			l.turns <- struct{}{}
			defer func() { <-l.turns }()
			l.mu.Lock()
			limit := min(l.left, visitFileBytes)
			l.mu.Unlock()
			if limit <= 0 || ctx.Err() != nil {
				l.miss()
				return
			}
			a := l.v.open(ctx, p, l.port(p), src, limit)
			l.mu.Lock()
			l.left -= int64(len(a.body))
			l.mu.Unlock()
			if a.status == 0 {
				l.miss()
			}
			if a.status == http.StatusOK {
				path, _, _ := strings.Cut(src, "?")
				l.read(path, a.body)
			}
		}()
	}
}

// files asks for /.env and /.git/config. A site that answers every address with its page is told from
// one that serves the file by what is in the answer.
func (l *look) files(ctx context.Context, p protocol.CheckPage) {
	for _, path := range []string{"/.env", "/.git/config"} {
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			a := l.v.open(ctx, p, l.port(p), path, 256<<10)
			switch {
			case a.status == 0:
				l.miss()
			case a.status != http.StatusOK || a.html:
			case path == "/.env":
				for _, name := range pagecheck.EnvFile(a.body, l.public) {
					l.found(name, path)
				}
			case pagecheck.GitConfig(a.body) && !slices.Contains(l.public, pagecheck.GitName):
				l.found(pagecheck.GitName, path)
			}
		}()
	}
}

// done waits for what is still being read, not for long, and returns what was found and whether all of
// it could be read.
func (l *look) done(wait time.Duration) (leaks []protocol.Leak, all bool) {
	read := make(chan struct{})
	go func() { l.wg.Wait(); close(read) }()
	select {
	case <-read:
		all = true
	case <-time.After(wait):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stop = true
	return slices.Clone(l.leaks), all && !l.missed
}

// shownBefore marks the leaks the version before has too: they are no reason to hold this deploy back.
func (v *visit) shownBefore(ctx context.Context, leaks []protocol.Leak, secrets []pagecheck.Secret) {
	if len(leaks) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, v.pace.reading)
	defer cancel()
	// Its value may have been another one before.
	secrets = slices.DeleteFunc(append(slices.Clone(secrets), pagecheck.Secrets(v.old.env, v.secrets, v.public)...), func(s pagecheck.Secret) bool {
		return !slices.ContainsFunc(leaks, func(k protocol.Leak) bool { return k.Name == s.Name })
	})
	l := newLook(v.old, func(p protocol.CheckPage) int { return p.OldPort }, secrets, v.public)
	l.files(ctx, v.pages[0])
	for _, p := range v.pages {
		a := v.old.open(ctx, p, p.OldPort, p.Path, visitPageBytes)
		if a.status == 0 {
			l.miss()
			continue
		}
		l.page(ctx, p, a)
	}
	before, all := l.done(v.pace.reading)
	for i, k := range leaks {
		leaks[i].Before = slices.ContainsFunc(before, func(b protocol.Leak) bool { return b.Name == k.Name })
		leaks[i].Unsure = !leaks[i].Before && !all
	}
}

// ---- the containers -------------------------------------------------------------------

// CheckPages is a deploy's first visit, as the control plane asks for it.
func (r *Runtime) CheckPages(ctx context.Context, req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
	now, err := r.visited(ctx, req.New)
	if err != nil {
		return protocol.CheckPagesResult{}, fmt.Errorf("the new version: %w", err)
	}
	before, err := r.visited(ctx, req.Old)
	if err != nil {
		return protocol.CheckPagesResult{}, fmt.Errorf("the version before: %w", err)
	}
	v := &visit{old: before, new: now, pages: req.Pages, secrets: req.SecretNames, public: req.PublicNames, pace: firstVisitPace}
	return v.run(ctx)
}

// visited finds one version's container here, or takes its address on another server.
func (r *Runtime) visited(ctx context.Context, at protocol.CheckVersion) (*visited, error) {
	if at.Address != "" {
		if net.ParseIP(at.Address) == nil {
			return nil, fmt.Errorf("%q is no address", at.Address)
		}
		return newVisited(at.Address), nil
	}
	insp, err := r.docker.ContainerInspect(ctx, at.Container, client.ContainerInspectOptions{})
	if err != nil {
		return nil, err
	}
	c := insp.Container
	if c.State == nil || !c.State.Running || c.NetworkSettings == nil || c.NetworkSettings.Networks[at.Network] == nil || !c.NetworkSettings.Networks[at.Network].IPAddress.IsValid() {
		return nil, errors.New("its container is not running")
	}
	v := newVisited(c.NetworkSettings.Networks[at.Network].IPAddress.String())
	v.env = map[string]string{}
	if c.Config != nil {
		for _, kv := range c.Config.Env {
			name, value, _ := strings.Cut(kv, "=")
			v.env[name] = value
		}
	}
	v.log = func(ctx context.Context, from, to time.Time) []string { return r.printed(ctx, at.Container, from, to) }
	return v, nil
}

// printed are the lines a container printed between two moments.
func (r *Runtime) printed(ctx context.Context, name string, from, to time.Time) []string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rc, err := r.docker.ContainerLogs(ctx, name, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true,
		Tail: "400", Since: from.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil
	}
	defer rc.Close()
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, rc)
		pw.CloseWithError(err)
	}()
	var out []string
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		at, line := splitTimestamp(sc.Text())
		if at.Before(from) || at.After(to) {
			continue
		}
		if line = strings.TrimRight(stripANSI(line), " \t\r"); line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > 500 {
			line = string(runes[:499]) + "…"
		}
		out = append(out, line)
	}
	return out
}

var (
	scriptRe = regexp.MustCompile(`(?i)<script\b[^>]*?\ssrc\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	linkRe   = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	hrefRe   = regexp.MustCompile(`(?i)\shref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	loadsRe  = regexp.MustCompile(`(?i)\brel\s*=\s*["']?modulepreload|\bas\s*=\s*["']?script`)
)

// pageScripts are the addresses of the scripts a page loads from its own site, with their queries.
func pageScripts(p protocol.CheckPage, body []byte) []string {
	base, err := url.Parse("http://" + p.Host + p.Path)
	if err != nil {
		return nil
	}
	var out []string
	add := func(m [][]byte) {
		src := strings.TrimSpace(html.UnescapeString(string(slices.Concat(m[1], m[2], m[3]))))
		u, err := base.Parse(src)
		if err != nil || src == "" || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Hostname(), hostOnly(p.Host)) {
			return
		}
		if at := u.RequestURI(); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	for _, m := range scriptRe.FindAllSubmatch(body, -1) {
		add(m)
	}
	for _, l := range linkRe.FindAll(body, -1) {
		if loadsRe.Match(l) {
			if m := hrefRe.FindSubmatch(l); m != nil {
				add(m)
			}
		}
	}
	return out
}
