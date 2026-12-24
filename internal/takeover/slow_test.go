package takeover

import (
	"context"
	"errors"
	"math/rand"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// slowNet carries messages to acceptors in memory; each way takes oneWay, give or take jitter. A
// share of the packets is lost, which TCP makes up for by sending again after 1 s, 2 s, 4 s.
type slowNet struct {
	acc            map[string]*Acceptor
	oneWay, jitter time.Duration
	loss           float64
	mu             sync.Mutex
	rng            *rand.Rand
}

func (n *slowNet) way(ctx context.Context) error {
	n.mu.Lock()
	d := n.oneWay + time.Duration((n.rng.Float64()*2-1)*float64(n.jitter))
	for again := time.Second; n.rng.Float64() < n.loss; again *= 2 {
		d += again
	}
	n.mu.Unlock()
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// slowLink is one server's side of the net: its own voter answers at once, as HTTPTransport's.
type slowLink struct {
	*slowNet
	self string
}

func (n slowLink) Send(ctx context.Context, voter string, m Msg) (Msg, error) {
	if voter != n.self {
		if err := n.way(ctx); err != nil {
			return Msg{}, err
		}
	}
	r, ok := n.acc[voter].Handle(m)
	if !ok {
		return Msg{}, errors.New("cannot answer")
	}
	if voter == n.self {
		return r, nil
	}
	return r, n.way(ctx)
}

// Two proposers, the database's agent and the control plane, read the register as often as they do
// on servers. Whatever the round trip, the agent hears a majority well within FenceAfter: before,
// an operation started over every 800 ms and none ended once a round trip took 400.
func TestRegisterOnSlowLinks(t *testing.T) {
	for _, c := range []struct {
		name           string
		oneWay, jitter time.Duration
		loss           float64
	}{
		{"35 ms", 18 * time.Millisecond, 0, 0},
		{"420 ms", 210 * time.Millisecond, 0, 0},
		{"600 ms, uneven", 300 * time.Millisecond, 100 * time.Millisecond, 0},
		{"300 ms, 15% lost", 150 * time.Millisecond, 50 * time.Millisecond, 0.15},
		{"600 ms, 15% lost", 300 * time.Millisecond, 100 * time.Millisecond, 0.15},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				voters := []string{"a", "b", "w"}
				n := &slowNet{acc: map[string]*Acceptor{}, oneWay: c.oneWay, jitter: c.jitter, loss: c.loss, rng: rand.New(rand.NewSource(1))}
				for _, v := range voters {
					n.acc[v] = &Acceptor{Name: v, Store: NewMemStore()}
				}
				agent := &Client{Key: "k", Name: "a#1", Voters: voters, Transport: slowLink{n, "a"}}
				cp := &Client{Key: "k", Name: "cp#1", Voters: voters, Transport: slowLink{n, "w"}, Yields: true}
				ctx, stop := context.WithCancel(context.Background())
				defer stop()
				for tries := 1; ; tries++ {
					if _, err := cp.Do(ctx, Init("a", Sync)); err == nil {
						break
					} else if tries == 10 {
						t.Fatal("ten changes in a row did not get through: ", err)
					}
				}
				var wg sync.WaitGroup
				var longest [2]time.Duration
				for i, cl := range []*Client{agent, cp} {
					wg.Go(func() {
						last := time.Now()
						for ctx.Err() == nil {
							if res, err := cl.Do(ctx, Read()); err == nil && res.Has {
								longest[i] = max(longest[i], time.Since(last))
								last = time.Now()
							}
							time.Sleep(2 * time.Second)
						}
					})
				}
				time.Sleep(30 * time.Minute)
				stop()
				wg.Wait()
				time.Sleep(time.Minute) // what was still under way
				t.Logf("longest without a majority: the agent %v, the control plane %v", longest[0], longest[1])
				if longest[0] == 0 || longest[0] >= DefaultGuardConfig.FenceAfter {
					t.Errorf("the agent heard no majority for %v: it would have stopped the database", longest[0])
				}
			})
		})
	}
}

// Asked again, a voter's first answer still counts, and one that answered is left alone.
func TestResendKeepsTheBallot(t *testing.T) {
	p := &Proposer{Name: "p", Voters: []string{"a", "b", "w"}}
	first := p.Start("k", Init("a", Alone))
	again := p.Resend()
	if len(again) != 3 || again[0].Ballot != first[0].Ballot || again[0].Op != first[0].Op {
		t.Fatalf("%+v", again)
	}
	answer := func(m Msg, k Kind) Msg { return Msg{From: m.To, Kind: k, Key: m.Key, Op: m.Op, Ballot: m.Ballot} }
	p.Handle(answer(first[0], KindPromise))
	if again = p.Resend(); len(again) != 2 || again[0].To != "b" {
		t.Fatalf("asked %+v", again)
	}
	accepts, _ := p.Handle(answer(first[1], KindPromise))
	if len(accepts) != 3 {
		t.Fatalf("accepts %+v", accepts)
	}
	p.Handle(answer(accepts[2], KindAccepted))
	if again = p.Resend(); len(again) != 2 || again[0] != accepts[0] || again[1] != accepts[1] {
		t.Fatalf("asked %+v, want the same accepts", again)
	}
	p.Handle(Msg{From: "a", Kind: KindNack, Key: "k", Op: accepts[0].Op, Ballot: accepts[0].Ballot, AcceptedBallot: Ballot{N: 9, Node: "q"}})
	if again = p.Resend(); again != nil {
		t.Fatalf("outbid, yet asked again at the old ballot: %+v", again)
	}
	if next := p.Retry(); !accepts[0].Ballot.Less(next[0].Ballot) || next[0].Ballot.N != 10 {
		t.Fatalf("%+v", next[0])
	}
}
