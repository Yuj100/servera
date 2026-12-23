package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Publishing at the free name (ADR 0113). servera.run is not in the owner's Cloudflare account, so the
// tunnel alone cannot carry a name under it: Cloudflare serves a name from the account that has it. A
// Pages project may have a name of any zone as its own, once that name is a CNAME to it. So the owner's
// account gets, besides the tunnel: a Workers VPC service that is the edge behind the tunnel, a Worker
// that hands requests to it, and a Pages project that has every address as a custom domain and hands
// its requests to the Worker. The names service answers the free name, and every name under it, with
// the project.

// freeDoorState is what stands in the owner's account, kept with the tunnel.
type freeDoorState struct {
	Name      string `json:"name"` // k7f3q.servera.run
	Service   string `json:"service"`
	Edge      string `json:"edge"` // where the service was last told the edge is
	Project   string `json:"project"`
	Subdomain string `json:"subdomain"` // servera-k7f3q.pages.dev
	Code      string `json:"code"`      // the hash of what was deployed
	// Asked: the names service was asked to have the name lead to the project, so it is asked to end
	// that too. Pointed: it said yes, and the name does so without it from then on.
	Asked   bool `json:"asked,omitempty"`
	Pointed bool `json:"pointed,omitempty"`
}

// freeDoorKeeper is the reconciler's memory of it between runs, under tunnelKeeper.mu.
type freeDoorKeeper struct {
	looked  time.Time            // when all of it was last looked at
	pointed time.Time            // when the names service was last told
	asked   map[string]time.Time // when Cloudflare was last asked to look at a name again
}

const (
	// freeDoorLook is how often all of it is looked at; the names are at every turn.
	freeDoorLook  = 10 * time.Minute
	freeDoorAgain = time.Minute
	workersDate   = "2026-12-01"
)

//go:embed freedoor/worker.js
var freeDoorWorker string

//go:embed freedoor/pages.js
var freeDoorPages string

// freeDoor: published at the free name.
func (s *Server) freeDoor() bool {
	d := s.doorNow.Load()
	return d != nil && s.cfg.Tunnel == "" && d.Kind == doorCloudflare && d.Free
}

// freeTarget is the Pages project a domain of the owner's own points at while the installation is
// published at its free name; empty otherwise.
func (s *Server) freeTarget() string {
	if s.tunnel == nil || !s.freeDoor() {
		return ""
	}
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	return s.tunnel.target
}

// ---- which account ------------------------------------------------------------------------------

type cfAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *cfClient) accounts(ctx context.Context) ([]cfAccount, error) {
	var as []cfAccount
	err := c.do(ctx, http.MethodGet, "/accounts?per_page=50", nil, &as)
	return as, err
}

// freeDoorNeeds are the permissions it takes, and where to see that a token has each.
var freeDoorNeeds = []struct{ name, path string }{
	{"Cloudflare Tunnel", "/cfd_tunnel?is_deleted=false&per_page=1"},
	{"Workers Scripts", "/workers/scripts"},
	{"Cloudflare Pages", "/pages/projects"},
	{"Connectivity Directory", "/connectivity/directory/services"},
}

// freeDoorTrouble says why a token cannot publish at the free name in an account; "" when it can.
func freeDoorTrouble(ctx context.Context, c *cfClient, account string) string {
	errs := make([]error, len(freeDoorNeeds))
	var wg sync.WaitGroup
	for i, n := range freeDoorNeeds {
		wg.Go(func() { errs[i] = c.do(ctx, http.MethodGet, "/accounts/"+account+n.path, nil, nil) })
	}
	wg.Wait()
	var lacks []string
	for i, err := range errs {
		var e cfAPIError
		switch {
		case err == nil:
		case errors.As(err, &e) && (e.status == http.StatusForbidden || e.status == http.StatusUnauthorized || e.status == http.StatusBadRequest):
			lacks = append(lacks, freeDoorNeeds[i].name)
		default:
			return err.Error()
		}
	}
	if len(lacks) == 0 {
		return ""
	}
	return "the Cloudflare token lacks a permission: " + strings.Join(lacks, ", ")
}

// publishFreeOf is what the choice of the free name looks like with the connected token.
func publishFreeOf(ctx context.Context, c *cfClient, name string) *publishFree {
	out := &publishFree{Name: name, Accounts: []publishAccount{}}
	as, err := c.accounts(ctx)
	switch {
	case err != nil:
		out.Problem = cfTrouble(err)
		return out
	case len(as) == 0:
		out.Problem = "the Cloudflare token reaches no account"
		return out
	}
	trouble := make([]string, len(as))
	var wg sync.WaitGroup
	for i, a := range as {
		wg.Go(func() { trouble[i] = freeDoorTrouble(ctx, c, a.ID) })
	}
	wg.Wait()
	for i, a := range as {
		if trouble[i] == "" {
			out.Accounts = append(out.Accounts, publishAccount{ID: a.ID, Name: a.Name})
		}
	}
	if len(out.Accounts) == 0 {
		out.Problem = trouble[0]
	}
	return out
}

// ---- what stands in the account -----------------------------------------------------------------

// edgeHost is where the connector finds the edge, as a VPC service names it. By its address when it can
// be told: Cloudflare remembers what a name led to for ten minutes, and an edge that was updated can
// have another address on the network.
func (s *Server) edgeHost(ctx context.Context, tunnel string) (string, map[string]any) {
	lookup := s.lookupEdge
	if s.addressMoves() { // the connector is on another server, whose edge cannot be looked up from here
		lookup = func(context.Context) (string, error) { return "", nil }
	} else if lookup == nil {
		lookup = func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", "servera-edge")
			if err != nil || len(ips) == 0 {
				return "", err
			}
			return ips[0].Unmap().String(), nil
		}
	}
	at := map[string]string{"tunnel_id": tunnel}
	if ip, err := lookup(ctx); err == nil && ip != "" {
		return ip, map[string]any{"ipv4": ip, "network": at}
	}
	return "servera-edge", map[string]any{"hostname": "servera-edge", "resolver_network": at}
}

type cfService struct {
	ID   string `json:"service_id"`
	Name string `json:"name"`
}

func (c *cfClient) services(ctx context.Context, account string) ([]cfService, error) {
	var out []cfService
	err := c.do(ctx, http.MethodGet, account+"/connectivity/directory/services?per_page=1000", nil, &out)
	return out, err
}

type cfPagesProject struct {
	Name      string `json:"name"`
	Subdomain string `json:"subdomain"`
}

type cfPagesDomain struct {
	Name         string `json:"name"`
	Status       string `json:"status"` // initializing, pending, active, deactivated, blocked or error
	Verification struct {
		Status  string `json:"status"`
		Message string `json:"error_message"`
	} `json:"verification_data"`
	Validation struct {
		Status  string `json:"status"`
		Message string `json:"error_message"`
	} `json:"validation_data"`
}

func (d cfPagesDomain) trouble() string {
	if d.Validation.Message != "" {
		return d.Validation.Message
	}
	return d.Verification.Message
}

// ensureFreeDoor finds or creates the service, the Worker and the Pages project of the free name in the
// tunnel's account, and keeps st in step. What stands already is used again: everything has a name of
// its own for this installation.
func (s *Server) ensureFreeDoor(ctx context.Context, c *cfClient, st *tunnelState, comment, fqdn string) error {
	label, _, _ := strings.Cut(fqdn, ".")
	free := freeDoorState{Name: fqdn, Project: "servera-" + label}
	if st.Free != nil && st.Free.Name == fqdn {
		free = *st.Free
	} else if err := s.keepFreeDoor(ctx, st, free); err != nil { // known before the first of it is made
		return err
	}
	edge, host := s.edgeHost(ctx, st.TunnelID)
	s.tunnel.mu.Lock()
	looked := s.tunnel.free.looked
	s.tunnel.mu.Unlock()
	whole := free.Subdomain != "" && time.Since(looked) < freeDoorLook
	if whole && free.Edge == edge {
		return nil
	}
	at := "/accounts/" + st.AccountID
	name := "servera-" + strings.TrimPrefix(comment, "servera:")

	service := map[string]any{"name": name, "type": "http", "http_port": 80, "host": host}
	services, err := c.services(ctx, at)
	if err != nil {
		return err
	}
	var out cfService
	if i := slices.IndexFunc(services, func(v cfService) bool { return v.Name == name }); i < 0 {
		if err := c.do(ctx, http.MethodPost, at+"/connectivity/directory/services", service, &out); err != nil {
			return err
		}
	} else {
		out = services[i]
		// The tunnel may be another one than it was made for, and the edge elsewhere.
		if err := c.do(ctx, http.MethodPut, at+"/connectivity/directory/services/"+out.ID, service, nil); err != nil {
			return err
		}
	}
	free.Service, free.Edge = out.ID, edge
	if whole {
		return s.keepFreeDoor(ctx, st, free)
	}

	sum := sha256.Sum256([]byte(strings.Join([]string{freeDoorWorker, freeDoorPages, workersDate, free.Service, name}, "\x00")))
	code := hex.EncodeToString(sum[:8])
	stale := free.Code != code
	worker := at + "/workers/scripts/" + name
	missing, err := c.gone(ctx, worker+"/settings")
	if err != nil {
		return err
	}
	if missing || stale {
		meta, _ := json.Marshal(map[string]any{"main_module": "index.js", "compatibility_date": workersDate,
			"bindings": []map[string]string{{"type": "vpc_service", "name": "EDGE", "service_id": free.Service}}})
		if err := c.form(ctx, http.MethodPut, worker, []formPart{{name: "metadata", kind: "application/json", body: string(meta)},
			{name: "index.js", file: "index.js", kind: "application/javascript+module", body: freeDoorWorker}}); err != nil {
			return err
		}
	}

	// Cloudflare forgets a project slowly: one of the same name, made soon after, may not be found by the
	// next call. That passes in seconds.
	for wait := time.Second; ; wait += time.Second {
		free.Subdomain, err = c.ensureDoorProject(ctx, at, free.Project, name, stale)
		var e cfAPIError
		if err == nil {
			break
		}
		if !errors.As(err, &e) || e.status != http.StatusNotFound || wait > 8*time.Second {
			return err
		}
		stale = true // it may be there without what the last calls were to give it
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
	free.Code = code
	if err := s.keepFreeDoor(ctx, st, free); err != nil {
		return err
	}
	s.tunnel.mu.Lock()
	s.tunnel.free.looked = time.Now()
	s.tunnel.mu.Unlock()
	return nil
}

// ensureDoorProject finds or creates the Pages project that hands everything to the Worker, and says where
// it is. stale: what stands is given its settings and its code again.
func (c *cfClient) ensureDoorProject(ctx context.Context, at, named, worker string, stale bool) (string, error) {
	project := at + "/pages/projects/" + named
	// Past the day's requests it says so, not "not found". Cloudflare takes fail_open for both or not at all.
	config := map[string]any{"deployment_configs": map[string]any{
		"preview": map[string]any{"compatibility_date": workersDate, "fail_open": false},
		"production": map[string]any{"compatibility_date": workersDate, "fail_open": false,
			"services": map[string]any{"DOOR": map[string]string{"service": worker, "environment": "production"}}}}}
	var p cfPagesProject
	missing, err := c.gone(ctx, project)
	if err != nil {
		return "", err
	} else if missing {
		config["name"], config["production_branch"] = named, "main"
		if err := c.do(ctx, http.MethodPost, at+"/pages/projects", config, &p); err != nil {
			return "", err
		}
	} else if stale {
		if err := c.do(ctx, http.MethodPatch, project, config, &p); err != nil {
			return "", err
		}
	} else if err := c.do(ctx, http.MethodGet, project, nil, &p); err != nil {
		return "", err
	}
	if p.Subdomain == "" {
		return "", cfAPIError{msg: "the Pages project has no address"}
	}
	if missing || stale {
		if err := c.form(ctx, http.MethodPost, project+"/deployments", []formPart{{name: "manifest", body: "{}"}, {name: "branch", body: "main"},
			{name: "_worker.js", file: "_worker.js", kind: "application/javascript", body: freeDoorPages}}); err != nil {
			return "", err
		}
	}
	return p.Subdomain, nil
}

func (s *Server) keepFreeDoor(ctx context.Context, st *tunnelState, free freeDoorState) error {
	if st.Free != nil && *st.Free == free {
		return nil
	}
	st.Free = &free
	return s.saveSealed(ctx, settingTunnel, *st)
}

// pointFreeName has the names service answer the free name with the project; again every day, so that
// it comes back after a long time off.
func (s *Server) pointFreeName(ctx context.Context, st *tunnelState) error {
	target := st.Free.Subdomain
	if d := s.doorNow.Load(); d != nil && d.PointedAt != nil {
		return nil // it leads to the home itself now; this way in is only for those who have the old answer
	}
	s.tunnel.mu.Lock()
	recent := s.tunnel.target == target && time.Since(s.tunnel.free.pointed) < 24*time.Hour
	s.tunnel.mu.Unlock()
	if recent {
		return nil
	}
	free := *st.Free
	free.Asked = true
	if err := s.keepFreeDoor(ctx, st, free); err != nil {
		return err
	}
	told := time.Now()
	if err := s.namesSend(ctx, "tcp", "/v1/publish", map[string]string{"target": target}, nil); err != nil {
		var refused errNamesRefused
		if !free.Pointed || errors.Is(err, errNameGone) || errors.As(err, &refused) {
			return err
		}
		// It leads there already, and visitors need nothing of the names service: the door stays open
		// while that is away. It is told again in ten minutes.
		s.log.Warn("the names service could not be told that this installation is there", "err", err)
		told = told.Add(10*time.Minute - 24*time.Hour)
	}
	free.Pointed = true
	if err := s.keepFreeDoor(ctx, st, free); err != nil {
		return err
	}
	s.tunnel.mu.Lock()
	s.tunnel.target, s.tunnel.free.pointed = target, told
	s.tunnel.mu.Unlock()
	return nil
}

// reconcileFree keeps the door at the free name: what stands in the account, the name, and one custom
// domain of the project for every hostname served.
func (s *Server) reconcileFree(ctx context.Context) error {
	c, err := s.cloudflare(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("no Cloudflare token: add one under Settings → Domains")
	}
	fqdn := s.freeName()
	if fqdn == "" {
		return errors.New("this installation has no free name any more")
	}
	comment, err := s.tunnelComment(ctx)
	if err != nil {
		return err
	}
	st, err := s.ensureTunnel(ctx, c, s.doorNow.Load().Account, comment)
	if err != nil {
		return err
	}
	if err := s.ensureFreeDoor(ctx, c, &st, comment, fqdn); err != nil {
		return err
	}
	if err := s.pointFreeName(ctx, &st); err != nil {
		return err
	}
	hosts, err := s.servedHosts(ctx)
	if err != nil {
		return err
	}
	status, err := s.projectDomains(ctx, c, st, hosts)
	if err != nil {
		return err
	}
	s.tunnelSettled(ctx, st, status)
	return nil
}

// projectDomains makes the project's custom domains exactly the hosts served, and says how each stands.
func (s *Server) projectDomains(ctx context.Context, c *cfClient, st tunnelState, hosts []string) (map[string]tunnelHost, error) {
	at := "/accounts/" + st.AccountID + "/pages/projects/" + st.Free.Project + "/domains"
	have, err := c.pagesDomains(ctx, at)
	if err != nil {
		var e cfAPIError
		if errors.As(err, &e) && e.status == http.StatusNotFound {
			s.lookAgain() // the project was deleted there: made again at the next turn
		}
		return nil, err
	}
	status := map[string]tunnelHost{}
	for _, h := range hosts {
		h = strings.ToLower(h)
		if _, seen := status[h]; seen || strings.HasSuffix(h, ".localhost") {
			continue
		}
		d, ok := have[h]
		delete(have, h)
		if !ok {
			if err := c.do(ctx, http.MethodPost, at, map[string]string{"name": h}, &d); err != nil {
				status[h] = tunnelHost{Problem: err.Error()}
				continue
			}
		}
		switch d.Status {
		case "active":
			status[h] = tunnelHost{Routed: true}
			continue
		case "blocked", "deactivated":
			status[h] = tunnelHost{Problem: "Cloudflare does not serve it (" + d.Status + ")"}
			continue
		}
		// On its way. Cloudflare looks at a name that was not ready less and less often, so it is asked to.
		if ok && s.askAgain(h) {
			_ = c.do(ctx, http.MethodPatch, at+"/"+url.PathEscape(h), nil, nil)
		}
		switch own := h == st.Free.Name || strings.HasSuffix(h, "."+st.Free.Name); {
		case !own:
			status[h] = tunnelHost{Record: st.Free.Subdomain}
		case d.Status == "error" && d.trouble() != "":
			status[h] = tunnelHost{Problem: "Cloudflare: " + d.trouble()}
		default:
			status[h] = tunnelHost{Pending: "Cloudflare is making its certificate. This takes a few minutes."}
		}
	}
	for h := range have { // for a hostname no longer served
		if err := c.do(ctx, http.MethodDelete, at+"/"+url.PathEscape(h), nil, nil); err != nil {
			s.log.Warn("cloudflare pages: removing a domain", "name", h, "err", err)
		}
	}
	return status, nil
}

// lookAgain has everything in the account looked at at the next turn.
func (s *Server) lookAgain() {
	s.tunnel.mu.Lock()
	s.tunnel.free.looked = time.Time{}
	s.tunnel.mu.Unlock()
}

func (s *Server) askAgain(host string) bool {
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	if s.tunnel.free.asked == nil {
		s.tunnel.free.asked = map[string]time.Time{}
	}
	last, seen := s.tunnel.free.asked[host]
	if !seen || time.Since(last) >= freeDoorAgain {
		s.tunnel.free.asked[host] = time.Now()
	}
	return seen && time.Since(last) >= freeDoorAgain // not at the first sight: it was only just added
}

// closeFreeDoor takes away what the free name's door left: the name leads nowhere first, so that nobody
// can take the project's address while it still does.
func (s *Server) closeFreeDoor(ctx context.Context, c *cfClient, st tunnelState, comment string) error {
	if st.Free.Asked {
		var old errNamesOld
		if err := s.namesSend(ctx, "tcp", "/v1/unpublish", nil, nil); err != nil && !errors.Is(err, errNameGone) && !errors.As(err, &old) {
			return fmt.Errorf("%s still leads to Cloudflare: %w", st.Free.Name, err)
		}
	}
	if c == nil {
		return nil
	}
	at := "/accounts/" + st.AccountID
	if st.Free.Project != "" {
		project := at + "/pages/projects/" + st.Free.Project
		have, err := c.pagesDomains(ctx, project+"/domains")
		if err != nil && !notFound(err) {
			return err
		}
		for h := range have { // a project with domains is not deleted
			if err := c.drop(ctx, project+"/domains/"+url.PathEscape(h)); err != nil {
				return err
			}
		}
		if err := c.drop(ctx, project); err != nil {
			return err
		}
	}
	name := "servera-" + strings.TrimPrefix(comment, "servera:")
	if err := c.drop(ctx, at+"/workers/scripts/"+name+"?force=true"); err != nil {
		return err
	}
	services, err := c.services(ctx, at) // by its name: it may have been made without an answer
	if err != nil {
		return err
	}
	for _, v := range services {
		if v.Name == name {
			if err := c.drop(ctx, at+"/connectivity/directory/services/"+v.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- Cloudflare's API ---------------------------------------------------------------------------

func notFound(err error) bool {
	var e cfAPIError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}

// gone says whether there is nothing at path.
func (c *cfClient) gone(ctx context.Context, path string) (bool, error) {
	err := c.do(ctx, http.MethodGet, path, nil, nil)
	if notFound(err) {
		return true, nil
	}
	return false, err
}

// drop deletes what is at path; nothing there is no error.
func (c *cfClient) drop(ctx context.Context, path string) error {
	if err := c.do(ctx, http.MethodDelete, path, nil, nil); err != nil && !notFound(err) {
		return err
	}
	return nil
}

func (c *cfClient) pagesDomains(ctx context.Context, path string) (map[string]cfPagesDomain, error) {
	out := map[string]cfPagesDomain{}
	for page := 1; page <= 50; page++ {
		var ds []cfPagesDomain
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=20&page=%d", path, page), nil, &ds); err != nil {
			return nil, err
		}
		for _, d := range ds {
			out[strings.ToLower(d.Name)] = d
		}
		if len(ds) < 20 {
			break
		}
	}
	return out, nil
}

type formPart struct{ name, file, kind, body string }

// form sends parts as multipart/form-data, as Cloudflare takes code.
func (c *cfClient) form(ctx context.Context, method, path string, parts []formPart) error {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, p := range parts {
		h := textproto.MIMEHeader{}
		at := fmt.Sprintf(`form-data; name="%s"`, p.name)
		if p.file != "" {
			at += fmt.Sprintf(`; filename="%s"`, p.file)
		}
		h.Set("Content-Disposition", at)
		if p.kind != "" {
			h.Set("Content-Type", p.kind)
		}
		pw, err := w.CreatePart(h)
		if err != nil {
			return err
		}
		_, _ = pw.Write([]byte(p.body))
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.send(ctx, method, path, w.FormDataContentType(), &b, nil)
}
