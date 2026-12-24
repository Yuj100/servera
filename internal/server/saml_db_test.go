package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/xml"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
)

type oneSP struct{ meta *saml.EntityDescriptor }

func (o oneSP) GetServiceProvider(*http.Request, string) (*saml.EntityDescriptor, error) {
	if o.meta == nil {
		return nil, os.ErrNotExist
	}
	return o.meta, nil
}

// Signing in through a SAML identity provider: a signed answer to Servera's own request, from the
// browser that asked, signs in; a replayed or unsolicited one does not (ADR 0073).
func TestSignInWithSAML(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	_, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	mu, _ := url.Parse("https://idp.test/metadata")
	su, _ := url.Parse("https://idp.test/sso")
	sps := &oneSP{}
	idp := &saml.IdentityProvider{Key: key, Certificate: cert, MetadataURL: *mu, SSOURL: *su, ServiceProviderProvider: sps,
		Logger: nil}
	idpMeta, _ := xml.Marshal(idp.Metadata())

	srv := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{PublicURL: "http://servera.test"},
		loginLimiter: newLimiter(1000, time.Minute), accountLimiter: newLimiter(1000, time.Minute), inviteLimiter: newLimiter(1000, time.Minute)}
	srv.github = newGHClient(srv)
	mux := srv.routes()
	prov := SignInProvider{ID: uuid.New(), Kind: "saml", Name: "Acme SSO", JoinRole: "member", AllowedDomains: []string{},
		GroupsClaim: "eduPersonAffiliation", GroupMappings: []GroupMapping{{Group: "servera-users", WorkspaceID: ws.ID, Role: "member"}},
		samlMetadata: string(idpMeta)}
	if err := store.SaveSignInProvider(ctx, prov, ""); err != nil {
		t.Fatal(err)
	}
	// The identity provider learns Servera from Servera's metadata.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/saml/metadata", nil))
	var spMeta saml.EntityDescriptor
	if rec.Code != http.StatusOK || xml.Unmarshal(rec.Body.Bytes(), &spMeta) != nil {
		t.Fatalf("metadata: %d %s", rec.Code, rec.Body)
	}
	sps.meta = &spMeta

	proto := "http" // how the browser reaches the dashboard
	// start goes to the identity provider; respond answers as it would, for this person.
	start := func() (*http.Cookie, *saml.IdpAuthnRequest) {
		t.Helper()
		rec := httptest.NewRecorder()
		out := httptest.NewRequest("GET", "/api/v1/auth/sso/"+prov.ID.String()+"/start?redirect=/projects", nil)
		out.Header.Set("X-Forwarded-Proto", proto)
		mux.ServeHTTP(rec, out)
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, "https://idp.test/sso?") {
			t.Fatalf("start: %d %s", rec.Code, loc)
		}
		var bind *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if strings.HasSuffix(c.Name, samlStateCookie) {
				bind = c
			}
		}
		req, err := saml.NewIdpAuthnRequest(idp, httptest.NewRequest("GET", loc, nil))
		if err != nil {
			t.Fatal(err)
		}
		if err := req.Validate(); err != nil {
			t.Fatal(err)
		}
		return bind, req
	}
	respond := func(req *saml.IdpAuthnRequest, groups []string) saml.IdpAuthnRequestForm {
		t.Helper()
		err := saml.DefaultAssertionMaker{}.MakeAssertion(req, &saml.Session{ID: "s1", Index: "1", CreateTime: time.Now(),
			ExpireTime: time.Now().Add(time.Hour), NameID: "dev@acme.test", UserEmail: "dev@acme.test", UserCommonName: "Dev", Groups: groups})
		if err != nil {
			t.Fatal(err)
		}
		form, err := req.PostBinding()
		if err != nil {
			t.Fatal(err)
		}
		return form
	}
	post := func(form saml.IdpAuthnRequestForm, bind *http.Cookie) (string, bool) {
		t.Helper()
		u, _ := url.Parse(form.URL)
		body := url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}.Encode()
		req := httptest.NewRequest("POST", u.Path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://idp.test") // posted from the identity provider's page
		req.Header.Set("X-Forwarded-Proto", proto)
		if bind != nil {
			req.AddCookie(bind)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		for _, c := range rec.Result().Cookies() {
			if strings.HasSuffix(c.Name, sessionCookie) && c.Value != "" {
				return rec.Header().Get("Location"), true
			}
		}
		return rec.Header().Get("Location"), false
	}

	bind, req := start()
	form := respond(req, []string{"servera-users"})
	if loc, ok := post(form, nil); ok {
		t.Fatalf("an answer without the browser's binding signed in: %s", loc)
	}
	bind, req = start()
	form = respond(req, []string{"servera-users"})
	if loc, ok := post(form, bind); !ok || loc != "/projects" {
		t.Fatalf("sign-in: %s %v", loc, ok)
	}
	var role string
	if err := store.db.QueryRow(ctx, `SELECT m.role FROM workspace_members m JOIN users u ON u.id=m.user_id
		WHERE u.email='dev@acme.test' AND m.workspace_id=$1`, ws.ID).Scan(&role); err != nil || role != "member" {
		t.Fatalf("the mapped group's workspace: %q %v", role, err)
	}
	// The same answer again is a replay.
	if loc, ok := post(form, bind); ok {
		t.Fatalf("a replayed answer signed in: %s", loc)
	}
	// An answer to another request (or to none) is refused.
	bind, _ = start()
	_, other := start()
	if loc, ok := post(respond(other, []string{"servera-users"}), bind); ok {
		t.Fatalf("an answer to another request signed in: %s", loc)
	}
	// A tampered assertion fails its signature.
	bind, req = start()
	form = respond(req, []string{"servera-users"})
	raw, _ := base64Decode(form.SAMLResponse)
	form.SAMLResponse = base64Encode([]byte(strings.Replace(string(raw), "dev@acme.test", "owner@example.com", -1)))
	if loc, ok := post(form, bind); ok {
		t.Fatalf("a tampered answer signed in: %s", loc)
	}
	// Over HTTPS the binding is one that no other site of the domain can set, and only that one counts.
	proto = "https"
	bind, req = start()
	if !hostOnly(bind) || bind.SameSite != http.SameSiteNoneMode {
		t.Errorf("the binding over HTTPS: %+v", bind)
	}
	if loc, ok := post(respond(req, []string{"servera-users"}), &http.Cookie{Name: samlStateCookie, Value: bind.Value}); ok {
		t.Fatalf("signed in with a binding another site could have set: %s", loc)
	}
	bind, req = start()
	if loc, ok := post(respond(req, []string{"servera-users"}), bind); !ok {
		t.Fatalf("sign-in over HTTPS: %s", loc)
	}
}

func base64Decode(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
func base64Encode(b []byte) string          { return base64.StdEncoding.EncodeToString(b) }
