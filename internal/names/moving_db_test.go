package names

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	oldHome = "203.0.113.7"
	newV4   = "198.51.100.9"
	newV6   = "2001:db8::9"
	pages   = "servera-one.pages.dev"
)

// held is a new name without records, with its key and full name. Each comes from an address of its own,
// so the limits per address are not met.
func held(t *testing.T, s *Service) (auth [2]string, fqdn string) {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(t.Context(), `SELECT count(*) FROM names`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	code, c := call(t, s, "/v1/hold", fmt.Sprintf("20.0.%d.%d", n/250, n%250+1), [2]string{}, nil)
	if code != http.StatusCreated {
		t.Fatalf("hold: %d %v", code, c)
	}
	return [2]string{c["name"], c["key"]}, c["fqdn"]
}

func published(t *testing.T, s *Service) (auth [2]string, fqdn string) {
	t.Helper()
	auth, fqdn = held(t, s)
	if code, out := call(t, s, "/v1/publish", oldHome, auth, map[string]string{"target": pages}); code != http.StatusOK {
		t.Fatalf("publish: %d %v", code, out)
	}
	return auth, fqdn
}

// recordsOf is where a name and its wildcard lead, with challenges, as "TYPE name content".
func recordsOf(dns *fakeDNS, fqdn string) string {
	return strings.Join(slices.DeleteFunc(dns.zone(), func(r string) bool { return !strings.Contains(r, fqdn+" ") }), "|")
}

func leadsTo(fqdn string, typed ...string) string {
	var out []string
	for i := 0; i < len(typed); i += 2 {
		out = append(out, typed[i]+" *."+fqdn+" "+typed[i+1], typed[i]+" "+fqdn+" "+typed[i+1])
	}
	return strings.Join(out, "|")
}

// kept is everything the database knows of a name.
func kept(t *testing.T, s *Service, name string) string {
	t.Helper()
	var out string
	if err := s.DB.QueryRow(t.Context(), `SELECT to_jsonb(n)::text || COALESCE((SELECT jsonb_agg(t)::text FROM name_targets t WHERE t.name = n.name), '-')
		|| COALESCE((SELECT jsonb_agg(a ORDER BY a.family)::text FROM name_addresses a WHERE a.name = n.name), '-')
		|| COALESCE((SELECT jsonb_agg(c ORDER BY c.id)::text FROM name_challenges c WHERE c.name = n.name), '-')
		FROM names n WHERE n.name = $1`, name).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func termOfName(t *testing.T, s *Service, name string) (term int64) {
	t.Helper()
	if err := s.DB.QueryRow(t.Context(), `SELECT term FROM names WHERE name = $1`, name).Scan(&term); err != nil {
		t.Fatal(err)
	}
	return term
}

// listed is a name as "servera-names list" shows it.
func listed(t *testing.T, s *Service, name string) Entry {
	t.Helper()
	list, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		t.Fatalf("%s is not listed", name)
	}
	return list[i]
}

// neverNowhere fails the test when a name that led somewhere does not for even one step, neither itself
// nor its wildcard: the zone's own answer would be 127.0.0.1.
func neverNowhere(t *testing.T, dns *fakeDNS, fqdn string) {
	t.Helper()
	answers := func(host string) bool {
		for _, r := range dns.records {
			if r.Name == host && r.Type != "TXT" {
				return true
			}
		}
		return false
	}
	hosts := []string{fqdn, "*." + fqdn}
	dns.mu.Lock()
	defer dns.mu.Unlock()
	led := map[string]bool{fqdn: answers(fqdn), "*." + fqdn: answers("*." + fqdn)}
	dns.watch = func() {
		for _, h := range hosts {
			now := answers(h)
			if led[h] && !now {
				t.Errorf("%s has no record for a moment", h)
			}
			led[h] = led[h] || now
		}
	}
}

func unwatch(dns *fakeDNS) {
	dns.mu.Lock()
	defer dns.mu.Unlock()
	dns.watch, dns.failAt, dns.after = nil, 0, false
}

var v1Calls = []string{"/v1/renew", "/v1/publish", "/v1/unpublish", "/v1/release", "/v1/prepare", "/v1/point"}

// A home with a lower term than the name has seen is refused in every state of the name, and changes
// nothing, here or at Cloudflare (ADR 0115).
func TestLowerTermIsRefused(t *testing.T) {
	s, dns, _ := newTestService(t)
	target := map[string]string{"target": "servera-two.pages.dev"}
	states := map[string]func() ([2]string, string){
		"held":      func() ([2]string, string) { return held(t, s) },
		"published": func() ([2]string, string) { return published(t, s) },
		"pointed": func() ([2]string, string) {
			auth, fqdn := held(t, s)
			call(t, s, "/v1/point", newV4, auth, nil)
			return auth, fqdn
		},
		"suspended": func() ([2]string, string) {
			auth, fqdn := published(t, s)
			if err := s.Suspend(t.Context(), auth[0], "abuse"); err != nil {
				t.Fatal(err)
			}
			return auth, fqdn
		},
		"released": func() ([2]string, string) {
			auth, fqdn := held(t, s)
			call(t, s, "/v1/release", oldHome, auth, nil)
			return auth, fqdn
		},
	}
	for state, make := range states {
		auth, fqdn := make()
		if _, err := s.DB.Exec(t.Context(), `UPDATE names SET term = 5 WHERE name = $1`, auth[0]); err != nil {
			t.Fatal(err)
		}
		db, zone, calls := kept(t, s, auth[0]), recordsOf(dns, fqdn), dns.calls
		for _, path := range v1Calls {
			for _, term := range []string{"", "0", "4"} {
				code, out := callAt(t, s, term, path, oldHome, auth, target)
				if code != http.StatusConflict || out["code"] != "moved" || out["error"] == "" {
					t.Errorf("%s, %s with term %q: %d %v", state, path, term, code, out)
				}
			}
			for _, term := range []string{"-1", "+6", "six", "6.0", "0x6", "9223372036854775808"} {
				if code, _ := callAt(t, s, term, path, oldHome, auth, target); code != http.StatusBadRequest {
					t.Errorf("%s, %s with term %q: %d", state, path, term, code)
				}
			}
			// Somebody without the key learns nothing of it, and cannot raise it.
			if code, _ := callAt(t, s, "9", path, oldHome, [2]string{auth[0], "other"}, target); code != http.StatusUnauthorized {
				t.Errorf("%s, %s with another key: %d", state, path, code)
			}
		}
		if now := kept(t, s, auth[0]); now != db {
			t.Errorf("%s: a refused call changed\n%s\nto\n%s", state, db, now)
		}
		if now := recordsOf(dns, fqdn); now != zone || dns.calls != calls {
			t.Errorf("%s: a refused call reached Cloudflare: %s, was %s", state, now, zone)
		}
	}
}

// The write itself refuses a lower term too, whatever was checked before it.
func TestSeenKeepsTheHighestTerm(t *testing.T) {
	s, _, now := newTestService(t)
	auth, _ := held(t, s)
	callAt(t, s, "5", "/v1/renew", oldHome, auth, nil)
	before := kept(t, s, auth[0])
	*now = now.Add(time.Hour)
	var refused *apiError
	if err := s.seen(t.Context(), s.DB, auth[0], 4); !errors.As(err, &refused) || refused.code != "moved" {
		t.Errorf("a lower term: %v", err)
	}
	if got := kept(t, s, auth[0]); got != before {
		t.Errorf("a lower term changed\n%s\nto\n%s", before, got)
	}
	if err := s.seen(t.Context(), s.DB, auth[0], 5); err != nil || kept(t, s, auth[0]) == before {
		t.Errorf("the same term is not seen: %v", err)
	}
}

// The highest term is kept by whichever call says it first; one that is refused for another reason
// leaves it as it was.
func TestHigherTermIsKept(t *testing.T) {
	s, _, _ := newTestService(t)
	for _, path := range v1Calls {
		auth, _ := published(t, s)
		body := map[string]string{"target": pages}
		if code, out := callAt(t, s, "3", path, newV4, auth, body); code != http.StatusOK {
			t.Errorf("%s: %d %v", path, code, out)
		}
		if got := termOfName(t, s, auth[0]); got != 3 {
			t.Errorf("%s keeps term %d", path, got)
		}
		if path == "/v1/release" {
			continue
		}
		if code, _ := callAt(t, s, "3", "/v1/renew", newV4, auth, nil); code != http.StatusOK {
			t.Errorf("the same term after %s: %d", path, code)
		}
		if code, out := callAt(t, s, "2", "/v1/renew", oldHome, auth, nil); code != http.StatusConflict || out["code"] != "moved" {
			t.Errorf("a lower one after %s: %d %v", path, code, out)
		}
	}

	auth, _ := held(t, s)
	callAt(t, s, "8", "/v1/publish", newV4, auth, map[string]string{"target": "203.0.113.1"})
	callAt(t, s, "8", "/v1/point", "192.168.1.4", auth, nil)
	if got := termOfName(t, s, auth[0]); got != 0 {
		t.Errorf("refused calls left term %d", got)
	}

	for _, path := range []string{"/v1/claim", "/v1/hold"} {
		code, c := callAt(t, s, "4", path, "203.0.113.40", [2]string{}, nil)
		if code != http.StatusCreated || termOfName(t, s, c["name"]) != 4 {
			t.Errorf("%s with a term: %d %v", path, code, c)
		}
		if code, _ := callAt(t, s, "x", path, "203.0.113.40", [2]string{}, nil); code != http.StatusBadRequest {
			t.Errorf("%s with an unreadable term: %d", path, code)
		}
	}
	// The edge knows no term.
	auth, _ = held(t, s)
	callAt(t, s, "7", "/v1/point", newV4, auth, nil)
	if code, out := call(t, s, "/update", newV4, auth, map[string]string{"subdomain": auth[0], "txt": strings.Repeat("a", 43)}); code != http.StatusOK {
		t.Errorf("a challenge after a move: %d %v", code, out)
	}
}

// A call that waited while the home moved, or while the name was suspended, is refused too: it was let in
// with what was true before.
func TestChangedWhileWaiting(t *testing.T) {
	s, dns, _ := newTestService(t)
	for change, want := range map[string]int{"term = 1": http.StatusConflict, "suspended_at = now()": http.StatusForbidden, "released_at = now()": http.StatusGone} {
		auth, fqdn := held(t, s)
		call(t, s, "/v1/point", newV4, auth, nil)
		s.mu.Lock()
		code := make(chan int)
		go func() {
			r := httptest.NewRequest(http.MethodPost, "/v1/renew", nil)
			r.RemoteAddr = "203.0.113.7:4000"
			r.Header.Set("X-Api-User", auth[0])
			r.Header.Set("X-Api-Key", auth[1])
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			code <- w.Code
		}()
		time.Sleep(300 * time.Millisecond) // past its first look, before the lock
		_, err := s.DB.Exec(t.Context(), `UPDATE names SET `+change+` WHERE name = $1`, auth[0])
		s.mu.Unlock()
		if got := <-code; err != nil || got != want {
			t.Errorf("%s: renewed with %d, want %d (%v)", change, got, want, err)
		}
		if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", newV4) {
			t.Errorf("%s: %s", change, got)
		}
	}
}

// A held name gets its certificate for a day after it was prepared, and no other record.
func TestPrepare(t *testing.T) {
	s, dns, now := newTestService(t)
	challenge := func(auth [2]string) int {
		code, _ := call(t, s, "/update", oldHome, auth, map[string]string{"subdomain": auth[0], "txt": strings.Repeat("a", 43)})
		return code
	}
	for state, make := range map[string]func(*testing.T, *Service) ([2]string, string){"held": held, "published": published} {
		auth, fqdn := make(t, s)
		before := recordsOf(dns, fqdn)
		if code := challenge(auth); code != http.StatusConflict {
			t.Errorf("%s, not prepared: %d", state, code)
		}
		start := *now
		code, out := callAt(t, s, "1", "/v1/prepare", newV4, auth, nil)
		if until, err := time.Parse(time.RFC3339, out["until"]); code != http.StatusOK || err != nil || !until.Equal(start.Add(24*time.Hour)) || out["address"] != newV4 {
			t.Fatalf("%s: prepare %d %v %v", state, code, out, err)
		}
		if got := recordsOf(dns, fqdn); got != before {
			t.Errorf("%s: preparing changed %s to %s", state, before, got)
		}
		*now = start.Add(24*time.Hour - time.Second)
		if code := challenge(auth); code != http.StatusOK {
			t.Errorf("%s, prepared: %d", state, code)
		}
		if code, out := callAt(t, s, "1", "/v1/renew", newV4, auth, nil); code != http.StatusOK || out["address"] != "" {
			t.Errorf("%s: renewed while prepared: %d %v", state, code, out)
		}
		*now = start.Add(24 * time.Hour)
		if code := challenge(auth); code != http.StatusConflict {
			t.Errorf("%s, a day later: %d", state, code)
		}
		*now = start.Add(26 * time.Hour)
		if err := s.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := recordsOf(dns, fqdn); got != before {
			t.Errorf("%s: %s after it was not pointed, was %s", state, got, before)
		}
	}
	auth, fqdn := held(t, s)
	call(t, s, "/v1/point", newV4, auth, nil)
	if code, out := call(t, s, "/v1/prepare", newV4, auth, nil); code != http.StatusOK || out["until"] == "" {
		t.Errorf("prepare a pointed name: %d %v", code, out)
	}
	*now = now.Add(48 * time.Hour)
	if code := challenge(auth); code != http.StatusOK {
		t.Errorf("a pointed name's challenge is bound to the preparation: %d", code)
	}
	if got := recordsOf(dns, fqdn); !strings.HasPrefix(got, leadsTo(fqdn, "A", newV4)+"|TXT") {
		t.Errorf("zone: %s", got)
	}
}

func TestPoint(t *testing.T) {
	s, dns, now := newTestService(t)
	for state, make := range map[string]func(*testing.T, *Service) ([2]string, string){"held": held, "published": published} {
		auth, fqdn := make(t, s)
		neverNowhere(t, dns, fqdn)
		code, out := callAt(t, s, "1", "/v1/point", newV4, auth, nil)
		if code != http.StatusOK || out["name"] != auth[0] || out["fqdn"] != fqdn || out["address"] != newV4 {
			t.Fatalf("%s: point %d %v", state, code, out)
		}
		if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", newV4) {
			t.Errorf("%s: %s", state, got)
		}
		if e := listed(t, s, auth[0]); e.Held || e.Addresses != newV4 {
			t.Errorf("%s: pointed, and listed as %+v", state, e)
		}
		calls := dns.calls
		if code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil); code != http.StatusOK || dns.calls != calls {
			t.Errorf("%s: asked again: %d, %d calls to Cloudflare", state, code, dns.calls-calls)
		}
		both := leadsTo(fqdn, "A", newV4, "AAAA", newV6)
		for range 2 {
			if code, out := callAt(t, s, "1", "/v1/point", newV6, auth, nil); code != http.StatusOK || out["address"] != newV6 {
				t.Errorf("%s: over IPv6: %d %v", state, code, out)
			}
			if got := recordsOf(dns, fqdn); got != both {
				t.Errorf("%s: over IPv6: %s", state, got)
			}
		}

		// An ordinary pointed name from here on.
		if code, out := callAt(t, s, "1", "/v1/publish", newV4, auth, map[string]string{"target": pages}); code != http.StatusConflict || out["code"] != "" {
			t.Errorf("%s: publish afterwards: %d %v", state, code, out)
		}
		if code, _ := callAt(t, s, "1", "/v1/unpublish", newV4, auth, nil); code != http.StatusOK {
			t.Errorf("%s: unpublish afterwards: %d", state, code)
		}
		if got := recordsOf(dns, fqdn); got != both {
			t.Errorf("%s: after publish and unpublish: %s", state, got)
		}
		if code, out := callAt(t, s, "1", "/v1/renew", "198.51.100.10", auth, nil); code != http.StatusOK || out["address"] != "198.51.100.10" {
			t.Errorf("%s: renew: %d %v", state, code, out)
		}
		if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", "198.51.100.10", "AAAA", newV6) {
			t.Errorf("%s: renewed: %s", state, got)
		}
		if e := listed(t, s, auth[0]); e.Held || e.Addresses != "198.51.100.10 "+newV6 {
			t.Errorf("%s: listed as %+v", state, e)
		}
		unwatch(dns)

		// The family it renews no more goes, and all of it after a month, not a year.
		*now = now.Add(4 * 24 * time.Hour)
		callAt(t, s, "1", "/v1/renew", newV4, auth, nil)
		if err := s.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", newV4) {
			t.Errorf("%s: a stale family: %s", state, got)
		}
		*now = now.Add(31 * 24 * time.Hour)
		if err := s.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		if code, _ := callAt(t, s, "1", "/v1/renew", newV4, auth, nil); code != http.StatusGone || recordsOf(dns, fqdn) != "" {
			t.Errorf("%s: a month later: %d %s", state, code, recordsOf(dns, fqdn))
		}
	}
	auth, _ := held(t, s)
	if code, _ := call(t, s, "/v1/point", "192.168.1.5", auth, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("point at a private address: %d", code)
	}
}

// Pointing is cut off before and after each call to Cloudflare, as a failure or a crash would, and
// finished by whatever comes next: the same call, one over the other family, a renewal, the sweep, or
// the door that closes. The name never leads nowhere in between.
func TestPointCutOff(t *testing.T) {
	s, dns, _ := newTestService(t)
	ctx := t.Context()
	starts := map[string]func() ([2]string, string){
		"held":      func() ([2]string, string) { return held(t, s) },
		"published": func() ([2]string, string) { return published(t, s) },
		"half published": func() ([2]string, string) {
			auth, fqdn := held(t, s)
			dns.lost = fqdn
			call(t, s, "/v1/publish", oldHome, auth, map[string]string{"target": pages})
			dns.lost = ""
			return auth, fqdn
		},
	}
	next := map[string]func(auth [2]string) (int, string, string){
		"point": func(auth [2]string) (int, string, string) {
			code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil)
			return code, "A", newV4
		},
		"point from a new address": func(auth [2]string) (int, string, string) {
			code, _ := callAt(t, s, "1", "/v1/point", "198.51.100.77", auth, nil)
			return code, "A", "198.51.100.77"
		},
		"point over IPv6": func(auth [2]string) (int, string, string) {
			code, _ := callAt(t, s, "1", "/v1/point", newV6, auth, nil)
			return code, "AAAA", newV6
		},
		"renew": func(auth [2]string) (int, string, string) {
			code, _ := callAt(t, s, "1", "/v1/renew", newV4, auth, nil)
			return code, "A", newV4
		},
		"unpublish": func(auth [2]string) (int, string, string) {
			code, _ := callAt(t, s, "1", "/v1/unpublish", newV4, auth, nil)
			return code, "A", newV4
		},
		"sweep": func(auth [2]string) (int, string, string) {
			if err := s.Sweep(ctx); err != nil {
				t.Error(err)
			}
			return http.StatusOK, "A", newV4
		},
	}
	cut := 0
	for state, start := range starts {
		for what, then := range next {
			for _, after := range []bool{false, true} {
				for at := 1; ; at++ {
					when := fmt.Sprintf("%s, cut off at call %d (done: %v), then %s", state, at, after, what)
					auth, fqdn := start()
					neverNowhere(t, dns, fqdn)
					dns.failAt, dns.after = dns.calls+at, after
					code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil)
					reached := dns.calls >= dns.failAt
					dns.failAt = 0
					if !reached {
						if code != http.StatusOK {
							t.Fatalf("%s: %d without a failure", when, code)
						}
						unwatch(dns)
						break
					}
					cut++
					if code != http.StatusInternalServerError {
						t.Errorf("%s: %d", when, code)
					}
					// Half done, it is the new home's already, and not to be published again.
					if code, out := call(t, s, "/v1/renew", oldHome, auth, nil); code != http.StatusConflict || out["code"] != "moved" {
						t.Errorf("%s: the old home renews: %d %v", when, code, out)
					}
					if code, _ := callAt(t, s, "1", "/v1/publish", newV4, auth, map[string]string{"target": pages}); code != http.StatusConflict {
						t.Errorf("%s: published: %d", when, code)
					}
					code, typ, addr := then(auth)
					if got := recordsOf(dns, fqdn); code != http.StatusOK || got != leadsTo(fqdn, typ, addr) {
						t.Errorf("%s: %d %s", when, code, got)
					}
					calls := dns.calls
					from := addr
					if code, out := callAt(t, s, "1", "/v1/renew", from, auth, nil); code != http.StatusOK || out["address"] != addr || dns.calls != calls {
						t.Errorf("%s: not finished: %d %v, %d calls", when, code, out, dns.calls-calls)
					}
					unwatch(dns)
				}
			}
		}
	}
	if cut < 100 {
		t.Errorf("only %d failures tried", cut)
	}
}

// The second family of a pointed name, and a new address of the first, are cut off the same way.
func TestPointedNameCutOff(t *testing.T) {
	s, dns, _ := newTestService(t)
	for _, from := range []string{newV6, "198.51.100.77"} {
		for _, after := range []bool{false, true} {
			for at := 1; ; at++ {
				auth, fqdn := held(t, s)
				call(t, s, "/v1/point", newV4, auth, nil)
				neverNowhere(t, dns, fqdn)
				dns.failAt, dns.after = dns.calls+at, after
				call(t, s, "/v1/point", from, auth, nil)
				reached := dns.calls >= dns.failAt
				dns.failAt = 0
				want := leadsTo(fqdn, "A", from)
				if from == newV6 {
					want = leadsTo(fqdn, "A", newV4, "AAAA", newV6)
				}
				if code, _ := call(t, s, "/v1/point", from, auth, nil); code != http.StatusOK || recordsOf(dns, fqdn) != want {
					t.Errorf("%s, cut off at %d (done: %v): %d %s", from, at, after, code, recordsOf(dns, fqdn))
				}
				unwatch(dns)
				if !reached {
					break
				}
			}
		}
	}
}

// A new address of a pointed name that was cut off is finished by the sweep: the caller may not ask again
// for a day, because its other family was renewed.
func TestSweepFinishesAPointedName(t *testing.T) {
	s, dns, _ := newTestService(t)
	const movedV4, movedV6 = "198.51.100.77", "2001:db8::77"
	auth, fqdn := held(t, s)
	call(t, s, "/v1/point", newV4, auth, nil)
	call(t, s, "/v1/point", newV6, auth, nil)
	neverNowhere(t, dns, fqdn)
	for _, from := range []string{movedV4, movedV6} {
		dns.failAt = dns.calls + 1
		if code, _ := call(t, s, "/v1/renew", from, auth, nil); code != http.StatusInternalServerError {
			t.Fatalf("renew from %s without Cloudflare: %d", from, code)
		}
	}
	dns.failAt = 0
	if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", newV4, "AAAA", newV6) {
		t.Fatalf("cut off: %s", got)
	}
	if err := s.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", movedV4, "AAAA", movedV6) {
		t.Errorf("swept: %s", got)
	}
	calls := dns.calls
	if err := s.Sweep(t.Context()); err != nil || dns.calls != calls {
		t.Errorf("swept again: %v, %d calls to Cloudflare", err, dns.calls-calls)
	}
}

// A stale family stays while the fresh one has no records yet: they are all the name has.
func TestStaleFamilyStaysUntilTheOtherLeads(t *testing.T) {
	s, dns, now := newTestService(t)
	auth, fqdn := held(t, s)
	call(t, s, "/v1/point", newV4, auth, nil)
	*now = now.Add(4 * 24 * time.Hour)
	neverNowhere(t, dns, fqdn)
	dns.failAt = dns.calls + 1
	if code, _ := call(t, s, "/v1/renew", newV6, auth, nil); code != http.StatusInternalServerError {
		t.Fatalf("renew without Cloudflare: %d", code)
	}
	dns.failAt = dns.calls + 1 // the sweep cannot finish it either
	if err := s.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "A", newV4) {
		t.Errorf("swept while Cloudflare refuses: %s", got)
	}
	dns.failAt = 0
	if err := s.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := recordsOf(dns, fqdn); got != leadsTo(fqdn, "AAAA", newV6) {
		t.Errorf("swept afterwards: %s", got)
	}
}

// "servera-names suspend" is a process of its own. Whichever step of a change it comes in at, the name
// leads nowhere when both are done.
func TestSuspendedByAnotherProcess(t *testing.T) {
	s, dns, _ := newTestService(t)
	ctx := t.Context()
	other := &Service{DB: s.DB, DNS: dns, Zone: s.Zone, Log: s.Log, Now: s.Now}
	changes := map[string]func(auth [2]string){
		"point":   func(auth [2]string) { call(t, s, "/v1/point", newV4, auth, nil) },
		"publish": func(auth [2]string) { call(t, s, "/v1/publish", oldHome, auth, map[string]string{"target": pages}) },
		"a second family": func(auth [2]string) {
			call(t, s, "/v1/point", newV4, auth, nil)
			call(t, s, "/v1/point", newV6, auth, nil)
		},
	}
	for what, change := range changes {
		for at := 1; ; at++ {
			auth, fqdn := held(t, s)
			done := make(chan error, 1)
			began, steps := false, 0
			dns.mu.Lock()
			dns.watch = func() {
				if steps++; steps != at {
					return
				}
				began = true
				go func() { done <- other.Suspend(ctx, auth[0], "abuse") }()
				// On until it waits for its turn; without one it would be through by then.
				for range 200 {
					var waits bool
					if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
						AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waits); err != nil || waits {
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
				t.Errorf("%s: suspending at step %d does not wait", what, at)
			}
			dns.mu.Unlock()
			change(auth)
			unwatch(dns)
			if !began {
				break
			}
			if err := <-done; err != nil {
				t.Errorf("%s, suspended at step %d: %v", what, at, err)
			}
			if got := recordsOf(dns, fqdn); got != "" {
				t.Errorf("%s, suspended at step %d: %s", what, at, got)
			}
			if code, _ := call(t, s, "/v1/renew", newV4, auth, nil); code != http.StatusForbidden {
				t.Errorf("%s, suspended at step %d: renewed: %d", what, at, code)
			}
		}
	}
}

// What a cut-off pointing left at Cloudflare goes with the name, whoever takes it away.
func TestCutOffPointingIsTakenAway(t *testing.T) {
	s, dns, _ := newTestService(t)
	ctx := t.Context()
	half := func() ([2]string, string) {
		auth, fqdn := published(t, s)
		dns.lost = fqdn
		if code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil); code != http.StatusInternalServerError {
			t.Fatalf("point without an answer: %d", code)
		}
		dns.lost = ""
		return auth, fqdn
	}
	auth, fqdn := half()
	if code, _ := callAt(t, s, "1", "/v1/release", newV4, auth, nil); code != http.StatusOK || recordsOf(dns, fqdn) != "" {
		t.Errorf("released: %d %s", code, recordsOf(dns, fqdn))
	}

	auth, fqdn = half()
	if err := s.Suspend(ctx, auth[0], "abuse"); err != nil || recordsOf(dns, fqdn) != "" {
		t.Errorf("suspended: %v %s", err, recordsOf(dns, fqdn))
	}
	if code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil); code != http.StatusForbidden {
		t.Errorf("point a suspended name: %d", code)
	}

	// Suspended while Cloudflare is away: the sweep takes the records, and does not finish the pointing.
	auth, fqdn = half()
	dns.stuck = "*." + fqdn
	if err := s.Suspend(ctx, auth[0], "abuse"); err == nil {
		t.Error("suspended with its records left")
	}
	dns.stuck = ""
	if code, _ := callAt(t, s, "1", "/v1/unpublish", newV4, auth, nil); code != http.StatusOK {
		t.Errorf("unpublish a suspended name: %d", code)
	}
	var stillHeld bool
	if err := s.DB.QueryRow(ctx, `SELECT held FROM names WHERE name = $1`, auth[0]).Scan(&stillHeld); err != nil || !stillHeld {
		t.Errorf("a suspended name was pointed by its unpublishing: %v", err)
	}
	if err := s.Sweep(ctx); err != nil || recordsOf(dns, fqdn) != "" {
		t.Errorf("suspended and swept: %v %s", err, recordsOf(dns, fqdn))
	}
	if err := s.Unsuspend(ctx, auth[0]); err != nil {
		t.Fatal(err)
	}
	if code, _ := callAt(t, s, "1", "/v1/point", newV4, auth, nil); code != http.StatusOK || recordsOf(dns, fqdn) != leadsTo(fqdn, "A", newV4) {
		t.Errorf("pointed after it was suspended: %d %s", code, recordsOf(dns, fqdn))
	}
}

// Held names cost the zone nothing, so many may be held; pointing them is limited as publishing is, and
// said while the home can still stay where it is.
func TestPointLimit(t *testing.T) {
	s, _, now := newTestService(t)
	var last [2]string
	for i := range PublishedNamesPerAddress + 1 {
		_, c := call(t, s, "/v1/hold", "203.0.113.9", [2]string{}, nil)
		last = [2]string{c["name"], c["key"]}
		*now = now.Add(2 * time.Hour)
		if i == PublishedNamesPerAddress {
			break
		}
		if i%2 == 0 {
			call(t, s, "/v1/publish", "203.0.113.9", last, map[string]string{"target": pages})
		}
		if code, out := call(t, s, "/v1/point", newV4, last, nil); code != http.StatusOK {
			t.Fatalf("name %d: %d %v", i, code, out)
		}
	}
	for _, path := range []string{"/v1/prepare", "/v1/point", "/v1/publish"} {
		if code, out := call(t, s, path, newV4, last, map[string]string{"target": pages}); code != http.StatusTooManyRequests {
			t.Errorf("%s of one more: %d %v", path, code, out)
		}
	}
}

// A home that was told it may move has its place: neighbours that come after it do not take it.
func TestPreparedNameKeepsItsPlace(t *testing.T) {
	s, _, now := newTestService(t)
	hold := func() [2]string {
		t.Helper()
		code, c := call(t, s, "/v1/hold", "203.0.113.9", [2]string{}, nil)
		if code != http.StatusCreated {
			t.Fatalf("hold: %d %v", code, c)
		}
		*now = now.Add(2 * time.Hour)
		return [2]string{c["name"], c["key"]}
	}
	publish := func(auth [2]string) int {
		code, _ := call(t, s, "/v1/publish", "203.0.113.9", auth, map[string]string{"target": pages})
		return code
	}
	for range PublishedNamesPerAddress - 1 {
		if code := publish(hold()); code != http.StatusOK {
			t.Fatalf("publish: %d", code)
		}
	}
	home, late, neighbour := hold(), hold(), hold()
	prepare := func(auth [2]string) int {
		code, _ := call(t, s, "/v1/prepare", newV4, auth, nil)
		return code
	}
	if code := prepare(home); code != http.StatusOK {
		t.Fatalf("prepare: %d", code)
	}
	if code := publish(neighbour); code != http.StatusTooManyRequests {
		t.Errorf("a neighbour took the prepared name's place: %d", code)
	}
	if code := prepare(late); code != http.StatusTooManyRequests {
		t.Errorf("prepared beyond the limit: %d", code)
	}
	// A claimed name has its records whatever the others have.
	if code, out := call(t, s, "/v1/claim", "203.0.113.9", [2]string{}, nil); code != http.StatusCreated {
		t.Fatalf("claim: %d %v", code, out)
	}
	*now = now.Add(23 * time.Hour)
	if code := prepare(home); code != http.StatusOK {
		t.Errorf("prepared again: %d", code)
	}
	*now = now.Add(23 * time.Hour)
	if code, out := call(t, s, "/v1/point", newV4, home, nil); code != http.StatusOK {
		t.Errorf("point: %d %v", code, out)
	}

	// Not renewed, the place is free after a day.
	other := hold()
	if _, err := s.DB.Exec(t.Context(), `UPDATE names SET challenges_until = $2 WHERE name = $1`, other[0], *now); err != nil {
		t.Fatal(err)
	}
	if code := prepare(other); code != http.StatusTooManyRequests {
		t.Errorf("a preparation that ran out still counts: %d", code)
	}
}

// A database from before terms gets them, and its names go on as they are.
func TestMigrateTerm(t *testing.T) {
	s, _, _ := newTestService(t)
	auth, _ := published(t, s)
	if _, err := s.DB.Exec(t.Context(), `ALTER TABLE names DROP COLUMN term, DROP COLUMN challenges_until`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := termOfName(t, s, auth[0]); got != 0 {
		t.Errorf("term %d", got)
	}
	if code, _ := call(t, s, "/v1/renew", oldHome, auth, nil); code != http.StatusOK {
		t.Errorf("renew: %d", code)
	}
}
