package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The addresses of an installation that moved away from a computer (ADR 0115, section 6). Its way in
// stays on that computer, whose edge passes everything on, until the new home answers by itself. Then
// the free name is pointed at the new home, or its tunnel gets its connector there.

// HomeAddress says how far the installation's address is on its way to the home.
type HomeAddress struct {
	// Through is the server visitors still come in through.
	Through   string    `json:"through"`
	ThroughID uuid.UUID `json:"throughId"`
	// Step: certificate (the home is getting ready to answer), pointed (the name leads to the home,
	// the old way in stays open for those who have the old answer), tunnel (its connector moves).
	Step string `json:"step" enum:"certificate,pointed,tunnel"`
	// Problem is what keeps it there; it is tried again every minute.
	Problem string `json:"problem,omitempty"`
}

const errAddressMoves = "the installation's address is moving to the server Servera runs on now: try again when that is done"

// How long the old way in stays after the free name was pointed: names services tell its records for a
// minute, and some resolvers keep them longer.
const (
	oldAnswerKept        = 5 * time.Minute
	oldAnswerKeptPrivate = 90 * time.Second // nobody outside ever had one
)

// addressMoves: visitors still come in through the server that was the home.
func (s *Server) addressMoves() bool {
	d := s.doorNow.Load()
	return d != nil && d.Node != nil && s.door() != doorAddress
}

// tunnelEndsAt: visitors come in through a tunnel, and it ends at this server: the home, or the one that
// was it until the address follows.
func (s *Server) tunnelEndsAt(node uuid.UUID, home bool) bool {
	if !s.tunnelEnabled() {
		return false
	}
	if d := s.doorNow.Load(); d != nil && d.Node != nil {
		return *d.Node == node
	}
	return home
}

// addressThrough is the server visitors still come in through while the address is on its way: the
// installation would lose its address with it. nil when the address does not need that server. A tunnel
// does not need one that is off: its connector starts at the home without it.
func (s *Server) addressThrough(ctx context.Context) (*uuid.UUID, error) {
	if s.addressMoves() {
		if d := s.doorNow.Load(); !s.ownTunnel() || s.hub.Online(*d.Node) {
			return d.Node, nil
		}
		return nil, nil
	}
	from, err := s.freeNameAt(ctx)
	if err != nil || from == nil {
		return nil, err
	}
	return &from.ID, nil
}

func (s *Server) homeAddress(ctx context.Context) *HomeAddress {
	if !s.addressMoves() {
		s.freeNames.mu.Lock()
		waits := s.freeNames.waits
		s.freeNames.mu.Unlock()
		if from, err := s.freeNameAt(ctx); waits != nil && err == nil && from != nil {
			return &HomeAddress{Through: from.Name, ThroughID: from.ID, Step: "certificate", Problem: *waits}
		}
		return nil
	}
	d := s.doorNow.Load()
	n, err := s.store.GetNode(ctx, *d.Node)
	if err != nil {
		return nil
	}
	a := &HomeAddress{Through: n.Name, ThroughID: n.ID, Step: "certificate"}
	switch {
	case s.ownTunnel():
		a.Step = "tunnel"
	case d.PointedAt != nil:
		a.Step = "pointed"
	}
	if p := s.addressProblem.Load(); p != nil {
		a.Problem = *p
	}
	return a
}

// ownTunnel: published through a tunnel at a domain of the owner's.
func (s *Server) ownTunnel() bool { return s.tunnelEnabled() && !s.freeDoor() }

func (s *Server) runHomeAddress(ctx context.Context) {
	failed := 0 // in a row
	for {
		wait := 15 * time.Second
		if s.addressMoves() && !s.homeMoving(ctx) {
			err := s.moveAddress(ctx)
			wait = 5 * time.Second
			said := ""
			if err == nil {
				failed = 0
			} else {
				failed++
				wait = addressRetry(failed)
				if failed > addressQuietTries {
					said = err.Error()
				}
			}
			if was := s.addressProblem.Swap(&said); said != "" && (was == nil || *was != said) {
				s.log.Warn("the installation's address cannot move to its new home yet", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// addressQuietTries is how often it may fail before that is called a problem: a certificate takes from
// seconds to a minute or two to arrive, and nothing is wrong meanwhile.
const addressQuietTries = 8

func addressRetry(failed int) time.Duration {
	if failed <= addressQuietTries {
		return 15 * time.Second
	}
	return time.Minute
}

// moveAddress does the next thing; each is kept before the one after it, and can be asked again.
func (s *Server) moveAddress(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if !s.addressMoves() {
		return nil
	}
	here, err := s.homeNode(ctx)
	if err != nil {
		return err
	}
	if s.isDoorNode(ctx, here.ID) && s.doorNow.Load().Both == nil {
		d := *s.doorNow.Load() // it moved back to where visitors come in
		d.Node, d.Opening, d.PointedAt = nil, false, nil
		return s.changeDoor(ctx, d)
	}
	if s.ownTunnel() {
		return s.moveTunnel(ctx)
	}
	return s.openAddress(ctx, here)
}

// changeDoor keeps the door and has every server follow.
func (s *Server) changeDoor(ctx context.Context, d doorSetting) error {
	if err := s.keepDoor(ctx, d); err != nil {
		return err
	}
	s.hub.PushAll(context.WithoutCancel(ctx))
	return nil
}

// openAddress takes the free name from the old way in to the home's own address.
func (s *Server) openAddress(ctx context.Context, here Node) error {
	d := *s.doorNow.Load()
	if s.freeName() == "" {
		return errors.New("the installation has no name that could lead here: give it a domain under Settings → Domains")
	}
	if d.PointedAt == nil {
		address, err := s.prepareName(ctx)
		if err != nil {
			return err
		}
		if !d.Opening {
			d.Opening = true
			return s.changeDoor(ctx, d) // its edge orders the certificate now
		}
		if address == "" {
			address = serverAddress(here)
		}
		if err := s.edgeAnswers(ctx, here.ID, address, s.names().Panel); err != nil {
			return err
		}
		if err := s.namesCall(ctx, "tcp4", "/v1/point", nil); err != nil {
			return err
		}
		now := time.Now().UTC()
		d.PointedAt = &now
		s.log.Info("the free name leads to the new home", "name", s.freeName(), "address", address)
		return s.keepDoor(ctx, d)
	}
	kept := oldAnswerKept
	if s.private() {
		kept = oldAnswerKeptPrivate
	}
	if time.Since(*d.PointedAt) < kept {
		return nil
	}
	return s.addressOpened(ctx, d)
}

// prepareName has the names service allow the certificate of a name that leads elsewhere, and says from
// which address this server is seen: the one the name will be pointed at.
func (s *Server) prepareName(ctx context.Context) (string, error) {
	var out struct {
		Address string `json:"address"`
	}
	err := s.namesCall(ctx, "tcp4", "/v1/prepare", &out)
	return out.Address, err
}

// addressOpened makes the home's own address the installation's: what stood at Cloudflare is taken away,
// and apps that hold the buckets' inner address are deployed again.
func (s *Server) addressOpened(ctx context.Context, was doorSetting) error {
	door := doorSetting{Kind: doorAddress, Redeploy: true, Inside: s.storageEnabled() && s.storageInside(), Closing: was.Kind == doorCloudflare || was.Closing, Left: was.Left}
	var next domainsSetting
	if err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		next = cur
		same := domainPair{Panel: cur.Panel, Base: cur.Base}
		next.Moved = append(next.Moved, domainMoved{From: same, To: same, At: time.Now().UTC(), How: "home"})
		if _, err := tx.Exec(ctx, `UPDATE domains SET `+uncheckedDomain); err != nil {
			return err
		}
		if err := writeDomains(ctx, tx, &next, cur.Version); err != nil {
			return err
		}
		return writeDoor(ctx, tx, door)
	}); err != nil {
		return err
	}
	s.doorChanged(ctx, door, next)
	s.freeNameHere(ctx) // it was pointed here already
	select {
	case s.freeNames.kick <- struct{}{}: // renewed from here, with every address this server has
	default:
	}
	s.log.Info("the installation answers at its new home's own address")
	return nil
}

// moveTunnel gives the tunnel a connector at the home, beside the one it has, and takes the old one away
// once Cloudflare sees the new one. Both edges serve everything meanwhile.
func (s *Server) moveTunnel(ctx context.Context) error {
	d := *s.doorNow.Load()
	if d.Both == nil {
		now := time.Now().UTC()
		d.Both = &now
		return s.changeDoor(ctx, d)
	}
	var st tunnelState
	if ok, err := s.loadSealed(ctx, settingTunnel, &st); err != nil {
		return err
	} else if !ok || st.TunnelID == "" {
		return errors.New("the tunnel is not known yet")
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("no Cloudflare token: add one under Settings → Domains")
	}
	conns, err := c.connectors(ctx, st.AccountID, st.TunnelID)
	if err != nil {
		return err
	}
	// The new one is the one that started since; the old one may be off by now.
	if !slices.ContainsFunc(conns, func(v cfConnector) bool { return len(v.Conns) > 0 && v.RunAt.After(d.Both.Add(-10*time.Second)) }) {
		if time.Since(*d.Both) > 3*time.Minute {
			return errors.New("the connector here has not reached Cloudflare: TCP and UDP 7844 must be open outwards")
		}
		return nil
	}
	d.Node, d.Both, d.Private, d.Renamed = nil, nil, nil, nil // there is no computer to be private on any more
	if err := s.changeDoor(ctx, d); err != nil {
		return err
	}
	s.log.Info("the tunnel ends at the new home")
	return nil
}

type cfConnector struct {
	ID    string            `json:"id"`
	RunAt time.Time         `json:"run_at"`
	Conns []json.RawMessage `json:"conns"`
}

// connectors are the programs that hold a tunnel open.
func (c *cfClient) connectors(ctx context.Context, account, id string) ([]cfConnector, error) {
	var out []cfConnector
	err := c.do(ctx, http.MethodGet, "/accounts/"+account+"/cfd_tunnel/"+id+"/connections", nil, &out)
	return out, err
}

// addressProblems are what would keep an installation without an address of its own from getting one at
// target, told before Servera moves there.
func (s *Server) addressProblems(ctx context.Context, target Node) []string {
	if s.ownTunnel() {
		return nil
	}
	if s.freeName() == "" {
		return []string{"This installation has no name that could lead to " + target.Name + "."}
	}
	if _, err := s.prepareName(ctx); err != nil {
		return []string{fmt.Sprintf("The address %s cannot be moved right now: %v.", s.freeName(), err)}
	}
	var out []string
	for _, port := range []string{"80", "443"} {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		conn, err := (&net.Dialer{}).DialContext(dctx, "tcp", net.JoinHostPort(serverAddress(target), port))
		cancel()
		if err == nil {
			_ = conn.Close()
			continue
		}
		var late net.Error
		if errors.As(err, &late) && late.Timeout() {
			out = append(out, fmt.Sprintf("Port %s of %s does not answer. Open TCP 80 and 443 in the provider's firewall.", port, target.Name))
		}
	}
	return out
}
