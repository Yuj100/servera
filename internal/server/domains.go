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
	"github.com/servera-build/servera/internal/protocol"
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
	StagedBase             string
	// After a move, until retired: the old names, still served.
	PrevPanel, PrevBase string
	// Moved: the installation has moved at least once, so its servers are told its address.
	Moved bool
	// Version is the stored setting's: a snapshot never replaces a newer one.
	Version int64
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
	// KeptHere are the domains that were under the current apps domain before the switch and kept
	// their names; KeptThere, those left under the previous one. Move Back and the sweep for names
	// made while the switch ran leave them alone. Ids, not times: the database's clock and the
	// server's need not agree.
	KeptHere  []string `json:"keptHere,omitempty"`
	KeptThere []string `json:"keptThere,omitempty"`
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

// appBases are the apps domains names are generated under: the current one, the previous one still
// served, and one being proven.
func (n domainNames) appBases() []string {
	var out []string
	for _, b := range []string{n.Base, n.PrevBase, n.StagedBase} {
		if b != "" {
			out = append(out, b)
		}
	}
	return out
}

// reserved says whether host is the storage gateway's name, under an apps domain in play or inside the
// private networks (ADR 0127), the extensions' there (ADR 0129), or a wildcard over one inside: a service
// that held it would be sent the requests of every app that uses a bucket, or the tokens of extensions.
func (n domainNames) reserved(host string) bool {
	for _, inside := range []string{protocol.StoragePrivateHost, protocol.ExtensionsPrivateHost} {
		if _, parent, _ := strings.Cut(inside, "."); host == inside || host == "*."+parent {
			return true
		}
	}
	for _, b := range n.appBases() {
		if host == "s3."+b {
			return true
		}
	}
	return false
}

// storeNames installs a snapshot unless a newer one is already there: two commits finishing in the
// other order must not leave the older names served.
func (s *Server) storeNames(n *domainNames) {
	for {
		old := s.domainSnap.Load()
		if old != nil && old.Version > n.Version {
			return
		}
		if s.domainSnap.CompareAndSwap(old, n) {
			return
		}
	}
}

// served is what the edges see of a snapshot: its version aside.
func (n domainNames) served() domainNames {
	n.Version = 0
	return n
}

func namesOf(st domainsSetting) *domainNames {
	n := &domainNames{Panel: st.Panel, Base: st.Base, Version: st.Version, Moved: len(st.Moved) > 0 || st.Previous != nil}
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
		if m.Base != st.Base {
			n.StagedBase = m.Base
		}
		n.CheckHost = m.CheckHost
	}
	return n
}

// loadDomains reads the stored pair, seeding it from the env the first time, and stages a move when
// the env asks for another pair. It never fails a start; false says the setting could not be read,
// and the caller tries again.
func (s *Server) loadDomains(ctx context.Context) bool {
	env := domainPair{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
	var st domainsSetting
	err := s.store.GetSetting(ctx, domainsKey, &st)
	switch {
	case errors.Is(err, ErrNotFound) || (err == nil && st.Panel == "" && st.Base == ""):
		st = domainsSetting{Version: 1, Panel: env.Panel, Base: env.Base, Seed: env}
		if err := s.store.SetSetting(ctx, domainsKey, st); err != nil {
			s.log.Warn("domains: keep the configured pair", "err", err)
			return false
		}
	case err != nil:
		s.log.Warn("domains: read the stored pair; trying again", "err", err)
		return false
	}
	s.storeNames(namesOf(st))
	// A move the env asked for, which the env no longer asks for, ends here.
	if m := st.Move; m != nil && m.Origin == "env" && (domainPair{Panel: m.Panel, Base: m.Base}) != env {
		if err := s.setDomains(ctx, func(d *domainsSetting) error {
			if d.Move != nil && d.Move.ID == m.ID {
				d.Move = nil
			}
			return nil
		}); err == nil {
			st.Move = nil
		}
	}
	current := domainPair{Panel: st.Panel, Base: st.Base}
	switch {
	case env == st.Seed, st.Dismiss != nil && *st.Dismiss == env:
		return true
	case env == current: // the env caught up with a move made in the dashboard
		_ = s.setDomains(ctx, func(d *domainsSetting) error { d.Seed = env; return nil })
		return true
	case st.Move != nil || st.Previous != nil || env.Panel == "":
		// One move at a time, none while old names are served; an env without a dashboard name is
		// a development setup.
		return true
	}
	// The installer or an edit asks for another pair: prove it first, then it moves on its own.
	s.log.Info("domains: the environment names other domains; staging a move", "panel", env.Panel, "base", env.Base)
	if err := s.stageMove(ctx, env, "env"); err != nil {
		s.log.Warn("domains: the environment's domains cannot be staged", "err", err)
	}
	return true
}

// waitFor reads a stored setting before anything is served: serving the configured domains
// meanwhile, say, would after a move route the old names and generate addresses under them.
func (s *Server) waitFor(ctx context.Context, load func(context.Context) bool) error {
	for !load(ctx) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

// lockDomains reads the setting inside tx and holds it until the transaction ends: whoever changes
// domain rows with it locks it first, so two changes run one after the other.
func lockDomains(ctx context.Context, tx pgx.Tx) (domainsSetting, error) {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1 FOR UPDATE`, domainsKey).Scan(&raw); err != nil {
		return domainsSetting{}, mapErr(err)
	}
	var cur domainsSetting
	return cur, json.Unmarshal(raw, &cur)
}

func writeDomains(ctx context.Context, tx pgx.Tx, next *domainsSetting, from int64) error {
	next.Version = from + 1
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE settings SET value=$2, updated_at=now() WHERE key=$1`, domainsKey, b)
	return err
}

// setDomains changes the stored setting on its own, under its lock, then swaps the snapshot and
// tells the edges when what they serve changed.
func (s *Server) setDomains(ctx context.Context, fn func(*domainsSetting) error) error {
	var next domainsSetting
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		next = cur
		if err := fn(&next); err != nil {
			return err
		}
		return writeDomains(ctx, tx, &next, cur.Version)
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// domainsChanged swaps the snapshot after a commit and tells everything that derives from it, when
// the names served changed: a proof recorded changes nothing the edges see.
func (s *Server) domainsChanged(ctx context.Context, st domainsSetting) {
	before := s.names().served()
	n := namesOf(st)
	s.storeNames(n)
	if n.served() == before {
		return
	}
	s.hub.PushAll(context.WithoutCancel(ctx))
	s.kickTunnel()
	if st.Move != nil && (n.StagedPanel != before.StagedPanel || n.CheckHost != before.CheckHost) {
		s.kickDomainMove() // a new move: prove it as soon as the edges route it
	}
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
	for _, rn := range renames {
		// A name another row holds now cannot be this row's new one, even if that row moves too: a
		// name is current or previous, never both (the database refuses it as well).
		if sv, ok := taken[rn.To]; ok {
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
	errNoChange  = errors.New("no change")
	errMoveOpen  = errors.New("a move is already being proven: finish or cancel it first")
	errGraceOpen = errors.New("the previous names are still served: retire them, or move back, before another move")
)

// stageMove starts proving target: its names are served next to the current ones, nothing else
// changes.
func (s *Server) stageMove(ctx context.Context, target domainPair, origin string) error {
	if s.cfg.PublicURL != "" {
		return errors.New("the dashboard address is fixed by SERVERA_PUBLIC_URL")
	}
	if s.private() {
		return errors.New(errPrivate("its domains can move")) // a move is proven from outside
	}
	if s.freeDoor() {
		return errors.New("this installation is published at its free name: stop publishing, then publish it at your domain")
	}
	if problems, _ := s.checkPair(ctx, target); len(problems) > 0 {
		return fmt.Errorf("%s", problems[0].Message)
	}
	cur := s.names()
	check := ""
	if target.Base != cur.Base {
		// A random name only the wildcard record answers: it proves the apps domain, whatever
		// record the dashboard's own name has.
		check = "servera-check-" + hex.EncodeToString(randomBytes(3)) + "." + target.Base
	}
	return s.setDomains(ctx, func(d *domainsSetting) error {
		if d.Move != nil {
			return errMoveOpen
		}
		if d.Previous != nil {
			return errGraceOpen
		}
		d.Move = &domainMove{ID: ids.New().String(), Origin: origin, Panel: target.Panel, Base: target.Base,
			ProbeKey: hex.EncodeToString(randomBytes(32)), CheckHost: check, StartedAt: time.Now().UTC()}
		return nil
	})
}

// cancelMove stops proving a move. An env move cancelled is remembered, so the next start does not
// stage it again.
func (s *Server) cancelMove(ctx context.Context) error {
	env := domainPair{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
	return s.setDomains(ctx, func(d *domainsSetting) error {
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
	mode := s.outsideTLS(host)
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
	err = s.setDomains(ctx, func(d *domainsSetting) error {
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

// underBase is the SQL condition for a hostname under the apps domain in parameter $n.
func underBase(n int) string {
	return fmt.Sprintf(`right(lower(hostname), length($%d)+1) = '.' || lower($%d)`, n, n)
}

// keptUnder lists the domains under base that no switch renamed (no previous name).
func keptUnder(ctx context.Context, tx pgx.Tx, base string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id::text FROM domains WHERE previous_hostname IS NULL AND `+underBase(1), base)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ownNamesFree refuses a switch that left a domain holding one of Servera's own names: the
// dashboard's, current or previous, or storage's.
func ownNamesFree(ctx context.Context, tx pgx.Tx, names ...string) error {
	var host string
	err := tx.QueryRow(ctx, `SELECT hostname FROM domains WHERE lower(hostname) = ANY($1) OR lower(previous_hostname) = ANY($1) LIMIT 1`, names).Scan(&host)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("an app address would become %s, a name Servera itself uses: rename that domain first", host)
}

// commitMove switches to the staged names in one transaction: the setting, and every app name under
// the apps domain renamed with its old name kept. From here the old names are served next to the
// new ones until they are retired.
func (s *Server) commitMove(ctx context.Context, moveID, how string) error {
	st, err := s.domainsSetting(ctx)
	if err != nil {
		return err
	}
	if st.Move == nil {
		return ErrNotFound
	}
	// The app names may have changed since the move was staged.
	if problems, _ := s.checkPair(ctx, domainPair{Panel: st.Move.Panel, Base: st.Move.Base}); len(problems) > 0 {
		return errors.New(problems[0].Message)
	}
	env := domainPair{Panel: s.cfg.PanelDomain, Base: s.cfg.BaseDomain}
	var next domainsSetting
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		m := cur.Move
		if m == nil || (moveID != "" && m.ID != moveID) {
			return ErrNotFound
		}
		if !m.freshlyProven() {
			return errors.New("the new names are not proven: they must answer as this installation first")
		}
		from := domainPair{Panel: cur.Panel, Base: cur.Base}
		prev := &domainsPrev{Panel: from.Panel, Base: from.Base, MovedAt: time.Now().UTC()}
		if m.Base != from.Base {
			if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=hostname,
				hostname=left(hostname, length(hostname)-length($1)) || $2, dns_checked_at=NULL, reached_at=NULL, failing_since=NULL
				WHERE previous_hostname IS NULL AND `+underBase(1), from.Base, m.Base); err != nil {
				return nameClash(err)
			}
			if prev.KeptHere, err = keptUnder(ctx, tx, m.Base); err != nil {
				return err
			}
			if prev.KeptThere, err = keptUnder(ctx, tx, from.Base); err != nil {
				return err
			}
		}
		if err := ownNamesFree(ctx, tx, m.Panel, from.Panel, "s3."+m.Base, "s3."+from.Base); err != nil {
			return err
		}
		now := prev.MovedAt
		next = cur
		next.Previous = prev
		next.Panel, next.Base, next.Move = m.Panel, m.Base, nil
		if m.Origin == "env" {
			next.Seed = env // the env got what it asked for: a later move in the dashboard stays
		}
		next.Moved = append(next.Moved, domainMoved{From: from, To: domainPair{Panel: m.Panel, Base: m.Base}, At: now, How: how})
		return writeDomains(ctx, tx, &next, cur.Version)
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// nameClash says which name a rename would have taken twice.
func nameClash(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "is in use") || errors.Is(mapErr(err), ErrConflict) {
		return fmt.Errorf("a renamed address would take a name already in use: %v", err)
	}
	return mapErr(err)
}

// moveBack returns to the previous names while they are still served: the same switch the other way.
// Names made under the new apps domain since the move go back too, keeping theirs as previous;
// names that were under it before the move stay as they are.
func (s *Server) moveBack(ctx context.Context, to string) error {
	var next domainsSetting
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		if cur.Previous == nil {
			return errors.New("there are no previous names to move back to")
		}
		if cur.Move != nil {
			return errMoveOpen
		}
		if to != "" && !strings.EqualFold(to, cur.Previous.Panel) {
			return fmt.Errorf("the dashboard already moved back to %s", cur.Panel)
		}
		now := domainPair{Panel: cur.Panel, Base: cur.Base}
		back := domainPair{Panel: cur.Previous.Panel, Base: cur.Previous.Base}
		prev := &domainsPrev{Panel: now.Panel, Base: now.Base, MovedAt: time.Now().UTC()}
		if back.Base != now.Base {
			// Renamed by the move: swapped back.
			if _, err := tx.Exec(ctx, `UPDATE domains SET hostname=previous_hostname, previous_hostname=hostname, dns_checked_at=NULL, reached_at=NULL, failing_since=NULL
				WHERE previous_hostname IS NOT NULL`); err != nil {
				return nameClash(err)
			}
			// Made since the move (generated or not): under the new apps domain with no previous
			// name, and not one that was there before.
			if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=hostname,
				hostname=left(hostname, length(hostname)-length($1)) || $2, dns_checked_at=NULL, reached_at=NULL, failing_since=NULL
				WHERE previous_hostname IS NULL AND `+underBase(1)+` AND NOT (id::text = ANY(COALESCE($3::text[], '{}')))`,
				now.Base, back.Base, cur.Previous.KeptHere); err != nil {
				return nameClash(err)
			}
			if prev.KeptHere, err = keptUnder(ctx, tx, back.Base); err != nil {
				return err
			}
			if prev.KeptThere, err = keptUnder(ctx, tx, now.Base); err != nil {
				return err
			}
		}
		if err := ownNamesFree(ctx, tx, back.Panel, now.Panel, "s3."+back.Base, "s3."+now.Base); err != nil {
			return err
		}
		next = cur
		next.Previous = prev
		next.Panel, next.Base = back.Panel, back.Base
		next.Moved = append(next.Moved, domainMoved{From: now, To: back, At: prev.MovedAt, How: "back"})
		return writeDomains(ctx, tx, &next, cur.Version)
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	return nil
}

// sweepStragglers moves names made under the previous apps domain since the switch: one generated
// from the names read just before it committed. Under the lock, like every change of domain rows.
func (s *Server) sweepStragglers(ctx context.Context) {
	var moved int64
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		moved, err = sweepIn(ctx, tx, cur)
		return err
	})
	if err != nil {
		s.log.Warn("domains: move names made during the switch", "err", err)
		return
	}
	if moved > 0 {
		s.log.Info("domains: moved names made during the switch", "count", moved)
		s.hub.PushAll(context.WithoutCancel(ctx))
		s.kickTunnel()
	}
}

func sweepIn(ctx context.Context, tx pgx.Tx, cur domainsSetting) (int64, error) {
	p := cur.Previous
	if p == nil || p.Base == cur.Base {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=hostname,
		hostname=left(hostname, length(hostname)-length($1)) || $2, dns_checked_at=NULL, reached_at=NULL, failing_since=NULL
		WHERE previous_hostname IS NULL AND `+underBase(1)+` AND NOT (id::text = ANY(COALESCE($3::text[], '{}')))`,
		p.Base, cur.Base, p.KeptThere)
	if err != nil {
		return 0, nameClash(err)
	}
	if tag.RowsAffected() > 0 {
		if err := ownNamesFree(ctx, tx, cur.Panel, p.Panel, "s3."+cur.Base, "s3."+p.Base); err != nil {
			return 0, err
		}
	}
	return tag.RowsAffected(), nil
}

// retireNames stops serving the previous names.
func (s *Server) retireNames(ctx context.Context) error {
	var next domainsSetting
	err := s.store.tx(ctx, func(tx pgx.Tx) error {
		cur, err := lockDomains(ctx, tx)
		if err != nil {
			return err
		}
		if cur.Previous == nil {
			return ErrNotFound
		}
		// A server still dialling the old dashboard name would keep sending its token there, to
		// whoever holds the name next.
		if cur.Previous.Panel != cur.Panel {
			var names []string
			rows, err := tx.Query(ctx, `SELECT name FROM nodes WHERE status <> 'removed' AND lower(connect_host) = lower($1) ORDER BY name`, cur.Previous.Panel)
			if err != nil {
				return err
			}
			for rows.Next() {
				var n string
				if err := rows.Scan(&n); err == nil {
					names = append(names, n)
				}
			}
			rows.Close()
			if len(names) > 0 {
				return &serversBehindError{panel: cur.Previous.Panel, names: names}
			}
		}
		// A name made during the switch under the old apps domain goes along first.
		if _, err := sweepIn(ctx, tx, cur); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE domains SET previous_hostname=NULL WHERE previous_hostname IS NOT NULL`); err != nil {
			return err
		}
		next = cur
		next.Moved = append(next.Moved, domainMoved{From: domainPair{Panel: cur.Previous.Panel, Base: cur.Previous.Base},
			To: domainPair{Panel: cur.Panel, Base: cur.Base}, At: time.Now().UTC(), How: "retire"})
		next.Previous = nil
		return writeDomains(ctx, tx, &next, cur.Version)
	})
	if err != nil {
		return err
	}
	s.domainsChanged(ctx, next)
	s.kickFreeName() // a free name no longer used is released (ADR 0094)
	return nil
}

// serversBehindError: Retire refused while servers still connect through the old dashboard name.
type serversBehindError struct {
	panel string
	names []string
}

func (e *serversBehindError) Error() string {
	return strings.Join(e.names, ", ") + " still connect through " + e.panel +
		": retire once they follow the new address (Settings → Domains lists why not), or remove them"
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
		if err != nil {
			continue
		}
		if st.Previous != nil {
			s.sweepStragglers(ctx)
		}
		if st.Move == nil {
			continue
		}
		m, err := s.proveMove(ctx)
		if err != nil || m == nil {
			continue
		}
		if m.Origin == "env" && m.freshlyProven() && (m.Panel == st.Panel || s.signInProviders(ctx) == 0) {
			if err := s.commitMove(ctx, m.ID, "env"); err != nil {
				s.log.Warn("domains: commit the move the environment asked for", "err", err)
				// Shown on the page, which has no Move button for a move that commits by itself.
				msg := err.Error()
				_ = s.setDomains(ctx, func(d *domainsSetting) error {
					if d.Move == nil || d.Move.ID != m.ID || d.Move.Error == msg {
						return errNoChange
					}
					d.Move.Error = msg
					return nil
				})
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
