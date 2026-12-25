package pagecheck

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

// The keys here are made up, and written in two pieces so that nobody's scanner takes them for real.
const (
	stripeKey = "sk_" + "live_51MadeUpForThisTest00aBcD"
	githubKey = "ghp" + "_MadeUpForThisTest0123456789abcdefgh"
	openaiKey = "sk-" + "proj-MadeUp4Th1sT3st0123456789abcdef"
	dbPass    = "q7Yt2mXc9LkP4vRz8NsB"
)

func jwt(claims string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"HS256"}`)) + "." + enc([]byte(claims)) + "." + enc([]byte("not-a-signature"))
}

func names(ss []Secret) []string {
	out := []string{}
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return out
}

func TestSecrets(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7\n", 4) + "-----END PRIVATE KEY-----"
	for _, c := range []struct {
		title          string
		env            map[string]string
		sealed, public []string
		want           []string
	}{
		{title: "known keys, whatever their names", env: map[string]string{"A": stripeKey, "B": githubKey, "C": openaiKey, "NEXT_PUBLIC_D": githubKey + "2"},
			want: []string{"A", "B", "C", "NEXT_PUBLIC_D"}},
		{title: "a private key and a service account", env: map[string]string{"KEY": pem, "ACCOUNT": `{"private_key":"` + strings.ReplaceAll(strings.ReplaceAll(pem, "\n", `\n`), "MIIE", "MIIF") + `"}`},
			want: []string{"ACCOUNT", "KEY"}},
		{title: "a database's password once, by its own name", env: map[string]string{"DATABASE_URL": "postgresql://postgres:" + dbPass + "@db.servera.internal:5432/app", "PGPASSWORD": dbPass, "ALSO": dbPass},
			sealed: []string{"ALSO"}, want: []string{"ALSO"}},
		{title: "connection strings", env: map[string]string{"NET": "Server=db;Database=app;User Id=sa;Password=" + dbPass + ";", "GO": "app:" + dbPass + "x@tcp(db:3306)/app", "WEAK": "postgres://postgres:postgres@db/app"},
			want: []string{"GO", "NET", "WEAK"}},
		{title: "names that say so", env: map[string]string{"JWT_SECRET": "supersecretvalue123", "ADMIN_PASSWORD": "hunter22", "NEXTAUTH_SECRET": "cN4pQz81kLmT0vXy", "AWS_SECRET_ACCESS_KEY": "wJalrXUt/nFEMI7K7MDENG/bPxRfiCY1234567890"},
			want: []string{"ADMIN_PASSWORD", "AWS_SECRET_ACCESS_KEY", "JWT_SECRET", "NEXTAUTH_SECRET"}},
		{title: "sealed and random", env: map[string]string{"MAILER": "f3a9c1d27b6e48f0a5c2", "ALGOLIA_ADMIN": "9d8f7a6b5c4e3d2f1a0b9c8d"}, sealed: []string{"MAILER", "ALGOLIA_ADMIN"},
			want: []string{"ALGOLIA_ADMIN", "MAILER"}},
		{title: "sealed, whatever the name says", env: map[string]string{"EMAIL_API_KEY": "f3a9c1d27b6e48f0a5c2", "S3_WRITE_URL_KEY": "Xk29-vb77-qq", "OAUTH_CLIENT_ID": "0a1b2c3d4e5f60718293"},
			sealed: []string{"EMAIL_API_KEY", "S3_WRITE_URL_KEY", "OAUTH_CLIENT_ID"}, want: []string{"EMAIL_API_KEY", "OAUTH_CLIENT_ID", "S3_WRITE_URL_KEY"}},
		{title: "Supabase's two keys", env: map[string]string{"SERVICE": jwt(`{"role":"service_role"}`), "ANON": jwt(`{"role":"anon"}`)}, sealed: []string{"ANON", "SERVICE"},
			want: []string{"SERVICE"}},

		// Nothing here may ever stop a deploy.
		{title: "plain settings, sealed by somebody who seals everything", env: map[string]string{
			"SHOP_NAME": "Acme", "REGION": "eu-central-1", "S3_BUCKET": "acme-assets-2026", "SUPPORT_EMAIL": "help@example.com", "API": "https://api.example.com/v2",
			"STRIPE_PRICE": "price_1MadeUpForThisTest00aBcD", "SENTRY_DSN": "https://0a1b2c3d4e5f60718293a4b5c6d7e8f9@o1.ingest.example.com/12",
			"GOOGLE_MAPS_KEY": "AIzaMadeUpForThisTest0123456789abcdefgh", "GA": "G-AB12CD34EF", "FEATURES": "checkout,search,reviews", "MODE": "production", "MAX": "1000000000",
			"CLERK_KEY": "pk_live_MadeUpForThisTest00", "WEB_PORT": "8080", "LAUNCH": "2026-12-22T10:00:00", "DB_HOST": "db-7f3a9c2b1d.eu-west-1.rds.example.com"},
			sealed: []string{"SHOP_NAME", "REGION", "S3_BUCKET", "SUPPORT_EMAIL", "API", "STRIPE_PRICE", "SENTRY_DSN", "GOOGLE_MAPS_KEY", "GA", "FEATURES", "MODE", "MAX", "CLERK_KEY", "WEB_PORT", "LAUNCH", "DB_HOST"}},
		{title: "names that only sound like it", env: map[string]string{"SECRET_SANTA_TITLE": "Secret Santa 2026", "PASSWORD_MIN_LENGTH": "12", "RESET_PASSWORD": "https://example.com/reset", "FORGOT_PASSWORD": "/forgot-password", "DB_PASSWORD": "postgres", "PASSWORD_TEMPLATE": "password-reset-v2"}},
		{title: "a key nobody sealed and no form tells", env: map[string]string{"MAP_TOKEN": "f3a9c1d27b6e48f0a5c2", "API_KEY": "0a1b2c3d4e5f60718293a4b5c6d7e8f9"}},
		{title: "public by design", env: map[string]string{"NEXT_PUBLIC_WRITE": "f3a9c1d27b6e48f0a5c2", "VITE_APP_PASSWORD": "hunter22xy"}, sealed: []string{"NEXT_PUBLIC_WRITE"}},
		{title: "the same value under a public name", env: map[string]string{"ANALYTICS_TOKEN": "f3a9c1d27b6e48f0a5c2", "NEXT_PUBLIC_ANALYTICS_TOKEN": "f3a9c1d27b6e48f0a5c2"}, sealed: []string{"ANALYTICS_TOKEN"}},
		{title: "meant to be public, by all its names", env: map[string]string{"DEMO_KEY": stripeKey, "SAME": stripeKey}, public: []string{"DEMO_KEY"}},
		{title: "nothing", env: map[string]string{"SECRET": "", "PASSWORD": "  "}},
	} {
		if got := names(Secrets(c.env, c.sealed, c.public)); !slices.Equal(got, append([]string{}, c.want...)) {
			t.Errorf("%s: %v, want %v", c.title, got, c.want)
		}
	}
}

func TestSecretIn(t *testing.T) {
	find := func(value, text string) bool {
		ss := Secrets(map[string]string{"X_SECRET": value}, nil, nil)
		if len(ss) != 1 {
			t.Fatalf("%q is no secret", value)
		}
		return ss[0].In([]byte(text))
	}
	odd := `a/b+c&d"e<f>g'h1`
	for _, text := range []string{
		`key="` + odd + `"`,
		`{"k":"a/b+c&d\"e<f>g'h1"}`,
		`{"k":"a/b+c&d\"e<f>g'h1"}`,
		`<i data-k="a/b+c&amp;d&#34;e&lt;f&gt;g&#39;h1">`,
		`<i data-k="a/b+c&amp;d&quot;e&lt;f&gt;g&#x27;h1">`,
		`?k=a%2Fb%2Bc%26d%22e%3Cf%3Eg%27h1&x`,
	} {
		if !find(odd, text) {
			t.Errorf("not found in %s", text)
		}
	}
	if !find("wJal/nFEMI7K7MDENG", `"wJal\/nFEMI7K7MDENG"`) {
		t.Error("not found with its slash escaped")
	}
	if find("hunter22", "the file hunter22a.js and xhunter22") || !find("hunter22", "a hunter22b, then (hunter22)") {
		t.Error("a short value must stand by itself")
	}
	db := Secrets(map[string]string{"DATABASE_URL": "postgres://app:p%40ss-w0rd-long@db/app"}, nil, nil)[0]
	if !db.In([]byte("postgres://app:p%40ss-w0rd-long@db/app")) || !db.In([]byte("p@ss-w0rd-long")) || db.In([]byte("postgres://app@db/app")) {
		t.Error("an address's password is looked for as it is written and as it is")
	}
	weak := Secrets(map[string]string{"DATABASE_URL": "postgres://postgres:postgres@db/app"}, nil, nil)[0]
	if weak.In([]byte("we use postgres:16 and postgres")) || !weak.In([]byte(`"postgres://postgres:postgres@db/app"`)) {
		t.Error("a password that is a word is looked for together with its user and host")
	}
}

func TestEnvFile(t *testing.T) {
	found := func(text string, public ...string) []string { return names(EnvFile([]byte(text), nil, public)) }
	got := found("# local\n\nPORT=3000\nexport STRIPE_KEY=\"" + stripeKey + "\"\nDB_PASSWORD='hunter22'\nNAME=shop\n")
	if !slices.Equal(got, []string{"DB_PASSWORD", "STRIPE_KEY"}) {
		t.Errorf("found %v", got)
	}
	for _, text := range []string{"PORT=3000\nNODE_ENV=production\n", "<!doctype html>\n<script>API_SECRET=\"" + stripeKey + "\"</script>", "", "Not found", "{\"a\":1}"} {
		if got := found(text); len(got) > 0 {
			t.Errorf("%q: found %v", text, got)
		}
	}
	if got := found("STRIPE_KEY="+stripeKey, "STRIPE_KEY"); len(got) > 0 {
		t.Errorf("a name meant to be public: %v", got)
	}
}

func TestGitConfig(t *testing.T) {
	if !GitConfig([]byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n")) || GitConfig([]byte("<html>[core]</html>")) {
		t.Error("a git config is told by what is in it")
	}
}

func TestVeil(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\nBKcwggSjAgEAAoIBAQC7madeupforthis\n-----END PRIVATE KEY-----"
	hide := Veil(map[string]string{"STRIPE": stripeKey, "PIN": "4711", "SHOP": "Acme", "API_TOKEN": "a/b+c=d9", "KEY": pem,
		"DATABASE_URL": "postgres://app:" + dbPass + "@db/app", "LONG_SECRET": "a/b+c=d9-and-more"}, []string{"PIN"})
	for text, want := range map[string]string{
		"Acme answers 4711":                      "Acme answers ${PIN}",
		"key " + stripeKey + ".":                 "key ${STRIPE}.",
		`{"t":"a\/b+c=d9"}`:                      `{"t":"${API_TOKEN}"}`,
		"a%2Fb%2Bc%3Dd9 a/b+c=d9-and-more":       "${API_TOKEN} ${LONG_SECRET}",
		"  BKcwggSjAgEAAoIBAQC7madeupforthis":    "  ${KEY}",
		"cannot reach postgres://app:" + dbPass:  "cannot reach postgres://app:${DATABASE_URL}",
		"redis://default:other-word@cache:6379/": "redis://••••@cache:6379/",
		"https://acme.example/a:b@c":             "https://acme.example/a:b@c",
	} {
		if got := hide(text); got != want {
			t.Errorf("%q became %q, want %q", text, got, want)
		}
	}
	if got := Veil(nil, nil)("nothing to hide"); got != "nothing to hide" {
		t.Errorf("%q", got)
	}
}

// What leaves Servera is hidden more strictly than what stays: every environment a line may come from,
// short passwords, and the fields of a secret that is JSON.
func TestCover(t *testing.T) {
	c := NewCover(
		Environment{Vars: map[string]string{"OLD_TOKEN": "first-value", "PASSWORD": "zebra9", "PIN_SECRET": "12345", "NAME": "hello-world",
			"ACCOUNT": `{"type":"service_account","private_key":"-----BEGIN KEY-----\nabcdefghijklmnopqrstuvwxyz0123456789\n-----END KEY-----","client_id":"plain"}`}},
		Environment{Vars: map[string]string{"OLD_TOKEN": "second-value", "WORD": "sesame"}, Sealed: []string{"WORD"}})
	for text, want := range map[string]string{
		"first-value second-value":        "${OLD_TOKEN} ${OLD_TOKEN}",
		"zebra9 sesame 12345 hello-world": "${PASSWORD} ${WORD} 12345 hello-world",
		"postgres://app:whatever@db/app":  "postgres://••••@db/app",
		"service_account plain":           "service_account plain",
		"nothing here":                    "nothing here",
	} {
		if got := c.Hide(text); got != want {
			t.Errorf("%q became %q, not %q", text, got, want)
		}
	}
	if got := c.Hide("-----BEGIN KEY-----\nabcdefghijklmnopqrstuvwxyz0123456789"); strings.Contains(got, "abcdefghij") {
		t.Errorf("a key, line by line: %q", got)
	}
	if !c.Holds("x zebra9") || c.Holds(c.Hide("x zebra9")) {
		t.Error("Holds")
	}
}
