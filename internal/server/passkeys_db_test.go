package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

// softKey is a passkey made of software: what a browser and a device answer, with each lie a test needs.
type softKey struct {
	t      *testing.T
	key    *ecdsa.PrivateKey
	id     []byte
	user   []byte // the user handle
	count  uint32
	synced bool
}

type lie struct {
	origin, host string
	unverified   bool
	crossOrigin  bool
	challenge    string
	user         []byte
	badSignature bool
}

func newSoftKey(t *testing.T) *softKey {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &softKey{t: t, key: key, id: randomBytes(32)}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (k *softKey) clientData(kind, challenge string, l lie) []byte {
	if l.challenge != "" {
		challenge = l.challenge
	}
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": l.origin, "crossOrigin": l.crossOrigin})
	return raw
}

func (k *softKey) authData(l lie, attested []byte) []byte {
	flags := byte(0x01) // present
	if !l.unverified {
		flags |= 0x04
	}
	if k.synced {
		flags |= 0x18 // may be backed up, and is
	}
	if attested != nil {
		flags |= 0x40
	}
	host := sha256.Sum256([]byte(l.host))
	return append(binary.BigEndian.AppendUint32(append(host[:], flags), k.count), attested...)
}

// create answers the options for adding a passkey.
func (k *softKey) create(options map[string]any, l lie) string {
	k.t.Helper()
	pk := options["publicKey"].(map[string]any)
	k.user, _ = base64.RawURLEncoding.DecodeString(pk["user"].(map[string]any)["id"].(string))
	point, err := k.key.PublicKey.Bytes() // 0x04, x, y
	if err != nil {
		k.t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:65]})
	if err != nil {
		k.t.Fatal(err)
	}
	attested := binary.BigEndian.AppendUint16(make([]byte, 16), uint16(len(k.id)))
	attested = append(append(attested, k.id...), cose...)
	object, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": k.authData(l, attested)})
	if err != nil {
		k.t.Fatal(err)
	}
	return k.answer(map[string]any{"clientDataJSON": b64(k.clientData("webauthn.create", pk["challenge"].(string), l)), "attestationObject": b64(object), "transports": []string{"internal"}})
}

// get answers the options for signing in.
func (k *softKey) get(options map[string]any, l lie) string {
	k.t.Helper()
	pk := options["publicKey"].(map[string]any)
	client, auth := k.clientData("webauthn.get", pk["challenge"].(string), l), k.authData(l, nil)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, auth...), hash[:]...))
	if l.badSignature {
		digest[0] ^= 1
	}
	sig, err := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	if err != nil {
		k.t.Fatal(err)
	}
	user := k.user
	if l.user != nil {
		user = l.user
	}
	return k.answer(map[string]any{"clientDataJSON": b64(client), "authenticatorData": b64(auth), "signature": b64(sig), "userHandle": b64(user)})
}

func (k *softKey) answer(response map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"credential": map[string]any{"id": b64(k.id), "rawId": b64(k.id), "type": "public-key",
		"response": response, "clientExtensionResults": map[string]any{"credProps": map[string]any{"rk": true}}}})
	return string(raw)
}

// passkeyBench is a server with a browser in front of it.
type passkeyBench struct {
	t     *testing.T
	s     *Server
	mux   http.Handler
	host  string
	owner *User
}

const benchPassword = "correct-horse-battery"

func newPasskeyBench(t *testing.T) *passkeyBench {
	store := newTestStore(t)
	owner, _, err := store.CreateOwner(t.Context(), "owner@example.com", "Owner", hashPassword(benchPassword))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(1000, time.Minute), passkeyLimiter: newLimiter(1000, time.Minute),
		accountLimiter: newLimiter(20, time.Minute), cfg: Config{Version: "v-test", PanelDomain: "panel.example.com", BaseDomain: "example.com"}}
	return &passkeyBench{t: t, s: s, mux: s.routes(), host: "panel.example.com", owner: owner}
}

func (b *passkeyBench) honest() lie { return lie{origin: "https://" + b.host, host: b.host} }

// browser is a cookie jar.
type browser map[string]string

func (b *passkeyBench) call(who browser, method, path, body string) *httptest.ResponseRecorder {
	b.t.Helper()
	req := httptest.NewRequestWithContext(b.t.Context(), method, "https://"+b.host+"/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Origin", "https://"+b.host)
	for name, value := range who {
		if name == "bearer" {
			req.Header.Set("Authorization", "Bearer "+value)
			continue
		}
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	rec := httptest.NewRecorder()
	b.mux.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		who[c.Name] = c.Value
	}
	return rec
}

func (b *passkeyBench) options(who browser, path, body string) map[string]any {
	b.t.Helper()
	rec := b.call(who, "POST", path, body)
	var out map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		b.t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	return out
}

func (b *passkeyBench) signedIn(user uuid.UUID) browser {
	b.t.Helper()
	tok, hash := newToken("")
	if err := b.s.store.CreateSession(b.t.Context(), hash, user, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		b.t.Fatal(err)
	}
	return browser{"__Host-" + sessionCookie: tok}
}

// user makes a second account with the bench's password, a member of nothing.
func (b *passkeyBench) user(email string) uuid.UUID {
	b.t.Helper()
	id := uuid.New()
	if _, err := b.s.store.db.Exec(b.t.Context(), `INSERT INTO users (id,email,name,password_hash) VALUES ($1,$2,'',$3)`, id, email, hashPassword(benchPassword)); err != nil {
		b.t.Fatal(err)
	}
	return id
}

const confirmBody = `{"password":"` + benchPassword + `"}`

// add makes a passkey for the browser's account.
func (b *passkeyBench) add(who browser, k *softKey) Passkey {
	b.t.Helper()
	rec := b.call(who, "POST", "/account/passkeys", k.create(b.options(who, "/account/passkeys/options", confirmBody), b.honest()))
	var out Passkey
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		b.t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	return out
}

func (b *passkeyBench) signIn(who browser, k *softKey, l lie) *httptest.ResponseRecorder {
	b.t.Helper()
	k.count++
	if k.synced {
		k.count = 0
	}
	return b.call(who, "POST", "/auth/passkey/login", k.get(b.options(who, "/auth/passkey/options", ""), l))
}

func (b *passkeyBench) audited(action string) (n int, last string) {
	b.t.Helper()
	if err := b.s.store.db.QueryRow(b.t.Context(), `SELECT count(*), coalesce((SELECT data::text FROM audit_log WHERE action=$1 ORDER BY created_at DESC, id DESC LIMIT 1), '')
		FROM audit_log WHERE action=$1`, action).Scan(&n, &last); err != nil {
		b.t.Fatal(err)
	}
	return n, last
}

func TestPasskeyFromAddingToRemoving(t *testing.T) {
	b := newPasskeyBench(t)
	desk := b.signedIn(b.owner.ID)
	key := newSoftKey(t)

	// Adding asks for the password first, and gives nothing without it.
	if rec := b.call(desk, "POST", "/account/passkeys/options", `{"password":"wrong"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("options with a wrong password: %d %s", rec.Code, rec.Body)
	}
	made := b.add(desk, key)
	if made.Host != b.host || !made.Usable || made.LastUsedAt != nil || made.CredentialID != b64(key.id) || made.Name != "Passkey" {
		t.Fatalf("made: %+v", made)
	}
	if string(key.user) != string(b.owner.ID[:]) {
		t.Errorf("the user handle is %x", key.user)
	}

	// Two-step sign-in is on: the passkey is both steps, no code follows.
	if _, err := b.s.store.db.Exec(t.Context(), `UPDATE users SET totp_enabled_at=now() WHERE id=$1`, b.owner.ID); err != nil {
		t.Fatal(err)
	}
	phone := browser{}
	rec := b.signIn(phone, key, b.honest())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "owner@example.com") {
		t.Fatalf("sign in: %d %s", rec.Code, rec.Body)
	}
	if me := b.call(phone, "GET", "/me", ""); me.Code != http.StatusOK {
		t.Fatalf("the session: %d", me.Code)
	}
	if _, last := b.audited("auth.login"); !strings.Contains(last, `"passkey": "Passkey"`) {
		t.Errorf("how the session began is not in the log: %s", last)
	}
	if _, err := b.s.store.db.Exec(t.Context(), `UPDATE users SET totp_enabled_at=NULL WHERE id=$1`, b.owner.ID); err != nil {
		t.Fatal(err)
	}

	// Renaming needs no password; removing does, and takes the browser it signed in with it, not the desk.
	path := "/account/passkeys/" + made.ID.String()
	if rec := b.call(desk, "PATCH", path, `{"name":"  My phone "}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"My phone"`) {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(desk, "DELETE", path, `{"password":"wrong"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("remove with a wrong password: %d", rec.Code)
	}
	if rec := b.call(desk, "DELETE", path, confirmBody); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if me := b.call(phone, "GET", "/me", ""); me.Code != http.StatusUnauthorized {
		t.Errorf("the browser that signed in with it is still in: %d", me.Code)
	}
	if me := b.call(desk, "GET", "/me", ""); me.Code != http.StatusOK {
		t.Errorf("the browser that removed it was signed out: %d", me.Code)
	}
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), codePasskeyRemoved) {
		t.Errorf("a removed passkey: %d %s", rec.Code, rec.Body)
	}
	for _, action := range []string{"auth.passkey.add", "auth.passkey.remove"} {
		if n, last := b.audited(action); n != 1 || !strings.Contains(last, `"passkey"`) {
			t.Errorf("%s: %d times, %s", action, n, last)
		}
	}
}

// A browser that removes the very passkey it signed in with stays signed in.
func TestRemovingThePasskeyOneIsSignedInWith(t *testing.T) {
	b := newPasskeyBench(t)
	key := newSoftKey(t)
	made := b.add(b.signedIn(b.owner.ID), key)
	here, there := browser{}, browser{}
	b.signIn(here, key, b.honest())
	b.signIn(there, key, b.honest())
	if rec := b.call(here, "DELETE", "/account/passkeys/"+made.ID.String(), confirmBody); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if me := b.call(here, "GET", "/me", ""); me.Code != http.StatusOK {
		t.Errorf("signed itself out: %d", me.Code)
	}
	if me := b.call(there, "GET", "/me", ""); me.Code != http.StatusUnauthorized {
		t.Errorf("the other one is still in: %d", me.Code)
	}
}

func TestPasskeyAnswersThatAreRefused(t *testing.T) {
	b := newPasskeyBench(t)
	other := b.user("other@example.com")
	key := newSoftKey(t)
	b.add(b.signedIn(b.owner.ID), key)

	lies := map[string]func(*lie){
		"another site's page":          func(l *lie) { l.origin = "https://panel.example.com.evil.example" },
		"a sibling's page":             func(l *lie) { l.origin = "https://shop.example.com" },
		"the same name without TLS":    func(l *lie) { l.origin = "http://panel.example.com" },
		"another port":                 func(l *lie) { l.origin = "https://panel.example.com:8443" },
		"made for another host":        func(l *lie) { l.host = "example.com" },
		"a frame on another site":      func(l *lie) { l.crossOrigin = true },
		"no user verification":         func(l *lie) { l.unverified = true },
		"another account's handle":     func(l *lie) { l.user = other[:] },
		"no handle":                    func(l *lie) { l.user = []byte{} },
		"a signature of other content": func(l *lie) { l.badSignature = true },
		"a challenge never given":      func(l *lie) { l.challenge = b64(randomBytes(32)) },
	}
	for name, tell := range lies {
		b.s.accountLimiter = newLimiter(20, time.Minute)
		who, l := browser{}, b.honest()
		tell(&l)
		rec := b.signIn(who, key, l)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if who["__Host-"+sessionCookie] != "" {
			t.Errorf("%s: got a session", name)
		}
	}
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusOK {
		t.Fatalf("the honest answer after all of them: %d %s", rec.Code, rec.Body)
	}

	// The same answer twice, and an answer from another browser than the one that asked.
	who := browser{}
	key.count++
	answer := key.get(b.options(who, "/auth/passkey/options", ""), b.honest())
	if rec := b.call(browser{}, "POST", "/auth/passkey/login", answer); rec.Code != http.StatusUnauthorized {
		t.Errorf("without the cookie: %d", rec.Code)
	}
	if rec := b.call(who, "POST", "/auth/passkey/login", answer); rec.Code != http.StatusUnauthorized {
		t.Errorf("a challenge that was tried is used up: %d", rec.Code)
	}
	key.count++
	answer = key.get(b.options(who, "/auth/passkey/options", ""), b.honest())
	if rec := b.call(who, "POST", "/auth/passkey/login", answer); rec.Code != http.StatusOK {
		t.Fatalf("sign in: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(who, "POST", "/auth/passkey/login", answer); rec.Code != http.StatusUnauthorized {
		t.Errorf("a replay: %d", rec.Code)
	}

	for body, want := range map[string]int{`{}`: 422, `{"credential":{}}`: 422, `{"credential":"x"}`: 422, `{"credential":null}`: 422,
		`{"credential":{"id":"` + strings.Repeat("a", passkeyAnswerMax) + `"}}`: 422} {
		if rec := b.call(who, "POST", "/auth/passkey/login", body); rec.Code != want {
			t.Errorf("%.40s: %d, want %d", body, rec.Code, want)
		}
	}
}

// Adding takes only what the browser that confirmed its password made, here, with its user verified.
func TestPasskeysThatAreNotAdded(t *testing.T) {
	b := newPasskeyBench(t)
	desk := b.signedIn(b.owner.ID)
	for name, tell := range map[string]func(*lie){
		"another site's page":   func(l *lie) { l.origin = "https://evil.example" },
		"made for another host": func(l *lie) { l.host = "evil.example" },
		"no user verification":  func(l *lie) { l.unverified = true },
	} {
		l := b.honest()
		tell(&l)
		if rec := b.call(desk, "POST", "/account/passkeys", newSoftKey(t).create(b.options(desk, "/account/passkeys/options", confirmBody), l)); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The password was confirmed in another browser of the same account: this one has not.
	answer := newSoftKey(t).create(b.options(desk, "/account/passkeys/options", confirmBody), b.honest())
	if rec := b.call(b.signedIn(b.owner.ID), "POST", "/account/passkeys", answer); rec.Code != http.StatusConflict {
		t.Errorf("another session's challenge: %d", rec.Code)
	}
	// A sign-in challenge, which anybody gets without a password, adds nothing.
	if rec := b.call(desk, "POST", "/account/passkeys", newSoftKeyFor(t, b.owner.ID).create(withUser(b.options(desk, "/auth/passkey/options", ""), b.owner.ID), b.honest())); rec.Code != http.StatusConflict {
		t.Errorf("a sign-in challenge: %d", rec.Code)
	}
	// One credential is one account's.
	key := newSoftKey(t)
	b.add(desk, key)
	if rec := b.call(desk, "POST", "/account/passkeys", key.create(b.options(desk, "/account/passkeys/options", confirmBody), b.honest())); rec.Code != http.StatusConflict {
		t.Errorf("the same credential twice: %d", rec.Code)
	}
	// The device is told which it has already.
	if opts := b.options(desk, "/account/passkeys/options", confirmBody); len(opts["publicKey"].(map[string]any)["excludeCredentials"].([]any)) != 1 {
		t.Errorf("excludeCredentials: %v", opts)
	}
	for range passkeysMax - 1 {
		b.add(desk, newSoftKey(t))
	}
	if rec := b.call(desk, "POST", "/account/passkeys/options", confirmBody); rec.Code != http.StatusConflict {
		t.Errorf("one more than the most: %d", rec.Code)
	}
	if keys, _ := b.s.store.passkeys(t.Context(), b.owner.ID); len(keys) != passkeysMax || keys[1].Name != "Passkey 2" || keys[19].Name != "Passkey 20" {
		t.Errorf("%d passkeys: %+v", len(keys), keys)
	}
}

func newSoftKeyFor(t *testing.T, uid uuid.UUID) *softKey {
	k := newSoftKey(t)
	k.user = uid[:]
	return k
}

func withUser(options map[string]any, uid uuid.UUID) map[string]any {
	options["publicKey"].(map[string]any)["user"] = map[string]any{"id": b64(uid[:])}
	return options
}

func TestPasskeyCounter(t *testing.T) {
	b := newPasskeyBench(t)
	desk := b.signedIn(b.owner.ID)

	// A synced passkey reports 0 every time.
	synced := newSoftKey(t)
	synced.synced = true
	b.add(desk, synced)
	for range 3 {
		if rec := b.signIn(browser{}, synced, b.honest()); rec.Code != http.StatusOK {
			t.Fatalf("a synced passkey: %d %s", rec.Code, rec.Body)
		}
	}

	key := newSoftKey(t)
	b.add(desk, key)
	key.count = 40
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusOK {
		t.Fatalf("count 41: %d %s", rec.Code, rec.Body)
	}
	for _, before := range []uint32{40, 6} { // the same count again, then a lower one
		key.count = before
		who := browser{}
		if rec := b.signIn(who, key, b.honest()); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "copied") || who["__Host-"+sessionCookie] != "" {
			t.Errorf("count %d after 41: %d %s", before+1, rec.Code, rec.Body)
		}
	}
	if n, last := b.audited("auth.passkey.refused"); n != 2 || !strings.Contains(last, "Passkey 2") {
		t.Errorf("the log: %d, %s", n, last)
	}

	// Two answers with one count at the same time: one of them is a copy.
	b.s.accountLimiter = newLimiter(1000, time.Minute)
	for round := range 15 {
		key.count = 100 + uint32(round)
		var answers [2]string
		who := [2]browser{{}, {}}
		for i := range answers {
			answers[i] = key.get(b.options(who[i], "/auth/passkey/options", ""), b.honest())
		}
		var codes [2]int
		var wg sync.WaitGroup
		for i := range answers {
			wg.Go(func() { codes[i] = b.call(who[i], "POST", "/auth/passkey/login", answers[i]).Code })
		}
		wg.Wait()
		if codes[0]+codes[1] != http.StatusOK+http.StatusUnauthorized {
			t.Fatalf("both at once: %v", codes)
		}
	}
}

// What closes the password closes the passkey, and says the same.
func TestPasskeyOfAnAccountThatMayNotSignIn(t *testing.T) {
	b := newPasskeyBench(t)
	ctx := t.Context()
	uid := b.user("member@example.com")
	member, key := b.signedIn(uid), newSoftKey(t)
	b.add(member, key)
	expect := func(when string, code int, says string) {
		t.Helper()
		if rec := b.signIn(browser{}, key, b.honest()); rec.Code != code || !strings.Contains(rec.Body.String(), says) {
			t.Errorf("%s: %d %s", when, rec.Code, rec.Body)
		}
	}
	expect("before", http.StatusOK, "member@example.com")

	if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	expect("disabled", http.StatusForbidden, "disabled")
	l := b.honest()
	l.badSignature = true
	if rec := b.signIn(browser{}, key, l); strings.Contains(rec.Body.String(), "disabled") {
		t.Errorf("an account's state is told to somebody who has not proven to be its owner: %s", rec.Body)
	}
	if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET disabled_at=NULL WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}

	if err := b.s.store.SetSetting(ctx, signInPolicySetting, signInPolicy{ProvidersOnly: true}); err != nil {
		t.Fatal(err)
	}
	expect("providers only", http.StatusForbidden, "identity provider")
	if rec := b.call(member, "POST", "/account/passkeys/options", confirmBody); rec.Code != http.StatusConflict {
		t.Errorf("adding one that could not sign in: %d", rec.Code)
	}
	if err := b.s.store.SetSetting(ctx, signInPolicySetting, signInPolicy{}); err != nil {
		t.Fatal(err)
	}

	// An account an identity provider made has no password, and gets no passkey.
	if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET password_hash='' WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	expect("no password", http.StatusForbidden, "identity provider")
	if rec := b.call(member, "GET", "/account/passkeys", ""); strings.Contains(rec.Body.String(), `"origin"`) {
		t.Errorf("offers to add one: %s", rec.Body)
	}

	if _, err := b.s.store.db.Exec(ctx, `DELETE FROM users WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	expect("removed", http.StatusUnauthorized, "not one of this installation")
}

// A browser offers a page every passkey of its host, which at localhost are those of all programs of that
// computer. Only one that was this installation's may be called removed, since the browser then drops it.
func TestPasskeysThatAreNotKnown(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	made := b.add(desk, key)
	stranger := newSoftKey(t)
	for name, handle := range map[string][]byte{"another program's": randomBytes(32), "another installation's": randomBytes(16), "one without a handle": {}} {
		stranger.user = handle
		if rec := b.signIn(browser{}, stranger, b.honest()); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), `"code"`) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := b.call(desk, "DELETE", "/account/passkeys/"+made.ID.String(), confirmBody); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"code":"passkey_removed"`) {
		t.Errorf("a removed one: %d %s", rec.Code, rec.Body)
	}
}

// A stranger with a network of addresses takes nothing from the others.
func TestPasskeyChallengesOutliveAFlood(t *testing.T) {
	b := newPasskeyBench(t)
	b.s.passkeyLimiter = newLimiter(60, time.Minute)
	desk, key, added := b.signedIn(b.owner.ID), newSoftKey(t), newSoftKey(t)
	b.add(desk, key)
	who := browser{}
	key.count++
	signIn := key.get(b.options(who, "/auth/passkey/options", ""), b.honest())
	adding := added.create(b.options(desk, "/account/passkeys/options", confirmBody), b.honest())
	given := 0
	for i := range passkeysWaiting {
		req := httptest.NewRequestWithContext(t.Context(), "POST", "https://"+b.host+"/api/v1/auth/passkey/options", nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8:1:2::%x]:1000", i)
		rec := httptest.NewRecorder()
		b.mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			given++
		}
	}
	if given != 60 {
		t.Errorf("one network was given %d challenges", given)
	}
	if rec := b.call(who, "POST", "/auth/passkey/login", signIn); rec.Code != http.StatusOK {
		t.Errorf("the sign-in that waited: %d %s", rec.Code, rec.Body)
	}
	// Even all networks together do not touch what somebody gave a password for.
	for i := range passkeysWaiting {
		b.s.passkeyWaits.begin(passkeyCeremony{session: webauthn.SessionData{Challenge: fmt.Sprint(i)}})
	}
	if rec := b.call(desk, "POST", "/account/passkeys", adding); rec.Code != http.StatusCreated {
		t.Errorf("the passkey that was being added: %d %s", rec.Code, rec.Body)
	}
}

// What a client says about how it reaches its device is kept only where it means something.
func TestPasskeyTransports(t *testing.T) {
	b := newPasskeyBench(t)
	desk := b.signedIn(b.owner.ID)
	made := newSoftKey(t).create(b.options(desk, "/account/passkeys/options", confirmBody), b.honest())
	made = strings.Replace(made, `["internal"]`, `["internal","hybrid","internal"`+strings.Repeat(`,"junk"`, 5000)+`]`, 1)
	if rec := b.call(desk, "POST", "/account/passkeys", made); rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	var kept []string
	if err := b.s.store.db.QueryRow(t.Context(), `SELECT transports FROM passkeys`).Scan(&kept); err != nil || !slices.Equal(kept, []string{"internal", "hybrid"}) {
		t.Errorf("kept %d transports: %.60v %v", len(kept), kept, err)
	}
}

// The log can be followed from the day a passkey was added, also when it was given another name.
func TestPasskeyLog(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	made := b.add(desk, key)
	path := "/account/passkeys/" + made.ID.String()
	b.signIn(browser{}, key, b.honest())
	for _, name := range []string{"Work laptop", "Work laptop"} { // the second changes nothing
		if rec := b.call(desk, "PATCH", path, `{"name":"`+name+`"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), name) {
			t.Fatalf("rename: %d %s", rec.Code, rec.Body)
		}
	}
	b.call(desk, "DELETE", path, confirmBody)
	for action, says := range map[string]string{"auth.passkey.add": `"Passkey"`, "auth.login": `"Passkey"`, "auth.passkey.rename": `"was": "Passkey"`, "auth.passkey.remove": `"Work laptop"`} {
		if n, data := b.audited(action); n != 1 || !strings.Contains(data, says) || !strings.Contains(data, made.ID.String()) {
			t.Errorf("%s: %d times, %s", action, n, data)
		}
	}
}

// A private installation has two names on its computer, and a passkey works at the one it was made at.
func TestPasskeysAtAPrivateInstallation(t *testing.T) {
	b := newPasskeyBench(t)
	none := doorNone
	b.s.doorNow.Store(&doorSetting{Kind: none})
	desk := b.signedIn(b.owner.ID)
	desk[sessionCookie] = desk["__Host-"+sessionCookie] // plain HTTP there
	if _, err := b.s.store.db.Exec(t.Context(), `INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags) VALUES (gen_random_uuid(),$1,'\\x01','\\x01','panel.localhost','Here',0)`, b.owner.ID); err != nil {
		t.Fatal(err)
	}
	for host, usable := range map[string]bool{"panel.localhost": true, "localhost": false} {
		b.host = host
		var out accountPasskeys
		if rec := b.call(desk, "GET", "/account/passkeys", ""); json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Passkeys) != 1 || out.Passkeys[0].Usable != usable {
			t.Errorf("at %s: %d %s", host, rec.Code, rec.Body)
		}
	}
}

func TestPasskeyLimits(t *testing.T) {
	b := newPasskeyBench(t)
	key := newSoftKey(t)
	b.add(b.signedIn(b.owner.ID), key)
	b.s.accountLimiter = newLimiter(3, time.Minute)
	bad := b.honest()
	bad.badSignature = true
	for range 3 {
		b.signIn(browser{}, key, bad)
	}
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusTooManyRequests {
		t.Errorf("after too many failures: %d", rec.Code)
	}
	if rec := b.call(browser{}, "POST", "/auth/login", `{"email":"owner@example.com","password":"`+benchPassword+`"}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("the password has the same budget: %d", rec.Code)
	}

	// Opening the page many times does not use up the sign-ins, and has a limit of its own.
	b.s.accountLimiter, b.s.loginLimiter, b.s.passkeyLimiter = newLimiter(20, time.Minute), newLimiter(2, time.Minute), newLimiter(30, time.Minute)
	for range 28 {
		b.options(browser{}, "/auth/passkey/options", "")
	}
	for want := range 2 {
		if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusOK {
			t.Errorf("sign-in %d: %d %s", want, rec.Code, rec.Body)
		}
	}
	if rec := b.call(browser{}, "POST", "/auth/passkey/options", ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("one page too many: %d", rec.Code)
	}
	if rec := b.call(browser{}, "POST", "/auth/passkey/login", `{"credential":{}}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a third sign-in: %d", rec.Code)
	}
}

// What a stranger is told is the same whoever has an account, a passkey or neither.
func TestPasskeyOptionsSayNothing(t *testing.T) {
	b := newPasskeyBench(t)
	keys := func() string {
		opts := b.options(browser{}, "/auth/passkey/options", "")["publicKey"].(map[string]any)
		delete(opts, "challenge")
		raw, _ := json.Marshal(opts)
		return string(raw) + b.call(browser{}, "GET", "/auth/providers", "").Body.String()
	}
	before := keys()
	b.add(b.signedIn(b.owner.ID), newSoftKey(t))
	if after := keys(); after != before {
		t.Errorf("before: %s\nafter: %s", before, after)
	}
	if !strings.Contains(before, `"userVerification":"required"`) || !strings.Contains(before, `"passkeyOrigin":"https://panel.example.com"`) || strings.Contains(before, "allowCredentials") {
		t.Errorf("options: %s", before)
	}
}

// After a move the old passkeys stay in the list and count for nothing; moving back brings them back.
func TestPasskeysAfterAMove(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	list := func() accountPasskeys {
		t.Helper()
		var out accountPasskeys
		rec := b.call(desk, "GET", "/account/passkeys", "")
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return out
	}
	reminded := func() bool {
		t.Helper()
		snap := &needsSnapshot{}
		if err := b.s.accountNeeds(t.Context(), &needScope{projects: map[uuid.UUID]Project{uuid.New(): {}}}, snap); err != nil {
			t.Fatal(err)
		}
		return len(snap.rows) > 0
	}
	if got := list(); got.Origin != "https://panel.example.com" || !got.Passkeys[0].Usable || b.s.passkeysHere(t.Context()) != 1 || reminded() {
		t.Fatalf("before the move: %+v, reminded %v", got, reminded())
	}
	b.s.domainSnap.Store(&domainNames{Panel: "panel.new.example", Base: "new.example", PrevPanel: "panel.example.com"})
	if got := list(); got.Origin != "https://panel.new.example" || got.Passkeys[0].Usable || got.Passkeys[0].Host != "panel.example.com" || b.s.passkeysHere(t.Context()) != 0 || !reminded() {
		t.Fatalf("after the move: %+v, reminded %v", got, reminded())
	}
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusUnauthorized {
		t.Errorf("at the old name: %d %s", rec.Code, rec.Body)
	}
	// A challenge given before the move is not taken after it.
	b.s.domainSnap.Store(&domainNames{Panel: "panel.example.com", Base: "example.com"})
	who := browser{}
	key.count++
	answer := key.get(b.options(who, "/auth/passkey/options", ""), b.honest())
	b.s.domainSnap.Store(&domainNames{Panel: "panel.new.example", Base: "new.example"})
	if rec := b.call(who, "POST", "/auth/passkey/login", answer); rec.Code != http.StatusUnauthorized {
		t.Errorf("a challenge from before the move: %d", rec.Code)
	}
	b.s.domainSnap.Store(&domainNames{Panel: "panel.example.com", Base: "example.com"})
	if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusOK || !list().Passkeys[0].Usable {
		t.Errorf("after moving back: %d %s", rec.Code, rec.Body)
	}

	// A bare IP has none, and offers none.
	b.s.domainSnap.Store(&domainNames{Panel: "203.0.113.7"})
	if got := list(); got.Origin != "" {
		t.Errorf("at an IP: %+v", got)
	}
	if rec := b.call(browser{}, "POST", "/auth/passkey/options", ""); rec.Code != http.StatusConflict {
		t.Errorf("options at an IP: %d", rec.Code)
	}
	if rec := b.call(browser{}, "GET", "/auth/providers", ""); strings.Contains(rec.Body.String(), "passkeyOrigin") {
		t.Errorf("the sign-in page at an IP: %s", rec.Body)
	}
}

func TestWhoMayChangePasskeys(t *testing.T) {
	b := newPasskeyBench(t)
	ctx := t.Context()
	desk := b.signedIn(b.owner.ID)
	made := b.add(desk, newSoftKey(t))
	path := "/account/passkeys/" + made.ID.String()

	tok, hash := newToken(tokenPrefix)
	if _, err := b.s.store.CreateAPIToken(ctx, b.owner.ID, "script", hash, tok[:8]); err != nil {
		t.Fatal(err)
	}
	script := browser{"bearer": tok}
	for _, c := range [][3]string{{"GET", "/account/passkeys", ""}, {"POST", "/account/passkeys/options", confirmBody}, {"POST", "/account/passkeys", `{}`}, {"PATCH", path, `{"name":"x"}`}, {"DELETE", path, confirmBody}} {
		if rec := b.call(script, c[0], c[1], c[2]); rec.Code != http.StatusForbidden {
			t.Errorf("an API token, %s %s: %d %s", c[0], c[1], rec.Code, rec.Body)
		}
		if rec := b.call(browser{}, c[0], c[1], c[2]); rec.Code != http.StatusUnauthorized {
			t.Errorf("nobody, %s %s: %d", c[0], c[1], rec.Code)
		}
	}
	// Somebody else's passkey is not there.
	uid := b.user("other@example.com")
	other := b.signedIn(uid)
	if rec := b.call(other, "PATCH", path, `{"name":"mine"}`); rec.Code != http.StatusNotFound {
		t.Errorf("renaming another's: %d", rec.Code)
	}
	if rec := b.call(other, "DELETE", path, confirmBody); rec.Code != http.StatusNotFound {
		t.Errorf("removing another's: %d", rec.Code)
	}

	// A paired app shows and removes them; adding belongs to the browser.
	var p devicePairingResponse
	_ = json.Unmarshal(b.call(desk, "POST", "/account/devices/pairing", "").Body.Bytes(), &p)
	_, code, _ := strings.Cut(p.Link, "code=")
	code, _, _ = strings.Cut(code, "&")
	var d pairDeviceResponse
	if rec := b.call(browser{}, "POST", "/devices/pair", `{"code":"`+code+`","name":"Mac","model":"MacBook Pro"}`); json.Unmarshal(rec.Body.Bytes(), &d) != nil || d.Token == "" {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	app := browser{"bearer": d.Token}
	if rec := b.call(app, "GET", "/account/passkeys", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), made.ID.String()) {
		t.Errorf("the app's list: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(app, "POST", "/account/passkeys/options", confirmBody); rec.Code != http.StatusForbidden {
		t.Errorf("the app adds: %d", rec.Code)
	}
	if rec := b.call(app, "DELETE", path, `{"password":"wrong"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("the app without the password: %d", rec.Code)
	}
	if rec := b.call(app, "DELETE", path, confirmBody); rec.Code != http.StatusNoContent {
		t.Errorf("the app removes: %d %s", rec.Code, rec.Body)
	}
}

// Opening an account again on the server takes away every passkey: one may be on the stolen device, or
// somebody else's.
func TestServerRecoveryRemovesPasskeys(t *testing.T) {
	b := newPasskeyBench(t)
	ctx := t.Context()
	for name, reset := range map[string]func(context.Context) error{
		"reset-password": func(ctx context.Context) error {
			_, err := ResetPassword(ctx, b.s.store, "owner@example.com")
			return err
		},
		"reset-two-step": func(ctx context.Context) error { return ResetTwoStep(ctx, b.s.store, "owner@example.com") },
	} {
		if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, b.owner.ID, hashPassword(benchPassword)); err != nil {
			t.Fatal(err)
		}
		key, who := newSoftKey(t), browser{}
		b.add(b.signedIn(b.owner.ID), key)
		b.signIn(who, key, b.honest())
		if err := reset(ctx); err != nil { // two-step sign-in is off: the passkeys alone are a reason
			t.Fatalf("%s: %v", name, err)
		}
		if rec := b.signIn(browser{}, key, b.honest()); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: the passkey still signs in: %d", name, rec.Code)
		}
		if me := b.call(who, "GET", "/me", ""); me.Code != http.StatusUnauthorized {
			t.Errorf("%s: its session lives: %d", name, me.Code)
		}
	}
	if err := ResetTwoStep(ctx, b.s.store, "owner@example.com"); err == nil {
		t.Error("nothing to reset is said")
	}
}

// Whoever holds the account may be adding a passkey at the very moment it is taken back: what was
// confirmed before then adds nothing after it.
func TestServerRecoveryLeavesNoPasskeyBehind(t *testing.T) {
	b := newPasskeyBench(t)
	ctx := t.Context()
	for name, reset := range map[string]func() error{
		"reset-password": func() error { _, err := ResetPassword(ctx, b.s.store, "owner@example.com"); return err },
		"reset-two-step": func() error { return ResetTwoStep(ctx, b.s.store, "owner@example.com") },
	} {
		if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, b.owner.ID, hashPassword(benchPassword)); err != nil {
			t.Fatal(err)
		}
		thief := b.signedIn(b.owner.ID)
		b.add(b.signedIn(b.owner.ID), newSoftKey(t))
		answer := newSoftKey(t).create(b.options(thief, "/account/passkeys/options", confirmBody), b.honest())

		// Both wait for the account's row, the recovery first: they go on in that order.
		held, err := b.s.store.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := held.Exec(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, b.owner.ID); err != nil {
			t.Fatal(err)
		}
		done, added := make(chan error, 1), make(chan int, 1)
		go func() { done <- reset() }()
		b.untilWaiting(1)
		go func() { added <- b.call(thief, "POST", "/account/passkeys", answer).Code }()
		b.untilWaiting(2)
		if err := held.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		code := <-added
		if keys, _ := b.s.store.passkeys(ctx, b.owner.ID); code != http.StatusUnauthorized || len(keys) != 0 {
			t.Errorf("%s: the passkey that was being added: %d, and %d are left", name, code, len(keys))
		}
	}
}

// untilWaiting returns when n statements of this test's database wait for a lock.
func (b *passkeyBench) untilWaiting(n int) {
	b.t.Helper()
	for range 500 {
		var waiting int
		if err := b.s.store.db.QueryRow(b.t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			b.t.Fatal(err)
		}
		if waiting == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("%d statements never waited for a lock", n)
}
