package agent

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// A service with an address is live only once its port answers (waitHealthy). One that gets its address
// later was healthy as soon as it kept running: every visit then fails, and nothing says why. So the port
// of a healthy workload that gets requests is tried again now and then, and the status says when nothing
// is there, with the ports that are.

const (
	portEvery = 20 * time.Second
	// silentEvery is how soon it is tried again while nothing answers: what mends it shows at once.
	silentEvery = 5 * time.Second
	// listeningMost is how many ports are told: more is no answer to "which one".
	listeningMost = 5
)

type portState struct {
	port      int // the port requests go to; 0 when none do
	tried     time.Time
	silent    bool
	listening []int
}

// set takes over which port a workload answers on. A new one is tried at the next status.
func (p *portState) set(w protocol.Workload) {
	port := 0
	if w.WaitForPort {
		port = w.Port
	}
	if port != p.port {
		*p = portState{port: port}
	}
}

// silentPort is the port requests go to while nothing accepts them there, and the ports it listens on.
func (r *Runtime) silentPort(ctx context.Context, name string) (int, []int) {
	r.mu.Lock()
	h := r.health[name]
	if h == nil || h.port.port == 0 {
		r.mu.Unlock()
		return 0, nil
	}
	p := h.port
	r.mu.Unlock()
	every := portEvery
	if p.silent {
		every = silentEvery
	}
	if time.Since(p.tried) >= every {
		p.tried = time.Now()
		p.silent, p.listening = !accepts(ctx, name, p.port), nil
		if p.silent {
			p.listening = r.listening(ctx, name)
		}
		r.mu.Lock()
		if cur := r.health[name]; cur == h && h.port.port == p.port {
			h.port = p
		}
		r.mu.Unlock()
	}
	if !p.silent {
		return 0, nil
	}
	return p.port, p.listening
}

func accepts(ctx context.Context, host string, port int) bool {
	dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(dctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return ctx.Err() != nil // the agent stops: nothing was learned
	}
	conn.Close()
	return true
}

// elsewhere adds to a port that nothing answers on where the workload listens instead.
func (r *Runtime) elsewhere(ctx context.Context, w protocol.Workload, err error) error {
	if !errors.Is(err, errSilent) {
		return err
	}
	ports := r.listening(ctx, w.Name)
	if len(ports) == 0 {
		return err
	}
	names := make([]string, len(ports))
	for i, p := range ports {
		names[i] = strconv.Itoa(p)
	}
	return fmt.Errorf("%w; it listens on %s", err, strings.Join(names, ", "))
}

// errSilent: nothing accepts connections where requests go.
var errSilent = errors.New("is not accepting connections")

// listening reads a container's own table of sockets. An image without cat tells nothing.
func (r *Runtime) listening(ctx context.Context, name string) []int {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	// A container without IPv6 has no second table: what there is of the first one counts.
	if _, err := r.execIn(cctx, name, []string{"cat", "/proc/net/tcp", "/proc/net/tcp6"}, nil, &limitedWriter{w: &out, n: 1 << 18}, &limitedWriter{w: &bytes.Buffer{}}); err != nil {
		return nil
	}
	return listeningPorts(out.String())
}

// listeningPorts are the ports in /proc/net/tcp that others can reach, lowest first. What listens for
// its own container alone (127.0.0.1, ::1) is left out: a request never gets there.
func listeningPorts(table string) []int {
	const listen = "0A"
	var out []int
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != listen {
			continue
		}
		addr, hexPort, ok := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(hexPort, 16, 16)
		if !ok || err != nil || port == 0 || ownAddress(addr) || slices.Contains(out, int(port)) {
			continue
		}
		out = append(out, int(port))
	}
	slices.Sort(out)
	return out[:min(len(out), listeningMost)]
}

// ownAddress says whether an address of the table is the loopback one. It is written in words of four
// bytes, each with its last byte first.
func ownAddress(s string) bool {
	b, err := hex.DecodeString(s)
	if err != nil || len(b)%4 != 0 {
		return false
	}
	for i := 0; i < len(b); i += 4 {
		slices.Reverse(b[i : i+4])
	}
	return net.IP(b).IsLoopback()
}
