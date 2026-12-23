package names

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// The caller is the connection, unless it comes through the edge in front: then the last address
// the edge added. A client cannot name someone else's address by sending the header itself.
func TestClientAddress(t *testing.T) {
	s := &Service{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	for _, c := range []struct {
		remote, xff, want string
	}{
		{"203.0.113.7:4000", "", "203.0.113.7"},
		{"203.0.113.7:4000", "198.51.100.1", "203.0.113.7"},            // not from the edge: ignored
		{"10.1.2.3:4000", "198.51.100.1", "198.51.100.1"},              // from the edge
		{"10.1.2.3:4000", "198.51.100.66, 203.0.113.9", "203.0.113.9"}, // the client's own first entry is not believed
		{"10.1.2.3:4000", "203.0.113.9, 10.9.9.9", "203.0.113.9"},      // through two of ours
		{"[2001:db8::1]:4000", "", "2001:db8::1"},
		{"10.1.2.3:4000", "::ffff:203.0.113.5", "203.0.113.5"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/v1/claim", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		got, err := s.ClientAddress(r)
		if err != nil || got.String() != c.want {
			t.Errorf("%s + %q: %v %v, want %s", c.remote, c.xff, got, err, c.want)
		}
	}
	// Only public addresses get names.
	for _, a := range []string{"10.0.0.1", "192.168.1.1", "127.0.0.1", "fd00::1", "::1"} {
		if err := s.usable(netip.MustParseAddr(a)); err == nil {
			t.Errorf("%s may claim a name", a)
		}
	}
	if err := s.usable(netip.MustParseAddr("203.0.113.1")); err != nil {
		t.Error(err)
	}
}

// The Cloudflare client sends records unproxied, reads ids back, and takes a record already gone
// as deleted.
func TestCloudflare(t *testing.T) {
	var got []map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones"):
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"z1","name":"servera.run"}]}`)
		case r.Method == http.MethodPost:
			var m map[string]any
			_ = json.NewDecoder(r.Body).Decode(&m)
			got = append(got, m)
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"r1"}}`)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/gone"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"code":81044,"message":"Record does not exist."}]}`)
		case r.Method == http.MethodPut:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"code":9005,"message":"Content for A record is invalid."}]}`)
		}
	}))
	defer api.Close()
	cf := &Cloudflare{Token: "tok", API: api.URL, HTTP: api.Client()}
	if err := cf.findZone(context.Background(), "servera.run"); err != nil || cf.ZoneID != "z1" {
		t.Fatalf("zone %q %v", cf.ZoneID, err)
	}
	id, err := cf.Create(context.Background(), Record{Type: "A", Name: "k7f3q.servera.run", Content: "203.0.113.7"})
	if err != nil || id != "r1" || got[0]["proxied"] != false || got[0]["type"] != "A" {
		t.Fatalf("create %q %v %v", id, err, got)
	}
	if _, err := cf.Create(context.Background(), Record{Type: "TXT", Name: "_acme-challenge.k7f3q.servera.run", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[1]["proxied"]; ok {
		t.Error("a TXT record says proxied")
	}
	if err := cf.Delete(context.Background(), "gone"); err != nil {
		t.Errorf("deleting a record already gone: %v", err)
	}
	if err := cf.Update(context.Background(), "r1", Record{Type: "A", Name: "k7f3q.servera.run", Content: "x"}); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Errorf("an error from Cloudflare: %v", err)
	}
}

// A batch says what goes and what comes in one request, and the ids are read by what each record is.
func TestCloudflareBatch(t *testing.T) {
	var path string
	var got map[string][]map[string]any
	answer := `{"success":true,"result":{"deletes":[{"id":"c1"}],"patches":[],"puts":[{"id":"a1"}],"posts":[
		{"id":"n2","type":"A","name":"*.k7f3q.servera.run"},{"id":"n1","type":"A","name":"k7f3q.servera.run"}]}}`
	status := http.StatusOK
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer api.Close()
	cf := &Cloudflare{Token: "tok", ZoneID: "z1", API: api.URL, HTTP: api.Client()}
	change := Change{
		Delete: []string{"c1", "c2"},
		Put:    []Kept{{ID: "a1", Record: Record{Type: "AAAA", Name: "k7f3q.servera.run", Content: "2001:db8::1"}}},
		Post: []Record{{Type: "A", Name: "k7f3q.servera.run", Content: "203.0.113.7"},
			{Type: "A", Name: "*.k7f3q.servera.run", Content: "203.0.113.7"}},
	}
	ids, err := cf.Batch(context.Background(), change)
	if err != nil || strings.Join(ids, " ") != "n1 n2" {
		t.Fatalf("batch: %v %v", ids, err)
	}
	if path != "POST /zones/z1/dns_records/batch" {
		t.Errorf("asked at %s", path)
	}
	if len(got["deletes"]) != 2 || got["deletes"][0]["id"] != "c1" || len(got["puts"]) != 1 || got["puts"][0]["id"] != "a1" || got["puts"][0]["type"] != "AAAA" ||
		len(got["posts"]) != 2 || got["posts"][1]["name"] != "*.k7f3q.servera.run" || got["posts"][0]["proxied"] != false || got["posts"][0]["comment"] != recordComment {
		t.Errorf("sent %v", got)
	}
	if _, ok := got["posts"][0]["id"]; ok {
		t.Error("a new record says an id")
	}
	answer = `{"success":true,"result":{"posts":[{"id":"n1","type":"A","name":"k7f3q.servera.run"}]}}`
	if _, err := cf.Batch(context.Background(), change); err == nil {
		t.Error("a record without an answer counts as made")
	}
	status, answer = http.StatusBadRequest, `{"success":false,"errors":[{"code":81044,"message":"Record does not exist."}],"result":null}`
	if _, err := cf.Batch(context.Background(), change); err == nil || !strings.Contains(err.Error(), "81044") {
		t.Errorf("a refused batch: %v", err)
	}
}
