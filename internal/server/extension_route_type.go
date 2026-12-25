package server

import "net/http"

// DELETE this file when the part "core" is merged: the type is in its extension_api.go.

// extensionRoute is one route an extension may call. Permission is the one it needs; empty for those that
// every extension has.
type extensionRoute struct {
	Method, Path, Permission string
	Handler                  func(*Server, http.ResponseWriter, *http.Request, *extension)
}
