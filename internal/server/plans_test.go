package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"maps"
	"regexp"
	"testing"
)

func mapsEqual[V comparable](a, b map[string]V) bool { return maps.Equal(a, b) }

func sha(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func unzip(t *testing.T, raw []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlanSecret(t *testing.T) {
	for form, want := range map[string]string{
		"hex:32":      `^[0-9a-f]{64}$`,
		"hex:16":      `^[0-9a-f]{32}$`,
		"base64:32":   `^[A-Za-z0-9+/]{43}=$`,
		"base64::32":  `^base64:[A-Za-z0-9+/]{43}=$`,
		"list:4":      `^([A-Za-z0-9+/]{22}==,){3}[A-Za-z0-9+/]{22}==$`,
		"hex:0":       "",
		"hex:9999":    "",
		"roman:4":     "",
		"swordfish":   "",
		"base64::abc": "",
	} {
		a, err := planSecret(form)
		if want == "" {
			if err == nil {
				t.Errorf("%s gave %q", form, a)
			}
			continue
		}
		b, _ := planSecret(form)
		if err != nil || !regexp.MustCompile(want).MatchString(a) || a == b {
			t.Errorf("%s gave %q and %q (%v)", form, a, b, err)
		}
	}
}
