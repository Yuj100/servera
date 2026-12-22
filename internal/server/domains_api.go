package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Settings → Domains (ADR 0095): the names in use, a move being proven, the old names still served,
// and what is left to do before they can be retired.

type domainsState struct {
	Panel    string `json:"panel"`
	Base     string `json:"base"`
	PanelURL string `json:"panelUrl"`
	// Free: the names are a free name under servera.run (ADR 0094).
	Free bool `json:"free"`
	// FreeNameError: why the free name's last renewal failed; it is kept 30 days without one.
	FreeNameError string `json:"freeNameError,omitempty"`
	// Fixed: SERVERA_PUBLIC_URL sets the dashboard's address; moves are off.
	Fixed  bool `json:"fixed"`
	Tunnel bool `json:"tunnel"`
	// SignInProviders: identity providers use the dashboard's address; a move of it needs them updated.
	SignInProviders int `json:"signInProviders"`
	// Passkeys: how many people's passkeys work at the dashboard's present address and stop working
	// when it moves (ADR 0111).
	Passkeys int              `json:"passkeys"`
	Previous *domainsPrev     `json:"previous,omitempty"`
	Move     *domainMoveState `json:"move,omitempty"`
	Todo     []domainTodo     `json:"todo"`
}

type domainMoveState struct {
	ID        string          `json:"id"`
	Origin    string          `json:"origin" enum:"dashboard,env"`
	Panel     string          `json:"panel"`
	Base      string          `json:"base"`
	StartedAt time.Time       `json:"startedAt"`
	Proven    bool            `json:"proven"`
	ProvenAt  *time.Time      `json:"provenAt,omitempty"`
	Checks    []domainCheckOf `json:"checks"`
	Records   []DNSRecord     `json:"records"`
	Renames   int             `json:"renames"`
	// Error: why a move the installer asked for, which moves by itself, has not.
	Error string `json:"error,omitempty"`
}

// domainCheckOf is what the last probe of one name found.
type domainCheckOf struct {
	Host   string `json:"host"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// domainTodo is one thing to do after a move before the old names can be retired.
type domainTodo struct {
	ID     string `json:"id"`
	State  string `json:"state" enum:"done,pending,info"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Values are names and addresses to copy.
	Values []domainTodoValue `json:"values,omitempty"`
	Items  []string          `json:"items,omitempty"`
}

type domainTodoValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type domainPairRequest struct {
	Panel string `json:"panel"`
	Base  string `json:"base"`
}

type domainCheckResponse struct {
	Valid    bool            `json:"valid"`
	Problems []domainProblem `json:"problems"`
	Records  []DNSRecord     `json:"records"`
	Renames  []nameRename    `json:"renames"`
	// CertificateWarning: more new names under one registered domain than Let's Encrypt issues in
	// a week (ADR 0061); the old names keep serving meanwhile.
	CertificateWarning bool `json:"certificateWarning"`
}

type confirmedRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
}

type domainsBackRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
	// To is the dashboard name being moved back to: a request sent twice moves back once.
	To string `json:"to"`
}

type commitDomainsRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
	// SignInReady: the new dashboard address was added at every identity provider. Needed when
	// providers exist and the dashboard moves: sign-in through them uses the new address at once.
	SignInReady bool `json:"signInReady,omitempty"`
}

// freeNameSuffix is the domain free names are under (ADR 0094).
const freeNameSuffix = ".servera.run"

func (s *Server) getDomains(w http.ResponseWriter, r *http.Request) {
	st, err := s.domainsSettingFresh(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.domainsStateOf(r.Context(), st))
}

func (s *Server) domainsSettingFresh(ctx context.Context) (domainsSetting, error) {
	return s.domainsSetting(ctx)
}

func (s *Server) domainsStateOf(ctx context.Context, st domainsSetting) domainsState {
	out := domainsState{Panel: st.Panel, Base: st.Base, PanelURL: panelURLOf(st.Panel, s.outsideTLS),
		Free: strings.HasSuffix("."+st.Base, freeNameSuffix), Fixed: s.cfg.PublicURL != "", Tunnel: s.tunnelEnabled(),
		Previous: st.Previous, Todo: []domainTodo{}, SignInProviders: s.signInProviders(ctx), Passkeys: s.passkeysHere(ctx)}
	if s.freeName() != "" {
		s.freeNames.mu.Lock()
		out.FreeNameError = s.freeNames.state.Error
		s.freeNames.mu.Unlock()
	}
	if m := st.Move; m != nil {
		ms := &domainMoveState{ID: m.ID, Origin: m.Origin, Panel: m.Panel, Base: m.Base, StartedAt: m.StartedAt,
			Proven: m.freshlyProven(), ProvenAt: m.ProvenAt, Checks: []domainCheckOf{}, Error: m.Error}
		hosts := []string{m.Panel}
		if m.CheckHost != "" {
			hosts = append(hosts, m.CheckHost)
		}
		for _, h := range hosts {
			c := domainCheckOf{Host: h, Detail: "Checking…"}
			if d, ok := m.Proof[h]; ok {
				c.OK, c.Detail = d == "ok", d
				if c.OK {
					c.Detail = "Answers as this installation"
				}
			}
			// Through the tunnel Servera makes the record: what stops it says more than the lookup.
			if th, ok := s.tunnelHostStatus(h); !c.OK && ok && th.Problem != "" && s.tunnelEnabled() {
				c.Detail = th.Problem
			}
			ms.Checks = append(ms.Checks, c)
		}
		ms.Records = s.moveRecords(ctx, domainPair{Panel: m.Panel, Base: m.Base})
		if rn, err := s.plannedRenames(ctx, st.Base, m.Base); err == nil {
			ms.Renames = len(rn)
		}
		out.Move = ms
	}
	if st.Previous != nil {
		out.Todo = s.domainTodos(ctx, st)
	}
	return out
}

// moveRecords are the DNS records the new names need: the dashboard's and every name under the
// apps domain at this installation's public addresses. Behind a Cloudflare Tunnel Servera makes them.
func (s *Server) moveRecords(ctx context.Context, p domainPair) []DNSRecord {
	if s.tunnelEnabled() {
		return []DNSRecord{}
	}
	var out []DNSRecord
	for _, ip := range s.publicAddrs(ctx) {
		typ := "A"
		if ip.Is6() {
			typ = "AAAA"
		}
		out = append(out, DNSRecord{Type: typ, Name: p.Panel, Value: ip.String()},
			DNSRecord{Type: typ, Name: "*." + p.Base, Value: ip.String()})
	}
	if out == nil {
		out = []DNSRecord{}
	}
	return out
}

func (s *Server) checkDomains(w http.ResponseWriter, r *http.Request) {
	var in domainPairRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	target := cleanPair(in)
	problems, renames := s.checkPair(r.Context(), target)
	if problems == nil {
		problems = []domainProblem{}
	}
	if renames == nil {
		renames = []nameRename{}
	}
	writeJSON(w, http.StatusOK, domainCheckResponse{Valid: len(problems) == 0, Problems: problems,
		Records: s.moveRecords(r.Context(), target), Renames: renames, CertificateWarning: len(renames) > 40})
}

func cleanPair(in domainPairRequest) domainPair {
	clean := func(v string) string {
		v = strings.ToLower(strings.TrimSpace(v))
		v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
		v = strings.TrimPrefix(v, "*.")
		v, _, _ = strings.Cut(v, "/")
		return strings.TrimSuffix(v, ".")
	}
	return domainPair{Panel: clean(in.Panel), Base: clean(in.Base)}
}

func (s *Server) stageDomainMove(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in domainPairRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	target := cleanPair(in)
	if problems, _ := s.checkPair(r.Context(), target); len(problems) > 0 {
		writeError(w, http.StatusUnprocessableEntity, problems[0].Message)
		return
	}
	if err := s.stageMove(r.Context(), target, "dashboard"); err != nil {
		if errors.Is(err, errMoveOpen) || errors.Is(err, errGraceOpen) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.audit(r, nil, "installation.domains.stage", "installation", nil, target)
	s.getDomains(w, r)
}

func (s *Server) cancelDomainMove(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	if err := s.cancelMove(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "installation.domains.cancel", "installation", nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

// POST /settings/domains/move/check: probe the staged names now.
func (s *Server) proveDomainMove(w http.ResponseWriter, r *http.Request) {
	if _, err := s.proveMove(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	s.getDomains(w, r)
}

func (s *Server) commitDomainMove(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in commitDomainsRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	st, err := s.domainsSetting(r.Context())
	if err != nil || st.Move == nil {
		writeError(w, http.StatusNotFound, "no move is being proven")
		return
	}
	if st.Move.Panel != st.Panel && !in.SignInReady && s.signInProviders(r.Context()) > 0 {
		writeError(w, http.StatusConflict, "the sign-in providers use the dashboard's address: add the new one at each, then confirm it")
		return
	}
	if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
		return
	}
	if !st.Move.freshlyProven() {
		// One more probe: the last may be older than ten minutes.
		if m, err := s.proveMove(r.Context()); err != nil || !m.freshlyProven() {
			writeError(w, http.StatusConflict, "the new names do not answer as this installation yet")
			return
		}
	}
	if err := s.commitMove(r.Context(), st.Move.ID, "dashboard"); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(r, nil, "installation.domains.move", "installation", nil, map[string]string{"panel": st.Move.Panel, "base": st.Move.Base})
	s.getDomains(w, r)
}

func (s *Server) moveDomainsBack(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in domainsBackRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
		return
	}
	if err := s.moveBack(r.Context(), in.To); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(r, nil, "installation.domains.move_back", "installation", nil, nil)
	s.getDomains(w, r)
}

type retireRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
	// Name is the old dashboard name, typed: retiring cannot be undone.
	Name string `json:"name"`
}

func (s *Server) retireDomains(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in retireRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	st, err := s.domainsSetting(r.Context())
	if err != nil || st.Previous == nil {
		writeError(w, http.StatusNotFound, "no previous names are served")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(in.Name), st.Previous.Panel) {
		writeError(w, http.StatusUnprocessableEntity, "type the old dashboard name, "+st.Previous.Panel+", to confirm")
		return
	}
	if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
		return
	}
	if err := s.retireNames(r.Context()); err != nil {
		var behind *serversBehindError
		if errors.As(err, &behind) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "installation.domains.retire", "installation", nil, map[string]string{"panel": st.Previous.Panel, "base": st.Previous.Base})
	s.getDomains(w, r)
}

// domainTodos lists what still names the old addresses after a move.
func (s *Server) domainTodos(ctx context.Context, st domainsSetting) []domainTodo {
	prev := st.Previous
	out := []domainTodo{}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Servers: each follows the dashboard on its own, from an agent that knows how.
	if nodes, err := s.store.ListNodes(ctx); err == nil {
		var behind []string
		total := 0
		for _, n := range nodes {
			if n.Status == "removed" || s.isControlPlaneNode(ctx, n.ID) {
				continue
			}
			total++
			if prev.Panel == st.Panel {
				continue
			}
			var why string
			switch {
			case n.ConnectHost == "":
				why = "has not connected since this version of Servera: check it follows before retiring"
			case n.ConnectHost != prev.Panel:
				continue // the new name, or an address of its own (a private network)
			case !s.hub.Online(n.ID):
				why = "is offline: it follows once it is back, if its Servera is this version or newer"
			case !s.hub.hasFeature(n.ID, "server-url"):
				why = "still connects through " + n.ConnectHost + ": update Servera on it (Settings → Updates), or set SERVERA_SERVER_URL=" +
					agentURLOf(st.Panel, s.outsideTLS) + " in its /opt/servera/.env and restart its agent"
			default:
				why = "still connects through " + n.ConnectHost + ": the new address does not answer from it yet"
			}
			behind = append(behind, n.Name+" "+why)
		}
		if total > 0 {
			t := domainTodo{ID: "servers", State: "done", Title: "Servers follow the new address",
				Detail: "Each server checks the new address and reconnects there on its own."}
			if len(behind) > 0 {
				t.State, t.Items = "pending", behind
			}
			out = append(out, t)
		}
	}

	// Custom domains still pointing at an old generated name.
	if prev.Base != "" && prev.Base != st.Base {
		rows, err := s.store.db.Query(ctx, `SELECT d.hostname, sv.name, d.dns_found FROM domains d JOIN services sv ON sv.id=d.service_id
			WHERE d.kind='custom' AND d.previous_hostname IS NULL`)
		if err == nil {
			var items []string
			for rows.Next() {
				var host, svc string
				var found []string
				if rows.Scan(&host, &svc, &found) != nil {
					continue
				}
				for _, f := range found {
					// "CNAME target": only a CNAME can name an old generated address.
					typ, target, ok := strings.Cut(f, " ")
					if !ok || !strings.EqualFold(typ, "CNAME") {
						continue
					}
					target = strings.TrimSuffix(strings.ToLower(target), ".")
					if strings.HasSuffix(target, "."+prev.Base) {
						items = append(items, host+" ("+svc+") is a CNAME of "+target+": change it to "+strings.TrimSuffix(target, prev.Base)+st.Base)
						break
					}
				}
			}
			rows.Close()
			t := domainTodo{ID: "custom-domains", State: "done", Title: "Custom domains point at the new names"}
			if len(items) > 0 {
				t.State, t.Items = "pending", items
				t.Detail = "Their DNS names an old address, which stops answering when the old names are retired."
			}
			out = append(out, t)
		}

		// Services that read addresses when they were deployed: SERVERA_PUBLIC_DOMAIN, a bucket's
		// ENDPOINT, TCP proxy names, other services' domains. Any deployed while another apps domain
		// was in use may hold old ones.
		rows, err = s.store.db.Query(ctx, `SELECT DISTINCT ON (dep.service_id, dep.environment_id) sv.name, p.name, COALESCE(dep.live_at, dep.created_at)
			FROM deployments dep JOIN services sv ON sv.id=dep.service_id JOIN projects p ON p.id=sv.project_id
			WHERE dep.status='active' AND sv.deleted_at IS NULL ORDER BY dep.service_id, dep.environment_id, dep.created_at DESC`)
		if err == nil {
			var items []string
			for rows.Next() {
				var name, project string
				var at time.Time
				if rows.Scan(&name, &project, &at) == nil && baseAt(st, at) != st.Base {
					items = append(items, name+" ("+project+")")
				}
			}
			rows.Close()
			sort.Strings(items)
			t := domainTodo{ID: "redeploy", State: "done", Title: "Services know the new addresses"}
			if len(items) > 0 {
				t.State, t.Items = "pending", items
				t.Detail = "Deployed before the move, they may hold old addresses (SERVERA_PUBLIC_DOMAIN, a bucket's ENDPOINT, TCP proxy names, other services' domains): redeploy them."
			}
			out = append(out, t)
		}
	}

	if prev.Panel != st.Panel {
		url := panelURLOf(st.Panel, s.outsideTLS)
		if s.signInProviders(ctx) > 0 {
			out = append(out, domainTodo{ID: "sign-in", State: "info", Title: "Sign-in providers",
				Detail: "Since the move, sign-in through them uses the new address: it must be registered at each identity provider. Settings → People → Sign-In shows the addresses each one needs.",
				Values: []domainTodoValue{{Label: "Redirect URI", Value: url + "/api/v1/auth/sso/callback"}}})
		}
		var app bool
		if s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM settings WHERE key=$1)`, settingGitHubApp).Scan(&app) == nil && app {
			out = append(out, domainTodo{ID: "github", State: "info", Title: "GitHub App",
				Detail: "In the app's settings on GitHub, change the addresses below; GitHub does not let Servera change them.",
				Values: []domainTodoValue{{Label: "Homepage URL", Value: url}, {Label: "Callback URL", Value: url + "/api/v1/auth/sso/callback"},
					{Label: "Setup URL", Value: url + "/api/v1/github/setup"}, {Label: "Webhook URL", Value: url + "/api/github/webhook"}}})
		}
		var n int
		if s.store.db.QueryRow(ctx, `SELECT count(*) FROM git_hooks`).Scan(&n) == nil && n > 0 {
			out = append(out, domainTodo{ID: "git-hooks", State: "info", Title: "Repository webhooks",
				Detail: "Webhooks on GitLab and similar providers name the old address: change their URL to the new one at the provider, or reconnect the repository.",
				Values: []domainTodoValue{{Label: "New address", Value: url}}})
		}
		out = append(out, domainTodo{ID: "clients", State: "info", Title: "Your CLI and apps",
			Detail: "Sign in again at the new address: servera login " + url + ", and pair the iPhone and Mac apps again."})
	}
	return out
}

func (s *Server) signInProviders(ctx context.Context) int {
	var n int
	_ = s.store.db.QueryRow(ctx, `SELECT count(*) FROM sign_in_providers`).Scan(&n)
	return n
}

// movedHost serves the dashboard's old name after a move, until it is retired: the API, the agents'
// connections, webhooks and identity providers' callbacks as before, and a person's pages at the
// new name (ADR 0095).
func (s *Server) movedHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := s.names()
		if n.PrevPanel == "" {
			next.ServeHTTP(w, r)
			return
		}
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != n.PrevPanel {
			next.ServeHTTP(w, r)
			return
		}
		newURL := panelURLOf(n.Panel, s.outsideTLS)
		w.Header().Set("Servera-Panel-URL", newURL)
		p := r.URL.Path
		page := (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(p, "/api/") &&
			p != "/install.sh" && p != "/cli/install.sh" && p != "/healthz"
		if page {
			target := newURL + p
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			// Not permanent: a move can be undone, and a browser must not remember it.
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// baseAt is the apps domain in use at a moment, from the moves on record.
func baseAt(st domainsSetting, at time.Time) string {
	moves := make([]domainMoved, 0, len(st.Moved))
	for _, m := range st.Moved {
		if m.How != "retire" {
			moves = append(moves, m)
		}
	}
	if len(moves) == 0 {
		return st.Base
	}
	base := moves[0].From.Base
	for _, m := range moves {
		if !m.At.After(at) {
			base = m.To.Base
		}
	}
	return base
}
