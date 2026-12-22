package server

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// How long a name may be, in the characters a person counts. Making and renaming ask the same.
const (
	projectNameMax     = 80
	environmentNameMax = 60
	serviceNameMax     = 64
	workspaceNameMax   = 60
	personNameMax      = 80
	tokenNameMax       = 100
	otherNameMax       = 80 // webhooks, channels, monitors, connected accounts
	providerNameMax    = 40
)

// givenName is a name as it is kept: without the space around it, there, and not longer than limit.
func givenName(name string, limit int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", validationError{errors.New("name is required")}
	}
	if utf8.RuneCountInString(name) > limit {
		return "", validationError{fmt.Errorf("name must be at most %d characters", limit)}
	}
	return name, nil
}
