package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// The free name (ADR 0094): an installation without a domain of its own got one under servera.run
// from the names service when it was installed (SERVERA_FREE_NAME, its key SERVERA_FREE_NAME_KEY).
// The control plane renews it every day, over IPv4 and IPv6 apart so each of the server's addresses
// is followed, and its edge gets one certificate for it and every app under it. Once the
// installation has moved to a domain of its own and retired the old names, the name is released.

const freeNameSetting = "free_name"

// freeNameState is what the dashboard shows of the free name, and whether it was released.
type freeNameState struct {
	Name      string    `json:"name"`
	RenewedAt time.Time `json:"renewedAt,omitzero"`
	Addresses []string  `json:"addresses,omitempty"`
	Error     string    `json:"error,omitempty"`
	Released  bool      `json:"released,omitempty"`
	// At is the server the name was pointed at last (ADR 0115).
	At *uuid.UUID `json:"at,omitempty"`
}

type freeNameKeeper struct {
	mu    sync.Mutex
	state freeNameState
	kick  chan struct{}
	// waits is set while the name still leads to the server the home moved from, and says what keeps it
	// there; "" while nothing is wrong.
	waits *string
	// prepared is when the names service heard last that the name is still in use, and address what it
	// said then. Only runFreeName uses them.
	prepared time.Time
	address  string
}

// freeName is the free name while the installation uses it: its names are under it, or its
// previous names still served are. Empty otherwise.
func (s *Server) freeName() string {
	fqdn := strings.ToLower(s.cfg.FreeName)
	if fqdn == "" || s.cfg.FreeNameKey == "" {
		return ""
	}
	s.freeNames.mu.Lock()
	released := s.freeNames.state.Released
	s.freeNames.mu.Unlock()
	if released {
		return ""
	}
	n := s.names()
	used := []string{n.Panel, n.Base, n.PrevPanel, n.PrevBase, n.StagedPanel, n.StagedBase}
	if p := s.privateNames(); p != nil { // kept for when it is private again
		used = append(used, p.Panel, p.Base)
	}
	for _, h := range used {
		if h == fqdn || strings.HasSuffix(h, "."+fqdn) {
			return fqdn
		}
	}
	return ""
}

// wildcardDesired is the free name's certificate for the control plane's edge, where the name
// points; nil elsewhere, when there is none, and while the installation is private: the names
// service would answer the challenge, and the certificate counts against the domain's weekly limit.
func (s *Server) wildcardDesired(ctx context.Context, nodeID uuid.UUID) *protocol.WildcardCert {
	fqdn := s.freeName()
	d := s.doorNow.Load()
	if (s.door() != doorAddress && (d == nil || !d.Opening)) || fqdn == "" || !s.isControlPlaneNode(ctx, nodeID) || !s.hub.hasFeature(nodeID, protocol.FeatureWildcardCert) {
		return nil
	}
	label, _, _ := strings.Cut(fqdn, ".")
	return &protocol.WildcardCert{Domain: fqdn, ACMEDNS: protocol.ACMEDNS{
		ServerURL: strings.TrimRight(s.cfg.NamesURL, "/"), Username: label, Password: s.cfg.FreeNameKey, Subdomain: label}}
}

// runFreeName renews the free name at start and every day, and releases it once the installation
// no longer uses it.
func (s *Server) runFreeName(ctx context.Context) {
	if s.cfg.FreeName == "" || s.cfg.FreeNameKey == "" {
		return
	}
	var st freeNameState
	if err := s.store.GetSetting(ctx, freeNameSetting, &st); err == nil {
		s.freeNames.mu.Lock()
		s.freeNames.state = st
		s.freeNames.mu.Unlock()
	}
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	retry := time.Duration(0)
	stays := 0 // in a row
	for {
		wait := (<-chan time.Time)(nil)
		if retry > 0 {
			wait = time.After(retry)
		}
		if err := s.freeNameStays(ctx); err != nil {
			stays++
			s.freeNameWaits(err, stays)
			wait = time.After(addressRetry(stays))
		} else if stays = 0; s.freeNameStep(ctx) {
			retry = 0
		} else {
			retry = min(max(retry*2, time.Minute), time.Hour)
			wait = time.After(retry)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wait:
		case <-s.freeNames.kick:
		}
	}
}

// oldHomeGone: this long without a word from the server the name leads to, and it takes nobody in any
// more. A restart of either server is shorter.
const oldHomeGone = 10 * time.Minute

// freeNameAt is the server the free name still leads to after the home moved from one with an address to
// another: every renewal points it at the server that asks, and the new home has not asked yet. nil when
// it leads here, or when that server cannot take visitors in any more.
func (s *Server) freeNameAt(ctx context.Context) (*Node, error) {
	h := s.home()
	s.freeNames.mu.Lock()
	at := s.freeNames.state.At
	s.freeNames.mu.Unlock()
	if at == nil { // the release that renewed it last did not say; a database's name leads there too
		if at = h.TCPNode; at == nil {
			at = h.From
		}
	}
	if h.Term == 0 || at == nil || s.door() != doorAddress || s.freeName() == "" {
		return nil, nil
	}
	from, err := s.store.GetNode(ctx, *at)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	here, err := s.homeNode(ctx)
	if err != nil {
		return nil, err
	}
	if from.ID == here.ID {
		return nil, nil
	}
	// Right after a start or a move no server is connected yet.
	heard := s.startedAt
	for _, t := range []*time.Time{h.MovedAt, from.LastSeenAt} {
		if t != nil && t.After(heard) {
			heard = *t
		}
	}
	if !s.hub.Online(from.ID) && time.Since(heard) > oldHomeGone {
		return nil, nil
	}
	return &from, nil
}

// errDatabaseStays: something reached by the name does not pass through the old home's edge.
type errDatabaseStays struct{ name, on string }

func (e errDatabaseStays) Error() string {
	return e.name + " is still on " + e.on + ", and its clients reach it by this address. Move it first."
}

// freeNameStays says why the name must not lead here yet: the old home passes visitors on, but only this
// one's certificate serves them here, and a database's clients are not passed on at all.
func (s *Server) freeNameStays(ctx context.Context) error {
	from, err := s.freeNameAt(ctx)
	if err != nil || from == nil {
		return err
	}
	if time.Since(s.freeNames.prepared) > time.Hour {
		address, err := s.prepareName(ctx)
		var old errNamesOld
		if err != nil && !errors.As(err, &old) {
			return err
		}
		s.freeNames.address, s.freeNames.prepared = address, time.Now()
	}
	if name, err := s.store.publicDatabaseOn(ctx, from.ID); err != nil {
		return err
	} else if name != "" {
		return errDatabaseStays{name, from.Name}
	}
	here, err := s.homeNode(ctx)
	if err != nil {
		return err
	}
	address := s.freeNames.address
	if address == "" {
		address = serverAddress(here)
	}
	fqdn, n := s.freeName(), s.names()
	for _, host := range []string{n.Panel, n.PrevPanel, n.StagedPanel} {
		if host == fqdn || strings.HasSuffix(host, "."+fqdn) {
			if address == "" || s.outsideTLS(host) == "none" {
				return nil
			}
			return s.edgeAnswers(ctx, here.ID, address, host)
		}
	}
	return nil
}

// freeNameWaits keeps why for the dashboard. A certificate that is on its way is not called a problem.
func (s *Server) freeNameWaits(err error, times int) {
	said := ""
	var db errDatabaseStays
	if times > addressQuietTries || errors.As(err, &db) {
		said = err.Error()
	}
	s.freeNames.mu.Lock()
	was := s.freeNames.waits
	s.freeNames.waits = &said
	s.freeNames.mu.Unlock()
	if said != "" && (was == nil || *was != said) {
		s.log.Warn("the free name cannot lead to the new home yet", "err", err)
	}
}

// freeNameHere: the name was pointed at this home.
func (s *Server) freeNameHere(ctx context.Context) {
	s.freeNames.mu.Lock()
	st := s.freeNames.state
	s.freeNames.mu.Unlock()
	if here, err := s.homeNode(ctx); err == nil {
		st.At = &here.ID
		s.saveFreeName(ctx, st)
	}
}

// freeNameStep renews or releases the name; false asks to try again soon.
func (s *Server) freeNameStep(ctx context.Context) bool {
	s.freeNames.mu.Lock()
	st := s.freeNames.state
	s.freeNames.mu.Unlock()
	if st.Released {
		return true
	}
	st.Name = strings.ToLower(s.cfg.FreeName)
	if s.freeName() == "" {
		// Moved to a domain of its own, the old names retired: the name goes back.
		if err := s.namesCall(ctx, "tcp", "/v1/release", nil); err != nil && !errors.Is(err, errNameGone) {
			s.log.Warn("free name: release", "name", st.Name, "err", err)
			return false
		}
		st.Released, st.Error = true, ""
		s.log.Info("free name: released, the installation uses its own domain now", "name", st.Name)
		s.saveFreeName(ctx, st)
		return true
	}
	var addrs, errs []string
	had := slices.IndexFunc(st.Addresses, func(a string) bool { return strings.Contains(a, ".") })
	renewed, whole := false, true
	for _, network := range []string{"tcp4", "tcp6"} {
		var out struct {
			Address string `json:"address"`
		}
		if err := s.namesCall(ctx, network, "/v1/renew", &out); err != nil {
			errs = append(errs, err.Error())
			if network == "tcp4" && had >= 0 { // it still leads where it did
				whole = false
				addrs = append(addrs, st.Addresses[had])
			}
			continue
		}
		renewed = true
		if out.Address != "" { // none for a held name, which leads nowhere (ADR 0099)
			addrs = append(addrs, out.Address)
		}
	}
	if renewed {
		st.RenewedAt, st.Addresses, st.Error = time.Now().UTC(), addrs, ""
		if here, err := s.homeNode(ctx); err == nil && whole {
			st.At = &here.ID
		}
	} else {
		st.Error = errs[0]
		s.log.Warn("free name: renew", "name", st.Name, "err", st.Error)
	}
	s.saveFreeName(ctx, st)
	return renewed && whole
}

func (s *Server) saveFreeName(ctx context.Context, st freeNameState) {
	s.freeNames.mu.Lock()
	changed := s.freeNames.state.Released != st.Released
	s.freeNames.state = st
	s.freeNames.mu.Unlock()
	if err := s.store.SetSetting(ctx, freeNameSetting, st); err != nil {
		s.log.Warn("free name: keep its state", "err", err)
	}
	if changed {
		s.hub.PushAll(context.WithoutCancel(ctx)) // the edge drops the name's certificate
	}
}

// kickFreeName asks for a renewal or release now: after a move retired the old names.
func (s *Server) kickFreeName() {
	select {
	case s.freeNames.kick <- struct{}{}:
	default:
	}
}

var errNameGone = errors.New("the name is no longer held")

// errNamesOld: this names service does not know the call, so it never did what the call would undo.
type errNamesOld struct{ url string }

func (e errNamesOld) Error() string {
	return "the names service at " + e.url + " is older than this Servera and cannot do this yet"
}

// errNamesRefused is the names service's own no, not its being away.
type errNamesRefused struct{ msg string }

func (e errNamesRefused) Error() string { return e.msg }

func (s *Server) namesCall(ctx context.Context, network, path string, out any) error {
	return s.namesSend(ctx, network, path, nil, out)
}

// namesSend sends the name and its key to the names service over network (tcp4, tcp6 or tcp):
// the service points the name at the address the call comes from.
func (s *Server) namesSend(ctx context.Context, network, path string, in, out any) error {
	var send io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		send = bytes.NewReader(b)
	}
	label, _, _ := strings.Cut(strings.ToLower(s.cfg.FreeName), ".")
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.cfg.NamesURL, "/")+path, send)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-User", label)
	req.Header.Set("X-Api-Key", s.cfg.FreeNameKey)
	// The names service refuses a home older than the one it knows (ADR 0115).
	req.Header.Set("X-Servera-Term", strconv.FormatInt(s.home().Term, 10))
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("the names service at %s: %w", s.cfg.NamesURL, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusGone {
		return errNameGone
	}
	if resp.StatusCode == http.StatusNotFound {
		return errNamesOld{s.cfg.NamesURL}
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		switch {
		case e.Error == "":
			return errors.New(resp.Status)
		case resp.StatusCode < http.StatusInternalServerError:
			return errNamesRefused{e.Error}
		}
		return errors.New(e.Error)
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}
