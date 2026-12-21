package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
)

// The installation's two domains (ADR 0095): the dashboard's, and the one apps get their names
// under. They were fixed in .env at install; they now live in the settings table, so they can move
// from the dashboard. The env pair seeds them and is compared with the last pair it seeded: a
// changed .env (an edit, the installer re-run with other domains) stages a move like the dashboard
// does, and is never applied unproven.
//
// Every read goes through s.names(), an immutable snapshot swapped in one step, so one plan never
// mixes old and new names. Config.PanelDomain and Config.BaseDomain are read only here
// (TestDomainReadsGoThroughNames).

const domainsKey = "installation_domains"

// domainNames is one snapshot of the names the installation answers to.
type domainNames struct {
	Panel, Base string
	// While a move is proven: the new dashboard name, and a name under the new apps domain routed
	// to the dashboard for its proof (when the dashboard is not under it).
	StagedPanel, CheckHost string
	// After a move, until retired: the old names, still served.
	PrevPanel, PrevBase string
}

// domainsSetting is what is stored under domainsKey.
type domainsSetting struct {
	Version  int64         `json:"version"`
	Panel    string        `json:"panel"`
	Base     string        `json:"base"`
	Seed     domainPair    `json:"seed"`
	Previous *domainsPrev  `json:"previous,omitempty"`
	Move     *domainMove   `json:"move,omitempty"`
	Dismiss  *domainPair   `json:"dismissedEnv,omitempty"`
	Moved    []domainMoved `json:"history,omitempty"`
}

type domainPair struct {
	Panel string `json:"panel"`
	Base  string `json:"base"`
}

type domainsPrev struct {
	Panel   string    `json:"panel"`
	Base    string    `json:"base"`
	MovedAt time.Time `json:"movedAt"`
}

// domainMoved is one finished move, for the record.
type domainMoved struct {
	From domainPair `json:"from"`
	To   domainPair `json:"to"`
	At   time.Time  `json:"at"`
	How  string     `json:"how"` // dashboard, env, back, retire
}

// domainMove is a move being proven: nothing is served differently but its staged names.
type domainMove struct {
	ID        string     `json:"id"`
	Origin    string     `json:"origin"` // dashboard or env
	Panel     string     `json:"panel"`
	Base      string     `json:"base"`
	ProbeKey  string     `json:"probeKey"`
	CheckHost string     `json:"checkHost,omitempty"`
	StartedAt time.Time  `json:"startedAt"`
	ProvenAt  *time.Time `json:"provenAt,omitempty"`
	// Proof says what the last probe of each name found.
	Proof map[string]string `json:"proof,omitempty"`
	Error string            `json:"error,omitempty"`
}

// names is the current snapshot. Before loadDomains runs (tests, the first moments of a start) it is
// the configured pair.
func (s *Server) names() domainNames {
	if p := s.domainSnap.Load(); p != nil {
		return *p
	}
	return domainNames{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
}

func (s *Server) panelDomain() string { return s.names().Panel }

// own says whether host is one of the dashboard's names: current, being proven, or still served.
func (n domainNames) own(host string) bool {
	return host != "" && (host == n.Panel || host == n.StagedPanel || host == n.CheckHost || host == n.PrevPanel)
}
func (s *Server) baseDomain() string { return s.names().Base }

func namesOf(st domainsSetting) *domainNames {
	n := &domainNames{Panel: st.Panel, Base: st.Base}
	if st.Previous != nil {
		n.PrevPanel, n.PrevBase = st.Previous.Panel, st.Previous.Base
		if n.PrevPanel == n.Panel {
			n.PrevPanel = ""
		}
		if n.PrevBase == n.Base {
			n.PrevBase = ""
		}
	}
	if m := st.Move; m != nil {
		if m.Panel != st.Panel {
			n.StagedPanel = m.Panel
		}
		n.CheckHost = m.CheckHost
	}
	return n
}

// loadDomains reads the stored pair, seeding it from the env the first time, and stages a move when
// the env asks for another pair. It never fails a start.
func (s *Server) loadDomains(ctx context.Context) {
	env := domainPair{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
	var st domainsSetting
	err := s.store.GetSetting(ctx, domainsKey, &st)
	switch {
	case errors.Is(err, ErrNotFound) || (err == nil && st.Panel == "" && st.Base == ""):
		st = domainsSetting{Version: 1, Panel: env.Panel, Base: env.Base, Seed: env}
		if err := s.store.SetSetting(ctx, domainsKey, st); err != nil {
			s.log.Warn("domains: keep the configured pair", "err", err)
		}
	case err != nil:
		s.log.Warn("domains: read the stored pair; serving the configured one", "err", err)
		return
	}
	s.domainSnap.Store(namesOf(st))
	if env == st.Seed || env == (domainPair{Panel: st.Panel, Base: st.Base}) || (st.Dismiss != nil && *st.Dismiss == env) {
		if env != st.Seed { // the env caught up with a move made in the dashboard
			_ = s.setDomains(ctx, nil, func(d *domainsSetting) error { d.Seed = env; return nil })
		}
		return
	}
	if st.Move != nil || env.Panel == "" {
		return // one move at a time; an env without a dashboard name is a development setup
	}
	// The installer or an edit asks for another pair: prove it first, then it moves on its own.
	s.log.Info("domains: the environment names other domains; staging a move", "panel", env.Panel, "base", env.Base)
	if err := s.stageMove(ctx, env, "env"); err != nil {
		s.log.Warn("domains: the environment's domains cannot be staged", "err", err)
	}
}

// setDomains changes the stored setting: inside tx when given, else on its own. It compares the
// version, so two writers cannot both win, then swaps the snapshot and tells the edges.
func (s *Server) setDomains(ctx context.Context, tx pgx.Tx, fn func(*domainsSetting) error) error {
	var next domainsSetting
	apply := func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1 FOR UPDATE`, domainsKey).Scan(&raw); err != nil {
			return mapErr(err)
		}
		var cur domainsSetting
		if err := json.Unmarshal(raw, &cur); err != nil {
			return err
		}
		next = cur
		if err := fn(&next); err != nil {
			return err
		}
		next.Version = cur.Version + 1
		b, err := json.Marshal(next)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE settings SET value=$2, updated_at=now() WHERE key=$1`, domainsKey, b)
		return err
	}
	var err error
	if tx != nil {
		err = apply(tx)
	} else {
		err = s.store.tx(ctx, apply)
	}
	if err != nil {
		return err
	}
	if tx == nil {
		s.domainsChanged(ctx, next)
	}
	return nil
}

// domainsChanged swaps the snapshot after a commit and tells everything that derives from it.
func (s *Server) domainsChanged(ctx context.Context, st domainsSetting) {
	s.domainSnap.Store(namesOf(st))
	s.hub.PushAll(context.WithoutCancel(ctx))
	s.kickTunnel()
	s.kickDomainMove()
}

func (s *Server) domainsSetting(ctx context.Context) (domainsSetting, error) {
	var st domainsSetting
	err := s.store.GetSetting(ctx, domainsKey, &st)
	if errors.Is(err, ErrNotFound) {
		n := s.names()
		return domainsSetting{Panel: n.Panel, Base: n.Base}, nil
	}
	return st, err
}

// ---- validation ---------------------------------------------------------------------------------

// domainProblem is one reason a pair cannot be moved to.
type domainProblem struct {
	Field   string `json:"field" enum:"panel,base"`
	Message string `json:"message"`
}

// nameRename is one app name a move renames.
type nameRename struct {
	DomainID string `json:"domainId"`
	Service  string `json:"service"`
	From     string `json:"from"`
	To       string `json:"to"`
}

// checkPair says what is wrong with moving to target, and which app names it would rename.
func (s *Server) checkPair(ctx context.Context, target domainPair) ([]domainProblem, []nameRename) {
	var problems []domainProblem
	cur := s.names()
	bad := func(field, msg string) { problems = append(problems, domainProblem{Field: field, Message: msg}) }
	for _, f := range []struct{ field, v string }{{"panel", target.Panel}, {"base", target.Base}} {
		switch {
		case f.v == "":
			bad(f.field, "a name is needed")
		case !hostnameRe.MatchString(f.v) || strings.HasPrefix(f.v, "*.") || net.ParseIP(f.v) != nil:
			bad(f.field, f.v+" is not a host name")
		case !strings.Contains(f.v, "."):
			bad(f.field, f.v+" needs at least two labels")
		case (f.v == "localhost" || strings.HasSuffix(f.v, ".localhost")) && !strings.HasSuffix(cur.Panel, "localhost"):
			bad(f.field, "a .localhost name only works on a development machine")
		}
	}
	if len(problems) > 0 {
		return problems, nil
	}
	if target.Panel == cur.Panel && target.Base == cur.Base {
		bad("panel", "these are the names in use")
		return problems, nil
	}
	if target.Panel != target.Base && strings.HasSuffix(target.Panel, "."+target.Base) {
		// The dashboard under the apps domain is fine, but not as a name an app could be given.
		if label := strings.TrimSuffix(target.Panel, "."+target.Base); !strings.Contains(label, ".") && strings.Contains(label, "-") {
			bad("panel", target.Panel+" looks like an app's generated name: pick another")
		}
	}
	for _, own := range []string{"s3." + target.Base, "tcp." + target.Base} {
		if target.Panel == own {
			bad("panel", own+" is Servera's own name for storage or TCP proxies")
		}
	}
	// The new dashboard name must not be any app's, now or after the move.
	renames, err := s.plannedRenames(ctx, cur.Base, target.Base)
	if err != nil {
		bad("base", "the app names could not be read: "+err.Error())
		return problems, nil
	}
	taken := map[string]string{}
	rows, err := s.store.db.Query(ctx, `SELECT d.hostname, COALESCE(d.previous_hostname,''), sv.name FROM domains d JOIN services sv ON sv.id=d.service_id`)
	if err == nil {
		for rows.Next() {
			var h, p, sv string
			if rows.Scan(&h, &p, &sv) == nil {
				taken[h] = sv
				if p != "" {
					taken[p] = sv
				}
			}
		}
		rows.Close()
	}
	moving := map[string]bool{}
	for _, rn := range renames {
		moving[rn.From] = true
	}
	for _, rn := range renames {
		if sv, ok := taken[rn.To]; ok && !moving[rn.To] {
			bad("base", fmt.Sprintf("%s (%s) would become %s, which %s already uses", rn.From, rn.Service, rn.To, sv))
		}
		if len(rn.To) > 253 {
			bad("base", rn.To+" would be longer than a host name can be")
		}
		if rn.To == target.Panel {
			bad("panel", target.Panel+" would be the name of "+rn.Service)
		}
	}
	if sv, ok := taken[target.Panel]; ok && target.Panel != cur.Panel {
		bad("panel", target.Panel+" is a domain of "+sv)
	}
	return problems, renames
}

// plannedRenames lists the names under from that a move to base to would rename: the generated
// names, and custom ones an administrator made under the apps domain. Labels are kept exactly.
func (s *Server) plannedRenames(ctx context.Context, from, to string) ([]nameRename, error) {
	if from == "" || from == to {
		return nil, nil
	}
	rows, err := s.store.db.Query(ctx, `SELECT d.id, sv.name, d.hostname FROM domains d JOIN services sv ON sv.id=d.service_id
		WHERE right(lower(d.hostname), length($1)+1) = '.' || lower($1) ORDER BY d.hostname`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []nameRename
	for rows.Next() {
		var rn nameRename
		var id [16]byte
		if err := rows.Scan(&id, &rn.Service, &rn.From); err != nil {
			return nil, err
		}
		rn.DomainID = fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
		rn.To = strings.TrimSuffix(rn.From, from) + to
		out = append(out, rn)
	}
	return out, rows.Err()
}

// ---- the move -----------------------------------------------------------------------------------

var (
	errMoveOpen  = errors.New("a move is already being proven: finish or cancel it first")
	errGraceOpen = errors.New("the previous names are still served: retire them, or move back, before another move")
)

// stageMove starts proving target: its names are served next to the current ones, nothing else
// changes.
func (s *Server) stageMove(ctx context.Context, target domainPair, origin string) error {
	if s.cfg.PublicURL != "" {
		return errors.New("the dashboard address is fixed by SERVERA_PUBLIC_URL")
	}
	if problems, _ := s.checkPair(ctx, target); len(problems) > 0 {
		return fmt.Errorf("%s", problems[0].Message)
	}
	cur := s.names()
	check := ""
	if target.Base != cur.Base && target.Panel != target.Base && !strings.HasSuffix(target.Panel, "."+target.Base) {
		check = "servera-check-" + hex.EncodeToString(randomBytes(3)) + "." + target.Base
	}
	return s.setDomains(ctx, nil, func(d *domainsSetting) error {
		if d.Move != nil {
			return errMoveOpen
		}
		if d.Previous != nil {
			return errGraceOpen
		}
		d.Move = &domainMove{ID: ids.New().String(), Origin: origin, Panel: target.Panel, Base: target.Base,
			ProbeKey: hex.EncodeToString(randomBytes(32)), CheckHost: check, StartedAt: time.Now().UTC()}
		d.Dismiss = nil
		return nil
	})
}

// cancelMove stops proving a move. An env move cancelled is remembered, so the next start does not
// stage it again.
func (s *Server) cancelMove(ctx context.Context) error {
	env := domainPair{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
	return s.setDomains(ctx, nil, func(d *domainsSetting) error {
		if d.Move == nil {
			return ErrNotFound
		}
		if d.Move.Origin == "env" {
			d.Dismiss = &env
		}
		d.Move = nil
		return nil
	})
}

// probeAnswer is what a name proves it reaches this installation with.
func probeAnswer(key, challenge string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte("servera-domain-move\x00" + challenge))
	return hex.EncodeToString(m.Sum(nil))
}

type domainProbeRequest struct {
	C string `query:"c" json:"-" description:"A random challenge, 16 to 128 characters."`
}

type domainProbeResponse struct {
	Answer string `json:"answer"`
}

// GET /api/v1/domain-move/probe?c=: answers a staged move's challenge, on any of its names.
func (s *Server) domainMoveProbe(w http.ResponseWriter, r *http.Request) {
	st, err := s.domainsSetting(r.Context())
	c := r.URL.Query().Get("c")
	if err != nil || st.Move == nil || len(c) < 16 || len(c) > 128 {
		writeError(w, http.StatusNotFound, "no move is being proven")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, domainProbeResponse{Answer: probeAnswer(st.Move.ProbeKey, c)})
}

// probeName asks host, from outside, whether it reaches this installation: over HTTPS with a valid
// certificate when the installation issues them, else as the edge serves it.
func (s *Server) probeName(ctx context.Context, host, key string) error {
	challenge := hex.EncodeToString(randomBytes(16))
	scheme := "https"
	mode := s.tlsMode(host)
	if mode == "none" {
		scheme = "http"
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !strings.HasSuffix(host, ".localhost") {
		dialer.Resolver = publicResolver(s.cfg.DNSResolvers).(*net.Resolver)
	}
	tr := &http.Transport{DialContext: dialer.DialContext, TLSClientConfig: &tls.Config{ServerName: host}}
	if mode == "internal" {
		// Caddy's own CA: the answer below still proves the name reaches this installation.
		tr.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // proven by the HMAC answer
	}
	if strings.HasSuffix(host, ".localhost") && s.cfg.PanelUpstream != "" {
		// Development: the edge is reached inside the Compose network.
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, devEdgeAddr)
		}
	}
	client := &http.Client{Transport: tr, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer tr.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+host+"/api/v1/domain-move/probe?c="+challenge, nil)
	resp, err := client.Do(req)
	if err != nil {
		return explainProbe(host, err)
	}
	defer resp.Body.Close()
	var out struct {
		Answer string `json:"answer"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil {
		return fmt.Errorf("%s answers, but not as this installation (HTTP %d): its DNS may point at another server", host, resp.StatusCode)
	}
	if !hmac.Equal([]byte(out.Answer), []byte(probeAnswer(key, challenge))) {
		return fmt.Errorf("%s answers as another Servera installation: its DNS points elsewhere", host)
	}
	return nil
}

func explainProbe(host string, err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("%s does not resolve yet: create its DNS record", host)
	case strings.Contains(msg, "certificate"):
		return fmt.Errorf("%s points here, but its certificate is not issued yet (it takes a minute once DNS points here)", host)
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "refused"):
		return fmt.Errorf("%s does not answer: its DNS may point at another address, or a firewall closes ports 80 and 443", host)
	}
	return fmt.Errorf("%s: %v", host, err)
}

// devEdgeAddr is the edge inside the development Compose network, where .localhost names lead.
const devEdgeAddr = "servera-edge:80"

// proveMove probes every name of the staged move and records what it found. A proof is valid for
// ten minutes; commit asks for a fresh one.
func (s *Server) proveMove(ctx context.Context) (*domainMove, error) {
	st, err := s.domainsSetting(ctx)
	if err != nil || st.Move == nil {
		return nil, ErrNotFound
	}
	m := *st.Move
	hosts := []string{m.Panel}
	if m.CheckHost != "" {
		hosts = append(hosts, m.CheckHost)
	}
	proof := map[string]string{}
	ok := true
	for _, h := range hosts {
		if err := s.probeName(ctx, h, m.ProbeKey); err != nil {
			proof[h], ok = err.Error(), false
		} else {
			proof[h] = "ok"
		}
	}
	var proven *time.Time
	if ok {
		now := time.Now().UTC()
		proven = &now
	}
	err = s.setDomains(ctx, nil, func(d *domainsSetting) error {
		if d.Move == nil || d.Move.ID != m.ID {
			return ErrNotFound
		}
		d.Move.Proof, d.Move.ProvenAt = proof, proven
		m = *d.Move
		return nil
	})
	return &m, err
}

func (m *domainMove) freshlyProven() bool {
	return m.ProvenAt != nil && time.Since(*m.ProvenAt) < 10*time.Minute
}

// commitMove switches to the staged names in one transaction: the setting, and every app name under
// the apps domain renamed with its old name kept. From here the old names are served next to the
// new ones until they are retired.
func (s *Server) commitMove(ctx context.Context, moveID, how string) error {
	st, err := s.domainsSetting(ctx)
	if err != nil {
		return err
	}
	if st.Move == nil || (moveID != "" && st.Move.ID != moveID) {
		return ErrNotFound
	}
	if !st.Move.freshlyProven() {
		return errors.New("the new names are not proven: they must answer as this installation first")
	}
	m := *st.Move
	from := domainPair{Panel: st.Panel, Base: st.Base}
	var next domainsSetting
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		if m.Base != from.Base {
			if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=hostname,
				hostname=left(hostname, length(hostname)-length($1)) || $2, dns_checked_at=NULL
				WHERE right(lower(hostname), length($1)+1) = '.' || lower($1)`, from.Base, m.Base); err != nil {
				return mapErr(err)
			}
		}
		return s.setDomains(ctx, tx, func(d *domainsSetting) error {
			if d.Move == nil || d.Move.ID != m.ID {
				return ErrNotFound
			}
			d.Previous = &domainsPrev{Panel: from.Panel, Base: from.Base, MovedAt: time.Now().UTC()}
			d.Panel, d.Base, d.Move = m.Panel, m.Base, nil
			d.Moved = append(d.Moved, domainMoved{From: from, To: domainPair{Panel: m.Panel, Base: m.Base}, At: time.Now().UTC(), How: how})
			next = *d
			return nil
		})
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// moveBack returns to the previous names while they are still served: the same switch the other way.
// Names made under the new apps domain meanwhile move back too, keeping theirs as previous.
func (s *Server) moveBack(ctx context.Context) error {
	st, err := s.domainsSetting(ctx)
	if err != nil {
		return err
	}
	if st.Previous == nil {
		return errors.New("there are no previous names to move back to")
	}
	if st.Move != nil {
		return errMoveOpen
	}
	cur := domainPair{Panel: st.Panel, Base: st.Base}
	back := domainPair{Panel: st.Previous.Panel, Base: st.Previous.Base}
	var next domainsSetting
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		if back.Base != cur.Base {
			if _, err := tx.Exec(ctx, `UPDATE domains SET hostname=previous_hostname, previous_hostname=hostname, dns_checked_at=NULL
				WHERE previous_hostname IS NOT NULL`); err != nil {
				return mapErr(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=hostname,
				hostname=left(hostname, length(hostname)-length($1)) || $2, dns_checked_at=NULL
				WHERE previous_hostname IS NULL AND right(lower(hostname), length($1)+1) = '.' || lower($1)`, cur.Base, back.Base); err != nil {
				return mapErr(err)
			}
		}
		return s.setDomains(ctx, tx, func(d *domainsSetting) error {
			d.Previous = &domainsPrev{Panel: cur.Panel, Base: cur.Base, MovedAt: time.Now().UTC()}
			d.Panel, d.Base = back.Panel, back.Base
			d.Moved = append(d.Moved, domainMoved{From: cur, To: back, At: time.Now().UTC(), How: "back"})
			next = *d
			return nil
		})
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// retireNames stops serving the previous names.
func (s *Server) retireNames(ctx context.Context) error {
	var next domainsSetting
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=NULL WHERE previous_hostname IS NOT NULL`); err != nil {
			return err
		}
		return s.setDomains(ctx, tx, func(d *domainsSetting) error {
			if d.Previous == nil {
				return ErrNotFound
			}
			d.Moved = append(d.Moved, domainMoved{From: domainPair{Panel: d.Previous.Panel, Base: d.Previous.Base},
				To: domainPair{Panel: d.Panel, Base: d.Base}, At: time.Now().UTC(), How: "retire"})
			d.Previous = nil
			next = *d
			return nil
		})
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// kickDomainMove wakes the loop that proves a staged move.
func (s *Server) kickDomainMove() {
	select {
	case s.domainMoveKick <- struct{}{}:
	default:
	}
}

// runDomainMoves proves a staged move every 20 seconds while one is open, and commits a move the
// env asked for as soon as it is proven: the dashboard's wait for the person's confirmation.
func (s *Server) runDomainMoves(ctx context.Context) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.domainMoveKick:
			// Routes for a staged name reach the edges first.
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
		st, err := s.domainsSetting(ctx)
		if err != nil || st.Move == nil {
			continue
		}
		m, err := s.proveMove(ctx)
		if err != nil || m == nil {
			continue
		}
		if m.Origin == "env" && m.freshlyProven() {
			if err := s.commitMove(ctx, m.ID, "env"); err != nil {
				s.log.Warn("domains: commit the move the environment asked for", "err", err)
			} else {
				s.log.Info("domains: moved to the environment's domains", "panel", m.Panel, "base", m.Base)
			}
		}
	}
}

// GET /api/agent/whoami (node token): the node's id. An agent asks it at a new dashboard address
// before following it there (ADR 0095).
func (s *Server) agentWhoami(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	node, err := s.store.NodeByToken(r.Context(), hashToken(tok))
	if err != nil || tok == "" {
		writeError(w, http.StatusUnauthorized, "invalid node token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"nodeId": node.ID.String()})
}

// agentURLOf is the address an agent connects to at a dashboard name.
func agentURLOf(panel string, tlsMode func(string) string) string {
	if tlsMode(panel) == "none" {
		return "ws://" + panel + "/api/agent/connect"
	}
	return "wss://" + panel + "/api/agent/connect"
}
