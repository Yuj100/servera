package model

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestImageByID(t *testing.T) {
	id := strings.Repeat("ab7b01c2", 8)
	for ref, want := range map[string]bool{
		id:                               true,
		strings.ToUpper(id):              true,
		id[:12]:                          true, // as docker images prints it
		"sha256:" + id:                   true,
		"sha256:ab7b":                    true,
		"SHA256:ab7b":                    true,
		"sha512:" + id + id:              true,
		"dead":                           false, // may be a name on Docker Hub
		"dead:latest":                    false,
		"nginx:1.29":                     false,
		"nginx@sha256:" + id:             false,
		"ghcr.io/acme/api:" + id:         false,
		"registry.example.com:5000/ab7b": false,
	} {
		if got := ImageByID(ref); got != want {
			t.Errorf("ImageByID(%q) = %v, want %v", ref, got, want)
		}
		err := ServiceConfig{Source: SourceConfig{Type: SourceImage, Image: ref}}.Defaults().Validate()
		if got := errors.Is(err, ErrImageByID); got != want {
			t.Errorf("Validate with %q: %v", ref, err)
		}
	}
}

func TestNamedImage(t *testing.T) {
	for ref, want := range map[string]string{
		"dead":             "docker.io/library/dead",
		"7":                "docker.io/library/7",
		"dead:1":           "dead:1",
		"acme/dead":        "acme/dead",
		"nginx":            "nginx",
		"mysql:9@sha256:a": "mysql:9@sha256:a",
	} {
		if got := NamedImage(ref); got != want {
			t.Errorf("NamedImage(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestBuiltFor(t *testing.T) {
	const svc, dep = "01a2617f-d163-72e1-b2d5-000000000001", "01a2617f-d163-72e1-b2d5-000000000002"
	digest := "@sha256:" + strings.Repeat("a", 64)
	for ref, want := range map[string]bool{
		"servera/" + svc + ":" + dep:                    true,
		"servera/" + svc + ":" + dep + digest:           true,
		"servera/" + svc + digest:                       true,
		"servera/" + svc:                                true,
		"docker.io/servera/" + svc + ":" + dep:          true,
		"index.docker.io/servera/" + svc + digest:       true,
		"SERVERA/" + strings.ToUpper(svc) + ":" + dep:   true,
		"servera/postgres:18-dev":                       false,
		"servera/agent:dev":                             false,
		"ghcr.io/servera/" + svc + ":" + dep:            false,
		"localhost:5000/servera/" + svc + ":" + dep:     false,
		"nginx:alpine":                                  false,
		"":                                              false,
		"ghcr.io/servera-build/servera-postgres:18-rc1": false,
	} {
		id, ok := BuiltFor(ref)
		if ok != want || ok && id != uuid.MustParse(svc) {
			t.Errorf("BuiltFor(%q) = %v, %v, want %v", ref, id, ok, want)
		}
	}
}
