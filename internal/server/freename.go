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
}

type freeNameKeeper struct {
	mu    sync.Mutex
	state freeNameState
	kick  chan struct{}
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
	for {
		wait := (<-chan time.Time)(nil)
		if retry > 0 {
			wait = time.After(retry)
		}
		if s.freeNameStep(ctx) {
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
	renewed := false
	for _, network := range []string{"tcp4", "tcp6"} {
		var out struct {
			Address string `json:"address"`
		}
		if err := s.namesCall(ctx, network, "/v1/renew", &out); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		renewed = true
		if out.Address != "" { // none for a held name, which leads nowhere (ADR 0099)
			addrs = append(addrs, out.Address)
		}
	}
	if renewed {
		st.RenewedAt, st.Addresses, st.Error = time.Now().UTC(), addrs, ""
	} else {
		st.Error = errs[0]
		s.log.Warn("free name: renew", "name", st.Name, "err", st.Error)
	}
	s.saveFreeName(ctx, st)
	return renewed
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
