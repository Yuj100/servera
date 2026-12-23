package home

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Forward passes connections on without looking into them, so WebSockets, streams, signed requests
// and the visitor's address stay as they are.
type Forward struct {
	// Dial opens the way on.
	Dial func(ctx context.Context) (net.Conn, error)
	// Allow, when set, is where connections may come from.
	Allow netip.Prefix
	// Away answers a request while nobody is there to pass it on to.
	Away http.Handler
	Log  *slog.Logger
}

// maxForwarded connections at once. Every agent, open dashboard, log stream and transfer holds one.
const maxForwarded = 4096

// DialTo dials an address on the mesh, or a socket when it starts with a slash.
func DialTo(address string) func(context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context) (net.Conn, error) {
		if address == "" {
			return nil, errors.New("the new home's address is not known")
		}
		if address[0] == '/' {
			return d.DialContext(ctx, "unix", address)
		}
		return d.DialContext(ctx, "tcp", address)
	}
}

// Serve passes on what ln accepts until ctx ends; then it closes everything it carries.
func (f *Forward) Serve(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	slots := make(chan struct{}, maxForwarded)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if f.Allow.IsValid() {
			ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
			if err != nil || !f.Allow.Contains(ap.Addr().Unmap()) {
				c.Close()
				continue
			}
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			f.join(ctx, c)
		}()
	}
}

func (f *Forward) join(ctx context.Context, c net.Conn) {
	defer c.Close()
	on, err := f.Dial(ctx)
	if err != nil {
		if f.Away != nil {
			answerOnce(c, f.Away)
		}
		return
	}
	defer on.Close()
	stop := context.AfterFunc(ctx, func() { c.Close(); on.Close() })
	defer stop()
	var wg sync.WaitGroup
	pass := func(to, from net.Conn) {
		defer wg.Done()
		if _, err := io.Copy(to, from); err != nil {
			// One side is gone: the other must not wait for it for ever.
			to.Close()
			from.Close()
			return
		}
		if w, ok := to.(interface{ CloseWrite() error }); ok {
			_ = w.CloseWrite()
		}
	}
	wg.Add(2)
	go pass(on, c)
	go pass(c, on)
	wg.Wait()
}

// answerOnce answers one HTTP request on a connection and closes it.
func answerOnce(c net.Conn, h http.Handler) {
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r, err := http.ReadRequest(bufio.NewReader(c))
	if err != nil {
		return
	}
	w := &onceWriter{header: http.Header{}}
	h.ServeHTTP(w, r)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.header.Set("Connection", "close")
	w.header.Set("Content-Length", fmt.Sprint(len(w.body)))
	bw := bufio.NewWriter(c)
	fmt.Fprintf(bw, "HTTP/1.1 %d %s\r\n", w.status, http.StatusText(w.status))
	_ = w.header.Write(bw)
	_, _ = bw.WriteString("\r\n")
	if r.Method != http.MethodHead {
		_, _ = bw.Write(w.body)
	}
	_ = bw.Flush()
	if t, ok := c.(*net.TCPConn); ok {
		// What the visitor still sends is read, or the answer could be lost with a reset.
		_ = t.CloseWrite()
		_, _ = io.Copy(io.Discard, io.LimitReader(c, 1<<20))
	}
}

type onceWriter struct {
	header http.Header
	status int
	body   []byte
}

func (w *onceWriter) Header() http.Header { return w.header }
func (w *onceWriter) WriteHeader(s int) {
	if w.status == 0 {
		w.status = s
	}
}
func (w *onceWriter) Write(b []byte) (int, error) { w.body = append(w.body, b...); return len(b), nil }
