// Package names hands out free names under one domain (servera.run) to installations without a
// domain of their own, and keeps their DNS records (ADR 0094).
//
// A name is five letters and digits; its records, the name and its wildcard, point at the address
// the installation called from, never one it names, so nobody can point a name at a server that is
// not theirs. The installation renews it daily with its key and follows its own address changes; a
// name not renewed for 30 days is released. An installation that is not public yet holds its name
// without records (ADR 0099): nothing leads to it until its owner publishes it, and then the name and
// its wildcard are a CNAME to a Pages project in the owner's Cloudflare account (ADR 0113), never to an
// address. Certificates come through the acme-dns protocol
// (POST /update), which sets the name's _acme-challenge TXT record: one wildcard certificate per
// installation. Names are never handed out twice.
package names

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits. A claim is cheap for the caller and costs records in a zone with few of them (ADR 0094).
const (
	ClaimsPerAddressPerDay = 3
	LiveNamesPerAddress    = 5
	UpdatesPerNamePerHour  = 12
	ReleaseAfter           = 30 * 24 * time.Hour
	// A held name has no records, so it costs the zone nothing: homes behind one provider address
	// share these limits, and a computer left off for months keeps its name.
	HoldsPerAddressPerDay = 20
	HeldNamesPerAddress   = 100
	ReleaseHeldAfter      = 365 * 24 * time.Hour
	// A published name has two records again.
	PublishedNamesPerAddress = 20
	// A family (IPv4 or IPv6) not renewed for this long, while the other is, is dropped: the
	// server lost that address.
	FamilyStaleAfter = 3 * 24 * time.Hour
	// Challenge records are left for this long: Let's Encrypt checks them within minutes.
	ChallengeTTL = time.Hour
)

// reserved are labels never handed out.
var reserved = map[string]bool{"names": true, "admin": true, "abuse": true, "proxy": true, "panel": true, "start": true, "setup": true, "login": true, "email": true, "staff": true, "store": true}

var (
	nameRE = regexp.MustCompile(`^[a-z][a-z0-9]{4}$`)
	txtRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	// targetRE is a Cloudflare Pages project's address. It serves only the names its owner added to it,
	// so a name pointed at somebody else's project leads to an error page and nowhere else.
	targetRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.pages\.dev$`)
)

// Service is the names service. It runs as one instance: changes are serialized in process.
type Service struct {
	DB   *pgxpool.Pool
	DNS  DNS
	Zone string // servera.run
	// TrustedProxies are the peers whose X-Forwarded-For is believed: the edge in front of the
	// service. Anyone else is taken at their connection's address.
	TrustedProxies []netip.Prefix
	// AllowPrivate lets private addresses claim names (tests and local development only).
	AllowPrivate bool
	Log          *slog.Logger
	Now          func() time.Time

	mu sync.Mutex
}

const schema = `
CREATE TABLE IF NOT EXISTS names (
	name            text PRIMARY KEY,
	key_hash        bytea NOT NULL,
	claimed_from    text NOT NULL,
	claimed_at      timestamptz NOT NULL,
	renewed_at      timestamptz NOT NULL,
	released_at     timestamptz,
	suspended_at    timestamptz,
	suspended_note  text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS names_claimed_from ON names (claimed_from, claimed_at);
ALTER TABLE names ADD COLUMN IF NOT EXISTS held boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS name_addresses (
	name      text NOT NULL REFERENCES names ON DELETE CASCADE,
	family    smallint NOT NULL,
	address   text NOT NULL,
	seen_at   timestamptz NOT NULL,
	apex_id   text NOT NULL,
	wild_id   text NOT NULL,
	PRIMARY KEY (name, family)
);
CREATE TABLE IF NOT EXISTS name_targets (
	name      text PRIMARY KEY REFERENCES names ON DELETE CASCADE,
	target    text NOT NULL,
	apex_id   text NOT NULL,
	wild_id   text NOT NULL
);
CREATE TABLE IF NOT EXISTS name_challenges (
	id          bigserial PRIMARY KEY,
	name        text NOT NULL REFERENCES names ON DELETE CASCADE,
	value       text NOT NULL,
	record_id   text,
	created_at  timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS name_challenges_name ON name_challenges (name, created_at);
CREATE TABLE IF NOT EXISTS zone_records (
	name       text PRIMARY KEY,
	record_id  text NOT NULL
);
`

// Migrate creates the tables.
func (s *Service) Migrate(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, schema)
	return err
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Handler serves the API.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/claim", s.claim)
	mux.HandleFunc("POST /v1/hold", s.hold)
	mux.HandleFunc("POST /v1/renew", s.renew)
	mux.HandleFunc("POST /v1/release", s.release)
	mux.HandleFunc("POST /v1/publish", s.publish)
	mux.HandleFunc("POST /v1/unpublish", s.unpublish)
	mux.HandleFunc("POST /update", s.update) // acme-dns
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return http.MaxBytesHandler(mux, 4096)
}

// Claimed is a name handed out, with its key: shown once, kept only as a hash.
type Claimed struct {
	Name    string `json:"name"`
	FQDN    string `json:"fqdn"`
	Key     string `json:"key"`
	Address string `json:"address,omitempty"`
}

// Renewed is a name renewed from an address: the address it points at, none for a held name.
type Renewed struct {
	Name    string `json:"name"`
	FQDN    string `json:"fqdn"`
	Address string `json:"address,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func fail(status int, format string, a ...any) error {
	return &apiError{status: status, msg: fmt.Sprintf(format, a...)}
}

func (s *Service) write(w http.ResponseWriter, status int, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			w.WriteHeader(ae.status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": ae.msg})
			return
		}
		s.log().Error("names: request failed", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "something went wrong on our side; try again in a minute"})
		return
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// ClientAddress is who called: the connection's address, or, from a trusted proxy, the last
// address it added to X-Forwarded-For that is not itself a trusted proxy.
func (s *Service) ClientAddress(r *http.Request) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, fail(http.StatusBadRequest, "cannot tell your address")
	}
	peer = peer.Unmap()
	if !s.trusted(peer) {
		return peer, nil
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, fail(http.StatusBadRequest, "cannot tell your address")
		}
		a = a.Unmap()
		if !s.trusted(a) {
			return a, nil
		}
	}
	return peer, nil
}

func (s *Service) trusted(a netip.Addr) bool {
	for _, p := range s.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// usable says whether an address may have a name: one the internet can reach.
func (s *Service) usable(a netip.Addr) error {
	if s.AllowPrivate {
		return nil
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return fail(http.StatusUnprocessableEntity, "%s is not a public address: a free name must point at an address the internet can reach", a)
	}
	return nil
}

func family(a netip.Addr) int {
	if a.Is4() {
		return 4
	}
	return 6
}

func recordType(fam int) string {
	if fam == 4 {
		return "A"
	}
	return "AAAA"
}

func hashKey(key string) []byte {
	h := sha256.Sum256([]byte(key))
	return h[:]
}

func randomString(alphabet string, n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func newKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) fqdn(name string) string { return name + "." + s.Zone }

// ---- claim ------------------------------------------------------------------------------------

func (s *Service) claim(w http.ResponseWriter, r *http.Request) {
	out, err := s.Claim(r.Context(), r, false)
	s.write(w, http.StatusCreated, out, err)
}

// hold is a path of its own rather than an option of claim: a service that does not know it says
// so, instead of pointing the name at a home that asked for it not to be.
func (s *Service) hold(w http.ResponseWriter, r *http.Request) {
	out, err := s.Claim(r.Context(), r, true)
	s.write(w, http.StatusCreated, out, err)
}

// Claim hands out a new name pointing at the caller's address, or held: without records.
func (s *Service) Claim(ctx context.Context, r *http.Request, held bool) (Claimed, error) {
	addr, err := s.ClientAddress(r)
	if err != nil {
		return Claimed{}, err
	}
	if err := s.usable(addr); err != nil {
		return Claimed{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var recent, live int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE claimed_at > $2), count(*) FILTER (WHERE released_at IS NULL)
		FROM names WHERE claimed_from = $1 AND held = $3`, addr.String(), now.Add(-24*time.Hour), held).Scan(&recent, &live); err != nil {
		return Claimed{}, err
	}
	perDay, most := ClaimsPerAddressPerDay, LiveNamesPerAddress
	if held {
		perDay, most = HoldsPerAddressPerDay, HeldNamesPerAddress
	}
	if recent >= perDay {
		return Claimed{}, fail(http.StatusTooManyRequests, "%s claimed %d names today: try again tomorrow, or renew the one you have", addr, recent)
	}
	if live >= most {
		return Claimed{}, fail(http.StatusTooManyRequests, "%s holds %d names already: release one first", addr, live)
	}
	key := newKey()
	var name string
	for range 20 {
		n := randomString("abcdefghijklmnopqrstuvwxyz", 1) + randomString("abcdefghijklmnopqrstuvwxyz0123456789", 4)
		if reserved[n] {
			continue
		}
		tag, err := s.DB.Exec(ctx, `INSERT INTO names (name, key_hash, claimed_from, claimed_at, renewed_at, held) VALUES ($1, $2, $3, $4, $4, $5)
			ON CONFLICT (name) DO NOTHING`, n, hashKey(key), addr.String(), now, held)
		if err != nil {
			return Claimed{}, err
		}
		if tag.RowsAffected() == 1 {
			name = n
			break
		}
	}
	if name == "" {
		return Claimed{}, errors.New("no free name found")
	}
	if held {
		s.log().Info("names: held", "name", name)
		return Claimed{Name: name, FQDN: s.fqdn(name), Key: key}, nil
	}
	if err := s.point(ctx, name, addr, now); err != nil {
		// Nothing half made: the name is kept (never handed out twice) but released.
		_, _ = s.DB.Exec(ctx, `UPDATE names SET released_at = $2 WHERE name = $1`, name, now)
		return Claimed{}, err
	}
	s.log().Info("names: claimed", "name", name, "address", addr)
	return Claimed{Name: name, FQDN: s.fqdn(name), Key: key, Address: addr.String()}, nil
}

// point makes the name and its wildcard point at addr, for addr's family: created, changed or kept.
func (s *Service) point(ctx context.Context, name string, addr netip.Addr, now time.Time) error {
	fam := family(addr)
	var cur, apexID, wildID string
	err := s.DB.QueryRow(ctx, `SELECT address, apex_id, wild_id FROM name_addresses WHERE name = $1 AND family = $2`, name, fam).Scan(&cur, &apexID, &wildID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		apex := Record{Type: recordType(fam), Name: s.fqdn(name), Content: addr.String()}
		wild := Record{Type: recordType(fam), Name: "*." + s.fqdn(name), Content: addr.String()}
		if apexID, err = s.DNS.Create(ctx, apex); err != nil {
			return err
		}
		if wildID, err = s.DNS.Create(ctx, wild); err != nil {
			_ = s.DNS.Delete(ctx, apexID)
			return err
		}
		_, err = s.DB.Exec(ctx, `INSERT INTO name_addresses (name, family, address, seen_at, apex_id, wild_id) VALUES ($1, $2, $3, $4, $5, $6)`,
			name, fam, addr.String(), now, apexID, wildID)
		if err != nil {
			_ = s.DNS.Delete(ctx, apexID)
			_ = s.DNS.Delete(ctx, wildID)
		}
		return err
	case err != nil:
		return err
	}
	if cur != addr.String() {
		if err := s.DNS.Update(ctx, apexID, Record{Type: recordType(fam), Name: s.fqdn(name), Content: addr.String()}); err != nil {
			return err
		}
		if err := s.DNS.Update(ctx, wildID, Record{Type: recordType(fam), Name: "*." + s.fqdn(name), Content: addr.String()}); err != nil {
			return err
		}
		s.log().Info("names: address changed", "name", name, "from", cur, "to", addr)
	}
	_, err = s.DB.Exec(ctx, `UPDATE name_addresses SET address = $3, seen_at = $4 WHERE name = $1 AND family = $2`, name, fam, addr.String(), now)
	return err
}

// ---- the name's key ---------------------------------------------------------------------------

// authorize checks the name and key in X-Api-User and X-Api-Key (as acme-dns has them).
func (s *Service) authorize(ctx context.Context, r *http.Request) (string, error) {
	name, suspended, err := s.holder(ctx, r)
	if err == nil && suspended {
		return "", fail(http.StatusForbidden, "%s is suspended; write to abuse@%s", s.fqdn(name), s.Zone)
	}
	return name, err
}

// holder is the name whose key the request carries, and whether it is suspended.
func (s *Service) holder(ctx context.Context, r *http.Request) (string, bool, error) {
	name := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Api-User")))
	key := r.Header.Get("X-Api-Key")
	if !nameRE.MatchString(name) || key == "" {
		return "", false, fail(http.StatusUnauthorized, "the name and its key are required (X-Api-User, X-Api-Key)")
	}
	var hash []byte
	var released, suspended *time.Time
	err := s.DB.QueryRow(ctx, `SELECT key_hash, released_at, suspended_at FROM names WHERE name = $1`, name).Scan(&hash, &released, &suspended)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(hash, hashKey(key)) != 1) {
		return "", false, fail(http.StatusUnauthorized, "no such name, or not this key")
	}
	if err != nil {
		return "", false, err
	}
	if released != nil {
		return "", false, fail(http.StatusGone, "%s was released: claim a new name", s.fqdn(name))
	}
	return name, suspended != nil, nil
}

// ---- renew ------------------------------------------------------------------------------------

func (s *Service) renew(w http.ResponseWriter, r *http.Request) {
	out, err := s.Renew(r.Context(), r)
	s.write(w, http.StatusOK, out, err)
}

// Renew keeps the name, and points it at the caller's address for the caller's family. A held name
// stays held: only its holder's explicit wish gives it records, never a renewal.
func (s *Service) Renew(ctx context.Context, r *http.Request) (Renewed, error) {
	name, err := s.authorize(ctx, r)
	if err != nil {
		return Renewed{}, err
	}
	addr, err := s.ClientAddress(r)
	if err != nil {
		return Renewed{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var held bool
	if err := s.DB.QueryRow(ctx, `SELECT held FROM names WHERE name = $1`, name).Scan(&held); err != nil {
		return Renewed{}, err
	}
	out := Renewed{Name: name, FQDN: s.fqdn(name), Held: held}
	if !held {
		if err := s.usable(addr); err != nil {
			return Renewed{}, err
		}
		if err := s.point(ctx, name, addr, now); err != nil {
			return Renewed{}, err
		}
		out.Address = addr.String()
	}
	if _, err := s.DB.Exec(ctx, `UPDATE names SET renewed_at = $2 WHERE name = $1`, name, now); err != nil {
		return Renewed{}, err
	}
	return out, nil
}

// ---- publish ----------------------------------------------------------------------------------

type publishRequest struct {
	Target string `json:"target"`
}

func (s *Service) publish(w http.ResponseWriter, r *http.Request) {
	var in publishRequest
	name, err := s.authorize(r.Context(), r)
	if err == nil && json.NewDecoder(r.Body).Decode(&in) != nil {
		err = fail(http.StatusBadRequest, "the body is {\"target\": …}")
	}
	if err == nil {
		err = s.Publish(r.Context(), name, in.Target)
	}
	s.write(w, http.StatusOK, map[string]string{"fqdn": s.fqdn(name), "target": in.Target}, err)
}

// Publish makes a held name and its wildcard a CNAME to a Pages project. It stays held: its renewals
// never point it at an address.
func (s *Service) Publish(ctx context.Context, name, target string) error {
	if !targetRE.MatchString(target) {
		return fail(http.StatusBadRequest, "target must be a Cloudflare Pages project, like my-project.pages.dev")
	}
	ctx, cancel := finish(ctx)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	var held bool
	var others int
	if err := s.DB.QueryRow(ctx, `SELECT held, (SELECT count(*) FROM name_targets t JOIN names o ON o.name = t.name
		WHERE o.claimed_from = n.claimed_from AND o.name <> n.name) FROM names n WHERE name = $1`, name).Scan(&held, &others); err != nil {
		return err
	}
	if !held {
		return fail(http.StatusConflict, "%s points at a server's address already", s.fqdn(name))
	}
	var cur, apexID, wildID string
	err := s.DB.QueryRow(ctx, `SELECT target, apex_id, wild_id FROM name_targets WHERE name = $1`, name).Scan(&cur, &apexID, &wildID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if others >= PublishedNamesPerAddress {
			return fail(http.StatusTooManyRequests, "%d names were published from the same address already", others)
		}
	case err != nil:
		return err
	}
	if cur != target {
		// Known here before it is at Cloudflare, without a target until all of it is: what a call that
		// was cut off leaves is finished by the next one, or taken away by the sweep.
		if _, err := s.DB.Exec(ctx, `INSERT INTO name_targets (name, target, apex_id, wild_id) VALUES ($1, '', '', '')
			ON CONFLICT (name) DO UPDATE SET target = ''`, name); err != nil {
			return err
		}
		if apexID, err = s.put(ctx, apexID, Record{Type: "CNAME", Name: s.fqdn(name), Content: target}); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET apex_id = $2 WHERE name = $1`, name, apexID); err != nil {
			return err
		}
		if wildID, err = s.put(ctx, wildID, Record{Type: "CNAME", Name: "*." + s.fqdn(name), Content: target}); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET wild_id = $2, target = $3 WHERE name = $1`, name, wildID, target); err != nil {
			return err
		}
		s.log().Info("names: published", "name", name, "target", target)
	}
	// An installation that asks for this is there: the sweep does not take it for one long gone.
	_, err = s.DB.Exec(ctx, `UPDATE names SET renewed_at = $2 WHERE name = $1`, name, s.now())
	return err
}

// put makes a record what it should be: the one known by id, one of ours that a lost answer left
// behind, or a new one.
func (s *Service) put(ctx context.Context, id string, rec Record) (string, error) {
	if id != "" {
		if err := s.DNS.Update(ctx, id, rec); !errors.Is(err, errNotFound) {
			return id, err
		}
	}
	id, err := s.DNS.Find(ctx, rec.Type, rec.Name)
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, s.DNS.Update(ctx, id, rec)
	}
	return s.DNS.Create(ctx, rec)
}

// finish is a context for work at Cloudflare that is not left half done when the caller hangs up.
func finish(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
}

// unpublish is for a suspended name too: it only takes away.
func (s *Service) unpublish(w http.ResponseWriter, r *http.Request) {
	name, suspended, err := s.holder(r.Context(), r)
	if err == nil {
		ctx, cancel := finish(r.Context())
		defer cancel()
		s.mu.Lock()
		err = s.dropTarget(ctx, name)
		s.mu.Unlock()
	}
	if err == nil && suspended {
		s.log().Info("names: a suspended name was unpublished by its holder", "name", name)
	}
	s.write(w, http.StatusOK, map[string]string{"fqdn": s.fqdn(name)}, err)
}

// dropTarget makes a published name lead nowhere again; one that is not published is no error. The
// caller holds s.mu.
func (s *Service) dropTarget(ctx context.Context, name string) error {
	var apexID, wildID string
	err := s.DB.QueryRow(ctx, `SELECT apex_id, wild_id FROM name_targets WHERE name = $1`, name).Scan(&apexID, &wildID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Without a target from here on: stopped half way, it is not taken for published.
	if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET target = '' WHERE name = $1`, name); err != nil {
		return err
	}
	for host, id := range map[string]string{s.fqdn(name): apexID, "*." + s.fqdn(name): wildID} {
		if id != "" {
			if err := s.DNS.Delete(ctx, id); err != nil {
				return err
			}
		}
		// The one known may be long gone, and another made without an answer.
		if id, err = s.DNS.Find(ctx, "CNAME", host); err != nil {
			return err
		}
		if id != "" {
			if err := s.DNS.Delete(ctx, id); err != nil {
				return err
			}
		}
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM name_targets WHERE name = $1`, name)
	return err
}

// ---- release ----------------------------------------------------------------------------------

func (s *Service) release(w http.ResponseWriter, r *http.Request) {
	name, err := s.authorize(r.Context(), r)
	if err == nil {
		s.mu.Lock()
		err = s.Release(r.Context(), name)
		s.mu.Unlock()
	}
	s.write(w, http.StatusOK, map[string]string{"released": s.fqdn(name)}, err)
}

// Release removes the name's records for good. The caller holds s.mu.
func (s *Service) Release(ctx context.Context, name string) error {
	if err := s.dropRecords(ctx, name); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `UPDATE names SET released_at = $2 WHERE name = $1 AND released_at IS NULL`, name, s.now())
	if err == nil {
		s.log().Info("names: released", "name", name)
	}
	return err
}

// dropRecords removes every record of the name: addresses, target and challenges.
func (s *Service) dropRecords(ctx context.Context, name string) error {
	if err := s.dropTarget(ctx, name); err != nil {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT family, apex_id, wild_id FROM name_addresses WHERE name = $1`, name)
	if err != nil {
		return err
	}
	type fam struct {
		f          int
		apex, wild string
	}
	var fams []fam
	for rows.Next() {
		var f fam
		if err := rows.Scan(&f.f, &f.apex, &f.wild); err != nil {
			rows.Close()
			return err
		}
		fams = append(fams, f)
	}
	rows.Close()
	for _, f := range fams {
		if err := s.DNS.Delete(ctx, f.apex); err != nil {
			return err
		}
		if err := s.DNS.Delete(ctx, f.wild); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `DELETE FROM name_addresses WHERE name = $1 AND family = $2`, name, f.f); err != nil {
			return err
		}
	}
	return s.dropChallenges(ctx, `name = $1`, name)
}

func (s *Service) dropChallenges(ctx context.Context, where string, args ...any) error {
	rows, err := s.DB.Query(ctx, `SELECT id, record_id FROM name_challenges WHERE record_id IS NOT NULL AND `+where, args...)
	if err != nil {
		return err
	}
	type ch struct {
		id  int64
		rec string
	}
	var chs []ch
	for rows.Next() {
		var c ch
		if err := rows.Scan(&c.id, &c.rec); err != nil {
			rows.Close()
			return err
		}
		chs = append(chs, c)
	}
	rows.Close()
	for _, c := range chs {
		if err := s.DNS.Delete(ctx, c.rec); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `UPDATE name_challenges SET record_id = NULL WHERE id = $1`, c.id); err != nil {
			return err
		}
	}
	return nil
}

// ---- acme-dns ---------------------------------------------------------------------------------

type updateRequest struct {
	Subdomain string `json:"subdomain"`
	TXT       string `json:"txt"`
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	var in updateRequest
	name, err := s.authorize(r.Context(), r)
	if err == nil {
		if derr := json.NewDecoder(r.Body).Decode(&in); derr != nil {
			err = fail(http.StatusBadRequest, "the body is {\"subdomain\": …, \"txt\": …}")
		}
	}
	if err == nil {
		err = s.Challenge(r.Context(), name, in)
	}
	s.write(w, http.StatusOK, map[string]string{"txt": in.TXT}, err)
}

// Challenge sets the name's _acme-challenge TXT record. As acme-dns does, the two newest values are
// kept: a certificate for the name and its wildcard asks for two at once.
func (s *Service) Challenge(ctx context.Context, name string, in updateRequest) error {
	if !strings.EqualFold(in.Subdomain, name) {
		return fail(http.StatusBadRequest, "subdomain must be the name, %s", name)
	}
	if !txtRE.MatchString(in.TXT) {
		return fail(http.StatusBadRequest, "txt must be an ACME challenge digest (43 characters)")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var held bool
	if err := s.DB.QueryRow(ctx, `SELECT held FROM names WHERE name = $1`, name).Scan(&held); err != nil {
		return err
	}
	if held {
		return fail(http.StatusConflict, "%s is held without records: it gets a certificate once it has an address", s.fqdn(name))
	}
	now := s.now()
	var recent int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM name_challenges WHERE name = $1 AND created_at > $2`, name, now.Add(-time.Hour)).Scan(&recent); err != nil {
		return err
	}
	if recent >= UpdatesPerNamePerHour {
		return fail(http.StatusTooManyRequests, "too many certificate challenges for %s this hour", s.fqdn(name))
	}
	id, err := s.DNS.Create(ctx, Record{Type: "TXT", Name: "_acme-challenge." + s.fqdn(name), Content: in.TXT})
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO name_challenges (name, value, record_id, created_at) VALUES ($1, $2, $3, $4)`, name, in.TXT, id, now); err != nil {
		_ = s.DNS.Delete(ctx, id)
		return err
	}
	return s.dropChallenges(ctx, `name = $1 AND id NOT IN (SELECT id FROM name_challenges WHERE name = $1 AND record_id IS NOT NULL ORDER BY id DESC LIMIT 2)`, name)
}

// ---- upkeep -----------------------------------------------------------------------------------

// EnsureRest gives every name without records of its own the address of the computer that asks. A name
// that does not exist is remembered as such for half an hour (the zone's SOA), so whoever tried theirs
// before it was published, or claimed, would not reach it for that long afterwards. This answer is
// remembered for a minute, and leads nowhere else.
func (s *Service) EnsureRest(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := "*." + s.Zone
	var id string
	err := s.DB.QueryRow(ctx, `SELECT record_id FROM zone_records WHERE name = $1`, name).Scan(&id)
	if err == nil || !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if id, err = s.put(ctx, "", Record{Type: "A", Name: name, Content: "127.0.0.1"}); err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO zone_records (name, record_id) VALUES ($1, $2)`, name, id)
	return err
}

// Sweep releases names not renewed for 30 days (held ones for a year; what they are published at is
// dropped after 30 days, and comes back when the installation does), drops an address family the server
// no longer renews while it renews the other, and removes challenge records Let's Encrypt has checked.
func (s *Service) Sweep(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var expired []string
	rows, err := s.DB.Query(ctx, `SELECT name FROM names WHERE released_at IS NULL
		AND renewed_at < CASE WHEN held THEN $2::timestamptz ELSE $1::timestamptz END`, now.Add(-ReleaseAfter), now.Add(-ReleaseHeldAfter))
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			expired = append(expired, n)
		}
	}
	rows.Close()
	for _, n := range expired {
		if err := s.Release(ctx, n); err != nil {
			return err
		}
	}
	rows, err = s.DB.Query(ctx, `SELECT t.name FROM name_targets t JOIN names n ON n.name = t.name WHERE n.renewed_at < $1 OR t.target = ''`, now.Add(-ReleaseAfter))
	if err != nil {
		return err
	}
	idle, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range idle {
		if err := s.dropTarget(ctx, n); err != nil {
			return err
		}
	}
	// A family stale while the other is fresh.
	rows, err = s.DB.Query(ctx, `SELECT a.name, a.family, a.apex_id, a.wild_id FROM name_addresses a
		WHERE a.seen_at < $1 AND EXISTS (SELECT 1 FROM name_addresses b WHERE b.name = a.name AND b.family <> a.family AND b.seen_at >= $1)`,
		now.Add(-FamilyStaleAfter))
	if err != nil {
		return err
	}
	type stale struct {
		name       string
		fam        int
		apex, wild string
	}
	var st []stale
	for rows.Next() {
		var x stale
		if err := rows.Scan(&x.name, &x.fam, &x.apex, &x.wild); err == nil {
			st = append(st, x)
		}
	}
	rows.Close()
	for _, x := range st {
		if err := s.DNS.Delete(ctx, x.apex); err != nil {
			return err
		}
		if err := s.DNS.Delete(ctx, x.wild); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `DELETE FROM name_addresses WHERE name = $1 AND family = $2`, x.name, x.fam); err != nil {
			return err
		}
		s.log().Info("names: dropped an address family no longer renewed", "name", x.name, "family", x.fam)
	}
	return s.dropChallenges(ctx, `created_at < $1`, now.Add(-ChallengeTTL))
}

// ---- the project's own hand -------------------------------------------------------------------

// Suspend takes a name's records away and refuses its renewals, after an abuse report.
func (s *Service) Suspend(ctx context.Context, name, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tag, err := s.DB.Exec(ctx, `UPDATE names SET suspended_at = $2, suspended_note = $3 WHERE name = $1`, name, s.now(), note)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no name %s", name)
	}
	return s.dropRecords(ctx, name)
}

// Unsuspend lets the name renew again; its records come back with its next renewal.
func (s *Service) Unsuspend(ctx context.Context, name string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE names SET suspended_at = NULL, suspended_note = '' WHERE name = $1`, name)
	if err == nil && tag.RowsAffected() == 0 {
		err = fmt.Errorf("no name %s", name)
	}
	return err
}

// Entry is a name as the project sees it.
type Entry struct {
	Name, ClaimedFrom, Addresses, Note string
	ClaimedAt, RenewedAt               time.Time
	Released, Suspended, Held          bool
}

// List is every name, newest first.
func (s *Service) List(ctx context.Context) ([]Entry, error) {
	rows, err := s.DB.Query(ctx, `SELECT n.name, n.claimed_from, n.claimed_at, n.renewed_at, n.released_at IS NOT NULL, n.suspended_at IS NOT NULL,
		n.held, n.suspended_note, COALESCE((SELECT string_agg(address, ' ' ORDER BY family) FROM name_addresses a WHERE a.name = n.name),
			(SELECT target FROM name_targets t WHERE t.name = n.name), '')
		FROM names n ORDER BY n.claimed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Name, &e.ClaimedFrom, &e.ClaimedAt, &e.RenewedAt, &e.Released, &e.Suspended, &e.Held, &e.Note, &e.Addresses); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
