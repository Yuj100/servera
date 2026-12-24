package takeover

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"
)

// Transport carries a message to a voter's acceptor and brings its answer back.
type Transport interface {
	Send(ctx context.Context, voter string, m Msg) (Msg, error)
}

// ErrNoMajority: no majority of the voters answered in time; the change may or may not have
// applied, and the next read tells.
var ErrNoMajority = errors.New("no majority of the voters answered in time")

// Client runs changes on one register over a transport, one at a time. Name must be an
// Incarnation: unique to this run of the process.
type Client struct {
	Key       string
	Name      string
	Voters    []string
	Transport Transport
	// Timeout bounds one change (default 8 s: less than a guard's FenceAfter). Voters that have not
	// answered are asked again every ResendAfter (default 800 ms).
	Timeout     time.Duration
	ResendAfter time.Duration
	// Yields: outbid, this client waits until the other one is through. The control plane's does,
	// whose reads can wait; the agent's has to hear a majority in time to keep its database running.
	Yields bool

	mu sync.Mutex
	p  *Proposer
}

// Do runs a change and returns the register's value after it.
func (c *Client) Do(ctx context.Context, change Change) (Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.p == nil {
		c.p = &Proposer{Name: c.Name, Voters: c.Voters}
	}
	timeout, resend := c.Timeout, c.ResendAfter
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	if resend <= 0 {
		resend = 800 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	replies := make(chan Msg, 4*len(c.Voters))
	send := func(msgs []Msg) {
		for _, m := range msgs {
			go func(m Msg) {
				// Not cut off when a majority has answered: that would close the connection to a
				// slower voter, which then needs a new one, and more time, for every message.
				sctx, done := context.WithTimeout(context.WithoutCancel(ctx), timeout)
				defer done()
				r, err := c.Transport.Send(sctx, m.To, m)
				if err != nil {
					return
				}
				select {
				case replies <- r:
				case <-ctx.Done():
				}
			}(m)
		}
	}
	p, outbid := c.p, false
	asked := time.Now()
	send(p.Start(c.Key, change))
	next := time.NewTimer(resend)
	defer next.Stop()
	for {
		select {
		case r := <-replies:
			out, res := p.Handle(r)
			if res != nil {
				return *res, nil
			}
			send(out)
			if p.Refused() && !outbid {
				// Outbid: again with a higher ballot, after a random wait so that two proposers do
				// not keep outbidding each other. How long the other one needs to finish is
				// measured by how long this refusal took.
				outbid = true
				took := min(max(time.Since(asked), 30*time.Millisecond), time.Second)
				wait := 5*time.Millisecond + rand.N(took)
				if c.Yields {
					wait = 2*took + rand.N(2*took)
				}
				next.Reset(wait)
			}
		case <-next.C:
			if outbid {
				outbid, asked = false, time.Now()
				send(p.Retry())
			} else {
				send(p.Resend())
			}
			next.Reset(resend)
		case <-ctx.Done():
			p.Abandon()
			return Result{}, ErrNoMajority
		}
	}
}

// Heartbeats is a voter's record of when it last heard each register's primary, on this process's
// monotonic clock, by register and sending node: after a takeover the old primary may still send
// some, and they must not keep the new one's lease alive.
type Heartbeats struct {
	mu      sync.Mutex
	started time.Time
	heard   map[[2]string]time.Time
}

// NewHeartbeats starts a record.
func NewHeartbeats() *Heartbeats {
	return &Heartbeats{started: time.Now(), heard: map[[2]string]time.Time{}}
}

// Heard records a heartbeat for key from the node from.
func (h *Heartbeats) Heard(key, from string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.heard[[2]string{key, from}] = time.Now()
}

// Age is how long since this voter heard node from as the primary of key. A voter that has not
// heard it since it started counts from its start: a voter that just restarted must not make a
// healthy primary look lost (it could only cause a needless takeover, never an unsafe one).
func (h *Heartbeats) Age(key, from string) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	at, ok := h.heard[[2]string{key, from}]
	if !ok {
		return time.Since(h.started)
	}
	return time.Since(at)
}

// Forget drops what was heard for key.
func (h *Heartbeats) Forget(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k := range h.heard {
		if k[0] == key {
			delete(h.heard, k)
		}
	}
}
