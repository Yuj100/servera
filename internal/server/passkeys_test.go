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

// The address is the installation's: what a request says about itself counts only on a private
// installation, and there only to tell its two own names apart.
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
	private.doorKind.Store(&none)
	for host, origin := range map[string]string{
		"localhost:8260": "http://localhost:8260", "LOCALHOST:8260": "http://localhost:8260", "servera.localhost": "http://servera.localhost",
		"shop.localhost": "", "127.0.0.1:8260": "", "[::1]:8260": "", "evil.example": "", "localhost.evil.example": "",
		"servera.k7f3q.example.run": "", "localhost:8260@evil.example": "", "": "",
	} {
		if got := at(private, host); got.Origin != origin {
			t.Errorf("private, asked as %q: %+v, want origin %q", host, got, origin)
		}
	}
}

func TestPasskeyCeremonyWorksOnce(t *testing.T) {
	var c passkeyCeremonies
	alice, me, other := uuid.New(), hashToken("me"), hashToken("other")
	begin := func(challenge string, user uuid.UUID) {
		c.begin(passkeyCeremony{session: webauthn.SessionData{Challenge: challenge}, browser: me, user: user})
	}
	taken := func(challenge string, browser []byte, user uuid.UUID) bool {
		_, ok := c.take(challenge, browser, user)
		return ok
	}
	begin("a", uuid.Nil)
	if !taken("a", me, uuid.Nil) || taken("a", me, uuid.Nil) {
		t.Error("a challenge works once")
	}
	begin("b", uuid.Nil)
	if taken("b", other, uuid.Nil) || taken("b", me, uuid.Nil) {
		t.Error("another browser's answer uses the challenge up and gets nothing")
	}
	begin("c", uuid.Nil)
	if taken("c", nil, uuid.Nil) {
		t.Error("a browser without its cookie got in")
	}
	// What was given to add a passkey is not one to sign in with, nor the other way round.
	begin("d", alice)
	begin("e", uuid.Nil)
	if taken("d", me, uuid.Nil) || taken("e", me, alice) || taken("never given", me, uuid.Nil) {
		t.Error("a challenge was taken for another purpose")
	}
	begin("f", alice)
	old := c.m["f"]
	old.expires = time.Now().Add(-time.Second)
	c.m["f"] = old
	if taken("f", me, alice) {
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
	if _, ok := c.take("0", hashToken("me"), uuid.Nil); ok {
		t.Error("the oldest is the one that goes")
	}
	if _, ok := c.take(fmt.Sprint(passkeysWaiting+99), hashToken("me"), uuid.Nil); !ok {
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
