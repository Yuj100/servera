package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// How an extension's container reaches Servera (ADR 0129). Each deployment gets an address and a token of
// its own. The address is a name that only the networks of extensions know: there the edge answers to it,
// passes it to the control plane at the home, and from another server to the home's door on the mesh. The
// request of a visitor who sends the name matches no route.

const (
	extensionURLVariable   = "SERVERA_EXTENSION_URL"
	extensionTokenVariable = "SERVERA_EXTENSION_TOKEN"
	extensionURL           = "http://" + protocol.ExtensionsPrivateHost + "/v1"
)

var errOldForExtensions = errors.New("extensions need a newer agent than this server's: update Servera on it (Settings → Updates → Update Servers), then try again")

// introduceExtension puts the address and a new token into the environment a deployment starts with. They
// are in no variable, so nothing that shows variables shows them; the environment is stored encrypted, and
// a container that starts again has the same ones. The token ends with its deployment.
func (s *Store) introduceExtension(ctx context.Context, extension, deployment uuid.UUID, env map[string]string) error {
	// A deployment that is prepared again, after the control plane stopped, has the last one only.
	if _, err := s.db.Exec(ctx, `DELETE FROM extension_tokens t WHERE extension_id=$1 AND (deployment_id=$2
		OR EXISTS (SELECT 1 FROM deployments d WHERE d.id=t.deployment_id AND d.status <> ALL($3)))`,
		extension, deployment, inUseStatuses()); err != nil {
		return err
	}
	token, err := s.newExtensionToken(ctx, extension, &deployment, nil)
	if err != nil {
		return err
	}
	env[extensionURLVariable], env[extensionTokenVariable] = extensionURL, token
	return nil
}

// extensionEnvironments are the environments that hold an extension.
func (s *Store) extensionEnvironments(ctx context.Context) (map[uuid.UUID]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT environment_id FROM extensions WHERE environment_id IS NOT NULL AND NOT development`)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil })
	return out, err
}

// routeExtensions gives the edge the extensions' name in the networks on this server that hold one, and
// says where the name leads. Every other network stays as it is: an edge that gets another name in one
// leaves it for a moment.
func (s *Server) routeExtensions(ctx context.Context, self Node, isHome bool, networks map[string]protocol.Network, extensions map[uuid.UUID]bool) (*protocol.Route, error) {
	var of []string
	for env := range extensions {
		if n, ok := networks[networkName(env)]; ok && n.Subnet != "" {
			of = append(of, n.Subnet)
		}
	}
	if len(of) == 0 {
		return nil, nil
	}
	up := s.cfg.ExtensionsUpstream
	if !isHome {
		home, err := s.homeNode(ctx)
		if err != nil {
			return nil, err // a plan without the name would take the edge out of those networks
		}
		if up = homeDoorAddr(home); up == "" {
			return nil, nil
		}
	}
	for env := range extensions {
		if n, ok := networks[networkName(env)]; ok && n.Subnet != "" {
			n.EdgeAliases = []string{protocol.ExtensionsPrivateHost}
			networks[n.Name] = n
		}
	}
	slices.Sort(of)
	return &protocol.Route{Host: protocol.ExtensionsPrivateHost, Upstreams: []string{up}, TLS: "none", Inside: true, InsideOf: of}, nil
}

func isExtensionsHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.EqualFold(host, protocol.ExtensionsPrivateHost)
}

// serveExtensions answers the edge beside it until ctx ends. An answer may take a minute: /next waits.
func (s *Server) serveExtensions(ctx context.Context) {
	srv := &http.Server{Addr: s.cfg.ExtensionsListen, Handler: s.extensionInside(), ReadHeaderTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if srv.Shutdown(shutdown) != nil {
			_ = srv.Close()
		}
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		s.log.Error("the extensions' door", "err", err)
	}
}
