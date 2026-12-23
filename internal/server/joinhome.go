package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/curve25519"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// A server joins a home nobody can reach (ADR 0115, section 5). An installation on a computer has no
// address a server could dial, so it dials the server: the join command carries the server's mesh key
// and its place in the mesh, and the home, told the server's address, opens the connection from inside.

const joinCodeVersion = "1"

// joinCode is what the installer writes the server's first mesh from. Its fields are joined by spaces:
// the installer reads it with nothing but a shell.
type joinCode struct {
	PrivateKey   string
	Index        int
	Endpoint     string // the server's own, empty for one behind a router
	HomeIndex    int
	HomeKey      string
	HomeEndpoint string // empty for a home nobody can dial
	Token        string
}

func (c joinCode) String() string {
	or := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{joinCodeVersion, c.PrivateKey, fmt.Sprint(c.Index), or(c.Endpoint),
		fmt.Sprint(c.HomeIndex), c.HomeKey, or(c.HomeEndpoint), c.Token}, " ")))
}

// newMeshKey makes a WireGuard key pair, clamped as WireGuard does.
func newMeshKey() (private, public string, err error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", "", err
	}
	key[0] &= 248
	key[31] = (key[31] & 127) | 64
	pub, err := curve25519.X25519(key, curve25519.Basepoint)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(key), base64.StdEncoding.EncodeToString(pub), nil
}

// joinsByCode: servers reach the home over the mesh only, because no address of its own answers.
func (s *Server) joinsByCode() bool { return s.door() != doorAddress }

var errJoinAddress = errors.New("give the server's public IPv4 address: Servera connects to it from here")

// publicIPv4 is an address the home can dial from anywhere.
func publicIPv4(addr string) (netip.Addr, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() || sharedRange.Contains(a) {
		return a, errJoinAddress
	}
	return a, nil
}

// sharedRange is what providers and overlay networks give out behind their own routers (RFC 6598).
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// joinCodeFor gives n a new mesh key and the code that carries it. Whatever n ran with before is cut
// off, as its old token is. The key itself is not kept here.
func (s *Server) joinCodeFor(ctx context.Context, n Node, token, endpoint string) (string, error) {
	here, err := s.homeNode(ctx)
	if err != nil {
		return "", err
	}
	if here.MeshIndex == nil || here.WGPublicKey == "" {
		return "", errPublish{"the private network of " + here.Name + " is not up yet: try again in a moment"}
	}
	private, public, err := newMeshKey()
	if err != nil {
		return "", err
	}
	index, err := s.store.SetNodeMesh(ctx, n.ID, public, endpoint)
	if err != nil {
		return "", err
	}
	s.hub.PushAll(context.WithoutCancel(ctx)) // the home begins to dial it
	return joinCode{PrivateKey: private, Index: index, Endpoint: endpoint, HomeIndex: *here.MeshIndex, HomeKey: here.WGPublicKey,
		HomeEndpoint: here.MeshEndpoint, Token: token}.String(), nil
}

// joinEndpoint is where the home dials a server that joins by code. One is needed where the home
// itself cannot be dialled.
func (s *Server) joinEndpoint(ctx context.Context, address string, behindRouter bool) (string, error) {
	here, err := s.homeNode(ctx)
	if err != nil {
		return "", err
	}
	if behindRouter {
		if here.MeshEndpoint == "" {
			return "", errPublish{"neither " + here.Name + " nor a server behind a router can be reached: add a server with a public address"}
		}
		return "", nil
	}
	a, err := publicIPv4(address)
	if err != nil {
		return "", errPublish{err.Error()}
	}
	return net.JoinHostPort(a.String(), fmt.Sprint(meshListenPort)), nil
}

func (s *Server) joinCommandByCode(code string) string {
	version := ""
	if releaseCheckable(s.cfg.Version) {
		version = "SERVERA_VERSION=v" + strings.TrimPrefix(s.cfg.Version, "v") + " "
	}
	return "curl -fsSL https://get.servera.build | sudo " + version + "bash -s -- --join-code " + code + s.registryFlag()
}

// joinCommandFor is the command that joins n, by the way this installation can be reached.
func (s *Server) joinCommandFor(ctx context.Context, n Node, token string) (string, error) {
	if !s.joinsByCode() {
		return s.joinCommand(n, token), nil
	}
	code, err := s.joinCodeFor(ctx, n, token, n.MeshEndpoint)
	if err != nil {
		return "", err
	}
	return s.joinCommandByCode(code), nil
}

// serverAddress is a server's public address, as its mesh endpoint says it.
func serverAddress(n Node) string {
	host, _, err := net.SplitHostPort(n.MeshEndpoint)
	if err != nil {
		return ""
	}
	return host
}

// edgeAnswers has servers elsewhere look whether address answers for host over HTTPS with a valid
// certificate, as a visitor would. Only what every one of them that could be asked sees counts; this
// server's own look is taken when none can be.
func (s *Server) edgeAnswers(ctx context.Context, homeID uuid.UUID, address, host string) error {
	req := protocol.CheckEdgeRequest{Address: net.JoinHostPort(address, "443"), Host: host, Insecure: s.cfg.TLSMode == "internal"}
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return err
	}
	asked := false
	for _, n := range nodes {
		if n.ID == homeID || !s.hub.Online(n.ID) || !s.hub.hasFeature(n.ID, protocol.FeatureHome) {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := s.hub.RequestOK(cctx, n.ID, protocol.RequestCheckEdge, req, nil, nil)
		cancel()
		if errors.Is(err, ErrNodeOffline) {
			continue
		}
		if err != nil {
			return fmt.Errorf("seen from %s: %w", n.Name, err)
		}
		asked = true
	}
	if asked {
		return nil
	}
	if s.lookEdge != nil {
		return s.lookEdge(ctx, req)
	}
	return home.CheckEdge(ctx, req)
}
