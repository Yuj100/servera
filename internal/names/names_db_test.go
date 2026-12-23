package names

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeDNS is a zone in memory.
type fakeDNS struct {
	mu      sync.Mutex
	n       int
	records map[string]Record
	fail    bool
	lost    string // a record of this name is made, and the answer does not arrive
	stuck   string // one of this name is not deleted

	calls  int    // of any kind so far
	failAt int    // this one fails, counted from 1; 0 for none
	after  bool   // it fails after its work: done, but the answer is lost
	watch  func() // called with mu held after every change
}

// step is one call to Cloudflare: work, unless it is the one that fails.
func (f *fakeDNS) step(work func() error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	broken := f.calls == f.failAt
	if broken && !f.after {
		return fmt.Errorf("cloudflare is down")
	}
	err := work()
	if f.watch != nil {
		f.watch()
	}
	if broken && err == nil {
		return fmt.Errorf("no answer")
	}
	return err
}

// add is Cloudflare's own rule: nothing beside a CNAME, and nothing twice. The caller holds mu.
func (f *fakeDNS) add(r Record) (string, error) {
	for _, x := range f.records {
		if x.Name == r.Name && (x.Type == "CNAME" || r.Type == "CNAME" || x == r) {
			return "", fmt.Errorf("81053: a record of that name exists")
		}
	}
	f.n++
	id := fmt.Sprintf("rec%d", f.n)
	f.records[id] = r
	return id, nil
}

// Batch does everything or nothing, deletes first, as Cloudflare does.
func (f *fakeDNS) Batch(ctx context.Context, c Change) (ids []string, err error) {
	err = f.step(func() error {
		if f.fail || ctx.Err() != nil {
			return fmt.Errorf("cloudflare is down")
		}
		before := maps.Clone(f.records)
		undo := func(err error) error { f.records = before; return err }
		for _, id := range c.Delete {
			if _, ok := f.records[id]; !ok {
				return undo(fmt.Errorf("delete %s: %w", id, errNotFound))
			}
			delete(f.records, id)
		}
		for _, k := range c.Put {
			if was, ok := f.records[k.ID]; !ok || was.Type != k.Type {
				return undo(fmt.Errorf("put %s: %w", k.ID, errNotFound))
			}
			f.records[k.ID] = k.Record
		}
		for _, r := range c.Post {
			id, err := f.add(r)
			if err != nil {
				return undo(err)
			}
			ids = append(ids, id)
		}
		for _, r := range f.records {
			if r.Name == f.lost {
				return fmt.Errorf("no answer")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (f *fakeDNS) Create(ctx context.Context, r Record) (id string, err error) {
	err = f.step(func() error {
		if f.fail || ctx.Err() != nil {
			return fmt.Errorf("cloudflare is down")
		}
		var err error
		if id, err = f.add(r); err == nil && r.Name == f.lost {
			return fmt.Errorf("no answer")
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (f *fakeDNS) Update(_ context.Context, id string, r Record) error {
	return f.step(func() error {
		if _, ok := f.records[id]; !ok {
			return errNotFound
		}
		f.records[id] = r
		return nil
	})
}

func (f *fakeDNS) Delete(_ context.Context, id string) error {
	return f.step(func() error {
		if r, ok := f.records[id]; ok && r.Name == f.stuck {
			return fmt.Errorf("cloudflare is down")
		}
		delete(f.records, id)
		return nil
	})
}

func (f *fakeDNS) Find(_ context.Context, typ, name string) (found string, err error) {
	err = f.step(func() error {
		for id, r := range f.records {
			if r.Type == typ && r.Name == name {
				found = id
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return found, nil
}

// zone lists the records as "TYPE name content", sorted.
func (f *fakeDNS) zone() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.records {
		out = append(out, r.Type+" "+r.Name+" "+r.Content)
	}
	sort.Strings(out)
	return out
}

func newTestService(t *testing.T) (*Service, *fakeDNS, *time.Time) {
	t.Helper()
	url := os.Getenv("SERVERA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set SERVERA_TEST_DATABASE_URL or run scripts/test-db.sh")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	db := fmt.Sprintf("names_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+db); err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = db
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+db+" WITH (FORCE)")
	})
	dns := &fakeDNS{records: map[string]Record{}}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s := &Service{DB: pool, DNS: dns, Zone: "servera.run", Log: slog.New(slog.DiscardHandler),
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, Now: func() time.Time { return now }}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return s, dns, &now
}

// call sends a request through the edge (10.0.0.2) for a client at from.
func call(t *testing.T, s *Service, path, from string, auth [2]string, body any) (int, map[string]string) {
	t.Helper()
	return callAt(t, s, "", path, from, auth, body)
}

// callAt is call from a home that says its term.
func callAt(t *testing.T, s *Service, term, path, from string, auth [2]string, body any) (int, map[string]string) {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	r.RemoteAddr = "10.0.0.2:5555"
	r.Header.Set("X-Forwarded-For", from)
	if auth[0] != "" {
		r.Header.Set("X-Api-User", auth[0])
		r.Header.Set("X-Api-Key", auth[1])
	}
	if term != "" {
		r.Header.Set("X-Servera-Term", term)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	out := map[string]string{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestNameLifecycle(t *testing.T) {
	s, dns, now := newTestService(t)
	ctx := t.Context()

	// Claim: the name and its wildcard point at the caller, whatever it says.
	code, c := call(t, s, "/v1/claim", "203.0.113.7", [2]string{}, map[string]string{"address": "198.51.100.1"})
	if code != http.StatusCreated || !nameRE.MatchString(c["name"]) || len(c["key"]) != 43 || c["address"] != "203.0.113.7" {
		t.Fatalf("claim %d %v", code, c)
	}
	name, key := c["name"], c["key"]
	fqdn := name + ".servera.run"
	want := []string{"A *." + fqdn + " 203.0.113.7", "A " + fqdn + " 203.0.113.7"}
	if got := dns.zone(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("zone %v, want %v", got, want)
	}
	auth := [2]string{name, key}

	// A wrong key, another name: refused.
	if code, _ := call(t, s, "/v1/renew", "203.0.113.7", [2]string{name, strings.Repeat("x", 43)}, nil); code != http.StatusUnauthorized {
		t.Errorf("renew with a wrong key: %d", code)
	}

	// Renew from a new address follows it; renew over IPv6 adds AAAA beside A.
	*now = now.Add(24 * time.Hour)
	if code, out := call(t, s, "/v1/renew", "203.0.113.8", auth, nil); code != http.StatusOK || out["address"] != "203.0.113.8" {
		t.Fatalf("renew %d %v", code, out)
	}
	if code, _ := call(t, s, "/v1/renew", "2001:db8::7", auth, nil); code != http.StatusOK {
		t.Fatalf("renew over IPv6: %d", code)
	}
	want = []string{"A *." + fqdn + " 203.0.113.8", "A " + fqdn + " 203.0.113.8", "AAAA *." + fqdn + " 2001:db8::7", "AAAA " + fqdn + " 2001:db8::7"}
	if got := dns.zone(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("zone after renewals %v", got)
	}

	// acme-dns: two challenge values kept at a time, for the name and its wildcard.
	for i, v := range []string{strings.Repeat("a", 43), strings.Repeat("b", 43), strings.Repeat("c", 43)} {
		if code, out := call(t, s, "/update", "203.0.113.8", auth, map[string]string{"subdomain": name, "txt": v}); code != http.StatusOK || out["txt"] != v {
			t.Fatalf("update %d: %d %v", i, code, out)
		}
	}
	var txts []string
	for _, r := range dns.zone() {
		if strings.HasPrefix(r, "TXT ") {
			txts = append(txts, r)
		}
	}
	if len(txts) != 2 || !strings.Contains(txts[0], "_acme-challenge."+fqdn+" bbb") || !strings.Contains(txts[1], "ccc") {
		t.Fatalf("challenges %v", txts)
	}
	if code, _ := call(t, s, "/update", "203.0.113.8", auth, map[string]string{"subdomain": "other", "txt": strings.Repeat("a", 43)}); code != http.StatusBadRequest {
		t.Errorf("a challenge for another name: %d", code)
	}
	if code, _ := call(t, s, "/update", "203.0.113.8", auth, map[string]string{"subdomain": name, "txt": "not a digest"}); code != http.StatusBadRequest {
		t.Errorf("a challenge that is not a digest: %d", code)
	}

	// The sweep: challenges go after an hour; IPv4 not renewed for 3 days goes while IPv6 is.
	*now = now.Add(2 * time.Hour)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	for _, r := range dns.zone() {
		if strings.HasPrefix(r, "TXT ") {
			t.Errorf("challenge left after an hour: %s", r)
		}
	}
	*now = now.Add(3 * 24 * time.Hour)
	if code, _ := call(t, s, "/v1/renew", "2001:db8::7", auth, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	want = []string{"AAAA *." + fqdn + " 2001:db8::7", "AAAA " + fqdn + " 2001:db8::7"}
	if got := dns.zone(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("zone after the stale family went %v", got)
	}

	// Suspended: records go, renewals are refused; back after unsuspend, at the next renewal.
	if err := s.Suspend(ctx, name, "phishing report #12"); err != nil {
		t.Fatal(err)
	}
	if len(dns.zone()) != 0 {
		t.Fatalf("records of a suspended name: %v", dns.zone())
	}
	if code, out := call(t, s, "/v1/renew", "203.0.113.8", auth, nil); code != http.StatusForbidden || !strings.Contains(out["error"], "abuse@servera.run") {
		t.Errorf("renew while suspended: %d %v", code, out)
	}
	if err := s.Unsuspend(ctx, name); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(t, s, "/v1/renew", "203.0.113.8", auth, nil); code != http.StatusOK || len(dns.zone()) != 2 {
		t.Fatalf("after unsuspending: %d %v", code, dns.zone())
	}

	// Not renewed for 30 days: released, records gone, and the name never handed out again.
	*now = now.Add(31 * 24 * time.Hour)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if len(dns.zone()) != 0 {
		t.Fatalf("records of an expired name: %v", dns.zone())
	}
	if code, _ := call(t, s, "/v1/renew", "203.0.113.8", auth, nil); code != http.StatusGone {
		t.Errorf("renew after release: %d", code)
	}
	list, _ := s.List(ctx)
	if len(list) != 1 || !list[0].Released {
		t.Errorf("list %+v", list)
	}
}

// Claims are limited per address: three a day, five held at once. Private addresses get none.
func TestClaimLimits(t *testing.T) {
	s, dns, now := newTestService(t)
	var keys [][2]string
	for i := range 3 {
		code, c := call(t, s, "/v1/claim", "203.0.113.20", [2]string{}, nil)
		if code != http.StatusCreated {
			t.Fatalf("claim %d: %d %v", i, code, c)
		}
		keys = append(keys, [2]string{c["name"], c["key"]})
	}
	if code, out := call(t, s, "/v1/claim", "203.0.113.20", [2]string{}, nil); code != http.StatusTooManyRequests || !strings.Contains(out["error"], "today") {
		t.Errorf("a fourth claim in a day: %d %v", code, out)
	}
	*now = now.Add(25 * time.Hour)
	for i := range 2 {
		if code, _ := call(t, s, "/v1/claim", "203.0.113.20", [2]string{}, nil); code != http.StatusCreated {
			t.Fatalf("claim on the next day %d: %d", i, code)
		}
	}
	*now = now.Add(25 * time.Hour)
	if code, out := call(t, s, "/v1/claim", "203.0.113.20", [2]string{}, nil); code != http.StatusTooManyRequests || !strings.Contains(out["error"], "holds 5") {
		t.Errorf("a sixth name held: %d %v", code, out)
	}
	// Releasing one makes room.
	if code, _ := call(t, s, "/v1/release", "203.0.113.20", keys[0], nil); code != http.StatusOK {
		t.Fatalf("release: %d", code)
	}
	if code, _ := call(t, s, "/v1/claim", "203.0.113.20", [2]string{}, nil); code != http.StatusCreated {
		t.Errorf("claim after a release: %d", code)
	}
	if code, _ := call(t, s, "/v1/claim", "192.168.1.5", [2]string{}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("a private address claimed: %d", code)
	}
	// Cloudflare down: no half-made name, no records.
	before := len(dns.zone())
	dns.fail = true
	if code, _ := call(t, s, "/v1/claim", "203.0.113.99", [2]string{}, nil); code != http.StatusInternalServerError {
		t.Errorf("claim with Cloudflare down: %d", code)
	}
	dns.fail = false
	if len(dns.zone()) != before {
		t.Errorf("records left by a failed claim: %v", dns.zone())
	}
}

// A held name (ADR 0099) leads nowhere, however often it is renewed, and outlives a computer that
// was off for months.
func TestHeldName(t *testing.T) {
	s, dns, now := newTestService(t)
	ctx := t.Context()
	code, c := call(t, s, "/v1/hold", "203.0.113.7", [2]string{}, nil)
	if code != http.StatusCreated || !nameRE.MatchString(c["name"]) || len(c["key"]) != 43 || c["address"] != "" {
		t.Fatalf("hold %d %v", code, c)
	}
	auth := [2]string{c["name"], c["key"]}
	for range 2 {
		code, out := call(t, s, "/v1/renew", "203.0.113.7", auth, nil)
		if code != http.StatusOK || out["address"] != "" || out["name"] != c["name"] {
			t.Fatalf("renew %d %v", code, out)
		}
	}
	if code, out := call(t, s, "/update", "203.0.113.7", auth, map[string]string{"subdomain": c["name"], "txt": strings.Repeat("a", 43)}); code != http.StatusConflict {
		t.Errorf("a held name's certificate challenge: %d %v", code, out)
	}
	if z := dns.zone(); len(z) != 0 {
		t.Errorf("a held name has records: %v", z)
	}
	*now = now.Add(200 * 24 * time.Hour)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, s, "/v1/renew", "203.0.113.7", auth, nil); code != http.StatusOK {
		t.Errorf("renew after 200 days off: %d %v", code, out)
	}
	*now = now.Add(366 * 24 * time.Hour)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(t, s, "/v1/renew", "203.0.113.7", auth, nil); code != http.StatusGone {
		t.Errorf("renew after more than a year off: %d, want gone", code)
	}
	// Held names do not use up the claims of an address many homes share, nor the other way round.
	for i := range 10 {
		if code, out := call(t, s, "/v1/hold", "203.0.113.8", [2]string{}, nil); code != http.StatusCreated {
			t.Fatalf("hold %d: %d %v", i, code, out)
		}
	}
	if code, out := call(t, s, "/v1/claim", "203.0.113.8", [2]string{}, nil); code != http.StatusCreated || out["address"] != "203.0.113.8" {
		t.Errorf("claim beside held names: %d %v", code, out)
	}
	if z := dns.zone(); len(z) != 2 {
		t.Errorf("records of one claimed name: %v", z)
	}
}

// Every other name leads back to the computer that asks: one that does not exist would be remembered as
// such for longer than it takes to publish it. Made once, over restarts too.
func TestEnsureRest(t *testing.T) {
	s, dns, _ := newTestService(t)
	dns.fail = true
	if err := s.EnsureRest(t.Context()); err == nil {
		t.Error("a record that was not made counts as made")
	}
	dns.fail = false
	for range 2 {
		if err := s.EnsureRest(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if z := dns.zone(); len(z) != 1 || z[0] != "A *."+s.Zone+" 127.0.0.1" {
		t.Errorf("zone: %v", z)
	}
}

// What a call that was cut off leaves is known: the next one finishes it, or the sweep takes it away.
func TestPublishCutOff(t *testing.T) {
	s, dns, now := newTestService(t)
	ctx := t.Context()
	_, c := call(t, s, "/v1/hold", "203.0.113.7", [2]string{}, nil)
	auth, fqdn, to := [2]string{c["name"], c["key"]}, c["fqdn"], map[string]string{"target": "servera-one.pages.dev"}
	whole := "CNAME *." + fqdn + " servera-one.pages.dev|CNAME " + fqdn + " servera-one.pages.dev"
	publish := func(when string, want int) {
		t.Helper()
		if code, _ := call(t, s, "/v1/publish", "203.0.113.7", auth, to); code != want {
			t.Errorf("%s: %d, want %d", when, code, want)
		}
	}
	zone := func(when, want string) {
		t.Helper()
		if got := strings.Join(dns.zone(), "|"); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	for _, lost := range []string{fqdn, "*." + fqdn} {
		dns.lost = lost
		publish("no answer for "+lost, http.StatusInternalServerError)
		dns.lost = ""
		publish("again", http.StatusOK)
		zone("again", whole)

		dns.stuck = "*." + fqdn
		if code, _ := call(t, s, "/v1/unpublish", "203.0.113.7", auth, nil); code != http.StatusInternalServerError {
			t.Errorf("unpublish half way: %d", code)
		}
		dns.stuck = ""
		publish("after half a removal", http.StatusOK)
		zone("after half a removal", whole)

		dns.stuck = fqdn
		call(t, s, "/v1/unpublish", "203.0.113.7", auth, nil)
		dns.stuck = ""
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		zone("swept", "")

		dns.lost = lost
		publish("no answer", http.StatusInternalServerError)
		dns.lost = ""
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		zone("swept after no answer", "")
	}

	// A record known from before that is gone, and a new one without an answer: neither is forgotten.
	for _, h := range []string{fqdn, "*." + fqdn} {
		publish("whole", http.StatusOK)
		dns.mu.Lock()
		for id, r := range dns.records {
			if r.Name == h {
				delete(dns.records, id)
			}
		}
		dns.mu.Unlock()
		if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET target = ''`); err != nil {
			t.Fatal(err)
		}
		dns.lost = h
		publish("no answer for "+h, http.StatusInternalServerError)
		dns.lost = ""
		if code, _ := call(t, s, "/v1/unpublish", "203.0.113.7", auth, nil); code != http.StatusOK {
			t.Errorf("unpublish: %d", code)
		}
		zone("unpublished with an old id", "")
	}

	// Back after a month and more, publishing before it renews: it is there, and stays.
	*now = now.Add(40 * 24 * time.Hour)
	publish("back", http.StatusOK)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	zone("back", whole)

	// A caller that hangs up does not stop it half way.
	gone, hangUp := context.WithCancel(ctx)
	hangUp()
	if err := s.Publish(gone, caller{name: c["name"]}, "servera-two.pages.dev"); err != nil {
		t.Errorf("hung up: %v", err)
	}
}

// A held name its owner publishes leads to their Pages project, never to an address, and nowhere once
// it is private again (ADR 0113).
func TestPublishedName(t *testing.T) {
	s, dns, now := newTestService(t)
	ctx := t.Context()
	_, c := call(t, s, "/v1/hold", "203.0.113.7", [2]string{}, nil)
	auth, fqdn := [2]string{c["name"], c["key"]}, c["fqdn"]
	to := func(target string) map[string]string { return map[string]string{"target": target} }
	for _, bad := range []string{"", "203.0.113.9", "shop.example.com", "a.b.pages.dev", "pages.dev", "x.pages.dev.example.com", "-x.pages.dev"} {
		if code, _ := call(t, s, "/v1/publish", "203.0.113.7", auth, to(bad)); code != http.StatusBadRequest {
			t.Errorf("target %q: %d", bad, code)
		}
	}
	if code, _ := call(t, s, "/v1/publish", "203.0.113.7", [2]string{c["name"], "other"}, to("a.pages.dev")); code != http.StatusUnauthorized {
		t.Errorf("with another key: %d", code)
	}
	is := func(when, target string) {
		t.Helper()
		want := ""
		if target != "" {
			want = "CNAME *." + fqdn + " " + target + "|CNAME " + fqdn + " " + target
		}
		if got := strings.Join(dns.zone(), "|"); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	for _, target := range []string{"servera-one.pages.dev", "servera-one.pages.dev", "servera-two.pages.dev"} {
		if code, out := call(t, s, "/v1/publish", "203.0.113.7", auth, to(target)); code != http.StatusOK || out["fqdn"] != fqdn {
			t.Fatalf("publish: %d %v", code, out)
		}
		is("published", target)
	}
	if code, out := call(t, s, "/v1/renew", "203.0.113.7", auth, nil); code != http.StatusOK || out["address"] != "" {
		t.Errorf("renew: %d %v", code, out)
	}
	is("renewed", "servera-two.pages.dev")

	// A computer that is off for a month: the records go, the name stays its own.
	*now = now.Add(31 * 24 * time.Hour)
	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	is("after a month off", "")
	if code, _ := call(t, s, "/v1/publish", "203.0.113.7", auth, to("servera-two.pages.dev")); code != http.StatusOK {
		t.Errorf("back again: %d", code)
	}
	is("back again", "servera-two.pages.dev")
	for range 2 {
		if code, out := call(t, s, "/v1/unpublish", "203.0.113.7", auth, nil); code != http.StatusOK {
			t.Errorf("unpublish: %d %v", code, out)
		}
		is("private again", "")
	}

	// A half made one leaves nothing; a suspended one loses its records.
	dns.fail = true
	if code, _ := call(t, s, "/v1/publish", "203.0.113.7", auth, to("servera-two.pages.dev")); code != http.StatusInternalServerError {
		t.Errorf("Cloudflare down: %d", code)
	}
	dns.fail = false
	is("Cloudflare down", "")
	call(t, s, "/v1/publish", "203.0.113.7", auth, to("servera-two.pages.dev"))
	if err := s.Suspend(ctx, c["name"], "abuse"); err != nil {
		t.Fatal(err)
	}
	is("suspended", "")
	if code, _ := call(t, s, "/v1/publish", "203.0.113.7", auth, to("servera-two.pages.dev")); code != http.StatusForbidden {
		t.Errorf("publish a suspended name: %d", code)
	}
	if code, _ := call(t, s, "/v1/unpublish", "203.0.113.7", auth, nil); code != http.StatusOK {
		t.Errorf("the holder of a suspended name cannot give up what it led to: %d", code)
	}

	// A server's own name has an address, and both cannot be.
	_, c = call(t, s, "/v1/claim", "203.0.113.8", [2]string{}, nil)
	if code, _ := call(t, s, "/v1/publish", "203.0.113.8", [2]string{c["name"], c["key"]}, to("a.pages.dev")); code != http.StatusConflict {
		t.Errorf("a claimed name: %d", code)
	}
	for i := range PublishedNamesPerAddress + 1 {
		_, c = call(t, s, "/v1/hold", "203.0.113.9", [2]string{}, nil)
		*now = now.Add(2 * time.Hour) // under the day's limit of new names
		want := http.StatusOK
		if i == PublishedNamesPerAddress {
			want = http.StatusTooManyRequests
		}
		if code, out := call(t, s, "/v1/publish", "203.0.113.9", [2]string{c["name"], c["key"]}, to("a.pages.dev")); code != want {
			t.Errorf("name %d from one address: %d %v", i, code, out)
		}
	}
}
