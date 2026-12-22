package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Publishing (ADR 0113): a private installation (ADR 0099) opens to the internet through a
// Cloudflare Tunnel in its owner's account, under a domain of theirs, and can be made private again.
// The door and the names change in one transaction; the tunnel's reconciler (ADR 0086) does the rest.

type publishState struct {
	Door string `json:"door" enum:"none,address,cloudflare"`
	// CanPublish: it is private. CanStop: it was published from here, and can be private again.
	CanPublish bool   `json:"canPublish"`
	CanStop    bool   `json:"canStop"`
	Panel      string `json:"panel"`
	Base       string `json:"base"`
	// Connected: a Cloudflare token is saved. Zones are the domains it can publish under.
	Connected bool          `json:"connected"`
	Zones     []publishZone `json:"zones" nullable:"false"`
	// Addresses are the services' addresses that open with it, or are open.
	Addresses []publishAddress `json:"addresses" nullable:"false"`
	// Open: the dashboard answered through Cloudflare. Problem: what is in the way.
	Open    bool   `json:"open"`
	Problem string `json:"problem,omitempty"`
}

type publishZone struct {
	Name string `json:"name"`
	// Problem: why nothing can be published under it with this token.
	Problem string `json:"problem,omitempty"`
}

type publishAddress struct {
	Service     string `json:"service"`
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Hostname    string `json:"hostname"`
	// Moves: its domain changes when the installation is published (shop.k7f3q.servera.run →
	// shop.example.com). One of the service's own stays as it is.
	Moves bool `json:"moves"`
	// Protected: only the project's team gets in.
	Protected bool `json:"protected"`
}

type publishRequest struct {
	// Domain is a zone of the Cloudflare token: the services' addresses are made under it.
	Domain string `json:"domain"`
	// Panel is the dashboard's name; servera.<domain> when empty.
	Panel string `json:"panel,omitempty"`
}

// errPublish is an answer for the person: what is in the way, and nothing was changed.
type errPublish struct{ msg string }

func (e errPublish) Error() string { return e.msg }

const needsTunnelPermission = "the Cloudflare token cannot make tunnels in this account: it needs Account → Cloudflare Tunnel → Edit"

// GET /settings/publish
func (s *Server) getPublish(w http.ResponseWriter, r *http.Request) {
	st, err := s.publishStateOf(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) publishStateOf(ctx context.Context) (publishState, error) {
	n := s.names()
	out := publishState{Door: s.door(), CanPublish: s.private(), CanStop: s.privateNames() != nil, Panel: n.Panel, Base: n.Base,
		Zones: []publishZone{}, Addresses: []publishAddress{}}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return out, err
	}
	out.Connected = c != nil
	if c != nil && out.CanPublish {
		zones, err := s.cloudflareZones(ctx, c)
		if err != nil {
			out.Problem = cfTrouble(err)
		}
		able := map[string]string{} // by account
		for _, z := range zones {
			why, seen := able[z.Account.ID]
			if !seen {
				why = tunnelTrouble(ctx, c, z.Account.ID)
				able[z.Account.ID] = why
			}
			if why == "" {
				why = zoneTrouble(z)
			}
			out.Zones = append(out.Zones, publishZone{Name: strings.ToLower(z.Name), Problem: why})
		}
	}
	if out.Addresses, err = s.publishAddresses(ctx, n.Base); err != nil {
		return out, err
	}
	if s.tunnelEnabled() {
		switch h, ok := s.tunnelHostStatus(n.Panel); {
		case !ok:
		case !h.Routed:
			out.Problem = h.Problem
		default:
			check, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			out.Open = s.askThroughCloudflare(check, n.Panel) == nil
		}
	}
	return out, nil
}

func (s *Server) askThroughCloudflare(ctx context.Context, host string) error {
	if s.through != nil {
		return s.through(ctx, host)
	}
	return httpsThroughProxy(ctx, host)
}

// zoneTrouble says why no address under a zone would answer.
func zoneTrouble(z cfZone) string {
	if z.Status == "" || z.Status == "active" {
		return ""
	}
	return "not active at Cloudflare yet: change its nameservers where it was bought"
}

// tunnelTrouble says why the token cannot make a tunnel in an account; "" when it can look at them.
func tunnelTrouble(ctx context.Context, c *cfClient, account string) string {
	_, err := c.findTunnel(ctx, account, "servera")
	var e cfAPIError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &e) && (e.status == http.StatusForbidden || e.status == http.StatusUnauthorized || e.status == http.StatusBadRequest):
		return needsTunnelPermission
	}
	return err.Error()
}

func (s *Server) publishAddresses(ctx context.Context, base string) ([]publishAddress, error) {
	rows, err := s.store.db.Query(ctx, `SELECT sv.name, p.name, e.name, d.hostname, d.protected, `+underBase(1)+`
		FROM domains d JOIN services sv ON sv.id=d.service_id AND sv.deleted_at IS NULL
		JOIN projects p ON p.id=sv.project_id AND p.deleted_at IS NULL
		JOIN environments e ON e.id=d.environment_id AND e.deleted_at IS NULL
		WHERE d.hostname NOT LIKE '%.localhost' ORDER BY p.name, sv.name, d.hostname`, base)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []publishAddress{}
	for rows.Next() {
		var a publishAddress
		if err := rows.Scan(&a.Service, &a.Project, &a.Environment, &a.Hostname, &a.Protected, &a.Moves); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// POST /settings/publish
func (s *Server) publish(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in publishRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	target := cleanPair(domainPairRequest{Panel: in.Panel, Base: in.Domain})
	if target.Panel == "" && target.Base != "" {
		target.Panel = "servera." + target.Base
	}
	if err := s.publishUnder(r.Context(), target); err != nil {
		s.failPublish(w, err)
		return
	}
	s.audit(r, nil, "installation.publish", "installation", nil, target)
	s.getPublish(w, r)
}

// POST /settings/publish/stop
func (s *Server) unpublish(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	if err := s.makePrivate(r.Context()); err != nil {
		s.failPublish(w, err)
		return
	}
	s.audit(r, nil, "installation.unpublish", "installation", nil, nil)
	s.getPublish(w, r)
}

func (s *Server) failPublish(w http.ResponseWriter, err error) {
	var p errPublish
	if errors.As(err, &p) {
		writeError(w, http.StatusConflict, p.msg)
		return
	}
	s.fail(w, err)
}

// publishUnder opens the installation under target. Everything that can be refused is asked for
// first: the names, the token's permissions, records that are somebody else's, the tunnel itself.
func (s *Server) publishUnder(ctx context.Context, target domainPair) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if !s.private() {
		return errPublish{"this installation is published already"}
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		return errPublish{"Cloudflare is not connected: add an API token first"}
	}
	zones, err := c.zones(ctx) // not the cached ones: a domain may just have been added
	if err != nil {
		return errPublish{err.Error()}
	}
	zone, ok := zoneFor(zones, target.Base)
	if !ok || !strings.EqualFold(zone.Name, target.Base) {
		// One level below a zone is all Cloudflare's free certificate covers.
		return errPublish{"the domain must be one of your Cloudflare account that the token can edit"}
	}
	if why := zoneTrouble(zone); why != "" {
		return errPublish{zone.Name + " cannot be used yet: " + why}
	}
	if label, ok := strings.CutSuffix(target.Panel, "."+target.Base); !ok || strings.Contains(label, ".") {
		return errPublish{"the dashboard's address must be one name under " + target.Base}
	}
	problems, renames := s.checkPair(ctx, target)
	if len(problems) > 0 {
		return errPublish{problems[0].Message}
	}
	if why := tunnelTrouble(ctx, c, zone.Account.ID); why != "" {
		return errPublish{why}
	}
	comment, err := s.tunnelComment(ctx)
	if err != nil {
		return err
	}
	wanted := []string{target.Panel}
	if s.storageEnabled() {
		wanted = append(wanted, "s3."+target.Base)
	}
	for _, rn := range renames {
		wanted = append(wanted, rn.To)
	}
	if taken, err := namesTaken(ctx, c, zones, wanted, comment); err != nil {
		return errPublish{err.Error()}
	} else if len(taken) > 0 {
		return errPublish{"the domain has DNS records that are not Servera's: " + strings.Join(taken, ", ") + ". Remove them in Cloudflare, or rename the services"}
	}
	if _, err := s.ensureTunnel(ctx, c, zone.Account.ID, comment); err != nil {
		return errPublish{err.Error()}
	}

	from := s.names()
	door := doorSetting{Kind: doorCloudflare, Private: &domainPair{Panel: from.Panel, Base: from.Base}, Redeploy: true}
	var next domainsSetting
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		if cur.Move != nil || cur.Previous != nil {
			return errPublish{errMoveOpen.Error()}
		}
		rows, err := tx.Query(ctx, `UPDATE domains SET hostname=left(hostname, length(hostname)-length($1)) || $2, `+uncheckedDomain+`
			WHERE `+underBase(1)+` RETURNING id`, cur.Base, target.Base)
		if err != nil {
			return nameClash(err)
		}
		if door.Renamed, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return nameClash(err)
		}
		// The ones of the services' own open too, and are looked at as such.
		if _, err := tx.Exec(ctx, `UPDATE domains SET `+uncheckedDomain); err != nil {
			return err
		}
		if err := ownNamesFree(ctx, tx, target.Panel, "s3."+target.Base); err != nil {
			return errPublish{err.Error()}
		}
		next = cur
		next.Panel, next.Base = target.Panel, target.Base
		next.Moved = append(next.Moved, domainMoved{From: *door.Private, To: target, At: time.Now().UTC(), How: "publish"})
		if err := writeDomains(ctx, tx, &next, cur.Version); err != nil {
			return err
		}
		return writeDoor(ctx, tx, door)
	})
	if err != nil {
		return err
	}
	s.doorChanged(ctx, door, next)
	s.log.Info("published through Cloudflare", "panel", target.Panel, "base", target.Base)
	return nil
}

// makePrivate closes the door that Publish opened: the names go back to the ones of before, which
// were kept, and the reconciler takes the records and the tunnel away at Cloudflare.
func (s *Server) makePrivate(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	back := s.privateNames()
	if back == nil {
		return errPublish{"this installation was not published from here"}
	}
	door := doorSetting{Kind: doorNone, Redeploy: true, Closing: true}
	var next domainsSetting
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		if cur.Move != nil {
			return errPublish{errMoveOpen.Error()}
		}
		if cur.Previous != nil {
			return errPublish{errGraceOpen.Error()}
		}
		var was doorSetting
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1 FOR UPDATE`, settingDoor).Scan(&raw); err != nil {
			return mapErr(err)
		}
		if err := json.Unmarshal(raw, &was); err != nil {
			return err
		}
		// Generated names, and those that came with it; a domain added since stays as it is.
		if _, err := tx.Exec(ctx, `UPDATE domains SET hostname=left(hostname, length(hostname)-length($1)) || $2
			WHERE `+underBase(1)+` AND (kind='generated' OR id = ANY($3))`, cur.Base, back.Base, was.Renamed); err != nil {
			return nameClash(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE domains SET `+uncheckedDomain); err != nil {
			return err
		}
		next = cur
		next.Moved = append(next.Moved, domainMoved{From: domainPair{Panel: cur.Panel, Base: cur.Base}, To: *back, At: time.Now().UTC(), How: "unpublish"})
		next.Panel, next.Base = back.Panel, back.Base
		if err := writeDomains(ctx, tx, &next, cur.Version); err != nil {
			return err
		}
		return writeDoor(ctx, tx, door)
	})
	if err != nil {
		return err
	}
	s.doorChanged(ctx, door, next)
	s.log.Info("private again: nothing is published")
	return nil
}

// uncheckedDomain forgets what was found out about a domain: it is looked at again.
const uncheckedDomain = `dns_state='unchecked', dns_detail='', dns_found='{}', dns_checked_at=NULL, reached_at=NULL, failing_since=NULL`

func writeDoor(ctx context.Context, tx pgx.Tx, d doorSetting) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2) ON CONFLICT (key) DO UPDATE SET value=$2, updated_at=now()`, settingDoor, b)
	return err
}

// doorChanged brings what is in memory in step with a door that was opened or closed, and has the
// servers and Cloudflare follow.
func (s *Server) doorChanged(ctx context.Context, d doorSetting, names domainsSetting) {
	s.doorNow.Store(&d)
	s.storeNames(namesOf(names))
	s.hub.PushAll(context.WithoutCancel(ctx))
	s.kickTunnel()
	go s.checkAllDomains(context.WithoutCancel(ctx))
}

// checkAllDomains looks at every domain now, not at its next turn.
func (s *Server) checkAllDomains(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ds, err := s.store.DomainsToCheck(ctx)
	if err != nil {
		return
	}
	for _, d := range ds {
		_, _ = s.checkDomain(ctx, d)
	}
}

// namesTaken lists the names that have an address in Cloudflare which is not this installation's.
func namesTaken(ctx context.Context, c *cfClient, zones []cfZone, hosts []string, comment string) ([]string, error) {
	var out []string
	for _, h := range hosts {
		z, ok := zoneFor(zones, h)
		if !ok {
			continue
		}
		rs, err := c.addressRecords(ctx, z.ID, h)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(rs, func(r cfRecord) bool { return r.Comment != comment }) && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out, nil
}

// settleDoor does what follows a door that was opened or closed, and is asked again until it is done:
// the services that hold the old addresses are deployed again (the new ones are routed by now), and a
// tunnel that is not used any more is removed at Cloudflare.
func (s *Server) settleDoor(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	cur := s.doorNow.Load()
	if cur == nil || !cur.Redeploy && !cur.Closing {
		return nil
	}
	d := *cur
	if d.Redeploy {
		if err := s.redeployForAddresses(ctx); err != nil {
			return err
		}
		d.Redeploy = false
		if err := s.store.SetSetting(ctx, settingDoor, d); err != nil {
			return err
		}
		s.doorNow.Store(&d)
	}
	if !d.Closing {
		return nil
	}
	if err := s.closeTunnel(ctx); err != nil {
		return err
	}
	done := d
	done.Closing = false
	if err := s.store.SetSetting(ctx, settingDoor, done); err != nil {
		return err
	}
	s.doorNow.Store(&done)
	return nil
}

// addressRefRe is a reference to what the installation's names are part of.
var addressRefRe = regexp.MustCompile(`(?i)\$\{\{[^}]*(PUBLIC_DOMAIN|PUBLIC_URL|STATIC_URL|ENDPOINT)[^}]*\}\}`)

// redeployForAddresses deploys again, as they are, the running services that were deployed before the
// last change of names and hold them: their own address, another service's, or a bucket's.
func (s *Server) redeployForAddresses(ctx context.Context) error {
	names, err := s.domainsSettingFresh(ctx)
	if err != nil {
		return err
	}
	if len(names.Moved) == 0 {
		return nil
	}
	rows, err := s.store.db.Query(ctx, `SELECT dep.service_id, dep.environment_id,
			EXISTS (SELECT 1 FROM domains d WHERE d.service_id=dep.service_id AND d.environment_id=dep.environment_id AND `+underBase(1)+`)
		FROM deployments dep JOIN services sv ON sv.id=dep.service_id AND sv.deleted_at IS NULL
		WHERE dep.status='active' AND dep.created_at < $2`, names.Base, names.Moved[len(names.Moved)-1].At)
	if err != nil {
		return err
	}
	type running struct {
		service, env uuid.UUID
		named        bool
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (running, error) {
		var x running
		err := r.Scan(&x.service, &x.env, &x.named)
		return x, err
	})
	if err != nil {
		return err
	}
	refers := map[uuid.UUID]map[uuid.UUID]bool{} // environment → service, uuid.Nil for all of them
	for _, x := range all {
		if refers[x.env] == nil {
			vars, err := s.store.ListVariables(ctx, x.env, nil, true)
			if err != nil {
				return err
			}
			refers[x.env] = map[uuid.UUID]bool{}
			for _, v := range vars {
				if !addressRefRe.MatchString(v.Value) {
					continue
				}
				if v.ServiceID == nil {
					refers[x.env][uuid.Nil] = true
				} else {
					refers[x.env][*v.ServiceID] = true
				}
			}
		}
		if !x.named && !refers[x.env][x.service] && !refers[x.env][uuid.Nil] {
			continue
		}
		if err := s.redeployActive(ctx, x.service, x.env, "redeploy"); err != nil {
			s.log.Warn("a service could not be deployed again with the new addresses", "service", x.service, "err", err)
		}
	}
	return nil
}

// closeTunnel takes away what a tunnel leaves at Cloudflare: its records, then the tunnel itself.
// Without a token there is nothing it can do, and nothing is asked for.
func (s *Server) closeTunnel(ctx context.Context) error {
	var st tunnelState
	if ok, err := s.loadSealed(ctx, settingTunnel, &st); err != nil || !ok || st.TunnelID == "" {
		return err
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return err
	}
	if c != nil {
		comment, err := s.tunnelComment(ctx)
		if err != nil {
			return err
		}
		zones, err := s.cloudflareZones(ctx, c)
		if err != nil {
			return err
		}
		for _, z := range zones {
			if z.Account.ID != st.AccountID {
				continue
			}
			ours, err := c.commentedRecords(ctx, z.ID, comment)
			if err != nil {
				return err
			}
			for _, r := range ours {
				if err := c.remove(ctx, z.ID, r.ID); err != nil {
					return err
				}
			}
		}
		if err := c.deleteTunnel(ctx, st.AccountID, st.TunnelID); err != nil {
			return fmt.Errorf("the tunnel could not be removed yet: %w", err)
		}
		s.log.Info("cloudflare tunnel removed", "tunnel", st.TunnelID)
	}
	if _, err := s.store.db.Exec(ctx, `DELETE FROM settings WHERE key=$1`, settingTunnel); err != nil {
		return err
	}
	s.tunnel.mu.Lock()
	s.tunnel.hosts, s.tunnel.problem, s.tunnel.configured, s.tunnel.token = nil, "", "", ""
	s.tunnel.mu.Unlock()
	return nil
}
