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
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Publishing (ADR 0113): a private installation (ADR 0099) opens to the internet through a
// Cloudflare Tunnel in its owner's account, at its free name or under a domain of theirs, and can be made
// private again. The door and the names change in one transaction; the tunnel's reconciler (ADR 0086) does the rest.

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
	// Free is the free name it can be published at, without a domain of one's own; absent when the
	// installation has none, or is published already.
	Free *publishFree `json:"free,omitempty"`
	// Addresses are the services' addresses that open with it, or are open.
	Addresses []publishAddress `json:"addresses" nullable:"false"`
	// Open: the dashboard answered through Cloudflare. Problem: what is in the way.
	Open    bool   `json:"open"`
	Problem string `json:"problem,omitempty"`
	// Closing: it is private again, and what was made at Cloudflare is still being taken away; tried until
	// it is gone. ClosingProblem: what kept the last try from it or, closed, why something is still there.
	Closing        bool   `json:"closing"`
	ClosingProblem string `json:"closingProblem,omitempty"`
}

type publishFree struct {
	Name string `json:"name"`
	// Accounts are the Cloudflare accounts the token can do it in; the first one, unless one is named.
	Accounts []publishAccount `json:"accounts" nullable:"false"`
	// Problem: why the token cannot; empty while Cloudflare is not connected.
	Problem string `json:"problem,omitempty"`
}

type publishAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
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
	// Domain is where the addresses open: the installation's free name, where they stay what they are,
	// or a zone of the Cloudflare token, under which they are made.
	Domain string `json:"domain"`
	// Account is the Cloudflare account that carries the free name, of those in free.accounts.
	Account string `json:"account,omitempty"`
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
	if d := s.doorNow.Load(); d != nil && d.Closing {
		out.Closing, out.ClosingProblem = true, s.tunnelProblem()
	} else if d != nil && d.Kind == doorNone && d.Left != nil {
		out.ClosingProblem = "What Servera made at Cloudflare is still there: the account it is in was not connected any more when it was to be removed"
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return out, err
	}
	out.Connected = c != nil
	if name := s.freeName(); name != "" && name == n.Base && out.CanPublish {
		out.Free = &publishFree{Name: name, Accounts: []publishAccount{}}
	}
	if c != nil && out.CanPublish {
		if out.Free != nil {
			out.Free = publishFreeOf(ctx, c, out.Free.Name)
		}
		zones, err := s.cloudflareZones(ctx, c)
		if err != nil && (out.Free == nil || out.Free.Problem != "") { // a token for the free name need not see domains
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
		case !h.coming():
			out.Problem = h.Problem
		default:
			check, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			out.Open = s.askThroughCloudflare(check, n.Panel) == nil && s.addressesOpen(check, out.Addresses)
		}
	}
	return out, nil
}

// addressesOpen says whether every address that came with the installation's name answers too: each has a
// certificate of its own at Cloudflare. One that cannot be opened there says so at its service, and keeps
// nobody waiting here.
func (s *Server) addressesOpen(ctx context.Context, addresses []publishAddress) bool {
	var wg sync.WaitGroup
	var waiting atomic.Bool
	for _, a := range addresses {
		if h, ok := s.tunnelHostStatus(a.Hostname); a.Moves && ok && h.coming() && !strings.HasPrefix(a.Hostname, "*.") {
			wg.Go(func() {
				if s.askThroughCloudflare(ctx, a.Hostname) != nil {
					waiting.Store(true)
				}
			})
		}
	}
	wg.Wait()
	return !waiting.Load()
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
	// Begun, it is finished: the page may be closed meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	r = r.WithContext(ctx)
	target := cleanPair(domainPairRequest{Panel: in.Panel, Base: in.Domain})
	if target.Base != "" && target.Base == s.freeName() {
		if err := s.publishFree(r.Context(), in.Account); err != nil {
			s.failPublish(w, err)
			return
		}
		n := s.names()
		s.audit(r, nil, "installation.publish", "installation", nil, domainPair{Panel: n.Panel, Base: n.Base})
		s.getPublish(w, r)
		return
	}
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
	if s.addressMoves() {
		return errPublish{errAddressMoves}
	}
	c, err := s.publishClient(ctx)
	if err != nil {
		return err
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
	door := doorSetting{Kind: doorCloudflare, Private: &domainPair{Panel: from.Panel, Base: from.Base}, Redeploy: true,
		Left: s.stillLeft(zone.Account.ID, false)}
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

// publishClient is the token publishing goes through, when publishing is possible at all.
func (s *Server) publishClient(ctx context.Context) (*cfClient, error) {
	if !s.private() {
		return nil, errPublish{"this installation is published already"}
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errPublish{"Cloudflare is not connected: add an API token first"}
	}
	// What an earlier time left to do is done first: services that hold the addresses of then, and what
	// stands at Cloudflare.
	if s.doorNow.Load().Redeploy {
		if err := s.redeployDoor(ctx); err != nil {
			return nil, err
		}
	}
	if err := s.closeDoor(ctx); err != nil {
		var e cfAPIError
		if !errors.As(err, &e) || e.status != http.StatusUnauthorized && e.status != http.StatusForbidden {
			return nil, errPublish{"not all that was published before is taken away yet: " + err.Error()}
		}
		// The names lead nowhere by now, and the token that is there now does not reach that account.
		s.log.Warn("what was published before stays at Cloudflare, in an account the token does not reach", "err", err)
		var st tunnelState
		if _, err := s.loadSealed(ctx, settingTunnel, &st); err != nil {
			return nil, err
		}
		if err := s.forgetTunnel(ctx); err != nil {
			return nil, err
		}
		if err := s.doorClosed(ctx, st.left()); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// publishFree opens the installation at the names it has, through the owner's account at Cloudflare
// (freedoor.go). All that can be refused is done before anything here changes, and taken away again
// when one step is.
func (s *Server) publishFree(ctx context.Context, account string) (err error) {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if s.addressMoves() {
		return errPublish{errAddressMoves}
	}
	c, err := s.publishClient(ctx)
	if err != nil {
		return err
	}
	n := s.names()
	fqdn := s.freeName()
	if fqdn == "" || fqdn != n.Base {
		return errPublish{"this installation has no free name"}
	}
	can := publishFreeOf(ctx, c, fqdn)
	if can.Problem != "" {
		return errPublish{can.Problem}
	}
	if account == "" {
		account = can.Accounts[0].ID
	} else if !slices.ContainsFunc(can.Accounts, func(a publishAccount) bool { return a.ID == account }) {
		return errPublish{"the Cloudflare token cannot publish in this account"}
	}
	comment, err := s.tunnelComment(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			cctx := context.WithoutCancel(ctx)
			if _, cerr := s.closeTunnel(cctx); cerr != nil {
				s.log.Warn("publishing failed, and something is left at Cloudflare; it is taken away later", "err", cerr)
				d := *s.doorNow.Load()
				d.Closing = true
				if err := s.keepDoor(cctx, d); err != nil {
					s.log.Warn("door: remember that something is left at Cloudflare", "err", err)
				}
			}
		}
	}()
	st, err := s.ensureTunnel(ctx, c, account, comment)
	if err != nil {
		return errPublish{err.Error()}
	}
	s.lookAgain()
	if err := s.ensureFreeDoor(ctx, c, &st, comment, fqdn); err != nil {
		return errPublish{err.Error()}
	}
	if err := s.pointFreeName(ctx, &st); err != nil {
		return errPublish{err.Error()}
	}
	here := domainPair{Panel: n.Panel, Base: n.Base}
	door := doorSetting{Kind: doorCloudflare, Free: true, Account: account, Private: &here, Redeploy: true,
		Left: s.stillLeft(account, true)}
	var next domainsSetting
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		if cur.Move != nil || cur.Previous != nil {
			return errPublish{errMoveOpen.Error()}
		}
		if _, err := tx.Exec(ctx, `UPDATE domains SET `+uncheckedDomain); err != nil {
			return err
		}
		next = cur
		next.Moved = append(next.Moved, domainMoved{From: here, To: here, At: time.Now().UTC(), How: "publish"})
		if err := writeDomains(ctx, tx, &next, cur.Version); err != nil {
			return err
		}
		return writeDoor(ctx, tx, door)
	})
	if err != nil {
		return err
	}
	s.doorChanged(ctx, door, next)
	s.log.Info("published at the free name through Cloudflare", "name", fqdn)
	return nil
}

// makePrivate closes the door that Publish opened: the names go back to the ones of before, which
// were kept, and the reconciler takes the records and the tunnel away at Cloudflare.
func (s *Server) makePrivate(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if s.addressMoves() {
		return errPublish{errAddressMoves}
	}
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
		door.Left = was.Left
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
		if (s.freeDoor() || d.Inside) && s.storageEnabled() {
			if !d.Inside && s.storageInside() {
				return nil // not open yet: the apps stay with what works
			}
			if d.Switched == nil {
				now := time.Now()
				d.Switched = &now
				if err := s.keepDoor(ctx, d); err != nil {
					return err
				}
				s.hub.PushAll(ctx) // from here on the buckets' name leads to Cloudflare inside too
			}
		}
		if err := s.redeployDoor(ctx); err != nil {
			return err
		}
	}
	if !d.Closing {
		return nil
	}
	return s.closeDoor(ctx)
}

func (s *Server) keepDoor(ctx context.Context, d doorSetting) error {
	if err := s.store.SetSetting(ctx, settingDoor, d); err != nil {
		return err
	}
	s.doorNow.Store(&d)
	return nil
}

// redeployDoor deploys again what holds the addresses of before; done once nothing that was begun before
// is still being made. The caller holds publishing.
func (s *Server) redeployDoor(ctx context.Context) error {
	d := *s.doorNow.Load()
	if later, err := s.redeployForAddresses(ctx, d.Switched); err != nil || later {
		return err
	}
	d.Redeploy, d.Switched, d.Inside = false, nil, false
	return s.keepDoor(ctx, d)
}

// closeDoor takes away what is left at Cloudflare of a door that was closed. The caller holds publishing.
func (s *Server) closeDoor(ctx context.Context) error {
	left, err := s.closeTunnel(ctx)
	if err != nil {
		return err
	}
	return s.doorClosed(ctx, left)
}

func (s *Server) doorClosed(ctx context.Context, left *doorLeft) error {
	d := s.doorNow.Load()
	if d == nil || !d.Closing {
		return nil
	}
	done := *d
	done.Closing = false
	if left != nil {
		done.Left = left
	}
	return s.keepDoor(ctx, done)
}

// addressRefRe is a reference to what the installation's names are part of.
var addressRefRe = regexp.MustCompile(`(?i)\$\{\{[^}]*(PUBLIC_DOMAIN|PUBLIC_URL|STATIC_URL|ENDPOINT)[^}]*\}\}`)

// endpointRefRe is one to a bucket's address, which opens at another scheme once it is published.
var endpointRefRe = regexp.MustCompile(`(?i)\$\{\{[^}]*ENDPOINT[^}]*\}\}`)

// privateEndpointRe is one to a bucket's private address, which no change of names touches (ADR 0127).
var privateEndpointRe = regexp.MustCompile(`(?i)\$\{\{\s*([^{}]+\.)?PRIVATE_ENDPOINT\s*\}\}`)

func refersToAddress(refs *regexp.Regexp, value string) bool {
	return refs.MatchString(privateEndpointRe.ReplaceAllString(value, ""))
}

// redeployForAddresses deploys again, as they are, the running services that were deployed before the
// last change of names, or before switched, and hold them: their own address, another service's, or a
// bucket's. later: one that does is still being made; what it was told is seen once it runs.
func (s *Server) redeployForAddresses(ctx context.Context, switched *time.Time) (later bool, err error) {
	names, err := s.domainsSettingFresh(ctx)
	if err != nil {
		return false, err
	}
	if len(names.Moved) == 0 {
		return false, nil
	}
	last, refs := names.Moved[len(names.Moved)-1], addressRefRe
	before := last.At
	same := last.From.Base == last.To.Base // at the free name every address stays what it is
	if same {
		refs = endpointRefRe
	}
	if switched != nil {
		before = *switched
	}
	rows, err := s.store.db.Query(ctx, `SELECT dep.service_id, dep.environment_id, dep.status='active',
			EXISTS (SELECT 1 FROM domains d WHERE d.service_id=dep.service_id AND d.environment_id=dep.environment_id AND `+underBase(1)+`)
		FROM deployments dep JOIN services sv ON sv.id=dep.service_id AND sv.deleted_at IS NULL
		WHERE dep.status IN ('active', 'queued', 'building', 'deploying') AND dep.created_at < $2
			AND NOT EXISTS (SELECT 1 FROM deployments n WHERE n.service_id=dep.service_id AND n.environment_id=dep.environment_id AND n.created_at >= $2)`, names.Base, before)
	if err != nil {
		return false, err
	}
	type running struct {
		service, env  uuid.UUID
		active, named bool
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (running, error) {
		var x running
		err := r.Scan(&x.service, &x.env, &x.active, &x.named)
		return x, err
	})
	if err != nil {
		return false, err
	}
	refers := map[uuid.UUID]map[uuid.UUID]bool{} // environment → service, uuid.Nil for all of them
	for _, x := range all {
		if refers[x.env] == nil {
			vars, err := s.store.ListVariables(ctx, x.env, nil, true)
			if err != nil {
				return false, err
			}
			refers[x.env] = map[uuid.UUID]bool{}
			for _, v := range vars {
				if !refersToAddress(refs, v.Value) {
					continue
				}
				if v.ServiceID == nil {
					refers[x.env][uuid.Nil] = true
				} else {
					refers[x.env][*v.ServiceID] = true
				}
			}
		}
	}
	for _, x := range all { // only now that nothing can stop it half way
		if (same || !x.named) && !refers[x.env][x.service] && !refers[x.env][uuid.Nil] {
			continue
		}
		if !x.active {
			later = true
			continue
		}
		if err := s.redeployActive(ctx, x.service, x.env, "redeploy"); err != nil {
			s.log.Warn("a service could not be deployed again with the new addresses", "service", x.service, "err", err)
		}
	}
	return later, nil
}

// closeTunnel takes away what a tunnel leaves at Cloudflare: its records, then the tunnel itself.
// Without a token there is nothing it can do, and nothing is asked for; left says that all of it is
// still there.
func (s *Server) closeTunnel(ctx context.Context) (left *doorLeft, err error) {
	var st tunnelState
	if ok, err := s.loadSealed(ctx, settingTunnel, &st); err != nil || !ok || st.TunnelID == "" {
		return nil, err
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		return nil, err
	}
	comment, err := s.tunnelComment(ctx)
	if err != nil {
		return nil, err
	}
	if st.Free != nil {
		if err := s.closeFreeDoor(ctx, c, st, comment); err != nil {
			return nil, err
		}
	}
	if c != nil {
		denied := func(err error) bool { // a token for the free name need not see any zone, nor its records
			var e cfAPIError
			return st.Free != nil && errors.As(err, &e) && (e.status == http.StatusUnauthorized || e.status == http.StatusForbidden)
		}
		zones, err := c.zones(ctx)
		if err != nil && !denied(err) {
			return nil, err
		}
		for _, z := range zones {
			if z.Account.ID != st.AccountID {
				continue
			}
			ours, err := c.commentedRecords(ctx, z.ID, comment)
			if denied(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, r := range ours {
				if err := c.remove(ctx, z.ID, r.ID); err != nil {
					return nil, err
				}
			}
		}
		if err := c.deleteTunnel(ctx, st.AccountID, st.TunnelID); err != nil {
			return nil, fmt.Errorf("the tunnel could not be removed yet: %w", err)
		}
		s.log.Info("cloudflare tunnel removed", "tunnel", st.TunnelID)
	}
	if c == nil {
		left = st.left()
	}
	return left, s.forgetTunnel(ctx)
}

// left is what stays at Cloudflare when this is forgotten.
func (st tunnelState) left() *doorLeft {
	if st.TunnelID == "" {
		return nil
	}
	return &doorLeft{Account: st.AccountID, Free: st.Free != nil}
}

func (s *Server) forgetTunnel(ctx context.Context) error {
	if _, err := s.store.db.Exec(ctx, `DELETE FROM settings WHERE key=$1`, settingTunnel); err != nil {
		return err
	}
	s.tunnel.mu.Lock()
	s.tunnel.hosts, s.tunnel.problem, s.tunnel.configured, s.tunnel.token, s.tunnel.target, s.tunnel.free = nil, "", "", "", "", freeDoorKeeper{}
	s.tunnel.mu.Unlock()
	return nil
}
