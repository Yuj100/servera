package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

func TestPasskeySiteOfAnAddress(t *testing.T) {
	for address, want := range map[string]passkeySite{
		"https://servera.example.com":      {"servera.example.com", "https://servera.example.com"},
		"https://Servera.Example.com:443/": {"servera.example.com", "https://servera.example.com"},
		"https://servera.example.com:8443": {"servera.example.com", "https://servera.example.com:8443"},
		"http://localhost:8080":            {"localhost", "http://localhost:8080"},
		"http://servera.localhost":         {"servera.localhost", "http://servera.localhost"},
		"http://localhost:80":              {"localhost", "http://localhost"},
		"http://servera.example.com":       {}, // browsers make passkeys over HTTPS only
		"https://203.0.113.7":              {}, // and for names only
		"https://[2001:db8::1]:8443":       {},
		"http://127.0.0.1:8080":            {},
		"":                                 {},
		"https://":                         {},
		"http://localhost:x":               {},
	} {
		if got := passkeySiteOf(address); got != want {
			t.Errorf("%q: %+v, want %+v", address, got, want)
		}
	}
}

// The address is the installation's: what a request says about itself counts only under localhost, for
// the port, and on a private installation to tell its two names apart.
func TestPasskeySiteDoesNotBelieveTheRequest(t *testing.T) {
	at := func(s *Server, host string) passkeySite {
		r := httptest.NewRequest("POST", "/", nil)
		r.Host = host
		r.Header.Set("Origin", "https://"+host)
		r.Header.Set("X-Forwarded-Host", host)
		return s.passkeySite(r)
	}
	public := &Server{cfg: Config{PanelDomain: "panel.example.com", BaseDomain: "example.com"}}
	for _, host := range []string{"panel.example.com", "evil.example", "localhost:8080", "203.0.113.7"} {
		if got := at(public, host); got.Origin != "https://panel.example.com" {
			t.Errorf("public, asked as %s: %+v", host, got)
		}
	}
	none := doorNone
	private := &Server{cfg: Config{PanelDomain: "servera.k7f3q.example.run", BaseDomain: "k7f3q.example.run"}}
	private.doorNow.Store(&doorSetting{Kind: none})
	for host, origin := range map[string]string{
		"localhost:8260": "http://localhost:8260", "LOCALHOST:8260": "http://localhost:8260", "servera.localhost": "http://servera.localhost",
		"shop.localhost": "", "127.0.0.1:8260": "", "[::1]:8260": "", "evil.example": "", "localhost.evil.example": "",
		"servera.k7f3q.example.run": "", "localhost:8260@evil.example": "", "": "",
	} {
		if got := at(private, host); got.Origin != origin {
			t.Errorf("private, asked as %q: %+v, want origin %q", host, got, origin)
		}
	}
	// In a virtual machine whose port 80 is another on this computer (docs/guides/your-own-computer.md).
	machine := &Server{cfg: Config{PanelDomain: "servera.localhost", BaseDomain: "servera.localhost"}}
	for host, origin := range map[string]string{
		"servera.localhost:8081": "http://servera.localhost:8081", "servera.localhost": "http://servera.localhost", "localhost:8081": "", "evil.example:8081": "",
	} {
		if got := at(machine, host); got.Origin != origin {
			t.Errorf("in a virtual machine, asked as %q: %+v, want origin %q", host, got, origin)
		}
	}
	// An address that was set is known with its port.
	set := &Server{cfg: Config{PublicURL: "http://localhost:3000"}}
	if got := at(set, "localhost:9999"); got.Origin != "http://localhost:3000" {
		t.Errorf("with an address of its own: %+v", got)
	}
}

func TestPasskeyCeremonyWorksOnce(t *testing.T) {
	var c passkeyCeremonies
	me, other := hashToken("me"), hashToken("other")
	begin := func(challenge string) {
		c.begin(passkeyCeremony{session: webauthn.SessionData{Challenge: challenge}, browser: me})
	}
	taken := func(challenge string, browser []byte) bool {
		_, ok := c.take(challenge, browser)
		return ok
	}
	begin("a")
	if !taken("a", me) || taken("a", me) {
		t.Error("a challenge works once")
	}
	begin("b")
	if taken("b", other) || taken("b", me) {
		t.Error("another browser's answer uses the challenge up and gets nothing")
	}
	begin("c")
	if taken("c", nil) || taken("never given", me) {
		t.Error("a browser without its cookie, or with a challenge of its own making, got in")
	}
	begin("d")
	old := c.m["d"]
	old.expires = time.Now().Add(-time.Second)
	c.m["d"] = old
	if taken("d", me) {
		t.Error("an old challenge still works")
	}
}

func TestPasskeyCeremoniesStayBounded(t *testing.T) {
	var c passkeyCeremonies
	for i := range passkeysWaiting + 100 {
		c.begin(passkeyCeremony{session: webauthn.SessionData{Challenge: fmt.Sprint(i)}, browser: hashToken("me")})
	}
	if len(c.m) > passkeysWaiting || len(c.order) > passkeysWaiting {
		t.Fatalf("%d waiting, %d in order", len(c.m), len(c.order))
	}
	if _, ok := c.take("0", hashToken("me")); ok {
		t.Error("the oldest is the one that goes")
	}
	if _, ok := c.take(fmt.Sprint(passkeysWaiting+99), hashToken("me")); !ok {
		t.Error("the newest was lost")
	}
}

func TestPasskeyName(t *testing.T) {
	onePassword := uuid.MustParse("bada5566-a7aa-401f-bd96-45619a55120d")
	made := func(aaguid uuid.UUID, transports ...protocol.AuthenticatorTransport) *webauthn.Credential {
		return &webauthn.Credential{Transport: transports, Authenticator: webauthn.Authenticator{AAGUID: aaguid[:]}}
	}
	for _, c := range []struct {
		made          *webauthn.Credential
		browser, want string
	}{
		{made(onePassword, protocol.Internal), "Firefox on Linux", "1Password"},
		{made(uuid.Nil, protocol.Internal), "Firefox on Linux", "Firefox on Linux"},
		{made(uuid.Nil, protocol.USB, protocol.NFC), "Firefox on Linux", "Security Key"},
		{made(uuid.Nil, protocol.Internal, protocol.Hybrid), "", "Passkey"},
		{made(uuid.Nil), "two\nlines", "Passkey"},
		{made(uuid.Nil), strings.Repeat("x", 200), "Passkey"},
		{&webauthn.Credential{}, " Safari on macOS ", "Safari on macOS"},
	} {
		if got := passkeyName(c.made, c.browser); got != c.want {
			t.Errorf("%v, %q: %q, want %q", c.made.Transport, c.browser, got, c.want)
		}
	}
	if got := untaken("1Password", []string{"1Password", "1Password 2"}); got != "1Password 3" {
		t.Errorf("a third one is %q", got)
	}
}

func TestNetworkOf(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.7": "203.0.113.7", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::1": "2001:db8:1:2::/64",
		"2001:db8:1:3::1": "2001:db8:1:3::/64", "fe80::1%en0": "fe80::/64", "not an address": "not an address",
	} {
		if got := networkOf(ip); got != want {
			t.Errorf("%s: %s, want %s", ip, got, want)
		}
	}
}
