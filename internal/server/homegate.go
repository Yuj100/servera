package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/servera-build/servera/internal/db"
	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/secretbox"
)

// Gate decides what this control plane is before it touches the database (ADR 0115): the home, a home
// that is being moved away, a new home that waits for its turn, or a former home. It returns when the
// control plane is the home and may run. The lock it returns is held until the process ends.
type Gate struct {
	DataDir string
	// Listen are the addresses the control plane answers at: the dashboard's and the storage gateway's.
	Listen []string
	// Ready tries what the first start as the home needs: the database, a secret, its own server.
	Ready func(ctx context.Context) error
	Log   *slog.Logger
}

const gateLook = 250 * time.Millisecond

// Pass returns the running control plane's lock, or an error with ctx ended.
func (g *Gate) Pass(ctx context.Context) (*os.File, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, there, err := home.Read[home.Waiting](g.DataDir, home.WaitingFile); err != nil {
			return nil, err
		} else if there {
			if err := g.wait(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if r, there, err := home.Read[home.Retired](g.DataDir, home.RetiredFile); err != nil {
			return nil, err
		} else if there {
			g.Log.Info("Servera runs on another server now; this copy does nothing by itself", "to", r.To, "term", r.Term, "found", r.Found,
				"to make this copy the home", "servera-server home take")
			if err := g.retired(ctx, r); err != nil {
				return nil, err
			}
			continue
		}
		lock, err := home.Run(g.DataDir)
		if err == nil {
			// A mark written between the look above and the lock.
			if _, there, _ := home.Read[home.Retired](g.DataDir, home.RetiredFile); there {
				lock.Close()
				continue
			}
			return lock, nil
		}
		if !errors.Is(err, home.ErrHeld) {
			return nil, err
		}
		g.Log.Info("Servera is moving to another server; this control plane waits")
		if err := g.moving(ctx); err != nil {
			return nil, err
		}
	}
}

// serve answers on every address until done says so.
func (g *Gate) serve(ctx context.Context, f *home.Forward, done func() bool) error {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var lns []net.Listener
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	for _, a := range g.Listen {
		if a == "" {
			continue
		}
		ln, err := net.Listen("tcp", a)
		if err != nil {
			return err
		}
		lns = append(lns, ln)
	}
	ln, err := listenDoor(g.DataDir)
	if err != nil {
		return err
	}
	lns = append(lns, ln)
	ended := make(chan struct{}, len(lns))
	for _, ln := range lns {
		go func() {
			if err := f.Serve(sctx, ln); err != nil {
				g.Log.Error("answer while Servera is elsewhere", "err", err)
			}
			ended <- struct{}{}
		}()
	}
	t := time.NewTicker(gateLook)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-t.C:
			if !done() {
				continue
			}
		}
		cancel()
		for range lns {
			<-ended // the addresses are free again for the control plane
		}
		return ctx.Err()
	}
}

func nobody(context.Context) (net.Conn, error) { return nil, errors.New("Servera has stepped aside") }

func (g *Gate) moving(ctx context.Context) error {
	now := func() home.Progress {
		p, _, _ := home.Read[home.Progress](g.DataDir, home.ProgressFile)
		return p
	}
	return g.serve(ctx, &home.Forward{Dial: nobody, Away: home.Away(now), Log: g.Log}, func() bool {
		lock, err := home.Run(g.DataDir)
		if err != nil {
			return !errors.Is(err, home.ErrHeld)
		}
		lock.Close()
		return true
	})
}

func (g *Gate) retired(ctx context.Context, r home.Retired) error {
	now := func() home.Progress { return home.Progress{To: r.To, Step: "start", Since: r.At} }
	return g.serve(ctx, &home.Forward{Dial: home.DialTo(r.Address), Away: home.Away(now), Log: g.Log}, func() bool {
		cur, there, err := home.Read[home.Retired](g.DataDir, home.RetiredFile)
		return err == nil && (!there || cur.Address != r.Address)
	})
}

// wait stands ready as the new home. What it answers at /healthz tells the receiver whether the first
// start will succeed; nothing else is answered.
func (g *Gate) wait(ctx context.Context) error {
	type state struct {
		Status string `json:"status"`
		Ready  bool   `json:"ready"`
		Error  string `json:"error,omitempty"`
	}
	var st atomic.Pointer[state]
	st.Store(&state{Status: "waiting"})
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for wctx.Err() == nil {
			err := g.Ready(wctx)
			if err == nil {
				st.Store(&state{Status: "waiting", Ready: true})
				return
			}
			st.Store(&state{Status: "waiting", Error: err.Error()})
			select {
			case <-wctx.Done():
			case <-time.After(time.Second):
			}
		}
	}()
	answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(st.Load())
	})
	return g.serve(ctx, &home.Forward{Dial: nobody, Away: answer, Log: g.Log}, func() bool {
		_, there, err := home.Read[home.Waiting](g.DataDir, home.WaitingFile)
		return err == nil && !there
	})
}

// listenDoor opens the home's door inside the data directory. servera-home-door runs as the same user.
func listenDoor(dataDir string) (net.Listener, error) {
	path := filepath.Join(dataDir, home.DoorSocket)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	// The next control plane has made its own by the time this one is done: it stays.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	return ln, nil
}

// MeshRange are the servers' own addresses on the mesh. A container of an environment, on any server,
// keeps its own address and is not among them.
var meshRange = netip.MustParsePrefix("10.127.0.0/16")

// RunDoor is servera-home-door: on the host's network, it listens on this server's mesh address and
// passes connections from the installation's other servers to the control plane's socket.
func RunDoor(ctx context.Context, dataDir string, log *slog.Logger) error {
	f := &home.Forward{Dial: home.DialTo(filepath.Join(dataDir, home.DoorSocket)), Allow: meshRange, Log: log}
	said := false
	for ctx.Err() == nil {
		addr, ok := meshAddress()
		if !ok {
			if !said {
				log.Info("the home's door waits for the mesh")
				said = true
			}
			sleepCtx(ctx, time.Second)
			continue
		}
		ln, err := net.Listen("tcp", netip.AddrPortFrom(addr, protocol.HomeDoorPort).String())
		if err != nil {
			log.Warn("the home's door", "err", err)
			sleepCtx(ctx, 2*time.Second)
			continue
		}
		log.Info("the home's door is open to this installation's servers", "at", ln.Addr().String())
		// The address goes when the mesh is set up anew under another one.
		lctx, cancel := context.WithCancel(ctx)
		go func() {
			for lctx.Err() == nil {
				if now, ok := meshAddress(); ok && now != addr {
					cancel()
				}
				sleepCtx(lctx, 5*time.Second)
			}
		}()
		err = f.Serve(lctx, ln)
		cancel()
		if err != nil {
			log.Warn("the home's door", "err", err)
			sleepCtx(ctx, time.Second)
		}
	}
	return nil
}

// meshAddress is this host's address on the mesh.
func meshAddress() (netip.Addr, bool) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Addr{}, false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok && meshRange.Contains(ip.Unmap()) {
				return ip.Unmap(), true
			}
		}
	}
	return netip.Addr{}, false
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// ReadyAsHome tries what the first start as the home needs, and changes nothing: the database is
// there and as new as this version, its secrets open with this key, and this server is in it.
func ReadyAsHome(ctx context.Context, dbURL string, box *secretbox.Box, nodeName string) error {
	pool, err := db.Open(ctx, dbURL, 5*time.Second)
	if err != nil {
		return err
	}
	defer pool.Close()
	st := NewStore(pool, box)
	var sealed []byte
	if err := st.GetSetting(ctx, settingHomeProbe, &sealed); err != nil {
		return fmt.Errorf("read the database: %w", err)
	}
	if _, err := box.Open(sealed, []byte(settingHomeProbe)); err != nil {
		return errors.New("the secret key does not open this database's secrets")
	}
	if nodeName != "" {
		if _, err := st.NodeByName(ctx, nodeName); err != nil {
			return fmt.Errorf("this server is not in the database as %q: %w", nodeName, err)
		}
	}
	return nil
}

// settingHomeProbe is a value sealed before the move, for the new home to open.
const settingHomeProbe = "homeProbe"
