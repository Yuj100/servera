package server

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// What has to be confirmed takes a passkey, and the three ways into the account do not (ADR 0130). A new
// route that asks for the password is on one of the two lists on purpose.
func TestWhatAPasskeyConfirms(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]struct {
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	raw, err := openAPIDocument()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var with, without []string
	for path, methods := range doc.Paths {
		for method, op := range methods {
			ref := op.RequestBody.Content["application/json"].Schema.Ref
			body := doc.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")].Properties
			if _, ok := body["passkey"]; ok {
				with = append(with, method+" "+path)
			} else if _, code := body["code"]; code && body["password"] != nil {
				without = append(without, method+" "+path)
			}
		}
	}
	slices.Sort(with)
	slices.Sort(without)
	if want := []string{"delete /account/passkeys/{passkeyID}", "post /me/two-step/recovery-codes",
		"post /settings/domains/move-back", "post /settings/domains/move/commit", "post /settings/domains/retire",
		"post /system/home/move", "post /system/upgrade", "post /system/upgrade/nodes",
		"put /settings/administrators/{userID}", "put /system/upgrade/auto"}; !slices.Equal(with, want) {
		t.Errorf("a passkey confirms\n%q, want\n%q", with, want)
	}
	// POST /me/password asks for the password as "current". A paired app's own confirmation has its passkey in the browser.
	if want := []string{"post /account/passkeys/options", "post /me/confirm", "post /me/email", "post /me/two-step/disable"}; !slices.Equal(without, want) {
		t.Errorf("only the password confirms\n%q, want\n%q", without, want)
	}
}

const (
	windowPath = "/system/upgrade/auto"
	windowBody = `{"window":{"startHour":3,"endHour":5}`
)

// proof is the passkey's answer alone, as a request carries it.
func (k *softKey) proof(options map[string]any, l lie) string {
	k.count++
	if k.synced {
		k.count = 0
	}
	var out struct{ Credential json.RawMessage }
	_ = json.Unmarshal([]byte(k.get(options, l)), &out)
	return string(out.Credential)
}

// window sends a request that has to be confirmed, with more in its body.
func (b *passkeyBench) window(who browser, more string) *httptest.ResponseRecorder {
	b.t.Helper()
	if more != "" {
		more = "," + more
	}
	return b.call(who, "PUT", windowPath, windowBody+more+"}")
}

func (b *passkeyBench) confirm(who browser, k *softKey, l lie) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.window(who, `"passkey":`+k.proof(b.options(who, "/me/passkey/options", ""), l))
}

func (b *passkeyBench) confirms(who browser) bool {
	b.t.Helper()
	rec := b.call(who, "GET", "/me", "")
	if rec.Code != http.StatusOK {
		b.t.Fatalf("/me: %d %s", rec.Code, rec.Body)
	}
	return strings.Contains(rec.Body.String(), `"confirmsWithPasskey":true`)
}

func TestConfirmingWithAPasskey(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	if b.confirms(desk) {
		t.Error("an account without a passkey confirms with one")
	}
	if rec := b.call(desk, "POST", "/me/passkey/options", ""); rec.Code != http.StatusConflict {
		t.Errorf("options without a passkey: %d", rec.Code)
	}
	b.add(desk, key)
	if !b.confirms(desk) {
		t.Error("an account with a passkey does not confirm with it")
	}
	if rec := b.call(desk, "PATCH", "/me", `{"name":"Owner"}`); !strings.Contains(rec.Body.String(), `"confirmsWithPasskey":true`) {
		t.Errorf("a new name loses it: %s", rec.Body)
	}

	// With two-step sign-in on, it is both.
	if _, err := b.s.store.db.Exec(t.Context(), `UPDATE users SET totp_enabled_at=now() WHERE id=$1`, b.owner.ID); err != nil {
		t.Fatal(err)
	}
	if rec := b.window(desk, `"password":"`+benchPassword+`"`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "code") {
		t.Errorf("the password alone: %d %s", rec.Code, rec.Body)
	}
	if rec := b.confirm(desk, key, b.honest()); rec.Code != http.StatusNoContent {
		t.Fatalf("a passkey: %d %s", rec.Code, rec.Body)
	}
	// It confirmed that one request and left nothing behind.
	if rec := b.window(desk, ""); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("the next request without anything: %d %s", rec.Code, rec.Body)
	}

	// What is asked for names this account's passkeys at this address, and nobody else's.
	other := b.signedIn(b.user("other@example.com"))
	b.add(other, newSoftKey(t))
	if _, err := b.s.store.db.Exec(t.Context(), `INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags) VALUES (gen_random_uuid(),$1,'\x01','\x01','old.example.com','Old',0)`, b.owner.ID); err != nil {
		t.Fatal(err)
	}
	rec := b.call(desk, "POST", "/me/passkey/options", "")
	var opts struct {
		PublicKey struct {
			AllowCredentials []struct{ ID string }
			UserVerification string
		}
	}
	if json.Unmarshal(rec.Body.Bytes(), &opts) != nil || len(opts.PublicKey.AllowCredentials) != 1 || opts.PublicKey.AllowCredentials[0].ID != b64(key.id) ||
		opts.PublicKey.UserVerification != "required" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("options: %s", rec.Body)
	}

	// Another passkey removed meanwhile changes nothing for this one.
	second := newSoftKey(t)
	if _, err := b.s.store.db.Exec(t.Context(), `UPDATE users SET totp_enabled_at=NULL WHERE id=$1`, b.owner.ID); err != nil {
		t.Fatal(err)
	}
	made := b.add(desk, second)
	options := b.options(desk, "/me/passkey/options", "")
	if rec := b.call(desk, "DELETE", "/account/passkeys/"+made.ID.String(), `{"passkey":`+key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())+`}`); rec.Code != http.StatusNoContent {
		t.Fatalf("removing one with the other: %d %s", rec.Code, rec.Body)
	}
	if rec := b.window(desk, `"passkey":`+key.proof(options, b.honest())); rec.Code != http.StatusNoContent {
		t.Errorf("after another was removed: %d %s", rec.Code, rec.Body)
	}
	// The removed one says that it is gone, for the browser to drop it.
	rec = b.window(desk, `"passkey":`+second.proof(b.options(desk, "/me/passkey/options", ""), b.honest()))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), codePasskeyRemoved) {
		t.Errorf("a removed passkey: %d %s", rec.Code, rec.Body)
	}
}

func TestConfirmingAnswersThatAreRefused(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	other := b.user("other@example.com")
	otherDesk, otherKey := b.signedIn(other), newSoftKey(t)
	b.add(otherDesk, otherKey)
	refused := func(name string, rec *httptest.ResponseRecorder, says string) {
		t.Helper()
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), says) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		var a autoUpgrade
		if b.s.store.GetSetting(t.Context(), autoUpgradeKey, &a) == nil {
			t.Fatalf("%s: it was done", name)
		}
	}
	for name, tell := range map[string]func(*lie){
		"another site's page":          func(l *lie) { l.origin = "https://panel.example.com.evil.example" },
		"made for another host":        func(l *lie) { l.host = "example.com" },
		"a frame on another site":      func(l *lie) { l.crossOrigin = true },
		"another account's handle":     func(l *lie) { l.user = other[:] },
		"a signature of other content": func(l *lie) { l.badSignature = true },
	} {
		l := b.honest()
		tell(&l)
		refused(name, b.confirm(desk, key, l), "not accepted")
	}
	l := b.honest()
	l.unverified = true
	refused("no user verification", b.confirm(desk, key, l), "did not check")
	l = b.honest()
	l.challenge = b64(randomBytes(32))
	refused("a challenge never given", b.confirm(desk, key, l), "too long")
	refused("another account's passkey", b.confirm(desk, otherKey, b.honest()), "another account")
	refused("nothing", b.window(desk, `"passkey":null`), "password")
	refused("no answer", b.window(desk, `"passkey":{}`), "not a passkey")
	refused("a passkey with the password beside it", b.window(desk, `"passkey":{},"password":"`+benchPassword+`"`), "not a passkey")

	// Challenges of one kind are not good for another, whoever asks for them.
	signIn := b.options(desk, "/auth/passkey/options", "")
	refused("the answer to a sign-in", b.window(desk, `"passkey":`+key.proof(signIn, b.honest())), "too long")
	key.count++
	if rec := b.call(desk, "POST", "/auth/passkey/login", key.get(b.options(desk, "/me/passkey/options", ""), b.honest())); rec.Code != http.StatusUnauthorized {
		t.Errorf("signing in with the answer to a confirmation: %d %s", rec.Code, rec.Body)
	}

	// Another browser of the same account, and then the one that asked: it is used up.
	proof := key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
	refused("another session", b.window(b.signedIn(b.owner.ID), `"passkey":`+proof), "too long")
	refused("used up by it", b.window(desk, `"passkey":`+proof), "too long")

	// Too old.
	proof = key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
	for c, cer := range b.s.passkeyConfirms.m {
		cer.expires = time.Now().Add(-time.Second)
		b.s.passkeyConfirms.m[c] = cer
	}
	refused("too old", b.window(desk, `"passkey":`+proof), "too long")

	// The dashboard moved meanwhile.
	proof = key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
	b.s.cfg.PanelDomain = "new.example.com"
	refused("another address", b.window(desk, `"passkey":`+proof), "too long")
	if b.confirms(desk) {
		t.Error("a passkey of the old address confirms at the new one")
	}
	b.s.cfg.PanelDomain = "panel.example.com"

	// Twice. The first one does it.
	proof = `"passkey":` + key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
	if rec := b.window(desk, proof); rec.Code != http.StatusNoContent {
		t.Fatalf("the honest one: %d %s", rec.Code, rec.Body)
	}
	if rec := b.window(desk, proof); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("twice: %d %s", rec.Code, rec.Body)
	}

	// A copy.
	key.count = 0
	if rec := b.confirm(desk, key, b.honest()); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "copied") {
		t.Errorf("a lower count: %d %s", rec.Code, rec.Body)
	}
	if n, _ := b.audited("auth.passkey.refused"); n != 1 {
		t.Errorf("the log has %d copies", n)
	}
}

// Failures count for the account that asks, with those of its password.
func TestConfirmingHasTheAccountsLimit(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	stranger := newSoftKey(t)
	b.add(b.signedIn(b.user("other@example.com")), stranger)
	b.s.accountLimiter = newLimiter(2, time.Minute)
	b.confirm(desk, stranger, b.honest())
	b.window(desk, `"password":"wrong"`)
	if rec := b.confirm(desk, key, b.honest()); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a passkey after too many: %d", rec.Code)
	}
	if rec := b.window(desk, `"password":"`+benchPassword+`"`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("the password after too many: %d", rec.Code)
	}
}

func TestConfirmingWithAnAccountThatMayNotSignIn(t *testing.T) {
	b := newPasskeyBench(t)
	ctx := t.Context()
	uid := b.user("member@example.com")
	desk, key := b.signedIn(uid), newSoftKey(t)
	made := b.add(desk, key)
	app := b.app(uid)
	remove := func(options map[string]any) *httptest.ResponseRecorder {
		return b.call(desk, "DELETE", "/account/passkeys/"+made.ID.String(), `{"passkey":`+key.proof(options, b.honest())+`}`)
	}

	// With providers only, passkeys are closed to all but administrators.
	options := b.options(desk, "/me/passkey/options", "")
	if err := b.s.store.SetSetting(ctx, signInPolicySetting, signInPolicy{ProvidersOnly: true}); err != nil {
		t.Fatal(err)
	}
	if b.confirms(desk) || b.confirms(app) {
		t.Error("with providers only it is offered")
	}
	if rec := remove(options); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "identity provider") {
		t.Errorf("with providers only: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(desk, "POST", "/me/passkey/options", ""); rec.Code != http.StatusConflict {
		t.Errorf("options with providers only: %d", rec.Code)
	}
	if err := b.s.store.SetSetting(ctx, signInPolicySetting, signInPolicy{}); err != nil {
		t.Fatal(err)
	}

	// Its sessions and tokens end when an account is disabled; the page of an app's request has neither.
	page := b.begin(app, "verifier")
	options = b.options(browser{}, "/auth/confirm/options", `{"request":"`+page+`"}`)
	if _, err := b.s.store.db.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	if rec := b.call(browser{}, "POST", "/auth/confirm", `{"request":"`+page+`","credential":`+key.proof(options, b.honest())+`}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "disabled") {
		t.Errorf("disabled: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(browser{}, "POST", "/auth/confirm/options", `{"request":"`+page+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("options of a disabled account: %d %s", rec.Code, rec.Body)
	}
}

// The ways into the account ask for the password, whatever else is at hand.
func TestWaysIntoTheAccountAskForThePassword(t *testing.T) {
	b := newPasskeyBench(t)
	b.s.inviteLimiter = newLimiter(100, time.Minute)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	app := b.app(b.owner.ID)
	if rec := b.call(app, "POST", "/me/confirm", confirmBody); rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
	for path, body := range map[string]string{
		"/me/password":              `"new":"a-new-long-password"`,
		"/me/email":                 `"email":"new@example.com"`,
		"/account/passkeys/options": ``,
	} {
		with := func(more string) string { return "{" + strings.Trim(body+","+more, ",") + "}" }
		proof := `"passkey":` + key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
		for name, sent := range map[string]string{"a passkey": with(proof), "nothing": with("")} {
			if rec := b.call(desk, "POST", path, sent); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s with %s: %d %s", path, name, rec.Code, rec.Body)
			}
		}
		// Nor does a paired app's open confirmation. It adds no passkey at all.
		if rec := b.call(app, "POST", path, with("")); rec.Code != http.StatusUnprocessableEntity && (path != "/account/passkeys/options" || rec.Code != http.StatusForbidden) {
			t.Errorf("%s from a confirmed app: %d %s", path, rec.Code, rec.Body)
		}
	}
	u, err := b.s.store.UserByID(t.Context(), b.owner.ID)
	if err != nil || u.Email != "owner@example.com" || !checkPassword(u.hash, benchPassword) {
		t.Errorf("the account changed: %v %v", u, err)
	}
}

// ---- a paired app ----------------------------------------------------------------------------------------

// app is a paired app of an account, as what it sends.
func (b *passkeyBench) app(user uuid.UUID) browser {
	b.t.Helper()
	tok, hash := newToken(tokenPrefix)
	if _, err := b.s.store.db.Exec(b.t.Context(), `INSERT INTO api_tokens (id,user_id,name,token_hash,prefix,kind) VALUES (gen_random_uuid(),$1,'Ada''s iPhone',$2,$3,'device')`,
		user, hash, tok[:8]); err != nil {
		b.t.Fatal(err)
	}
	return browser{"bearer": tok}
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return b64(sum[:])
}

// begin starts an app's confirmation and returns the page's request.
func (b *passkeyBench) begin(app browser, verifier string) string {
	b.t.Helper()
	rec := b.call(app, "POST", "/me/confirm/browser", `{"challenge":"`+challengeOf(verifier)+`"}`)
	var out browserConfirmResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		b.t.Fatalf("begin: %d %s", rec.Code, rec.Body)
	}
	request, ok := strings.CutPrefix(out.URL, "https://"+b.host+"/confirm#")
	if left := time.Until(out.ExpiresAt); !ok || left > 5*time.Minute || left < 4*time.Minute {
		b.t.Fatalf("begin: %+v", out)
	}
	return request
}

// page answers at the page and returns the code it comes back with, or the refusal.
func (b *passkeyBench) page(request string, k *softKey) (string, *httptest.ResponseRecorder) {
	b.t.Helper()
	rec := b.call(browser{}, "POST", "/auth/confirm/options", `{"request":"`+request+`"}`)
	if rec.Code != http.StatusOK {
		return "", rec
	}
	var options map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &options)
	if options["device"] != "Ada's iPhone" {
		b.t.Errorf("the page says that %v asks", options["device"])
	}
	rec = b.call(browser{}, "POST", "/auth/confirm", `{"request":"`+request+`","credential":`+k.proof(options, b.honest())+`}`)
	var out confirmPageResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		return "", rec
	}
	to, err := url.Parse(out.Redirect)
	if err != nil || to.Scheme != "servera" || to.Host != "confirmed" || to.Query().Get("code") == "" {
		b.t.Fatalf("redirect: %s", out.Redirect)
	}
	return to.Query().Get("code"), rec
}

func (b *passkeyBench) redeem(app browser, code, verifier string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.call(app, "POST", "/me/confirm", `{"browserCode":"`+code+`","verifier":"`+verifier+`"}`)
}

func TestAnAppConfirmsInTheBrowser(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	app, second := b.app(b.owner.ID), b.app(b.owner.ID)
	if b.confirms(app) {
		t.Error("offered without a passkey")
	}
	if rec := b.call(app, "POST", "/me/confirm/browser", `{"challenge":"`+challengeOf("v")+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("begun without a passkey: %d", rec.Code)
	}
	b.add(desk, key)
	if !b.confirms(app) {
		t.Error("not offered with a passkey")
	}
	notYet := func(app browser, when string) {
		t.Helper()
		if rec := b.window(app, ""); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), codeConfirmIdentity) {
			t.Fatalf("%s: %d %s", when, rec.Code, rec.Body)
		}
	}
	notYet(app, "before")

	code, rec := b.page(b.begin(app, "the verifier"), key)
	if code == "" {
		t.Fatalf("the page: %d %s", rec.Code, rec.Body)
	}
	notYet(app, "before the code is redeemed")
	rec = b.redeem(app, code, "the verifier")
	var until confirmResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &until) != nil || time.Until(until.Until) < 9*time.Minute {
		t.Fatalf("redeem: %d %s", rec.Code, rec.Body)
	}
	if n, last := b.audited("auth.device.confirm"); n != 1 || !strings.Contains(last, "passkeyId") {
		t.Errorf("the log: %d %s", n, last)
	}
	// The window is open for this app: what asks for the password takes nothing, and a wrong one is still wrong.
	if rec := b.window(app, ""); rec.Code != http.StatusNoContent {
		t.Errorf("confirmed: %d %s", rec.Code, rec.Body)
	}
	if rec := b.window(app, `"password":"wrong"`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a wrong password in the window: %d", rec.Code)
	}
	notYet(second, "another app of the account")
	// It does not confirm the next window, and it ends.
	if rec := b.call(app, "POST", "/me/confirm", `{}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a window that opens the next: %d", rec.Code)
	}
	if _, err := b.s.store.db.Exec(t.Context(), `UPDATE api_tokens SET confirmed_at=now() - interval '11 minutes' WHERE confirmed_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	notYet(app, "ten minutes later")

	// Every way that must not open it.
	if rec := b.redeem(app, code, "the verifier"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a code twice: %d", rec.Code)
	}
	code, _ = b.page(b.begin(app, "v2"), key)
	if rec := b.redeem(app, code, "another"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a wrong verifier: %d", rec.Code)
	}
	if rec := b.redeem(app, code, "v2"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a code that was tried: %d", rec.Code)
	}
	code, _ = b.page(b.begin(app, "v3"), key)
	if rec := b.redeem(second, code, "v3"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("another app's token: %d", rec.Code)
	}
	code, _ = b.page(b.begin(app, "v4"), key)
	for k, c := range b.s.browserConfirms.codes {
		c.expires = time.Now().Add(-time.Second)
		b.s.browserConfirms.codes[k] = c
	}
	if rec := b.redeem(app, code, "v4"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a code too late: %d", rec.Code)
	}
	notYet(app, "after all of them")
	notYet(second, "and the other")
}

func TestThePageOfAnAppsRequest(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	stranger := newSoftKey(t)
	b.add(b.signedIn(b.user("other@example.com")), stranger)
	app := b.app(b.owner.ID)
	over := func(name, request string) {
		t.Helper()
		if code, rec := b.page(request, key); code != "" || rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	request := b.begin(app, "v")
	// Somebody else's passkey, and one's own after it: a wrong answer does not end the request.
	if code, rec := b.page(request, stranger); code != "" || rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("another account's passkey: %d %s", rec.Code, rec.Body)
	}
	if code, rec := b.page(request, key); code == "" {
		t.Errorf("one's own: %d %s", rec.Code, rec.Body)
	}
	over("used", request)
	over("never given", "nothing")

	old := b.begin(app, "v")
	newer := b.begin(app, "v")
	over("replaced", old)
	for k, c := range b.s.browserConfirms.requests {
		c.expires = time.Now().Add(-time.Second)
		b.s.browserConfirms.requests[k] = c
	}
	over("too old", newer)

	// The challenge of one request answers no other, nor a session's own steps, nor a sign-in.
	mine, theirs := b.begin(app, "v"), b.begin(b.app(b.owner.ID), "v")
	options := func() map[string]any {
		return b.options(browser{}, "/auth/confirm/options", `{"request":"`+mine+`"}`)
	}
	if rec := b.call(browser{}, "POST", "/auth/confirm", `{"request":"`+theirs+`","credential":`+key.proof(options(), b.honest())+`}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("another request's challenge: %d %s", rec.Code, rec.Body)
	}
	if rec := b.window(desk, `"passkey":`+key.proof(options(), b.honest())); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a request's challenge in the dashboard: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(browser{}, "POST", "/auth/confirm", `{"request":"`+mine+`","credential":`+key.proof(b.options(browser{}, "/auth/passkey/options", ""), b.honest())+`}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a sign-in's challenge: %d %s", rec.Code, rec.Body)
	}

	// Only an app begins, with a hash; only this site's page answers.
	for name, who := range map[string]browser{"the dashboard": desk, "an API token": b.token()} {
		if rec := b.call(who, "POST", "/me/confirm/browser", `{"challenge":"`+challengeOf("v")+`"}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s begins: %d", name, rec.Code)
		}
	}
	for _, challenge := range []string{"", "short", challengeOf("v") + "="} {
		if rec := b.call(app, "POST", "/me/confirm/browser", `{"challenge":"`+challenge+`"}`); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("the challenge %q: %d", challenge, rec.Code)
		}
	}
	for _, who := range []browser{app, b.token()} {
		if rec := b.call(who, "POST", "/me/passkey/options", ""); rec.Code != http.StatusForbidden {
			t.Errorf("options for a token: %d", rec.Code)
		}
	}
	if b.confirms(b.token()) {
		t.Error("offered to an API token")
	}
	for _, path := range []string{"/auth/confirm/options", "/auth/confirm"} {
		req := httptest.NewRequest("POST", "https://"+b.host+"/api/v1"+path, strings.NewReader(`{"request":"`+mine+`"}`))
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		if b.mux.ServeHTTP(rec, req); rec.Code != http.StatusForbidden {
			t.Errorf("%s from another site: %d", path, rec.Code)
		}
	}
	b.s.loginLimiter, b.s.passkeyLimiter = newLimiter(1, time.Minute), newLimiter(1, time.Minute)
	for _, path := range []string{"/auth/confirm/options", "/auth/confirm"} {
		b.call(browser{}, "POST", path, `{"request":"x"}`)
		if rec := b.call(browser{}, "POST", path, `{"request":"x"}`); rec.Code != http.StatusTooManyRequests {
			t.Errorf("%s over its limit: %d", path, rec.Code)
		}
	}
}

func (b *passkeyBench) token() browser {
	b.t.Helper()
	tok, hash := newToken(tokenPrefix)
	if _, err := b.s.store.CreateAPIToken(b.t.Context(), b.owner.ID, "script", hash, tok[:8]); err != nil {
		b.t.Fatal(err)
	}
	return browser{"bearer": tok}
}

// An app is sent where the passkey works and the device can go: nobody opens another computer's localhost.
func TestWhereAnAppConfirms(t *testing.T) {
	b := newPasskeyBench(t)
	insert := func(host string) {
		t.Helper()
		if _, err := b.s.store.db.Exec(t.Context(), `INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags) VALUES (gen_random_uuid(),$1,$2,'\x01',$3,$3,0)`, b.owner.ID, randomBytes(8), host); err != nil {
			t.Fatal(err)
		}
	}
	app := b.app(b.owner.ID)
	at := func(asked, want string) {
		t.Helper()
		b.host = asked
		rec := b.call(app, "POST", "/me/confirm/browser", `{"challenge":"`+challengeOf("v")+`"}`)
		var out browserConfirmResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		origin, _, _ := strings.Cut(out.URL, "/confirm#")
		if origin != want || b.confirms(app) != (want != "") {
			t.Errorf("an app at %s is sent to %q, want %q (%d %s)", asked, origin, want, rec.Code, rec.Body)
		}
	}
	insert("old.example.com")
	at("panel.example.com", "")
	insert("panel.example.com")
	at("panel.example.com", "https://panel.example.com")
	at("203.0.113.7", "https://panel.example.com")
	at("evil.example", "https://panel.example.com")

	private := doorNone
	b.s.doorNow.Store(&doorSetting{Kind: private})
	at("localhost:4080", "")
	insert("panel.localhost")
	at("localhost:4080", "http://panel.localhost:4080")
	at("127.0.0.1:4080", "http://panel.localhost:4080")
	at("[::1]:4080", "http://panel.localhost:4080")
	at("panel.localhost", "http://panel.localhost")
	insert("localhost")
	at("localhost:4080", "http://localhost:4080")
	at("panel.localhost:4080", "http://panel.localhost:4080")
	at("192.168.1.20:4080", "")
}

// A page that still stands at another of the dashboard's addresses (the old one after a move, a bare IP) can
// ask for no passkey: the browser gives it to the present name only.
func TestConfirmingAtAnotherAddress(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	b.add(desk, key)
	app := b.app(b.owner.ID)
	page := b.begin(app, "v")
	for host, works := range map[string]bool{
		"panel.example.com": true, "panel.example.com:443": true, "PANEL.example.com": true,
		"panel.old.example": false, "203.0.113.7": false, "panel.example.com:8443": false,
	} {
		b.host = host
		if b.confirms(desk) != works {
			t.Errorf("at %s a passkey is offered: %v, want %v", host, !works, works)
		}
		want := http.StatusConflict
		if works {
			want = http.StatusOK
		}
		if rec := b.call(desk, "POST", "/me/passkey/options", ""); rec.Code != want {
			t.Errorf("options at %s: %d, want %d", host, rec.Code, want)
		}
		if rec := b.call(browser{}, "POST", "/auth/confirm/options", `{"request":"`+page+`"}`); rec.Code != want {
			t.Errorf("the page of an app's request at %s: %d, want %d", host, rec.Code, want)
		}
		if !b.confirms(app) {
			t.Errorf("an app at %s is not sent to the dashboard's name", host)
		}
	}
}

// Removing a passkey ends what it began, also a confirmation that is on its way back to the app.
func TestAPasskeyRemovedBeforeTheAppIsBack(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	made := b.add(desk, key)
	app := b.app(b.owner.ID)
	code, rec := b.page(b.begin(app, "v"), key)
	if code == "" {
		t.Fatalf("the page: %d %s", rec.Code, rec.Body)
	}
	if rec := b.call(desk, "DELETE", "/account/passkeys/"+made.ID.String(), confirmBody); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := b.redeem(app, code, "v"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("the code of a removed passkey: %d %s", rec.Code, rec.Body)
	}
	if rec := b.window(app, ""); rec.Code != http.StatusForbidden {
		t.Errorf("the app is confirmed by a removed passkey: %d", rec.Code)
	}
}

// At the same time is not twice: of many that send one answer, or one code, a single one gets through.
func TestConfirmingAtTheSameTime(t *testing.T) {
	b := newPasskeyBench(t)
	desk, key := b.signedIn(b.owner.ID), newSoftKey(t)
	key.synced = true // no counter that would catch it
	b.add(desk, key)
	app := b.app(b.owner.ID)
	atOnce := func(send func() *httptest.ResponseRecorder) (passed int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for range 8 {
			wg.Go(func() {
				rec := send()
				mu.Lock()
				defer mu.Unlock()
				if rec.Code < 300 {
					passed++
				} else if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusNotFound {
					t.Errorf("refused with %d %s", rec.Code, rec.Body)
				}
			})
		}
		wg.Wait()
		return passed
	}
	proof := `"passkey":` + key.proof(b.options(desk, "/me/passkey/options", ""), b.honest())
	if n := atOnce(func() *httptest.ResponseRecorder { return b.window(maps.Clone(desk), proof) }); n != 1 {
		t.Errorf("one answer confirmed %d requests", n)
	}
	// Two good answers to one request of an app give one code.
	request := b.begin(app, "v")
	var answers []string
	for range 8 {
		answers = append(answers, `{"request":"`+request+`","credential":`+key.proof(b.options(browser{}, "/auth/confirm/options", `{"request":"`+request+`"}`), b.honest())+`}`)
	}
	next := make(chan string, len(answers))
	for _, a := range answers {
		next <- a
	}
	var code string
	var mu sync.Mutex
	if n := atOnce(func() *httptest.ResponseRecorder {
		rec := b.call(browser{}, "POST", "/auth/confirm", <-next)
		if _, after, ok := strings.Cut(rec.Body.String(), "code="); ok {
			mu.Lock()
			code, _, _ = strings.Cut(after, `"`)
			mu.Unlock()
		}
		return rec
	}); n != 1 {
		t.Errorf("one request gave %d codes", n)
	}
	if n := atOnce(func() *httptest.ResponseRecorder { return b.redeem(maps.Clone(app), code, "v") }); n != 1 {
		t.Errorf("one code confirmed %d times", n)
	}
}
