package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// A server that fetches code gets a token for that alone, apart from the one Servera reports with.
func TestTokenForFetchingCodeOnlyReads(t *testing.T) {
	f := newKeptFixture(t)
	f.s.github = newGHClient(f.s)
	var asked []string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, string(body))
		token := "all"
		if len(body) > 0 {
			token = "reads"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "expires_at": time.Now().Add(time.Hour)})
	}))
	defer gh.Close()
	old := githubAPI
	githubAPI = gh.URL
	defer func() { githubAPI = old }()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.saveSealed(t.Context(), settingGitHubApp, githubApp{ID: 42, PEM: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		for readOnly, want := range map[bool]string{true: "reads", false: "all"} {
			if tok, err := f.s.github.installationToken(t.Context(), 7, readOnly); err != nil || tok != want {
				t.Errorf("read only %v: %q, %v", readOnly, tok, err)
			}
		}
	}
	slices.Sort(asked)
	if len(asked) != 2 || asked[1] != `{"permissions":{"contents":"read","metadata":"read"}}` {
		t.Errorf("asked GitHub for %q", asked)
	}
}
