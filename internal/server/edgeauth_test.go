package server

import (
	"encoding/base64"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/secretbox"
)

// Cookies of v0.1.0-rc.45 name no session; they are read as before, with the moment they were made.
func TestEdgeTokenOfEarlierRelease(t *testing.T) {
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: &Store{box: box}}
	user := uuid.New()
	expiry := time.Now().Add(edgeAccessTTL).Truncate(time.Second)
	raw := `{"k":"access","h":"a.example.com","u":"` + user.String() + `","e":` + strconv.FormatInt(expiry.Unix(), 10) + `}`
	got, ok := s.openEdgeToken("access", "a.example.com", base64.RawURLEncoding.EncodeToString(box.Seal([]byte(raw), edgeAAD("access"))))
	if !ok || got.User != user || got.Session != nil || !got.made().Equal(expiry.Add(-edgeAccessTTL)) {
		t.Errorf("%+v %v", got, ok)
	}
	session := hashToken("s_x")
	got, ok = s.openEdgeToken("access", "a.example.com", s.sealEdgeToken(edgeToken{Kind: "access", Host: "a.example.com", User: user, Expiry: expiry.Unix(), Session: session}))
	if !ok || string(got.Session) != string(session) {
		t.Errorf("%+v %v", got, ok)
	}
}
