package model

import (
	"errors"
	"regexp"
	"strings"

	"github.com/distribution/reference"
	"github.com/google/uuid"
)

// Docker takes one word for a name and for an image's ID alike. A service names its image: an ID, or
// the beginning of one, says nothing about whose image it is (ADR 0042).

var (
	hexWord  = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	digestRe = regexp.MustCompile(`(?i)^sha(256|384|512):`)
)

// ErrImageByID is an image source that is an ID.
var ErrImageByID = errors.New("source.image is an image's ID: use its name, such as nginx:1.29 or ghcr.io/acme/api:latest")

// ImageByID reports whether ref is an image's ID and not a name: "sha256:…", or the 12 or 64 digits
// Docker prints. A shorter word of such digits may be a name ("dead"): NamedImage reads it as one.
func ImageByID(ref string) bool {
	return digestRe.MatchString(ref) || len(ref) >= 12 && hexWord.MatchString(ref)
}

// NamedImage is ref written so that Docker reads it as a name only.
func NamedImage(ref string) string {
	if hexWord.MatchString(ref) {
		return "docker.io/library/" + ref
	}
	return ref
}

// BuiltFor is the service whose build ref names (servera/<service>:<deployment>), in any spelling
// Docker takes for the same name, with or without a digest. False for every other image.
func BuiltFor(ref string) (uuid.UUID, bool) {
	name, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(ref)), "@")
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil || reference.Domain(named) != "docker.io" {
		return uuid.Nil, false
	}
	service, ok := strings.CutPrefix(reference.Path(named), "servera/")
	if !ok {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(service)
	return id, err == nil
}
