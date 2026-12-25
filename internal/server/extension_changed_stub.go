package server

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

// DELETE this file when the part "core" is merged: extensionChanged is in its extension_hub.go.

// extensionTold is what was said, for the tests: "<id> <topic>".
var extensionTold sync.Map

func (s *Server) extensionChanged(_ context.Context, id uuid.UUID, topic string) {
	extensionTold.Store(id.String()+" "+topic, true)
}
