package catalog

import (
	_ "embed"
	"encoding/json"
)

//go:embed extensions.json
var rawExtensions []byte

// Extension is an extension somebody at Servera has read (ADR 0129), in extensions.json. That holds for one
// file and one image, byte for byte: Source names the file at a commit, SHA256 is the hash of its bytes, and
// Image has its digest. A new version is a new entry in its place.
type Extension struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	About   string `json:"about"`
	Version string `json:"version"`
	Source  string `json:"source"`
	SHA256  string `json:"sha256"`
	Image   string `json:"image"`
}

var extensions = mustParseExtensions(rawExtensions)

func mustParseExtensions(b []byte) []Extension {
	var list []Extension
	if err := json.Unmarshal(b, &list); err != nil {
		panic("extensions.json: " + err.Error())
	}
	return list
}

// Extensions are the reviewed ones, in the order they are shown.
func Extensions() []Extension { return append([]Extension(nil), extensions...) }
