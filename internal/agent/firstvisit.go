package agent

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
	"golang.org/x/net/html"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/pagecheck"
	"github.com/servera-build/servera/internal/protocol"
)

// The first visit of a deploy (ADR 0105): the pages people open, opened on the version that serves and on
// the one that is about to, and compared. It decides nothing about the deploy; it says what it saw.

// visitPace are a visit's times.
type visitPace struct {
	gaps    []time.Duration // before a page that did not work is opened again; the last one repeats
	pages   time.Duration   // when the pages end: until then a page may begin to work
	sure    time.Duration   // what did not work before this may still be an app that warms up
	slow    time.Duration   // how long the version before may say nothing
	alone   time.Duration   // how long a broken page's last look may take
	printed time.Duration   // how long an app may take to print what went wrong after it answered, and the edge to log a request
	reading time.Duration   // how long reading the scripts may go on after the pages
	all     time.Duration   // the end, whatever is still open: the control plane waits 30 seconds
}

var firstVisitPace = visitPace{
	gaps:  []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 4 * time.Second, 5 * time.Second},
	pages: 20 * time.Second, sure: 10 * time.Second, slow: 5 * time.Second,
	alone: 2 * time.Second, printed: 300 * time.Millisecond, reading: 3 * time.Second, all: 27 * time.Second,
}

const (
	visitPagesAtOnce = 2       // of each version: an app may have one worker, and visitors
	visitFilesAtOnce = 4       // scripts, which cost an app little
	visitPageBytes   = 1 << 20 // read of a page
	visitFileBytes   = 4 << 20 // read of a script
	visitAllBytes    = 8 << 20 // read of all scripts of a version
	visitScripts     = 80
	visitLogPages    = 3   // broken pages whose log lines are fetched
	visitLogLines    = 20  // lines of each
	visitLineLength  = 500 // characters of a line
	visitAsksAlike   = 3   // openings in a row in which a page asked its own address for the same thing
	// visitLogDelay is how far the edge's clock for a request may be from the visit's.
	visitLogDelay = 100 * time.Millisecond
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
	// patience is how long it may say nothing to any request before one is given up; 0 for as long as
	// the visit lasts.
	patience time.Duration
	turns    chan struct{} // its pages, a few at a time

	mu    sync.Mutex
	heard time.Time // when it last answered
	dead  bool      // it never answered, and was given up
	// opened is when each address was opened, and until when it answered.
	opened map[string][]span
}

type span struct{ from, to time.Time }

// holds reports whether something happened while the page was open, or as good as.
func (s span) holds(at time.Time) bool {
	return !at.Before(s.from.Add(-visitLogDelay)) && !at.After(s.to.Add(visitLogDelay))
}

func newVisited(ip string) *visited {
	return &visited{ip: ip, opened: map[string][]span{}, turns: make(chan struct{}, visitPagesAtOnce), client: &http.Client{
		// Straight to the container: no proxy of the agent's own surroundings, every request on a connection
		// of its own (Go quietly repeats one that fails on a used connection), uncompressed unless the app insists.
		Transport:     &http.Transport{DisableCompression: true, DisableKeepAlives: true, DialContext: (&net.Dialer{}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// silent is how long a request that began at start has waited while the version said nothing to any
// other either: one that answers others is busy, not stuck.
func (v *visited) silent(start time.Time) time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.heard.After(start) {
		start = v.heard
	}
	return time.Since(start)
}

// answer is what a version said to one request.
type answer struct {
	status  int    // 0: nothing
	leadsTo string // a redirect's target, without its query
	at      time.Time
	took    time.Duration
	html    bool
	body    []byte
	// late: it was not waited for any longer. silent is how long the version had said nothing then, 0 when
	// it was never asked.
	late   bool
	silent time.Duration
}

func (a answer) broken() bool { return a.status == 0 || a.status >= 500 }

// page opens a page when it is its turn.
func (v *visited) page(ctx context.Context, p protocol.CheckPage, port int) answer {
	select {
	case v.turns <- struct{}{}:
		defer func() { <-v.turns }()
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		return answer{late: true}
	}
	return v.open(ctx, p, port, p.Path, visitPageBytes)
}

// open asks for a path as the edge would for a visitor who comes for the first time: no cookies, the site's
// own name, and who asks.
func (v *visited) open(ctx context.Context, p protocol.CheckPage, port int, path string, limit int64) answer {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	if v.patience > 0 {
		v.mu.Lock()
		dead := v.dead
		v.mu.Unlock()
		if dead {
			return answer{late: true, silent: v.patience}
		}
		go func() {
			for left := v.patience; left > 0; left = v.patience - v.silent(start) {
				select {
				case <-time.After(left):
				case <-ctx.Done():
					return
				}
			}
			cancel()
		}()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(v.ip, strconv.Itoa(port))+path, nil)
	if err != nil {
		return answer{at: start}
	}
	req.Host = p.Host
	for k, val := range map[string]string{
		"User-Agent": visitAgent, "Accept": "text/html,application/xhtml+xml,*/*;q=0.8",
		"X-Forwarded-For": visitFrom, "X-Forwarded-Proto": p.Scheme, "X-Forwarded-Host": p.Host, "X-Request-Id": ids.New().String(),
	} {
		req.Header.Set(k, val)
	}
	resp, err := v.client.Do(req)
	a := answer{at: time.Now(), took: time.Since(start)}
	defer func() {
		v.mu.Lock()
		v.opened[p.Host+path] = append(v.opened[p.Host+path], span{start, time.Now()})
		v.mu.Unlock()
	}()
	if err != nil && ctx.Err() != nil {
		a.late, a.silent = true, v.silent(start)
	}
	v.mu.Lock()
	if a.late {
		v.dead = v.heard.IsZero()
	} else {
		v.heard = a.at // hanging up is an answer too
	}
	v.mu.Unlock()
	if err != nil {
		return a
	}
	defer resp.Body.Close()
	a.status, a.html = resp.StatusCode, strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/html")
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

// visit opens the pages of one deploy. Without a version before it only looks for secrets.
type visit struct {
	old, new *visited
	pages    []protocol.CheckPage
	secrets  []string // names the control plane says are secret
	public   []string // names meant to be public
	pace     visitPace
	begun    time.Time
	hide     func(string) string // the new version's secrets, in whatever leaves the agent as text
	// refused are the requests to the service's own addresses that failed since then, whoever sent them; nil
	// when they are not known here.
	refused func(since time.Time) []protocol.HTTPLogEntry
}

func (v *visit) run(parent context.Context) (protocol.CheckPagesResult, error) {
	v.begun = time.Now()
	ctx, cancel := context.WithTimeout(parent, v.pace.all)
	defer cancel()
	pageCtx, cancelPages := context.WithTimeout(ctx, v.pace.pages)
	defer cancelPages()
	v.hide = pagecheck.Veil(v.new.env, v.secrets)
	look := newLook(ctx, v.new, func(p protocol.CheckPage) int { return p.NewPort }, pagecheck.Secrets(v.new.env, v.secrets, v.public))
	files := sync.OnceFunc(func() { v.files(look) })

	out := protocol.CheckPagesResult{Pages: make([]protocol.CheckedPage, len(v.pages))}
	before, now := make([]answer, len(v.pages)), make([]answer, len(v.pages))
	var pages sync.WaitGroup
	for i, p := range v.pages {
		pages.Go(func() {
			time.Sleep(time.Duration(i) * time.Millisecond) // the most opened get the first turns
			out.Pages[i], before[i], now[i] = v.compare(pageCtx, p)
			if now[i].status != 0 {
				look.page(p, now[i])
				files() // once the app has said something: a cold one is asked for its pages first
			}
		})
	}
	pages.Wait()
	out.Leaks = v.shownBefore(ctx, look.done(v.pace.reading), before)
	v.confirm(ctx, &out, now)
	return out, parent.Err()
}

// compare opens a page on both versions, and returns their answers too. The new version is asked again
// until the page works or the time for pages is over; never while it still owes an answer. A page is
// broken only when the version before answers it and the new one does not.
func (v *visit) compare(ctx context.Context, p protocol.CheckPage) (res protocol.CheckedPage, before, now answer) {
	res.Path = p.Path
	if v.old == nil {
		ctx, cancel := context.WithTimeout(ctx, v.pace.slow)
		defer cancel()
		return res, before, v.new.page(ctx, p, p.NewPort)
	}
	newCtx, enough := context.WithCancel(ctx)
	defer enough()
	once := make(chan struct{})
	var first answer
	var tried sync.WaitGroup
	tried.Go(func() { first, now = v.insist(newCtx, p, once) })
	before = v.old.page(ctx, p, p.OldPort)
	if before.broken() { // nothing to compare with: how the new version answers first is all there is to know
		close(once)
		defer time.AfterFunc(v.pace.slow/2, enough).Stop()
	}
	tried.Wait()

	res.Before, res.After, res.MS = before.status, now.status, now.took.Milliseconds()
	switch {
	case before.late && before.silent > 0:
		res.Note = "Not compared: the version before took too long."
	case before.late:
		res.Note = "Not compared: there was no time left."
	case before.broken() && now.broken():
		res.Note = "Does not work on the version before either."
	case before.broken():
	case !now.broken() && first.status > 0 && first.broken():
		res.Note = fmt.Sprintf("Answered %d at first.", first.status)
	case !now.broken() && first.broken():
		res.Note = "Did not answer at first."
	case !now.broken():
		res.Note = v.hide(difference(before, now))
	case now.late && now.silent >= v.pace.sure, !now.late && now.at.Sub(v.begun) >= v.pace.sure:
		res.Broken = true
	default:
		res.Note = "Not compared: there was no time left."
	}
	return res, before, now
}

// insist opens a page of the new version until it works, and returns its first answer and its last. Once
// closes when one answer is enough.
func (v *visit) insist(ctx context.Context, p protocol.CheckPage, once <-chan struct{}) (first, last answer) {
	for n := 0; ; n++ {
		a := v.new.page(ctx, p, p.NewPort)
		if n == 0 {
			first = a
		}
		if n == 0 || !a.late || a.silent >= v.pace.sure { // else it was cut off, and the answer before it stands
			last = a
		}
		if !a.broken() || a.late {
			return first, last
		}
		select {
		case <-time.After(v.pace.gaps[min(n, len(v.pace.gaps)-1)]):
		case <-once:
			return first, last
		case <-ctx.Done():
			return first, last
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

// confirm opens each broken page once more, by itself: what the app prints then is that page's. A page
// that works now is not broken after all, nor is one that has stopped working on the version before.
func (v *visit) confirm(ctx context.Context, out *protocol.CheckPagesResult, now []answer) {
	told := 0
	for i := range out.Pages {
		page, p := &out.Pages[i], v.pages[i]
		if !page.Broken {
			continue
		}
		alone, cancel := context.WithTimeout(ctx, v.pace.alone)
		from := v.begun
		if !now[i].late {
			from = time.Now()
			if a := v.new.open(alone, p, p.NewPort, p.Path, visitPageBytes); !a.broken() {
				page.Broken, page.After, page.MS, page.Note = false, a.status, a.took.Milliseconds(), "Works again."
			}
		}
		printed := time.After(v.pace.printed)
		if a := v.old.open(alone, p, p.OldPort, p.Path, visitPageBytes); page.Broken && a.broken() && !a.late {
			page.Broken, page.Before, page.Note = false, a.status, "Does not work on the version before either."
		}
		cancel()
		if page.Broken {
			select {
			case <-printed:
			case <-ctx.Done():
			}
		}
		if asks := v.asksItself(p); page.Broken && asks != "" {
			page.Broken, page.Note = false, v.hide(fmt.Sprintf("Answers %d, but asks its own address for %s, and that still leads to the version before.", page.After, asks))
		}
		if !page.Broken || told == visitLogPages || v.new.log == nil {
			continue
		}
		told++
		lines := v.new.log(ctx, from, time.Now())
		if len(lines) == 0 {
			lines = v.new.log(ctx, v.begun, time.Now()) // it was printed the first time only
		}
		for _, l := range lines[max(0, len(lines)-visitLogLines):] {
			l = v.hide(l)
			if runes := []rune(l); len(runes) > visitLineLength {
				l = string(runes[:visitLineLength-1]) + "…"
			}
			page.Lines = append(page.Lines, l)
		}
	}
}

// asksItself is what a page asks the service's own public address for, when that fails: until the switch it
// leads to the version before, which may not have it yet, so the page's error says nothing about the new
// version. The edge does not know who asks. It is the page when the same request failed each of the last
// times the page was opened, and never while no page was.
func (v *visit) asksItself(p protocol.CheckPage) string {
	if v.refused == nil {
		return ""
	}
	v.new.mu.Lock()
	defer v.new.mu.Unlock()
	mine := v.new.opened[p.Host+p.Path]
	if len(mine) < visitAsksAlike {
		return ""
	}
	mine = mine[len(mine)-visitAsksAlike:]
	failed := map[string][]time.Time{}
	for _, e := range v.refused(v.begun) {
		path, _, _ := strings.Cut(e.Path, "?")
		failed[path] = append(failed[path], e.TS)
	}
	open := slices.Concat(slices.Collect(maps.Values(v.new.opened))...)
	for _, path := range slices.Sorted(maps.Keys(failed)) {
		during := func(s span) bool { return slices.ContainsFunc(failed[path], s.holds) }
		others := func(at time.Time) bool {
			return !slices.ContainsFunc(open, func(s span) bool { return s.holds(at) })
		}
		if !slices.ContainsFunc(mine, func(s span) bool { return !during(s) }) && !slices.ContainsFunc(failed[path], others) {
			return path
		}
	}
	return ""
}

// ---- what everybody can read ----------------------------------------------------------

// leak is a secret that can be read, and where.
type leak struct {
	pagecheck.Secret
	page protocol.CheckPage // whose address and port it is behind
	at   string             // the path, with its query
}

// look reads a version's pages and the scripts they load from the same site, and looks for secrets in them.
type look struct {
	ctx     context.Context
	v       *visited
	port    func(protocol.CheckPage) int
	secrets []pagecheck.Secret

	wg    sync.WaitGroup
	turns chan struct{}
	mu    sync.Mutex
	seen  map[string]bool
	left  int64 // bytes of files that may still be read
	leaks []leak
}

func newLook(ctx context.Context, v *visited, port func(protocol.CheckPage) int, secrets []pagecheck.Secret) *look {
	return &look{ctx: ctx, v: v, port: port, secrets: secrets, turns: make(chan struct{}, visitFilesAtOnce), seen: map[string]bool{}, left: visitAllBytes}
}

func (l *look) found(s pagecheck.Secret, p protocol.CheckPage, at string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.ContainsFunc(l.leaks, func(k leak) bool { return k.Same(s) }) { // once is enough to know
		l.leaks = append(l.leaks, leak{s, p, at})
	}
}

func (l *look) read(p protocol.CheckPage, at string, text []byte) {
	for _, s := range l.secrets {
		if s.In(text) {
			l.found(s, p, at)
		}
	}
}

// page looks through a page that was opened, and through its scripts.
func (l *look) page(p protocol.CheckPage, a answer) {
	l.read(p, p.Path, a.body)
	if !a.html || len(l.secrets) == 0 {
		return
	}
	for _, src := range pageScripts(p, a.body) {
		l.file(p, src, l.read)
	}
}

// file reads one file, once.
func (l *look) file(p protocol.CheckPage, at string, read func(p protocol.CheckPage, at string, text []byte)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen[at] || len(l.seen) >= visitScripts {
		return
	}
	l.seen[at] = true
	l.wg.Go(func() {
		l.turns <- struct{}{}
		defer func() { <-l.turns }()
		l.mu.Lock()
		limit := min(l.left, visitFileBytes)
		l.mu.Unlock()
		if limit <= 0 || l.ctx.Err() != nil {
			return
		}
		a := l.v.open(l.ctx, p, l.port(p), at, limit)
		l.mu.Lock()
		l.left -= int64(len(a.body))
		l.mu.Unlock()
		if a.status == http.StatusOK {
			read(p, at, a.body)
		}
	})
}

// done waits for what is still being read, not for long, and returns what was found.
func (l *look) done(wait time.Duration) []leak {
	read := make(chan struct{})
	go func() { l.wg.Wait(); close(read) }()
	select {
	case <-read:
	case <-l.ctx.Done():
	case <-time.After(wait):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.leaks)
}

const (
	envPath = "/.env"
	gitPath = "/.git/config"
)

// files asks for the two files that must never be served. A site that answers every address with its page
// is told from one that serves the file by what is in the answer.
func (v *visit) files(l *look) {
	l.file(v.pages[0], envPath, func(p protocol.CheckPage, at string, text []byte) {
		for _, s := range pagecheck.EnvFile(text, v.secrets, v.public) {
			l.found(s, p, at)
		}
	})
	if !slices.Contains(v.public, pagecheck.GitName) {
		l.file(v.pages[0], gitPath, l.git)
	}
}

func (l *look) git(p protocol.CheckPage, at string, text []byte) {
	if pagecheck.GitConfig(text) {
		l.found(pagecheck.Secret{Name: pagecheck.GitName}, p, at)
	}
}

// shownBefore tells the leaks the version before has too from the new ones: the very same value, read
// there. It is looked for where the new version shows it, and in the pages that were opened and their
// scripts. What cannot be read there counts as new.
func (v *visit) shownBefore(ctx context.Context, leaks []leak, before []answer) []protocol.Leak {
	var there []leak
	if v.old != nil && len(leaks) > 0 {
		l := newLook(ctx, v.old, func(p protocol.CheckPage) int { return p.OldPort }, nil)
		for _, k := range leaks {
			l.secrets = append(l.secrets, k.Secret)
		}
		for _, k := range leaks {
			if k.at == gitPath {
				l.file(k.page, k.at, l.git)
			} else {
				l.file(k.page, k.at, l.read)
			}
		}
		for i, a := range before {
			l.page(v.pages[i], a)
		}
		there = l.done(v.pace.reading)
	}
	var out []protocol.Leak
	for _, k := range leaks {
		path, _, _ := strings.Cut(k.at, "?")
		one := protocol.Leak{Name: k.Name, Path: v.hide(path), Before: slices.ContainsFunc(there, func(b leak) bool { return b.Same(k.Secret) })}
		if i := slices.IndexFunc(out, func(o protocol.Leak) bool { return o.Name == k.Name }); i < 0 {
			out = append(out, one)
		} else if out[i].Before { // two values by one name: the new one counts
			out[i] = one
		}
	}
	return out
}

// ---- the containers -------------------------------------------------------------------

// CheckPages is a deploy's first visit, as the control plane asks for it.
func (r *Runtime) CheckPages(ctx context.Context, req protocol.CheckPagesRequest, access *AccessLog) (protocol.CheckPagesResult, error) {
	v := &visit{pages: req.Pages, secrets: req.SecretNames, public: req.PublicNames, pace: firstVisitPace}
	if req.ServiceID != "" {
		v.refused = func(since time.Time) []protocol.HTTPLogEntry {
			return access.Logs(protocol.HTTPLogsRequest{ServiceID: req.ServiceID, EnvironmentID: req.EnvironmentID, Since: since, StatusMin: 400, Limit: accessRecentPerService})
		}
	}
	var err error
	if v.new, err = r.visited(ctx, req.New); err != nil {
		return protocol.CheckPagesResult{}, fmt.Errorf("the new version: %w", err)
	}
	if req.Old != nil {
		if v.old, err = r.visited(ctx, *req.Old); err != nil {
			return protocol.CheckPagesResult{}, fmt.Errorf("the version before: %w", err)
		}
		v.old.patience = v.pace.slow
	}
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
		if line = strings.TrimRight(strings.Map(printable, stripANSI(strings.ToValidUTF8(line, "�"))), " "); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// printable drops what a line of text cannot hold: a zero byte among it ends no deploy in a database's error.
func printable(r rune) rune {
	if r == '\t' {
		return ' '
	}
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

// pageScripts are the addresses of the scripts a browser would load for a page from its own site, with
// their queries. What only looks like one, in a comment or a text field, may have been written by anybody.
func pageScripts(p protocol.CheckPage, body []byte) []string {
	base, err := url.Parse("http://" + p.Host + p.Path)
	if err != nil {
		return nil
	}
	var out []string
	for z := html.NewTokenizer(bytes.NewReader(body)); ; {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
		default:
			continue
		}
		t := z.Token()
		attr := map[string]string{}
		for _, a := range t.Attr {
			attr[a.Key] = strings.TrimSpace(a.Val)
		}
		src := ""
		switch t.Data {
		case "base":
			if u, err := base.Parse(attr["href"]); err == nil {
				base = u
			}
		case "script":
			if kind := strings.ToLower(attr["type"]); kind == "" || kind == "module" || strings.HasSuffix(kind, "javascript") {
				src = attr["src"]
			}
		case "link":
			if rel := strings.ToLower(attr["rel"]); rel == "modulepreload" || rel == "preload" && strings.EqualFold(attr["as"], "script") {
				src = attr["href"]
			}
		}
		u, err := base.Parse(src)
		if err != nil || src == "" || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Hostname(), hostOnly(p.Host)) {
			continue
		}
		if at := u.RequestURI(); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
}
