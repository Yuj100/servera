package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/servera-build/servera/internal/extui"
)

// extensionRoute is one route an extension may call. Permission is the one it needs; empty for those that
// every extension has.
type extensionRoute struct {
	Method, Path, Permission string
	Handler                  func(*Server, http.ResponseWriter, *http.Request, *extension)
}

// refuseExtension answers an extension with an error: a code that stays, and why.
func refuseExtension(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// extensionLimit answers a call past a limit; after is when it is worth asking again, in seconds.
func extensionLimit(w http.ResponseWriter, after int, message string) {
	w.Header().Set("Retry-After", strconv.Itoa(after))
	refuseExtension(w, http.StatusTooManyRequests, "limit", message)
}

// extensionFails says what went wrong. What does not exist for the extension reads like what does not
// exist at all.
func (s *Server) extensionFails(w http.ResponseWriter, err error) {
	var bad validationError
	var words *extui.Problem
	switch {
	case errors.Is(err, ErrNotFound):
		refuseExtension(w, http.StatusNotFound, "not-found", "There is nothing here")
	case errors.As(err, &bad), errors.As(err, &words):
		refuseExtension(w, http.StatusUnprocessableEntity, "invalid", err.Error())
	default:
		s.log.Error("extension call", "err", err)
		refuseExtension(w, http.StatusInternalServerError, "internal", "Something went wrong in Servera")
	}
}
