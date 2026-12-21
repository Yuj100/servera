// Package streamguard keeps the edge's streams open across configuration reloads, and ends the
// ones whose access a reload took away (ADR 0096).
//
// Caddy reloads its whole configuration on every change of a route. The old reverse_proxy handlers
// then close the connections they upgraded (WebSockets), unless stream_close_delay holds them,
// which it does for every route alike. This module tells them apart: a handler, first on every
// route, registers each request under the route's access key while it runs, and an app ends every
// registered request whose key the configuration just started no longer has.
package streamguard

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"go.uber.org/zap"
)

func init() {
	caddy.RegisterModule(Guard{})
	caddy.RegisterModule(new(App))
}

// settle is how long a configuration runs before its app ends what it no longer has: one that
// fails to start is stopped within it, and ends nothing.
var settle = 2 * time.Second

// registry holds the requests running through guards, of every configuration loaded since the
// process started: a request outlives the configuration that let it in.
type registry struct {
	mu    sync.Mutex
	byKey map[string]map[*entry]struct{}
}

type entry struct{ cancel context.CancelFunc }

var running = &registry{byKey: map[string]map[*entry]struct{}{}}

func (r *registry) add(key string, cancel context.CancelFunc) *entry {
	e := &entry{cancel: cancel}
	r.mu.Lock()
	set := r.byKey[key]
	if set == nil {
		set = map[*entry]struct{}{}
		r.byKey[key] = set
	}
	set[e] = struct{}{}
	r.mu.Unlock()
	return e
}

func (r *registry) remove(key string, e *entry) {
	r.mu.Lock()
	if set := r.byKey[key]; set != nil {
		delete(set, e)
		if len(set) == 0 {
			delete(r.byKey, key)
		}
	}
	r.mu.Unlock()
}

// endAllBut ends every request whose key is not in keep, and says how many.
func (r *registry) endAllBut(keep map[string]struct{}) int {
	var ended []*entry
	r.mu.Lock()
	for key, set := range r.byKey {
		if _, ok := keep[key]; ok {
			continue
		}
		for e := range set {
			ended = append(ended, e)
		}
		delete(r.byKey, key)
	}
	r.mu.Unlock()
	for _, e := range ended {
		e.cancel()
	}
	return len(ended)
}

// count is how many requests run under key (for tests).
func (r *registry) count(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byKey[key])
}

// Guard registers each request under its route's access key while it runs.
type Guard struct {
	// Key is the route's access: its host, the service it reaches and the sign-in it asks for.
	// Requests under a key the next configuration no longer has are ended.
	Key string `json:"key"`
}

// CaddyModule returns the handler's module information.
func (Guard) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.servera_stream_guard", New: func() caddy.Module { return new(Guard) }}
}

// Provision tells this configuration's app the key it serves.
func (g *Guard) Provision(ctx caddy.Context) error {
	a, err := ctx.App("servera_streams")
	if err != nil {
		return err
	}
	a.(*App).serve(g.Key)
	return nil
}

func (g *Guard) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	ctx, cancel := context.WithCancel(r.Context())
	e := running.add(g.Key, cancel)
	defer func() {
		running.remove(g.Key, e)
		cancel()
	}()
	return next.ServeHTTP(w, r.WithContext(ctx))
}

// App ends, once its configuration runs, the requests whose key that configuration does not serve.
type App struct {
	mu      sync.Mutex
	keys    map[string]struct{}
	stopped bool
	ctx     caddy.Context
	logger  *zap.Logger
}

// CaddyModule returns the app's module information.
func (*App) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "servera_streams", New: func() caddy.Module { return new(App) }}
}

func (a *App) Provision(ctx caddy.Context) error {
	a.ctx, a.logger = ctx, ctx.Logger()
	a.mu.Lock()
	if a.keys == nil {
		a.keys = map[string]struct{}{}
	}
	a.mu.Unlock()
	return nil
}

func (a *App) serve(key string) {
	a.mu.Lock()
	if a.keys == nil {
		a.keys = map[string]struct{}{}
	}
	a.keys[key] = struct{}{}
	a.mu.Unlock()
}

// Start ends, after the configuration has settled, what it does not serve.
func (a *App) Start() error {
	a.mu.Lock()
	keep := make(map[string]struct{}, len(a.keys))
	for k := range a.keys {
		keep[k] = struct{}{}
	}
	a.mu.Unlock()
	wait := settle
	go func() {
		select {
		case <-time.After(wait):
		case <-a.ctx.Done():
			return // refused, or already replaced: the newer configuration decides
		}
		a.mu.Lock()
		stopped := a.stopped
		a.mu.Unlock()
		if stopped {
			return
		}
		if n := running.endAllBut(keep); n > 0 && a.logger != nil {
			a.logger.Info("ended requests whose route lost its access", zap.Int("count", n))
		}
	}()
	return nil
}

func (a *App) Stop() error {
	a.mu.Lock()
	a.stopped = true
	a.mu.Unlock()
	return nil
}

// Interface guards
var (
	_ caddy.App                   = (*App)(nil)
	_ caddy.Provisioner           = (*App)(nil)
	_ caddy.Provisioner           = (*Guard)(nil)
	_ caddyhttp.MiddlewareHandler = (*Guard)(nil)
)
