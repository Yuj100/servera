package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
)

// Private registries (ADR 0050). A workspace keeps credentials for the registries its images come
// from: a whole registry (ghcr.io) or one namespace in it (ghcr.io/acme). An image is pulled with the
// set whose registry is the longest prefix of its name, so one token serves every service that runs
// an image from there, and changing it is one edit. The token is sealed, never shown again, and goes
// to a server only inside the request that pulls the image.

// RegistryCredential is one set of credentials, as the API shows it: never the token.
type RegistryCredential struct {
	ID        uuid.UUID `json:"id"`
	Registry  string    `json:"registry" description:"A host, or a host and namespace: ghcr.io, ghcr.io/acme, docker.io/acme."`
	Username  string    `json:"username"`
	UsedBy    int       `json:"usedBy" description:"How many services in the workspace run an image these credentials pull."`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	workspaceID uuid.UUID
	secret      string
}

const registryCols = `id, workspace_id, registry, username, secret_enc, created_at, updated_at`

func registryAAD(id uuid.UUID) []byte { return append([]byte("registry:"), id[:]...) }

func (s *Store) scanRegistry(r pgx.Row) (RegistryCredential, error) {
	var c RegistryCredential
	var enc []byte
	if err := r.Scan(&c.ID, &c.workspaceID, &c.Registry, &c.Username, &enc, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, mapErr(err)
	}
	raw, err := s.box.Open(enc, registryAAD(c.ID))
	if err != nil {
		return c, err
	}
	c.secret = string(raw)
	return c, nil
}

// RegistryCredentials are a workspace's credentials, by registry.
func (s *Store) RegistryCredentials(ctx context.Context, workspaceID uuid.UUID) ([]RegistryCredential, error) {
	rows, err := s.db.Query(ctx, `SELECT `+registryCols+` FROM registry_credentials WHERE workspace_id=$1 ORDER BY registry`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RegistryCredential, error) { return s.scanRegistry(r) })
}

// AllRegistryCredentials are every workspace's credentials, by workspace: what a plan of the desired
// state looks up, once per plan.
func (s *Store) AllRegistryCredentials(ctx context.Context) (map[uuid.UUID][]RegistryCredential, error) {
	rows, err := s.db.Query(ctx, `SELECT `+registryCols+` FROM registry_credentials`)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RegistryCredential, error) { return s.scanRegistry(r) })
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]RegistryCredential{}
	for _, c := range all {
		out[c.workspaceID] = append(out[c.workspaceID], c)
	}
	return out, nil
}

func (s *Store) GetRegistryCredential(ctx context.Context, workspaceID, id uuid.UUID) (RegistryCredential, error) {
	return s.scanRegistry(s.db.QueryRow(ctx, `SELECT `+registryCols+` FROM registry_credentials WHERE id=$1 AND workspace_id=$2`, id, workspaceID))
}

func (s *Store) SaveRegistryCredential(ctx context.Context, c RegistryCredential) (RegistryCredential, error) {
	if c.ID == uuid.Nil {
		c.ID = ids.New()
	}
	return s.scanRegistry(s.db.QueryRow(ctx, `INSERT INTO registry_credentials (id, workspace_id, registry, username, secret_enc)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (id) DO UPDATE SET registry=$3, username=$4, secret_enc=$5, updated_at=now()
		RETURNING `+registryCols, c.ID, c.workspaceID, c.Registry, c.Username, s.box.Seal([]byte(c.secret), registryAAD(c.ID))))
}

func (s *Store) DeleteRegistryCredential(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM registry_credentials WHERE id=$1 AND workspace_id=$2`, id, workspaceID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// workspaceImages are the images the workspace's services are set to run, in every environment.
func (s *Store) workspaceImages(ctx context.Context, workspaceID uuid.UUID) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT si.config->'source'->>'image' FROM service_instances si
		JOIN services sv ON sv.id = si.service_id AND sv.deleted_at IS NULL
		JOIN environments e ON e.id = si.environment_id AND e.deleted_at IS NULL
		JOIN projects p ON p.id = sv.project_id AND p.deleted_at IS NULL
		WHERE p.workspace_id = $1 AND coalesce(si.config->'source'->>'image', '') <> ''`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ProjectWorkspaces are the workspaces of the given projects, by project.
func (s *Store) ProjectWorkspaces(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := s.db.Query(ctx, `SELECT id, workspace_id FROM projects WHERE id = ANY($1)`, projectIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var p, w uuid.UUID
		if err := rows.Scan(&p, &w); err != nil {
			return nil, err
		}
		out[p] = w
	}
	return out, rows.Err()
}

// The credentials of the workspace a Compose file is read for, so its private images can be looked
// up before they are deployed.
type workspaceRegistriesKey struct{}

func (s *Server) withWorkspaceRegistries(ctx context.Context, workspaceID uuid.UUID) context.Context {
	creds, err := s.store.RegistryCredentials(ctx, workspaceID)
	if err != nil || len(creds) == 0 {
		return ctx
	}
	return context.WithValue(ctx, workspaceRegistriesKey{}, creds)
}

func workspaceRegistriesOf(ctx context.Context) []RegistryCredential {
	c, _ := ctx.Value(workspaceRegistriesKey{}).([]RegistryCredential)
	return c
}

// ---- matching -------------------------------------------------------------------------------------

// The other names Docker Hub goes by; a person may paste any of them.
var dockerHubHosts = map[string]bool{"index.docker.io": true, "registry-1.docker.io": true, "registry.hub.docker.com": true, "hub.docker.com": true}

var registryNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?(/[a-z0-9]([a-z0-9._-]*[a-z0-9])?)*$`)

// normalizeRegistry reads what a person typed for a registry ("https://GHCR.io/Acme/") as Servera
// keeps it ("ghcr.io/acme").
func normalizeRegistry(raw string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(raw))
	r = strings.TrimPrefix(strings.TrimPrefix(r, "https://"), "http://")
	r = strings.Trim(r, "/")
	host, path, _ := strings.Cut(r, "/")
	if dockerHubHosts[host] {
		host = "docker.io"
	}
	if path != "" {
		r = host + "/" + path
	} else {
		r = host
	}
	if r == "" || !strings.ContainsAny(host, ".:") && host != "localhost" || !registryNameRe.MatchString(r) || len(r) > 255 {
		return "", validationError{errors.New("a registry is a host such as ghcr.io, optionally with a namespace: ghcr.io/acme")}
	}
	return r, nil
}

// imageRepository is the full name of an image's repository: "redis" is docker.io/library/redis,
// "acme/api:1" is docker.io/acme/api.
func imageRepository(ref string) (string, bool) {
	named, err := reference.ParseNormalizedNamed(imageName(ref))
	if err != nil {
		return "", false
	}
	return reference.Domain(named) + "/" + reference.Path(named), true
}

// credentialFor is the set of creds that pulls ref: the one whose registry is the longest prefix
// of the image's repository, at a slash. nil when none matches.
func credentialFor(creds []RegistryCredential, ref string) *RegistryCredential {
	repo, ok := imageRepository(ref)
	if !ok {
		return nil
	}
	var best *RegistryCredential
	for i := range creds {
		c := &creds[i]
		if repo == c.Registry || strings.HasPrefix(repo, c.Registry+"/") {
			if best == nil || len(c.Registry) > len(best.Registry) {
				best = c
			}
		}
	}
	return best
}

// dockerAuth is the credentials in the form Docker's pull takes (X-Registry-Auth): base64url of a
// JSON object. Docker Hub knows itself by its old index address.
func (c RegistryCredential) dockerAuth() string {
	host, _, _ := strings.Cut(c.Registry, "/")
	if host == "docker.io" {
		host = "https://index.docker.io/v1/"
	}
	raw, _ := json.Marshal(map[string]string{"username": c.Username, "password": c.secret, "serveraddress": host})
	return base64.URLEncoding.EncodeToString(raw)
}

// pullAuthFor is the X-Registry-Auth for ref in a workspace, or "" to pull anonymously.
func (s *Server) pullAuthFor(ctx context.Context, workspaceID uuid.UUID, ref string) (string, *RegistryCredential) {
	if workspaceID == uuid.Nil || s.localImage(ref) {
		return "", nil
	}
	creds, err := s.store.RegistryCredentials(ctx, workspaceID)
	if err != nil {
		s.log.Warn("registry credentials", "err", err)
		return "", nil
	}
	if c := credentialFor(creds, ref); c != nil {
		return c.dockerAuth(), c
	}
	return "", nil
}

// imageCopies is which copies of ref a server already has a service may run without the registry handing
// the image over (ADR 0050): every server keeps the images of all workspaces side by side. Nil, any,
// while there is one workspace, and for what an administrator of the installation deploys: the servers,
// and what was built or loaded on them, are theirs.
func (s *Server) imageCopies(ctx context.Context, serviceID uuid.UUID, by *uuid.UUID, ref string) (*protocol.ImageCopies, error) {
	ws := s.workspaceOfService(ctx, serviceID)
	var others bool
	if err := s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspaces WHERE id <> $1 AND NOT system)`, ws).Scan(&others); err != nil || !others {
		return nil, err
	}
	if by != nil {
		if admin, err := s.store.IsAdmin(ctx, *by); err != nil && !errors.Is(err, ErrNotFound) || admin {
			return nil, err
		}
	}
	all, err := s.store.AllRegistryCredentials(ctx)
	if err != nil {
		return nil, err
	}
	c := &protocol.ImageCopies{Unasked: true}
	for id, creds := range all {
		if id != ws && credentialFor(creds, ref) != nil {
			c.Unasked = false
		}
	}
	rows, err := s.store.db.Query(ctx, `SELECT split_part(d.image, '@', 2) FROM deployments d
		JOIN services sv ON sv.id=d.service_id JOIN projects p ON p.id=sv.project_id
		WHERE p.workspace_id=$1 AND starts_with(d.image, $2) AND strpos(d.image, '@') > 0
		GROUP BY 1 ORDER BY max(d.created_at) DESC LIMIT 1000`, ws, imageRepo(ref))
	if err != nil {
		return nil, err
	}
	c.Known, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return c, err
}

// ---- checking a set before it is saved -----------------------------------------------------------------

// registryLogin signs in to a registry as `docker login` does: GET /v2/, then, when the registry asks
// for a token, a token request with the credentials. A registry that accepts them returns 200 to one
// of the two; one that does not returns 401.
func (c *registryClient) login(ctx context.Context, registry, username, secret string) error {
	host, _, _ := strings.Cut(registry, "/")
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	get := func(u string, auth func(*http.Request)) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		auth(req)
		return c.http.Do(req)
	}
	resp, err := get("https://"+host+"/v2/", func(*http.Request) {})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		// Open to anyone: whether the credentials are right shows only on a pull.
		return nil
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("%s answered %s at /v2/: it may not be a container registry", host, resp.Status)
	}
	scheme, params, _ := strings.Cut(resp.Header.Get("WWW-Authenticate"), " ")
	basic := func(r *http.Request) { r.SetBasicAuth(username, secret) }
	if strings.EqualFold(scheme, "Basic") {
		if resp, err = get("https://"+host+"/v2/", basic); err != nil {
			return err
		}
		resp.Body.Close()
		return loginStatus(host, resp)
	}
	p := map[string]string{}
	for _, m := range challengeRe.FindAllStringSubmatch(params, -1) {
		p[m[1]] = m[2]
	}
	realm, err := url.Parse(p["realm"])
	if err != nil || realm.Scheme != "https" {
		return fmt.Errorf("%s gave no usable sign-in address", host)
	}
	q := realm.Query()
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	q.Set("account", username)
	if _, ns, ok := strings.Cut(registry, "/"); ok {
		// A namespace: ask for a pull of something in it, as a pull would. Registries answer this
		// with a token whether or not the repository exists, and refuse the credentials alike.
		q.Set("scope", "repository:"+ns+"/servera-login-check:pull")
	}
	realm.RawQuery = q.Encode()
	if resp, err = get(realm.String(), basic); err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return loginStatus(host, resp)
}

func loginStatus(host string, resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s: %s: the credentials were refused", host, resp.Status)
	default:
		return fmt.Errorf("%s: %s", host, resp.Status)
	}
}

// explainRegistryError says a failed sign-in in words, with what to do.
func explainRegistryError(registry, raw string) *channelProblem {
	if raw == "" {
		return nil
	}
	host, _, _ := strings.Cut(registry, "/")
	name := host
	if host == "docker.io" {
		name = "Docker Hub"
	}
	if strings.Contains(raw, "the credentials were refused") {
		fix := "Check the username and the token."
		switch host {
		case "ghcr.io":
			fix = "Use your GitHub username and a personal access token (classic) with the read:packages scope."
		case "docker.io":
			fix = "Use your Docker Hub username and an access token with read-only access."
		case "registry.gitlab.com":
			fix = "Use a deploy token with the read_registry scope: its username and its token."
		}
		return &channelProblem{Summary: name + " refused these credentials", Fix: fix}
	}
	low := strings.ToLower(raw)
	for _, s := range []string{"connection refused", "no such host", "timeout", "deadline exceeded", "private or local network", "x509", "certificate", "tls:"} {
		if strings.Contains(low, s) {
			// The check signs in from the control plane; the servers pull on their own. A registry on
			// a network only the servers reach fails here and works there.
			return &channelProblem{Summary: "Servera could not reach " + name + " to sign in",
				Fix: "Check the address. If only your other servers can reach it, save it anyway: they pull from it themselves."}
		}
	}
	if p := explainChannelError("webhook", raw); p != nil && p.Fix != "" {
		return p
	}
	return &channelProblem{Summary: sentence(raw)}
}
