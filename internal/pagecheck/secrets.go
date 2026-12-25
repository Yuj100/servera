package pagecheck

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Secret is a value nobody outside may read, by the variable that holds it.
type Secret struct {
	Name string
	// forms are the value as it may stand in a page, a script or a file: as it is, and escaped for
	// JSON, HTML and addresses.
	forms [][]byte
}

// Secrets picks the variables whose values are clearly secret: one in the form of a known key, one named
// and looking like a password, and one of sealed, the names the control plane says are secret (somebody
// sealed them, or they hold a database's password), whatever they are called. A value that may stand in a
// page by chance (a short one, a plain word, a number, a host) is left out: a false alarm stops a deploy.
//
// Names that are public by design (NEXT_PUBLIC_…) count only with the value of a known key. public are the
// names a person said are meant to be public, whatever they hold.
func Secrets(env map[string]string, sealed, public []string) []Secret {
	meant, byDesign := map[string]bool{}, map[string]bool{}
	for name, v := range env {
		switch v = strings.TrimSpace(v); {
		case slices.Contains(public, name):
			meant[v] = true
		case publicName(name):
			byDesign[v] = true
		}
	}
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	slices.Sort(names)
	var out []Secret
	seen := map[string]int{} // what is looked for → its place in out
	for _, name := range names {
		value := strings.TrimSpace(env[name])
		if value == "" || meant[value] || slices.Contains(public, name) {
			continue
		}
		parts := knownKey(name, value)
		if parts == nil && !byDesign[value] && !publicName(name) && secretByName(name, value, slices.Contains(sealed, name)) {
			parts = []string{value}
		}
		if len(parts) == 0 {
			continue
		}
		// A database's password stands in several variables: it is one secret. The variable that is the
		// password itself says it best.
		if i, ok := seen[parts[0]]; ok {
			if value == parts[0] && env[out[i].Name] != parts[0] {
				out[i].Name = name
			}
			continue
		}
		seen[parts[0]] = len(out)
		out = append(out, Secret{Name: name, forms: forms(parts)})
	}
	return out
}

// In reports whether the secret can be read in text.
func (s Secret) In(text []byte) bool {
	return slices.ContainsFunc(s.forms, func(f []byte) bool { return contains(text, f) })
}

// Same reports whether two secrets are the same value by the same name.
func (s Secret) Same(o Secret) bool {
	return s.Name == o.Name && slices.EqualFunc(s.forms, o.forms, bytes.Equal)
}

// contains looks for a value. A short one must stand by itself: eight letters may well be a part of
// something longer.
func contains(text, value []byte) bool {
	if len(value) >= 16 {
		return bytes.Contains(text, value)
	}
	letter := func(b byte) bool {
		return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	for from := 0; ; {
		i := bytes.Index(text[from:], value)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(value)
		if (i == 0 || !letter(text[i-1]) || !letter(value[0])) && (end == len(text) || !letter(text[end]) || !letter(value[len(value)-1])) {
			return true
		}
		from = i + 1
	}
}

func forms(parts []string) [][]byte {
	var out []string
	for _, v := range parts {
		plain, _ := json.Marshal(v)
		out = append(out, v, string(plain[1:len(plain)-1]), strings.ReplaceAll(v, "/", `\/`), html.EscapeString(v),
			strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace(v),
			strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v), url.QueryEscape(v), url.PathEscape(v))
	}
	slices.Sort(out)
	out = slices.Compact(out)
	b := make([][]byte, len(out))
	for i, v := range out {
		b[i] = []byte(v)
	}
	return b
}

// keys are the forms of keys that say themselves that they are secret, by whoever gives them out.
var keys = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`[sr]k_(?:live|test|prod)_[A-Za-z0-9_]{16,}`, // Stripe, Clerk, Paystack
	`whsec_[A-Za-z0-9+/=_-]{16,}`,
	`gh[pousr]_[A-Za-z0-9]{30,}`, `github_pat_[A-Za-z0-9_]{40,}`,
	`gl(?:pat|dt|rt|ptt|cbt|agent|ft|soat)-[A-Za-z0-9_.-]{18,}`,
	`xox[abeoprs]-[A-Za-z0-9-]{20,}`, `xapp-[A-Za-z0-9-]{20,}`,
	`https://hooks\.slack\.com/(?:services|workflows|triggers)/\S{20,}`,
	`https://(?:\w+\.)?discord(?:app)?\.com/api/webhooks/\d+/[\w-]{20,}`,
	`gsk_[A-Za-z0-9]{30,}`, `xai-[A-Za-z0-9]{30,}`, `pplx-[A-Za-z0-9]{30,}`, `hf_[A-Za-z0-9]{30,}`, `r8_[A-Za-z0-9]{30,}`,
	`SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`, `key-[0-9a-f]{32}`,
	`npm_[A-Za-z0-9]{36}`, `pypi-[A-Za-z0-9_-]{50,}`, `dckr_[po]at_[A-Za-z0-9_-]{20,}`,
	`GOCSPX-[A-Za-z0-9_-]{20,}`, `shp(?:at|ca|pa|ss)_[0-9a-fA-F]{32}`, `do[opr]_v1_[0-9a-f]{64}`,
	`sb_secret_[A-Za-z0-9_-]{20,}`, `sbp_[0-9a-f]{40}`, `lin_api_[A-Za-z0-9]{30,}`, `ntn_[A-Za-z0-9]{40,}`,
	`figd_[A-Za-z0-9_-]{30,}`, `pat[A-Za-z0-9]{14}\.[0-9a-f]{64}`, `hvs\.[A-Za-z0-9_-]{20,}`,
	`dp\.(?:pt|st|ct|sa|scim|audit)\.[A-Za-z0-9_.-]{30,}`, `pscale_(?:pw|tkn|oauth)_[A-Za-z0-9_=.-]{20,}`,
	`sntr[yu]s_[A-Za-z0-9+/=_-]{30,}`, `AGE-SECRET-KEY-1[0-9A-Z]{58}`,
	`\d{8,10}:[A-Za-z0-9_-]{35}`,                     // a Telegram bot
	`[MNO][A-Za-z\d_-]{23,28}\.[\w-]{6}\.[\w-]{27,}`, // a Discord bot
	`srv_[A-Za-z0-9_-]{43}`,                          // Servera's own
}, "|") + `)$`)

// looseKeys are known forms that plain names could have too: the rest must look random.
var looseKeys = regexp.MustCompile(`^(?:sk-|re_|secret_)[A-Za-z0-9_-]{20,}$`)

// knownKey returns what to look for when a value has the form of a known secret: itself, the password
// in an address, a line of a private key.
func knownKey(name, value string) []string {
	if keys.MatchString(value) || looseKeys.MatchString(value) && random(value[3:]) {
		return []string{value}
	}
	if strings.HasPrefix(value, "AIza") && len(value) == 39 && geminiRe.MatchString(name) {
		return []string{value} // the same form as a browser's key for maps, which is public
	}
	if line := privateKeyLine(value); line != "" {
		return []string{line}
	}
	if jwtRole(value) == "service_role" {
		return []string{value}
	}
	return passwords(value)
}

var geminiRe = regexp.MustCompile(`GEMINI|GENERATIVE_AI|GOOGLE_AI|GENAI`)

// privateKeyLine is a line from the middle of a private key in PEM form. The key's line breaks may be
// written out (\n), as in a service account's JSON; one line stands in every form of it.
func privateKeyLine(value string) string {
	if strings.HasPrefix(value, "LS0tLS1CRUdJTi") { // "-----BEGIN" in base64
		return value
	}
	_, rest, ok := strings.Cut(value, "PRIVATE KEY-----")
	if !ok {
		return ""
	}
	body, _, _ := strings.Cut(rest, "-----END")
	var lines []string
	for _, l := range strings.Fields(strings.NewReplacer(`\r`, " ", `\n`, " ").Replace(body)) {
		if len(l) >= 32 {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)/2]
}

// jwtRole is the role in a signed token: Supabase's keys are "anon", which is public, and
// "service_role", which opens the whole database.
func jwtRole(value string) string {
	parts := strings.Split(value, ".")
	if len(parts) != 3 || !strings.HasPrefix(value, "eyJ") {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Role string `json:"role"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Role
}

var (
	// scheme://user:password@host, and Go's user:password@tcp(host).
	addressRe = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]*://)?([^:/?#@\s]*):([^/?#\s]+)@([^/?#\s]+)`)
	// Password=…; in the connection strings of .NET, JDBC and libpq, and Azure's keys.
	settingRe = regexp.MustCompile(`(?i)(?:^|[;?&\s])(?:password|pwd|accountkey|sharedaccesskey)=([^;&\s]+)`)
)

// passwords are those in a connection string. A password anyone would write (postgres:postgres@db) is
// looked for together with its user and host: alone it is a word.
func passwords(value string) []string {
	if m := addressRe.FindStringSubmatch(value); m != nil && (strings.Contains(value, "://") || strings.HasPrefix(m[3], "tcp(") || strings.HasPrefix(m[3], "unix(")) {
		// The password itself may hold an @: the last one before the host ends it.
		user, pass, host := m[1], m[2], m[3]
		plain, err := url.PathUnescape(pass)
		if err != nil {
			plain = pass
		}
		if !distinctive(plain) {
			return []string{user + ":" + pass + "@" + host}
		}
		return slices.Compact([]string{plain, pass})
	}
	if m := settingRe.FindStringSubmatch(value); m != nil && distinctive(m[1]) {
		return []string{m[1]}
	}
	return nil
}

// byDesign are the prefixes with which frameworks put a variable into the scripts they send to browsers.
var byDesign = []string{"NEXT_PUBLIC_", "VITE_", "PUBLIC_", "REACT_APP_", "NUXT_PUBLIC_", "GATSBY_", "EXPO_PUBLIC_", "VUE_APP_",
	"NG_APP_", "BUN_PUBLIC_", "SNOWPACK_PUBLIC_", "PLASMO_PUBLIC_", "STORYBOOK_"}

func publicName(name string) bool {
	name = strings.ToUpper(name)
	return slices.ContainsFunc(byDesign, func(p string) bool { return strings.HasPrefix(name, p) }) ||
		strings.Contains(name, "PUBLIC") || strings.Contains(name, "PUBLISHABLE")
}

var (
	// secretEnd: names that end like this hold a secret, sealed or not.
	secretEnd = regexp.MustCompile(`(?:^|_)(?:SECRETS?|PASSWORD|PASSWD|PASSPHRASE|PASS|PWD|(?:PRIVATE|SECRET|SIGNING|ENCRYPTION|MASTER|ADMIN|ADMIN_API)_KEY|SECRET_KEY_BASE)(?:_\d+)?$`)
	// secretWord: with one of these in its name, a value that looks random is one.
	secretWord = regexp.MustCompile(`SECRET|PASSWORD|PASSWD|PASSPHRASE|PRIVATE_KEY`)
	// openForm: keys made for browsers.
	openForm = regexp.MustCompile(`^(?:pk_|pk\.eyJ|sb_publishable_|phc_|AIza|G-[A-Z0-9]{6,}$|GTM-|UA-\d|price_|prod_|acct_|6L[c-f][\w-]{37}$|0x4AAA)`)
)

// secretByName decides from a variable's name and its value's look.
func secretByName(name, value string, sealed bool) bool {
	name = strings.ToUpper(name)
	if openForm.MatchString(value) || jwtRole(value) == "anon" {
		return false
	}
	switch {
	case secretEnd.MatchString(name):
		return distinctive(value)
	case secretWord.MatchString(name):
		return random(value)
	case sealed:
		return distinctive(value) && !plainRe.MatchString(value)
	}
	return false
}

var (
	numberRe = regexp.MustCompile(`^[\d.,:+/ TZ-]+$`)                           // and times
	plainRe  = regexp.MustCompile(`^\p{L}+(?:[ ._,-]+(?:\p{L}+\d?|\d{1,4}))*$`) // Acme Store, eu-central-1, checkout,search
	hostRe   = regexp.MustCompile(`^[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}(?::\d+)?$`)
	mailRe   = regexp.MustCompile(`^[\w.+-]+@[\w-]+(?:\.[\w-]+)+$`)
)

// distinctive reports whether a value named a password would stand in a page only because it was put
// there: no plain word, number, name, address or path.
func distinctive(v string) bool {
	if len(v) < 8 || numberRe.MatchString(v) || hostRe.MatchString(v) || mailRe.MatchString(v) || strings.Contains(v, "://") {
		return false
	}
	if v[0] == '/' && !random(v) {
		return false
	}
	return len(v) >= 16 || strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) })
}

// envLine is one line of a .env file.
var envLine = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$`)

// EnvFile returns the clearly secret values in a .env file, and nothing for any other text: a site may
// answer every address with its page.
func EnvFile(text []byte, sealed, public []string) []Secret {
	if len(text) > 256<<10 {
		return nil
	}
	env := map[string]string{}
	for _, l := range strings.Split(string(text), "\n") {
		if t := strings.TrimSpace(l); t == "" || t[0] == '#' {
			continue
		}
		m := envLine.FindStringSubmatch(l)
		if m == nil {
			if len(env) == 0 {
				return nil // does not begin like one
			}
			continue
		}
		v := m[2]
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		env[m[1]] = v
	}
	return Secrets(env, sealed, public)
}

// GitConfig reports whether text is a repository's .git/config: whoever can read it can fetch the whole
// history beside it.
func GitConfig(text []byte) bool {
	return bytes.Contains(text, []byte("[core]")) && bytes.Contains(text, []byte("repositoryformatversion"))
}

// GitName is the name a readable repository has among a check's findings and among the names meant to be
// public.
const GitName = ".git"

// Veil returns what hides the secrets of env in a text that will be kept or shown: each value by the name
// of its variable, and the password in any address. It hides more than Secrets looks for: every sealed
// value, and all that a name calls secret. Hiding too much harms nobody.
func Veil(env map[string]string, sealed []string) func(string) string {
	c := &Cover{values: strings.NewReplacer(veiled([]Environment{{Vars: env, Sealed: sealed}}, 4, false)...)}
	return c.Hide
}

// Environment is what a program was given, and the names in it that are secret whatever they look like.
type Environment struct {
	Vars   map[string]string
	Sealed []string
}

// Cover hides the secrets of programs in what they print.
type Cover struct{ values *strings.Replacer }

// NewCover is Veil for text that leaves Servera: it takes every environment a line may come from, looks
// into secrets that are JSON, since a program prints their fields one by one, and hides a password of six
// letters too.
func NewCover(envs ...Environment) *Cover {
	return &Cover{strings.NewReplacer(veiled(envs, 6, true)...)}
}

// Hide writes the names in the place of the values.
func (c *Cover) Hide(text string) string {
	return inAddressRe.ReplaceAllString(c.values.Replace(text), "://••••@")
}

// Holds reports whether a value can be read in text.
func (c *Cover) Holds(text string) bool { return c.values.Replace(text) != text }

// veiled are the pairs of a value and the name that is shown for it. least is the shortest value that is
// hidden; with leaving, the text leaves Servera.
func veiled(envs []Environment, least int, leaving bool) []string {
	type hidden struct{ value, name string }
	var all []hidden
	add := func(name string, parts ...string) {
		for _, f := range forms(parts) {
			if len(f) >= least {
				all = append(all, hidden{string(f), "${" + name + "}"})
			}
		}
	}
	for _, env := range envs {
		for name, value := range env.Vars {
			value = strings.TrimSpace(value)
			secret := slices.Contains(env.Sealed, name) || len(value) >= 8 && veiledRe.MatchString(name) || leaving && secretEnd.MatchString(strings.ToUpper(name))
			if secret {
				add(name, value)
				if lines := strings.Fields(strings.ReplaceAll(value, `\n`, "\n")); len(lines) > 1 { // printed line by line
					for _, l := range lines {
						if len(l) >= 16 {
							add(name, l)
						}
					}
				}
			}
			if leaving {
				add(name, leaves(value, secret)...)
			}
			add(name, knownKey(name, value)...)
		}
	}
	// The longest first, so that a secret inside another is not half hidden.
	slices.SortFunc(all, func(a, b hidden) int {
		return cmp.Or(cmp.Compare(len(b.value), len(a.value)), cmp.Compare(a.name, b.name), cmp.Compare(a.value, b.value))
	})
	pairs := make([]string, 0, 2*len(all))
	seen := map[string]bool{}
	for _, h := range all {
		if !seen[h.value] {
			seen[h.value] = true
			pairs = append(pairs, h.value, h.name)
		}
	}
	return pairs
}

// leaves are the secret values within one that is JSON, such as a service account: all that are no plain
// words where the whole is secret, and otherwise those that a name in it calls secret.
func leaves(value string, secret bool) []string {
	if !strings.HasPrefix(value, "{") && !strings.HasPrefix(value, "[") {
		return nil
	}
	var v any
	if json.Unmarshal([]byte(value), &v) != nil {
		return nil
	}
	var out []string
	var walk func(name string, v any)
	walk = func(name string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				walk(k, x)
			}
		case []any:
			for _, x := range v {
				walk(name, x)
			}
		case string:
			out = append(out, knownKey(name, v)...)
			if !(secret && distinctive(v)) && !(len(v) >= 8 && veiledRe.MatchString(name)) && !secretEnd.MatchString(strings.ToUpper(name)) {
				return
			}
			out = append(out, v)
			for _, l := range strings.Fields(v) {
				if len(l) >= 32 && l != v { // a private key, line by line
					out = append(out, l)
				}
			}
		}
	}
	walk("", v)
	return out
}

var (
	veiledRe    = regexp.MustCompile(`(?i)(?:pass|pwd|secret|token|key|private|credential|auth|salt|cookie|session)`)
	inAddressRe = regexp.MustCompile(`://[^\s/@:]*:[^\s/@]+@`)
)
