// Package cli implements the servera command-line tool and its MCP server. Both talk to
// the public API with an API token, exactly like the dashboard.
package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

// ---- configuration ------------------------------------------------------------------------

// Link binds a directory to a project environment (and optionally a service).
type Link struct {
	ProjectID       string `json:"projectId"`
	ProjectName     string `json:"projectName"`
	EnvironmentID   string `json:"environmentId"`
	EnvironmentName string `json:"environmentName"`
	ServiceID       string `json:"serviceId,omitempty"`
	ServiceName     string `json:"serviceName,omitempty"`
}

// signIn is an installation, and the token to act there with.
type signIn struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type Config struct {
	signIn                 // what this run uses
	Links  map[string]Link `json:"links,omitempty"` // absolute directory → link
	saved  signIn          // what the file holds: only signing in and out changes it
}

func configPath() string {
	if p := os.Getenv("SERVERA_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "servera", "config.json")
}

// LoadConfig reads the config file; SERVERA_URL and SERVERA_TOKEN override it for this run (CI).
func LoadConfig() (*Config, error) {
	c := &Config{Links: map[string]Link{}}
	raw, err := os.ReadFile(configPath())
	if err == nil {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, fmt.Errorf("read %s: %w", configPath(), err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if c.Links == nil {
		c.Links = map[string]Link{}
	}
	c.saved = c.signIn
	if v := os.Getenv("SERVERA_URL"); v != "" {
		c.URL = v
	}
	if v := os.Getenv("SERVERA_TOKEN"); v != "" {
		c.Token = v
	}
	c.URL = strings.TrimSuffix(c.URL, "/")
	return c, nil
}

// Save writes the config with owner-only permissions (it holds the API token). Keys in the file that
// this version does not know stay: a newer CLI on the same machine may have written them.
func (c *Config) Save() error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	var file map[string]json.RawMessage
	var before struct {
		Links map[string]json.RawMessage `json:"links"`
	}
	raw, err := os.ReadFile(p)
	if err == nil {
		if err = json.Unmarshal(raw, &file); err == nil {
			err = json.Unmarshal(raw, &before)
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", p, err)
	}
	if file, err = writeOver(file, Config{signIn: c.saved}); err != nil {
		return err
	}
	if len(c.Links) > 0 {
		links := map[string]map[string]json.RawMessage{}
		for dir, l := range c.Links {
			var was Link
			var link map[string]json.RawMessage
			// What a link to another project said is not true of this one.
			if json.Unmarshal(before.Links[dir], &was) == nil && was.ProjectID == l.ProjectID {
				_ = json.Unmarshal(before.Links[dir], &link)
			}
			if links[dir], err = writeOver(link, l); err != nil {
				return err
			}
		}
		if file["links"], err = json.Marshal(links); err != nil {
			return err
		}
	}
	if raw, err = json.MarshalIndent(file, "", "  "); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// writeOver puts what v says into a JSON object. Every key that v has no field for stays as it was.
func writeOver(object map[string]json.RawMessage, v any) (map[string]json.RawMessage, error) {
	for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" {
			// In any case, as it is read.
			maps.DeleteFunc(object, func(key string, _ json.RawMessage) bool { return strings.EqualFold(key, name) })
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(raw, &object) // adds to what is there
	return object, err
}

// LinkFor returns the link of dir or its nearest linked parent.
func (c *Config) LinkFor(dir string) (Link, string, bool) {
	dir, _ = filepath.Abs(dir)
	for {
		if l, ok := c.Links[dir]; ok {
			return l, dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Link{}, "", false
		}
		dir = parent
	}
}

// linkOf is the link of the directory a command is about, else that of the one it is called in.
func (c *Config) linkOf(dir string) (Link, bool) {
	if dir != "" {
		if l, _, ok := c.LinkFor(dir); ok {
			return l, true
		}
	}
	wd, _ := os.Getwd()
	l, _, ok := c.LinkFor(wd)
	return l, ok
}

// ---- API client ---------------------------------------------------------------------------

type Client struct {
	URL   string
	Token string
	HTTP  *http.Client
}

type APIError struct {
	Status int
	// Code names the error where a client tells it apart (final_backup_failed).
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

func NewClient(c *Config) (*Client, error) {
	if c.URL == "" || c.Token == "" {
		return nil, errors.New("you are not signed in: run `servera login`")
	}
	return &Client{URL: c.URL, Token: c.Token, HTTP: &http.Client{Timeout: 0}}, nil
}

func (c *Client) req(ctx context.Context, method, path string, body io.Reader, contentType string, headers ...http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.URL+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	for _, h := range headers {
		maps.Copy(req.Header, h)
	}
	c.sign(ctx, req.Header)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return c.HTTP.Do(req)
}

// Do sends a JSON request and decodes a JSON response into out (if not nil). A call that needs a
// person's yes waits for it and is then sent again as it was (ADR 0108).
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var raw []byte
	ct := ""
	if in != nil {
		var err error
		if raw, err = json.Marshal(in); err != nil {
			return err
		}
		ct = "application/json"
	}
	for {
		held, err := c.once(ctx, method, path, raw, ct, nil, out)
		if held == "" {
			return err
		}
		if err := c.waitForYes(ctx, held); err != nil {
			return err
		}
	}
}

// settingsHeader names the state of a service's settings they were read in. A server from before it
// sends none.
const settingsHeader = "X-Servera-Settings"

// changeConfig changes some of a service's settings, given as an RFC 7386 merge patch. The server takes
// all of them at once, so when somebody changed another one in the meantime (a yes can take minutes),
// they are read and changed again: nothing of theirs is undone.
func (c *Client) changeConfig(ctx context.Context, service, envQuery string, patch any) (map[string]any, error) {
	path := "/services/" + service + "/config" + envQuery
	for {
		var cfg, out map[string]any
		var state string
		if _, err := c.once(ctx, http.MethodGet, path, nil, "", &state, &cfg); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(mergeSettings(cfg, patch))
		if err != nil {
			return nil, err
		}
		for {
			held, err := c.once(ctx, http.MethodPut, path, raw, "application/json", &state, &out)
			if held == "" {
				if ae := (*APIError)(nil); errors.As(err, &ae) && ae.Status == http.StatusPreconditionFailed {
					break
				}
				return out, err
			}
			if err := c.waitForYes(ctx, held); err != nil {
				return nil, err
			}
		}
	}
}

// mergeSettings is mergePatch for a service's settings, where a start command and startArgs take each other's
// place (ADR 0132): arguments that the patch gives remove the command, and any command there is removes
// arguments. The server keeps a list that it is not sent, so one that goes is sent empty.
func mergeSettings(cfg, patch any) any {
	deploy := func(v any) map[string]any {
		all, _ := v.(map[string]any)
		d, _ := all["deploy"].(map[string]any)
		return d
	}
	listed := func(v any) bool {
		args, _ := deploy(v)["startArgs"].([]any)
		return len(args) > 0
	}
	typed := func(v any) bool {
		command, _ := deploy(v)["startCommand"].(string)
		return command != ""
	}
	was, gives := listed(cfg), listed(patch) && !typed(patch) // before the merge, which changes cfg itself
	out := mergePatch(cfg, patch)
	switch {
	case gives:
		delete(deploy(out), "startCommand")
	case typed(out):
		delete(deploy(out), "startArgs")
	}
	if was && !listed(out) {
		return mergePatch(out, map[string]any{"deploy": map[string]any{"startArgs": []any{}}})
	}
	return out
}

// once sends a request once. held names the question when it waits for a person instead. With state,
// a read of a service's settings learns which state they are in, and a change says which it was made from.
func (c *Client) once(ctx context.Context, method, path string, body []byte, contentType string, state *string, out any) (held string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var r io.Reader
	if contentType != "" {
		r = bytes.NewReader(body)
	}
	h := http.Header{}
	if state != nil && *state != "" {
		h.Set(settingsHeader, *state)
	}
	resp, err := c.req(ctx, method, path, r, contentType, h)
	if err != nil {
		return "", err
	}
	if state != nil && method == http.MethodGet {
		*state = resp.Header.Get(settingsHeader)
	}
	if held = heldFor(resp); held != "" {
		resp.Body.Close()
		return held, nil
	}
	return "", readJSON(resp, out)
}

// readJSON takes an answer: its JSON into out, or the server's words as an APIError.
func readJSON(resp *http.Response, out any) error {
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		if resp.StatusCode == http.StatusUnauthorized {
			e.Error += " (run `servera login`)"
		}
		return &APIError{Status: resp.StatusCode, Code: e.Code, Message: e.Error}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Stream reads server-sent events from path and calls fn for each event until the stream
// ends, fn returns false, or ctx is done.
func (c *Client) Stream(ctx context.Context, path string, fn func(event string, data []byte) bool) error {
	resp, err := c.req(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &APIError{Status: resp.StatusCode, Message: firstNonEmpty(e.Error, resp.Status)}
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	event, data := "", []byte(nil)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if event != "" && !fn(event, data) {
				return nil
			}
			event, data = "", nil
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: ")...)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return sc.Err()
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func q(params ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		if params[i+1] != "" {
			v.Set(params[i], params[i+1])
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// ---- API types (subset of the server's JSON) ------------------------------------------------

type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Services    int    `json:"services"`
}

type Environment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Preview is the pull request a preview environment runs (ADR 0041).
	Preview *struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
		Title  string `json:"title"`
		URL    string `json:"url"`
	} `json:"preview,omitempty"`
}

type Service struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Kind     string `json:"kind"`
	Template string `json:"template"`
}

type Deployment struct {
	ID           string `json:"id"`
	ServiceID    string `json:"serviceId"`
	Status       string `json:"status"`
	StatusDetail string `json:"statusDetail"`
	Trigger      string `json:"trigger"`
	NodeID       string `json:"nodeId"`
	Image        string `json:"image"`
	CreatedAt    string `json:"createdAt"`
	Source       struct {
		Repo    string `json:"repo"`
		Branch  string `json:"branch"`
		Commit  string `json:"commit"`
		Message string `json:"message"`
		Image   string `json:"image"`
		Upload  string `json:"upload"`
		// Folder is there when Servera planned the folder it is a version of (ADR 0106).
		Folder *struct {
			Name string `json:"name"`
		} `json:"folder"`
	} `json:"source"`
	Config *struct {
		Source struct {
			Type string `json:"type"`
		} `json:"source"`
	} `json:"config,omitempty"`
	// Check is what its first visit saw (ADR 0105); nil from an older Servera, and where there was
	// nothing to compare.
	Check *DeploymentCheck `json:"check,omitempty"`
}

type Domain struct {
	Hostname string `json:"hostname"`
	Kind     string `json:"kind"`
	// LocalHostname is where it opens while the installation is private, on its own computer only.
	LocalHostname string `json:"localHostname"`
}

// address is where a domain opens. A private installation serves it at the port it is itself reached at.
func (c *Client) address(d Domain) string {
	if d.LocalHostname == "" {
		return "https://" + d.Hostname
	}
	if u, err := url.Parse(c.URL); err == nil && strings.HasSuffix(u.Hostname(), ".localhost") && u.Port() != "" {
		return "http://" + d.LocalHostname + ":" + u.Port()
	}
	return "http://" + d.LocalHostname
}

// Names under .localhost are this computer (RFC 6761). Not every system's resolver says so, and a
// private installation is reached by such a name (ADR 0099).
func init() {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok || t.DialContext == nil {
		return
	}
	dial := t.DialContext
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(strings.ToLower(host), ".localhost") {
			addr = net.JoinHostPort("localhost", port)
		}
		return dial(ctx, network, addr)
	}
}

type CanvasService struct {
	Service Service `json:"service"`
	// Config is the part of the service's settings commands read.
	Config struct {
		Source struct {
			Type    string `json:"type"`
			Runtime string `json:"runtime"`
			Mode    string `json:"mode"`
		} `json:"source"`
		Deploy struct {
			CronSchedule string `json:"cronSchedule"`
		} `json:"deploy"`
	} `json:"config"`
	Deployment *Deployment `json:"deployment"`
	// State is how it is (ADR 0101); empty from a server before it.
	State struct {
		Is         string `json:"is"`
		Doing      string `json:"doing"`
		LastFailed bool   `json:"lastFailed"`
		LastHeld   bool   `json:"lastHeld"` // beside lastFailed: held back, not failed (ADR 0105)
	} `json:"state"`
	Domains  []Domain `json:"domains"`
	CPU      float64  `json:"cpuPercent"`
	MemoryMB float64  `json:"memoryMB"`
	Replicas []struct {
		Name     string `json:"name"`
		State    string `json:"state"`
		Restarts int    `json:"restarts"`
	} `json:"replicas"`
}

// ofFolder reports whether the service runs a folder that Servera planned (ADR 0106): its next
// version is planned too, by the same rules.
func (s *CanvasService) ofFolder() bool {
	return s.Service.Kind == "app" && s.Config.Source.Type == "" && s.Deployment != nil && s.Deployment.Source.Folder != nil
}

type LogLine struct {
	TS     time.Time `json:"ts"`
	Stream string    `json:"stream"`
	Level  string    `json:"level,omitempty"`
	Line   string    `json:"line"`
	Source string    `json:"source,omitempty"`
}

// Needs is the one list of what needs a person, and what was checked (ADR 0101).
type Needs struct {
	State string     `json:"state"` // fine, needs or unknown
	Count int        `json:"count"`
	Rows  []Need     `json:"rows"`
	Facts []NeedFact `json:"facts"`
}

type Need struct {
	ID     string    `json:"id"`
	Rank   string    `json:"rank"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	Where  string    `json:"where,omitempty"`
	Since  time.Time `json:"since"`
	// ProjectID is empty for a row about the installation.
	ProjectID string `json:"projectId,omitempty"`
	Action    struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	} `json:"action"`
}

type NeedFact struct {
	ID    string    `json:"id"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	Fresh bool      `json:"fresh"`
}

// errNoList is a Servera from before the one list (ADR 0101).
var errNoList = errors.New("this Servera is older than the list of what needs you; update it, and `servera status` shows the list")

// Needs reads the one list. An error is no answer to whether something needs a person: whoever asked is
// told, never that all is fine.
func (c *Client) Needs(ctx context.Context) (*Needs, error) {
	var out Needs
	err := c.Do(ctx, http.MethodGet, "/needs", nil, &out)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil, errNoList
	}
	if err != nil {
		return nil, fmt.Errorf("could not read what needs you: %w", err)
	}
	return &out, nil
}

func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var out []Project
	return out, c.Do(ctx, http.MethodGet, "/projects", nil, &out)
}

func (c *Client) Environments(ctx context.Context, projectID string) ([]Environment, error) {
	var out struct {
		Environments []Environment `json:"environments"`
	}
	return out.Environments, c.Do(ctx, http.MethodGet, "/projects/"+projectID, nil, &out)
}

func (c *Client) Canvas(ctx context.Context, projectID, envID string) ([]CanvasService, error) {
	var out struct {
		Services []CanvasService `json:"services"`
	}
	return out.Services, c.Do(ctx, http.MethodGet, "/projects/"+projectID+"/canvas"+q("environment", envID), nil, &out)
}

// ResolveProject finds a project by id or name (case-insensitive).
func (c *Client) ResolveProject(ctx context.Context, ref string) (Project, error) {
	ps, err := c.Projects(ctx)
	if err != nil {
		return Project{}, err
	}
	var named []Project
	for _, p := range ps {
		if p.ID == ref {
			return p, nil
		}
		if strings.EqualFold(p.Name, ref) {
			named = append(named, p)
		}
	}
	switch len(named) {
	case 0:
		return Project{}, fmt.Errorf("project %q not found", ref)
	case 1:
		return named[0], nil
	}
	ids := make([]string, len(named))
	for i, p := range named {
		ids[i] = p.ID
	}
	return Project{}, fmt.Errorf("%d projects are called %s; pass the ID of the one you mean: %s", len(named), named[0].Name, strings.Join(ids, ", "))
}

// ResolveEnvironment finds an environment by id or name; empty ref means production (or the first).
func (c *Client) ResolveEnvironment(ctx context.Context, projectID, ref string) (Environment, error) {
	envs, err := c.Environments(ctx, projectID)
	if err != nil {
		return Environment{}, err
	}
	if len(envs) == 0 {
		return Environment{}, errors.New("the project has no environments")
	}
	if ref == "" {
		for _, e := range envs {
			if e.Name == "production" {
				return e, nil
			}
		}
		return envs[0], nil
	}
	for _, e := range envs {
		if e.ID == ref || strings.EqualFold(e.Name, ref) {
			return e, nil
		}
	}
	return Environment{}, fmt.Errorf("environment %q not found", ref)
}

// pickService finds a service by id, name or slug; nil when none is called so. When several answer to it
// the wrong one could be stopped or deleted, so it is taken only when one of them has both the name and
// the slug.
func pickService(svcs []CanvasService, ref string) (*CanvasService, error) {
	var match []*CanvasService
	for i := range svcs {
		s := &svcs[i]
		name, slug := strings.EqualFold(s.Service.Name, ref), strings.EqualFold(s.Service.Slug, ref)
		if s.Service.ID == ref || name && slug {
			return s, nil
		}
		if name || slug {
			match = append(match, s)
		}
	}
	switch len(match) {
	case 0:
		return nil, nil
	case 1:
		return match[0], nil
	}
	said := make([]string, len(match))
	for i, s := range match {
		said[i] = fmt.Sprintf("%s (called %s)", s.Service.ID, s.Service.Name)
		if !strings.EqualFold(s.Service.Slug, ref) {
			said[i] = fmt.Sprintf("%s (called %s)", s.Service.Slug, s.Service.Name)
		}
	}
	return nil, fmt.Errorf("%d services answer to %s; name the one you mean: %s", len(match), ref, strings.Join(said, ", "))
}

// ResolveService finds a service by id, name or slug in a project environment.
func (c *Client) ResolveService(ctx context.Context, projectID, envID, ref string) (CanvasService, error) {
	svcs, err := c.Canvas(ctx, projectID, envID)
	if err != nil {
		return CanvasService{}, err
	}
	if s, err := pickService(svcs, ref); s != nil || err != nil {
		return *cmp.Or(s, &CanvasService{}), err
	}
	names := make([]string, 0, len(svcs))
	for _, s := range svcs {
		names = append(names, s.Service.Name)
	}
	return CanvasService{}, fmt.Errorf("service %q not found (services: %s)", ref, strings.Join(names, ", "))
}
