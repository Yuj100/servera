package server

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func TestCheckLogo(t *testing.T) {
	if ct, err := checkLogo(pngOf(256, 256)); err != nil || ct != "image/png" {
		t.Fatalf("a square PNG: %q %v", ct, err)
	}
	for name, data := range map[string][]byte{
		"not square": pngOf(300, 200),
		"too small":  pngOf(8, 8),
		"svg":        []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":       []byte(`<html><script>alert(1)</script></html>`),
		"truncated":  pngOf(64, 64)[:40],
	} {
		if _, err := checkLogo(data); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOthersBuiltImage(t *testing.T) {
	own := uuid.MustParse("01a2617f-d163-72e1-b2d5-2cb592687f58")
	other := "01a2617f-d163-72e1-b2d5-000000000001"
	dep := "01a2617f-d163-72e1-b2d5-000000000002"
	digest := "@sha256:" + strings.Repeat("a", 64)
	for image, want := range map[string]bool{
		"servera/" + other + ":" + dep:                 true,
		"docker.io/servera/" + other + ":" + dep:       true,
		"index.docker.io/servera/" + other + ":" + dep: true,
		"SERVERA/" + other + ":" + dep:                 true,
		"servera/" + own.String() + ":" + dep:          false, // its own, a rollback
		"servera/postgres:18-dev":                      false,
		"nginx:alpine":                                 false,
		"ghcr.io/servera/" + other + ":" + dep:         false, // another registry: pulled, not local
		"servera/" + other + ":" + dep + digest:        true,
		"servera/" + other + digest:                    true,
		"docker.io/servera/" + other + digest:          true,
		"servera/" + own.String() + ":" + dep + digest: false,
		"nginx:alpine" + digest:                        false,
	} {
		if got := othersBuiltImage(image, own); got != want {
			t.Errorf("%s: %v, want %v", image, got, want)
		}
	}
}

// Settings are refused an image by its ID as they are another service's build, whoever saves them.
func TestMayConfigureImage(t *testing.T) {
	own := uuid.MustParse("01a2617f-d163-72e1-b2d5-2cb592687f58")
	const other = "servera/01a2617f-d163-72e1-b2d5-000000000001:01a2617f-d163-72e1-b2d5-000000000002"
	digest := "@sha256:" + strings.Repeat("a", 64)
	r := httptest.NewRequest(http.MethodPatch, "/", nil)
	for image, want := range map[string]error{
		"nginx:alpine":          nil,
		"dead":                  nil, // sent to the servers as docker.io/library/dead
		other:                   errOthersImage,
		other + digest:          errOthersImage,
		digest[1:]:              model.ErrImageByID,
		strings.Repeat("a", 64): model.ErrImageByID,
	} {
		next := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: image}}
		err := (&Server{}).mayConfigure(r, Service{ID: own, Kind: "app"}, uuid.New(), model.ServiceConfig{}, next)
		var refused validationError
		if want == nil && err != nil || want != nil && (!errors.As(err, &refused) || refused.error != want) {
			t.Errorf("%s: %v, want %v", image, err, want)
		}
	}
}
