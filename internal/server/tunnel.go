package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// An installation with no public server (ADR 0086): Cloudflare Tunnel carries its traffic. The
// control plane keeps the tunnel, its configuration (everything to the edge) and a proxied CNAME
// for every hostname it serves; the agent of its server runs the connector.

const settingTunnel = "cloudflare_tunnel" // sealed tunnelState JSON

// tunnelState is the tunnel the installation owns.
type tunnelState struct {
	AccountID string `json:"accountId"`
	TunnelID  string `json:"tunnelId"`
	Token     string `json:"token"` // the connector's
	// Free is what else stands in the account when the installation is published at its free name.
	Free *freeDoorState `json:"free,omitempty"`
}

// tunnelHost is how one hostname stands with the tunnel.
type tunnelHost struct {
	Routed  bool
	Problem string
	// Pending says what it waits for: nothing is wrong, it is not there yet.
	Pending string
	// Record is what a CNAME record that its owner makes has to point to, until Cloudflare has seen it.
	Record string
}

// coming: nothing is wrong with it, and it opens by itself.
func (h tunnelHost) coming() bool { return h.Routed || h.Pending != "" }

// tunnelKeeper is the reconciler's memory between runs.
type tunnelKeeper struct {
	mu         sync.Mutex
	hosts      map[string]tunnelHost
	problem    string // why the tunnel itself is not up, if it is not
	configured string // the tunnel id whose configuration was last written
	token      string // the connector token last sent to the agent
	target     string // the Pages project the free name leads to (freedoor.go)
	free       freeDoorKeeper
	kick       chan struct{}
}

// tunnelEdge is where the connector sends every request: the edge, by host as always.
const tunnelEdge = "http://servera-edge:80"

// tunnelComment marks the records this installation owns.
func (s *Server) tunnelComment(ctx context.Context) (string, error) {
	id, err := s.store.InstallationID(ctx)
	if err != nil {
		return "", err
	}
	return "servera:" + id.String(), nil
}

// kickTunnel asks for a reconcile now (a domain was added or removed).
func (s *Server) kickTunnel() {
	if s.tunnel == nil {
		return
	}
	select {
	case s.tunnel.kick <- struct{}{}:
	default:
	}
}

// runTunnel keeps the tunnel and its records, every 15 seconds and when kicked, for as long as the
// door is Cloudflare's; when it is closed again it takes them away.
func (s *Server) runTunnel(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		var err error
		if s.tunnelEnabled() {
			err = s.keepTunnel(ctx)
		}
		if err == nil {
			err = s.settleDoor(ctx)
		}
		if err != nil && ctx.Err() == nil {
			s.tunnel.mu.Lock()
			changed := s.tunnel.problem != err.Error()
			s.tunnel.problem = err.Error()
			s.tunnel.mu.Unlock()
			if changed {
				s.log.Warn("cloudflare tunnel", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.tunnel.kick:
		}
	}
}

// tunnelProblem is what kept its last turn from being done.
func (s *Server) tunnelProblem() string {
	if s.tunnel == nil {
		return ""
	}
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	return s.tunnel.problem
}

// keepTunnel is one turn of it. Not while the door is opened or closed: what a turn found out about the
// old one would be taken for the new.
func (s *Server) keepTunnel(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if !s.tunnelEnabled() {
		return nil
	}
	return s.reconcileTunnel(ctx)
}

func (s *Server) reconcileTunnel(ctx context.Context) error {
	if s.freeDoor() {
		return s.reconcileFree(ctx)
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return err
	}
	if c == nil && s.cfg.CloudflareToken != "" {
		// The installer's token becomes the installation's (Settings → Domains).
		if err := s.saveSealed(ctx, settingCloudflare, cloudflareSettings{Token: s.cfg.CloudflareToken}); err != nil {
			return err
		}
		if c, err = s.cloudflare(ctx); err != nil {
			return err
		}
	}
	if c == nil {
		return errors.New("no Cloudflare token: add one under Settings → Domains")
	}
	zones, err := s.cloudflareZones(ctx, c)
	if err != nil {
		return err
	}
	panelZone, ok := zoneFor(zones, s.panelDomain())
	if !ok {
		return fmt.Errorf("the Cloudflare token cannot edit the zone of %s", s.panelDomain())
	}
	account := panelZone.Account.ID
	comment, err := s.tunnelComment(ctx)
	if err != nil {
		return err
	}
	st, err := s.ensureTunnel(ctx, c, account, comment)
	if err != nil {
		return err
	}
	target := st.TunnelID + ".cfargotunnel.com"

	// Every hostname served: the dashboard and every domain, each in a zone of the tunnel's account.
	hosts, err := s.servedHosts(ctx)
	if err != nil {
		return err
	}
	status := map[string]tunnelHost{}
	byZone := map[string][]string{}
	zoneByID := map[string]cfZone{}
	for _, h := range hosts {
		h = strings.ToLower(h)
		z, ok := zoneFor(zones, h)
		switch {
		case !ok:
			status[h] = tunnelHost{Problem: "its DNS is not in a zone your Cloudflare token can edit, so the tunnel cannot carry it"}
		case z.Account.ID != account:
			status[h] = tunnelHost{Problem: "its zone is in another Cloudflare account than the tunnel"}
		default:
			byZone[z.ID] = append(byZone[z.ID], h)
			zoneByID[z.ID] = z
		}
	}
	// Zones holding records of ours, so a removed domain's record goes too.
	for _, z := range zones {
		if z.Account.ID == account {
			zoneByID[z.ID] = z
		}
	}
	for zid := range zoneByID {
		if err := s.tunnelRecords(ctx, c, zid, byZone[zid], target, comment, status); err != nil {
			for _, h := range byZone[zid] {
				status[h] = tunnelHost{Problem: err.Error()}
			}
		}
	}
	s.tunnelSettled(ctx, st, status)
	return nil
}

// servedHosts are the hostnames the installation answers at.
func (s *Server) servedHosts(ctx context.Context) ([]string, error) {
	hosts, err := s.store.DomainHostnames(ctx)
	if err != nil {
		return nil, err
	}
	// The dashboard's names: current, being proven, and still served after a move (ADR 0095).
	n := s.names()
	for _, h := range []string{n.Panel, n.StagedPanel, n.CheckHost, n.PrevPanel} {
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	if s.storageEnabled() {
		for _, b := range []string{n.Base, n.PrevBase} { // the buckets' endpoint, as the edge serves it
			if b != "" {
				hosts = append(hosts, "s3."+b)
			}
		}
	}
	return hosts, nil
}

// tunnelSettled keeps how each host stands after a turn, and has the connector run with its token.
func (s *Server) tunnelSettled(ctx context.Context, st tunnelState, status map[string]tunnelHost) {
	s.tunnel.mu.Lock()
	var routedNow []string
	for h, st := range status {
		if st.Routed && !s.tunnel.hosts[h].Routed {
			routedNow = append(routedNow, h)
		}
	}
	s.tunnel.hosts, s.tunnel.problem = status, ""
	newToken := s.tunnel.token != st.Token
	s.tunnel.token = st.Token
	s.tunnel.mu.Unlock()
	if newToken {
		s.hub.PushAll(ctx) // the connector runs with the new token
	}
	// A domain the tunnel routes now is checked now, not at its next turn.
	for _, h := range routedNow {
		if d, err := s.store.DomainByHostname(ctx, h); err == nil {
			go func() {
				time.Sleep(5 * time.Second) // Cloudflare takes a moment to serve a new record
				_, _ = s.checkDomain(context.WithoutCancel(ctx), d)
			}()
		}
	}
}

// ensureTunnel finds or creates the installation's tunnel and writes its configuration.
func (s *Server) ensureTunnel(ctx context.Context, c *cfClient, account, comment string) (tunnelState, error) {
	var st tunnelState
	if _, err := s.loadSealed(ctx, settingTunnel, &st); err != nil {
		return st, err
	}
	name := "servera-" + strings.TrimPrefix(comment, "servera:")
	if st.TunnelID != "" && st.AccountID == account {
		alive, err := c.tunnelAlive(ctx, account, st.TunnelID)
		if err != nil {
			return st, err
		}
		if !alive {
			s.log.Warn("cloudflare tunnel: gone at Cloudflare, creating it again", "tunnel", st.TunnelID)
			st = tunnelState{Free: st.Free}
			if st.Free != nil { // what stands for the free name stays; its service is told the new tunnel
				free := *st.Free
				free.Edge = ""
				st.Free = &free
			}
		}
	} else {
		st = tunnelState{}
	}
	if st.TunnelID == "" {
		id, err := c.findTunnel(ctx, account, name)
		if err != nil {
			return st, err
		}
		if id == "" {
			if id, err = c.createTunnel(ctx, account, name); err != nil {
				return st, err
			}
			s.log.Info("cloudflare tunnel created", "tunnel", id)
		}
		token, err := c.tunnelToken(ctx, account, id)
		if err != nil {
			return st, err
		}
		st = tunnelState{AccountID: account, TunnelID: id, Token: token, Free: st.Free}
		if err := s.saveSealed(ctx, settingTunnel, st); err != nil {
			return st, err
		}
	}
	s.tunnel.mu.Lock()
	configured := s.tunnel.configured == st.TunnelID
	s.tunnel.mu.Unlock()
	if !configured {
		if err := c.configureTunnel(ctx, account, st.TunnelID, tunnelEdge); err != nil {
			return st, err
		}
		s.tunnel.mu.Lock()
		s.tunnel.configured = st.TunnelID
		s.tunnel.mu.Unlock()
	}
	return st, nil
}

// tunnelRecords makes one zone's records of ours exactly the proxied CNAMEs of want. A name that has
// a record that is not ours is left alone, and reported.
func (s *Server) tunnelRecords(ctx context.Context, c *cfClient, zoneID string, want []string, target, comment string, status map[string]tunnelHost) error {
	ours, err := c.commentedRecords(ctx, zoneID, comment)
	if err != nil {
		return err
	}
	byName := map[string]cfRecord{}
	for _, r := range ours {
		byName[strings.ToLower(r.Name)] = r
	}
	record := cfRecord{Type: "CNAME", Content: target, Proxied: true, TTL: 1, Comment: comment}
	for _, h := range want {
		r := record
		r.Name = h
		if cur, ok := byName[h]; ok {
			delete(byName, h)
			if !cur.same(r) {
				r.ID = cur.ID
				if _, err := c.update(ctx, zoneID, r); err != nil {
					status[h] = tunnelHost{Problem: err.Error()}
					continue
				}
			}
			status[h] = tunnelHost{Routed: true}
			continue
		}
		others, err := c.addressRecords(ctx, zoneID, h)
		if err != nil {
			status[h] = tunnelHost{Problem: err.Error()}
			continue
		}
		if len(others) > 0 {
			o := others[0]
			status[h] = tunnelHost{Problem: fmt.Sprintf("it already has a %s record (%s) that Servera did not create, so it is left alone", o.Type, o.Content)}
			continue
		}
		if _, err := c.create(ctx, zoneID, r); err != nil {
			status[h] = tunnelHost{Problem: err.Error()}
			continue
		}
		status[h] = tunnelHost{Routed: true}
	}
	for _, r := range byName { // ours, for a hostname no longer served
		if err := c.remove(ctx, zoneID, r.ID); err != nil {
			s.log.Warn("cloudflare tunnel: removing a record", "name", r.Name, "err", err)
		}
	}
	return nil
}

// tunnelHostStatus is how a hostname stands with the tunnel; ok is false before the first reconcile.
func (s *Server) tunnelHostStatus(host string) (tunnelHost, bool) {
	if s.tunnel == nil {
		return tunnelHost{}, false
	}
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	if s.tunnel.problem != "" {
		return tunnelHost{Problem: "the Cloudflare tunnel is not up: " + s.tunnel.problem}, true
	}
	h, ok := s.tunnel.hosts[strings.ToLower(host)]
	return h, ok
}

// tunnelDesired is the connector for the desired state of the server visitors come in at; nil elsewhere.
func (s *Server) tunnelDesired(ctx context.Context, nodeID uuid.UUID) *protocol.Tunnel {
	if s.tunnel == nil || !s.tunnelEnabled() || !s.isDoorNode(ctx, nodeID) {
		return nil
	}
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	if s.tunnel.token == "" {
		return nil
	}
	return &protocol.Tunnel{Image: s.cfg.TunnelImage, Token: s.tunnel.token}
}

// ---- Cloudflare's tunnel API --------------------------------------------------------------------

type cfTunnel struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	DeletedAt *time.Time `json:"deleted_at"`
}

func (c *cfClient) findTunnel(ctx context.Context, account, name string) (string, error) {
	var ts []cfTunnel
	if err := c.do(ctx, http.MethodGet, "/accounts/"+account+"/cfd_tunnel?is_deleted=false&name="+url.QueryEscape(name), nil, &ts); err != nil {
		return "", err
	}
	i := slices.IndexFunc(ts, func(t cfTunnel) bool { return t.Name == name && t.DeletedAt == nil })
	if i < 0 {
		return "", nil
	}
	return ts[i].ID, nil
}

func (c *cfClient) createTunnel(ctx context.Context, account, name string) (string, error) {
	var t cfTunnel
	err := c.do(ctx, http.MethodPost, "/accounts/"+account+"/cfd_tunnel", map[string]string{"name": name, "config_src": "cloudflare"}, &t)
	return t.ID, err
}

func (c *cfClient) tunnelAlive(ctx context.Context, account, id string) (bool, error) {
	var t cfTunnel
	if err := c.do(ctx, http.MethodGet, "/accounts/"+account+"/cfd_tunnel/"+id, nil, &t); err != nil {
		var e cfAPIError
		if errors.As(err, &e) && (strings.Contains(e.msg, "(1003)") || strings.Contains(e.msg, "404") || strings.Contains(strings.ToLower(e.msg), "not found")) {
			return false, nil
		}
		return false, err
	}
	return t.ID != "" && t.DeletedAt == nil, nil
}

// deleteTunnel removes a tunnel; one that is gone already is no error. Connections a connector has
// just left are cleared first, or Cloudflare refuses.
func (c *cfClient) deleteTunnel(ctx context.Context, account, id string) error {
	if alive, err := c.tunnelAlive(ctx, account, id); err != nil || !alive {
		return err
	}
	at := "/accounts/" + account + "/cfd_tunnel/" + id
	if err := c.do(ctx, http.MethodDelete, at+"/connections", nil, nil); err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, at, nil, nil)
}

func (c *cfClient) tunnelToken(ctx context.Context, account, id string) (string, error) {
	var token string
	err := c.do(ctx, http.MethodGet, "/accounts/"+account+"/cfd_tunnel/"+id+"/token", nil, &token)
	if err == nil && token == "" {
		err = cfAPIError{msg: "no connector token for the tunnel"}
	}
	return token, err
}

// configureTunnel sends every request to service: one catch-all ingress rule.
func (c *cfClient) configureTunnel(ctx context.Context, account, id, service string) error {
	body := map[string]any{"config": map[string]any{"ingress": []map[string]string{{"service": service}}}}
	return c.do(ctx, http.MethodPut, "/accounts/"+account+"/cfd_tunnel/"+id+"/configurations", body, nil)
}

// commentedRecords are a zone's CNAME records with exactly this comment.
func (c *cfClient) commentedRecords(ctx context.Context, zoneID, comment string) ([]cfRecord, error) {
	var out []cfRecord
	for page := 1; page <= 50; page++ {
		var rs []cfRecord
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/zones/%s/dns_records?type=CNAME&per_page=500&page=%d", zoneID, page), nil, &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.Comment == comment {
				out = append(out, r)
			}
		}
		if len(rs) < 500 {
			break
		}
	}
	return out, nil
}
