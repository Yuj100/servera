package secretbox

import "testing"

func TestRoundTrip(t *testing.T) {
	b, err := FromBase64(GenerateKey())
	if err != nil {
		t.Fatal(err)
	}
	ct := b.Seal([]byte("postgres://secret"), []byte("var-1"))
	pt, err := b.Open(ct, []byte("var-1"))
	if err != nil || string(pt) != "postgres://secret" {
		t.Fatalf("round trip failed: %q %v", pt, err)
	}
	if _, err := b.Open(ct, []byte("var-2")); err == nil {
		t.Fatal("expected failure when additional data differs")
	}
	ct[len(ct)-1] ^= 1
	if _, err := b.Open(ct, []byte("var-1")); err == nil {
		t.Fatal("expected failure on tampered ciphertext")
	}
}

func TestDerive(t *testing.T) {
	key := make([]byte, 32)
	a, _ := New(key)
	b, _ := New(key)
	if string(a.Derive("one")) != string(b.Derive("one")) || len(a.Derive("one")) != 32 {
		t.Fatal("the same key and purpose give the same secret")
	}
	key[0] = 1
	c, _ := New(key)
	if string(a.Derive("one")) == string(a.Derive("two")) || string(a.Derive("one")) == string(c.Derive("one")) {
		t.Fatal("another purpose or key gives another secret")
	}
}
