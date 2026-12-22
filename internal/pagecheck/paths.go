// Package pagecheck holds the rules of a deploy's first visit (ADR 0105) that need nothing but their
// input: which paths Servera may open by itself, and which values nobody outside may read.
package pagecheck

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxPages is how many pages a visit opens at most.
const MaxPages = 10

// maxPath is the longest path that is opened. What is longer carries more than a name.
const maxPath = 256

// actions are the words of paths that do something when they are opened, or that are meant for one
// person. A page left out because of its name is only not compared; one opened by mistake cannot be
// taken back.
var actions = map[string]bool{
	"logout": true, "logoff": true, "signout": true, "signoff": true,
	"unsubscribe": true, "optout": true, "cancel": true,
	"delete": true, "destroy": true, "remove": true, "purge": true, "revoke": true, "disconnect": true, "unlink": true,
	"confirm": true, "confirmation": true, "verify": true, "verification": true, "activate": true, "activation": true, "deactivate": true,
	"approve": true, "accept": true, "decline": true, "reject": true,
	"reset": true, "invite": true, "invites": true, "invitation": true, "invitations": true, "magic": true, "token": true, "tokens": true,
	"callback": true, "oauth": true, "sso": true, "saml": true, "authorize": true, "impersonate": true,
	"cron": true, "webhook": true, "webhooks": true,
}

// pairs are actions people write as two words: /sign-out, /logOut.
var pairs = map[string]bool{"sign out": true, "log out": true, "sign off": true, "log off": true, "opt out": true}

var uuidRe = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// Path is a request's path as Servera would open it again: without its query. It is empty when Servera must
// not open it by itself, because it looks like it does something (signs out, deletes, confirms) or like
// it is meant for one person (a long random part, a mail address).
func Path(uri string) string {
	path, _, _ := strings.Cut(uri, "?")
	path, _, _ = strings.Cut(path, "#")
	if path == "" || path[0] != '/' || len(path) > maxPath {
		return ""
	}
	plain, err := url.PathUnescape(path)
	if err != nil || !utf8.ValidString(plain) || strings.ContainsFunc(plain, unicode.IsControl) || uuidRe.MatchString(plain) {
		return ""
	}
	for _, seg := range strings.Split(plain, "/") {
		if strings.HasPrefix(seg, ".") { // .env, .git, ..
			return ""
		}
		if at := strings.IndexByte(seg, '@'); at > 0 && strings.Contains(seg[at:], ".") { // jo@example.com, not /@jo
			return ""
		}
		before := ""
		for _, w := range words(seg) {
			w = strings.ToLower(w)
			if actions[w] || pairs[before+" "+w] {
				return ""
			}
			before = w
		}
		if random(seg) {
			return ""
		}
	}
	return path
}

// words splits a path's segment where people do: at signs, before a capital, between letters and digits.
func words(seg string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out, cur = append(out, string(cur)), nil
		}
	}
	for _, r := range seg {
		switch {
		case unicode.IsLetter(r):
			if n := len(cur); n > 0 && (unicode.IsDigit(cur[n-1]) || unicode.IsUpper(r) && unicode.IsLower(cur[n-1])) {
				flush()
			}
		case unicode.IsDigit(r):
			if n := len(cur); n > 0 && !unicode.IsDigit(cur[n-1]) {
				flush()
			}
		default:
			flush()
			continue
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// random reports whether a segment carries a long random part, as links meant for one person do. A
// name people wrote changes between letters and digits a few times at most (iphone-15-pro-256gb), a
// random value all the time.
func random(seg string) bool {
	parts := strings.FieldsFunc(seg, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	size, changes := 0, 0
	for _, p := range parts {
		n, c := len([]rune(p)), letterDigitChanges(p)
		if n >= 16 && (c >= 3 || digitsOnly(p) && n >= 20 || hexRe.MatchString(p) && c > 0 || c == 0 && !digitsOnly(p) && vowels(p)*5 < n) {
			return true
		}
		size, changes = size+n, changes+c
	}
	return size >= 16 && changes >= 4
}

var hexRe = regexp.MustCompile(`^(?i)[0-9a-f]+$`)

func letterDigitChanges(s string) int {
	changes, last := 0, 0
	for _, r := range s {
		kind := 1
		if unicode.IsDigit(r) {
			kind = 2
		}
		if last != 0 && kind != last {
			changes++
		}
		last = kind
	}
	return changes
}

func digitsOnly(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

// vowels counts them, in the Latin letters; a word of another script has none to miss.
func vowels(s string) int {
	n := 0
	for _, r := range strings.ToLower(s) {
		if strings.ContainsRune("aeiouy", r) || r > unicode.MaxASCII {
			n++
		}
	}
	return n
}
