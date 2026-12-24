package compose

import "strings"

// IsDatabaseImage reports whether an image is one of the databases Servera offers itself, so that a
// container of one is known for what it is.
func IsDatabaseImage(image string) bool {
	ref, _ := cutTag(image)
	_, ok := databaseImages[strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "index.docker.io/")]
	return ok
}
