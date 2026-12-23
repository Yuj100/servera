package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/wire"
)

// How the agent reaches its control plane and knows it (ADR 0117). The agent is in every
// environment's network, so a name it dials may be answered by a container of a service: the address
// of a container is asked of Docker, and any other name may not lead into an environment. Then the
// control plane proves that it knows this node before the agent sends its token or obeys.

// onSystemNetwork gives a host:port of one of Servera's own containers the form Docker's DNS looks up
// on Servera's own network alone. Others stay as they are.
func onSystemNetwork(hostport string) string {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || !model.OwnContainer(host) {
		return hostport
	}
	return net.JoinHostPort(host+"."+systemNetwork, port)
}

// controlPlaneDialer dials what a plain http:// or ws:// address names.
type controlPlaneDialer struct {
	docker *client.Client
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	dial   func(ctx context.Context, network, addr string) (net.Conn, error)
}

func newControlPlaneDialer(docker *client.Client) *controlPlaneDialer {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return &controlPlaneDialer{docker: docker, dial: d.DialContext,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}}
}

func (d *controlPlaneDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return d.dial(ctx, network, addr)
	}
	addrs, err := d.resolve(ctx, strings.ToLower(host))
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		var conn net.Conn
		if conn, err = d.dial(ctx, network, net.JoinHostPort(a.Unmap().String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

func (d *controlPlaneDialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	name := strings.TrimSuffix(host, "."+systemNetwork)
	if !strings.Contains(name, ".") {
		// Docker takes the start of an id for a name too.
		insp, err := d.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
		found := err == nil && insp.Container.Name == "/"+name
		if found && insp.Container.NetworkSettings != nil {
			if n := insp.Container.NetworkSettings.Networks[systemNetwork]; n != nil && n.IPAddress.IsValid() {
				return []netip.Addr{n.IPAddress}, nil
			}
		}
		if model.OwnContainer(name) {
			switch {
			case found:
				return nil, fmt.Errorf("the container %s has no address on %s: it is not running", name, systemNetwork)
			case err == nil:
				return nil, fmt.Errorf("no container is called %s on this server", name)
			}
			return nil, fmt.Errorf("find the container %s: %w", name, err)
		}
	}
	addrs, err := d.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	// After the lookup: a network made since cannot have answered it.
	nets, err := d.docker.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, fmt.Errorf("check where %s leads: %w", host, err)
	}
	for _, n := range nets.Items {
		if !strings.HasPrefix(n.Name, "servera-env-") {
			continue
		}
		for _, c := range n.IPAM.Config {
			for _, a := range addrs {
				if c.Subnet.Contains(a.Unmap()) {
					return nil, fmt.Errorf("%s leads to a service on this server (%s), not to the control plane: a service has that name", host, a.Unmap())
				}
			}
		}
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%s has no address", host)
	}
	return addrs, nil
}

// controlPlaneTransport dials plain addresses through the dialer. Over TLS the certificate says who
// answers.
type controlPlaneTransport struct{ plain, tls http.RoundTripper }

func (t controlPlaneTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return t.tls.RoundTrip(r)
	}
	return t.plain.RoundTrip(r)
}

func newControlPlaneClient(docker *client.Client) *http.Client {
	plain := http.DefaultTransport.(*http.Transport).Clone()
	plain.DialContext = newControlPlaneDialer(docker).DialContext
	plain.Proxy = func(r *http.Request) (*url.URL, error) {
		if model.OwnContainer(r.URL.Hostname()) {
			return nil, nil
		}
		return http.ProxyFromEnvironment(r)
	}
	return &http.Client{Transport: controlPlaneTransport{plain, http.DefaultTransport}}
}

// provenFile remembers that this node's control plane has proven itself once: from then on an answer
// that cannot is somebody else's, not an older version's.
const provenFile = "control-plane.json"

type provenRecord struct {
	// Token is a hash of the node's key: with another token, it is another installation's record.
	Token string `json:"token"`
	// At is when it proved itself; zero when it has not.
	At time.Time `json:"at,omitzero"`
	// Shown: the token went in the clear to one that had not. Who has the token can give the proof, so
	// with this token a proof says nothing any more.
	Shown bool `json:"shown,omitempty"`
}

// controlPlane is what the agent knows of its control plane.
type controlPlane struct {
	key    []byte // wire.NodeKey of the token
	token  string
	http   *http.Client
	file   string
	log    *slog.Logger
	fileMu sync.Mutex
	proven atomic.Bool
	shown  atomic.Bool
	// sealed: the control plane last connected to knows the handshake, and so wire.DownloadToken.
	sealed atomic.Bool
}

func newControlPlane(docker *client.Client, dataDir, token string, log *slog.Logger) *controlPlane {
	c := &controlPlane{key: wire.NodeKey(token), token: token, http: newControlPlaneClient(docker), file: filepath.Join(dataDir, provenFile), log: log}
	b, err := os.ReadFile(c.file)
	var rec provenRecord
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil || json.Unmarshal(b, &rec) != nil:
		log.Warn("the record of the control plane's proof is not readable: it has to prove itself", "file", c.file, "err", err)
		c.proven.Store(true)
	case rec.Token == c.mark():
		c.proven.Store(!rec.At.IsZero())
		c.shown.Store(rec.Shown)
	}
	c.sealed.Store(c.proven.Load())
	return c
}

func (c *controlPlane) mark() string {
	h := sha256.Sum256(c.key)
	return hex.EncodeToString(h[:])
}

func (c *controlPlane) prove() {
	if c.proven.Swap(true) {
		return
	}
	if err := c.save(); err != nil {
		c.log.Warn("remember that the control plane proved itself", "err", err)
	}
}

func (c *controlPlane) save() error {
	c.fileMu.Lock()
	defer c.fileMu.Unlock()
	rec := provenRecord{Token: c.mark(), Shown: c.shown.Load()}
	if c.proven.Load() {
		rec.At = time.Now().UTC()
	}
	return writeJSONSynced(c.file, rec)
}

// bearer is what a download shows: the token only to a control plane that knows nothing else.
func (c *controlPlane) bearer() string {
	if c.sealed.Load() {
		return wire.DownloadToken(c.key)
	}
	return c.token
}

// errOldControlPlane: it does not know the handshake, as releases up to v0.1.0-rc.45.
var errOldControlPlane = errors.New("the control plane does not know the handshake")

// dial connects to the control plane at url and has it prove itself. Nothing of the token is sent.
func (c *controlPlane) dial(ctx context.Context, url string) (*wire.Conn, error) {
	h, err := wire.NewHandshake(c.key)
	if err != nil {
		return nil, err
	}
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: c.http,
		HTTPHeader: http.Header{wire.HandshakeHeader: []string{h.Offer()}}})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			if resp.Header.Get(wire.HandshakeHeader) != "" {
				return nil, errors.New("the control plane does not know this server's token")
			}
			return nil, errOldControlPlane
		}
		return nil, err
	}
	keys, err := h.Accept(resp.Header.Get(wire.HandshakeHeader))
	if err != nil {
		_ = ws.CloseNow()
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	c.prove()
	return wire.NewSealed(ws, keys), nil
}

// connect is dial, and for a control plane of an earlier release the connection it knows. better: the
// agent also knows an address that says itself who answers.
func (c *controlPlane) connect(ctx context.Context, url string, better bool) (*wire.Conn, error) {
	conn, err := c.dial(ctx, url)
	if !errors.Is(err, errOldControlPlane) {
		return conn, err
	}
	if better && !vouched(url) {
		// Cutting that address off would otherwise be enough to be taken for the control plane here.
		return nil, fmt.Errorf("%s: %w, and this server has an address that says who answers", url, wire.ErrUnproven)
	}
	if err := c.trustOld(url); err != nil {
		return nil, err
	}
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: c.http,
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + c.token}}})
	if err != nil {
		return nil, err
	}
	return wire.New(ws), nil
}

// trustOld says whether the token may go to a control plane that cannot prove itself: one whose address
// says who it is, or one this server has not seen do it. That it goes to the second is remembered first.
func (c *controlPlane) trustOld(url string) error {
	if vouched(url) {
		return nil
	}
	if !c.proven.Load() {
		if c.shown.Swap(true) {
			return nil
		}
		if err := c.save(); err != nil {
			c.shown.Store(false)
			return fmt.Errorf("remember where this server's token goes: %w", err)
		}
		return nil
	}
	return fmt.Errorf("%s: %w, and it did before. If Servera was put back to v0.1.0-rc.45 or earlier by hand, remove %s on this server and restart its agent", url, wire.ErrUnproven, c.file)
}

// vouched reports whether an address itself says who answers: by its certificate, as another server in
// the private network, where WireGuard knows each by its key, or as one of Servera's own containers,
// which the dialer finds through Docker.
func vouched(addr string) bool {
	u, err := url.Parse(addr)
	if err != nil {
		return false
	}
	if u.Scheme == "wss" || u.Scheme == "https" || model.OwnContainer(strings.TrimSuffix(u.Hostname(), "."+systemNetwork)) {
		return true
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return err == nil && netip.MustParsePrefix(MeshRange).Contains(ip)
}

// longestWait is short for a control plane in a container beside this agent: asking again costs nothing,
// and after an update every second it waits is one in which nothing can be deployed.
func longestWait(addr string) time.Duration {
	if u, err := url.Parse(addr); err == nil && model.OwnContainer(u.Hostname()) {
		return 2 * time.Second
	}
	return 30 * time.Second
}
