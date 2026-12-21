package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// resolveServer finds a server of the installation by its name or ID, for new services to run on
// from the start (ADR 0091): a Mac or another machine behind a router takes work only that way, or by
// a move.
func resolveServer(ctx context.Context, cl *Client, ref string) (string, error) {
	var ns []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Online bool   `json:"online"`
	}
	if err := cl.Do(ctx, http.MethodGet, "/nodes", nil, &ns); err != nil {
		return "", err
	}
	names := []string{}
	for _, n := range ns {
		if n.ID == ref || strings.EqualFold(n.Name, ref) {
			return n.ID, nil
		}
		names = append(names, n.Name)
	}
	return "", fmt.Errorf("no server %q (%s)", ref, strings.Join(names, ", "))
}

// serverBody adds the chosen server to a request that creates services; nothing when none was chosen.
func serverBody(ctx context.Context, cl *Client, ref string, body map[string]any) error {
	if ref == "" {
		return nil
	}
	id, err := resolveServer(ctx, cl, ref)
	if err != nil {
		return err
	}
	body["nodeId"] = id
	return nil
}
