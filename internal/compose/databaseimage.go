package compose

import "strings"

// IsDatabaseImage reports whether an image is one of the databases Servera offers itself, so that a
// container of one is known for what it is.
func IsDatabaseImage(image string) bool {
	ref, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	_, ok := databaseImages[strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "index.docker.io/")]
	return ok
}
