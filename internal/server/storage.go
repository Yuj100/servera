package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Object storage (ADR 0017): a service of kind "bucket" gets, in every environment it is
// deployed to, its own Garage bucket and an access key limited to that bucket.

const (
	bucketTemplate = "bucket"
	storageRegion  = "servera" // s3_region in garage.toml
)

// bucketPurgeDelay is for a bucket whose deletion has no record, from before ADR 0100: its data goes 48
// hours after its keys were revoked. One with a record goes when it can no longer be put back.
// SERVERA_BUCKET_PURGE_SECONDS shortens it in tests.
func bucketPurgeDelay() time.Duration {
	if v, err := strconv.Atoi(os.Getenv("SERVERA_BUCKET_PURGE_SECONDS")); err == nil && v >= 0 {
		return time.Duration(v) * time.Second
	}
	return 48 * time.Hour
}

var errStorageDisabled = errors.New("object storage is not enabled on this installation (SERVERA_STORAGE_ADMIN_TOKEN is not set)")

// ---- Garage admin API -------------------------------------------------------------------------

type garageClient struct {
	url, token string
	http       *http.Client

	layoutMu sync.Mutex
	layoutOK bool
}

type garageKey struct {
	AccessKeyID     string  `json:"accessKeyId"`
	SecretAccessKey *string `json:"secretAccessKey"`
}

type garageBucket struct {
	ID      string `json:"id"`
	Objects int64  `json:"objects"`
	Bytes   int64  `json:"bytes"`
}

// garageError is the storage saying no.
type garageError struct {
	status int
	text   string
}

func (e garageError) Error() string { return e.text }

// notInStorage reports whether the storage does not know the bucket or the key at all.
func notInStorage(err error) bool {
	var e garageError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}

func (g *garageClient) call(ctx context.Context, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	u := strings.TrimSuffix(g.url, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("object storage unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return garageError{resp.StatusCode, fmt.Sprintf("object storage: %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// ensureLayout gives a fresh Garage node its storage role once: a new cluster has no layout
// and refuses every write until one is applied.
func (g *garageClient) ensureLayout(ctx context.Context) error {
	g.layoutMu.Lock()
	defer g.layoutMu.Unlock()
	if g.layoutOK {
		return nil
	}
	var st struct {
		LayoutVersion int64 `json:"layoutVersion"`
		Nodes         []struct {
			ID            string `json:"id"`
			DataPartition *struct {
				Total int64 `json:"total"`
			} `json:"dataPartition"`
		} `json:"nodes"`
	}
	if err := g.call(ctx, http.MethodGet, "/v2/GetClusterStatus", nil, nil, &st); err != nil {
		return err
	}
	if st.LayoutVersion > 0 {
		g.layoutOK = true
		return nil
	}
	if len(st.Nodes) == 0 {
		return errors.New("object storage has no server yet")
	}
	n := st.Nodes[0]
	capacity := int64(1 << 40) // a weight between nodes; the data partition size when known
	if n.DataPartition != nil && n.DataPartition.Total > 0 {
		capacity = n.DataPartition.Total
	}
	roles := map[string]any{"roles": []map[string]any{{"id": n.ID, "zone": "servera", "capacity": capacity, "tags": []string{}}}}
	if err := g.call(ctx, http.MethodPost, "/v2/UpdateClusterLayout", nil, roles, nil); err != nil {
		return err
	}
	if err := g.call(ctx, http.MethodPost, "/v2/ApplyClusterLayout", nil, map[string]int64{"version": st.LayoutVersion + 1}, nil); err != nil {
		return err
	}
	g.layoutOK = true
	return nil
}

// newLayout looks again whether the storage has its role: its disk may be another one now.
func (g *garageClient) newLayout(ctx context.Context) error {
	g.layoutMu.Lock()
	g.layoutOK = false
	g.layoutMu.Unlock()
	return g.ensureLayout(ctx)
}

func (g *garageClient) createBucket(ctx context.Context, name string) (string, error) {
	var b garageBucket
	err := g.call(ctx, http.MethodPost, "/v2/CreateBucket", nil, map[string]string{"globalAlias": name}, &b)
	return b.ID, err
}

func (g *garageClient) createKey(ctx context.Context, name string) (garageKey, error) {
	var k garageKey
	if err := g.call(ctx, http.MethodPost, "/v2/CreateKey", nil, map[string]any{"name": name, "neverExpires": true}, &k); err != nil {
		return k, err
	}
	if k.SecretAccessKey == nil || *k.SecretAccessKey == "" {
		return k, errors.New("object storage returned a key without its secret")
	}
	return k, nil
}

func (g *garageClient) allow(ctx context.Context, bucketID, keyID string) error {
	return g.call(ctx, http.MethodPost, "/v2/AllowBucketKey", nil, map[string]any{
		"bucketId": bucketID, "accessKeyId": keyID,
		"permissions": map[string]bool{"read": true, "write": true, "owner": true},
	}, nil)
}

func (g *garageClient) deleteKey(ctx context.Context, keyID string) error {
	err := g.call(ctx, http.MethodPost, "/v2/DeleteKey", url.Values{"id": {keyID}}, nil, nil)
	if notInStorage(err) {
		return nil // already gone
	}
	return err
}

func (g *garageClient) bucketInfo(ctx context.Context, id string) (garageBucket, error) {
	var b garageBucket
	err := g.call(ctx, http.MethodGet, "/v2/GetBucketInfo", url.Values{"id": {id}}, nil, &b)
	return b, err
}

// buckets are the ids of all buckets the storage has.
func (g *garageClient) buckets(ctx context.Context) (map[string]bool, error) {
	var list []garageBucket
	if err := g.call(ctx, http.MethodGet, "/v2/ListBuckets", nil, nil, &list); err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, b := range list {
		out[b.ID] = true
	}
	return out, nil
}

func (g *garageClient) deleteBucket(ctx context.Context, id string) error {
	_ = g.call(ctx, http.MethodPost, "/v2/CleanupIncompleteUploads", nil, map[string]any{"bucketId": id, "olderThanSecs": 0}, nil)
	err := g.call(ctx, http.MethodPost, "/v2/DeleteBucket", url.Values{"id": {id}}, nil, nil)
	if notInStorage(err) {
		return nil
	}
	return err
}

// ---- store ------------------------------------------------------------------------------------

// BucketInstance is one environment's bucket of a bucket service.
type BucketInstance struct {
	ServiceID      uuid.UUID
	EnvironmentID  uuid.UUID
	BucketName     string
	GarageBucketID string
	AccessKeyID    string
	Secret         string
	CreatedAt      time.Time
}

func bucketAAD(serviceID, envID uuid.UUID) []byte {
	return append(append([]byte{}, serviceID[:]...), envID[:]...)
}

const bucketCols = `service_id, environment_id, bucket_name, garage_bucket_id, access_key_id, secret_enc, created_at`

func (s *Store) scanBucket(r pgx.Row) (BucketInstance, error) {
	var b BucketInstance
	var enc []byte
	if err := r.Scan(&b.ServiceID, &b.EnvironmentID, &b.BucketName, &b.GarageBucketID, &b.AccessKeyID, &enc, &b.CreatedAt); err != nil {
		return b, mapErr(err)
	}
	pt, err := s.box.Open(enc, bucketAAD(b.ServiceID, b.EnvironmentID))
	if err != nil {
		return b, err
	}
	b.Secret = string(pt)
	return b, nil
}

func (s *Store) GetBucketInstance(ctx context.Context, serviceID, envID uuid.UUID) (BucketInstance, error) {
	return s.scanBucket(s.db.QueryRow(ctx, `SELECT `+bucketCols+` FROM bucket_instances
		WHERE service_id=$1 AND environment_id=$2 AND revoked_at IS NULL`, serviceID, envID))
}

// EnvironmentBuckets returns the live bucket instances of an environment by service.
func (s *Store) EnvironmentBuckets(ctx context.Context, envID uuid.UUID) (map[uuid.UUID]BucketInstance, error) {
	rows, err := s.db.Query(ctx, `SELECT `+bucketCols+` FROM bucket_instances WHERE environment_id=$1 AND revoked_at IS NULL`, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]BucketInstance{}
	for rows.Next() {
		b, err := s.scanBucket(rows)
		if err != nil {
			return nil, err
		}
		out[b.ServiceID] = b
	}
	return out, rows.Err()
}

func (s *Store) CreateBucketInstance(ctx context.Context, b BucketInstance) error {
	_, err := s.db.Exec(ctx, `INSERT INTO bucket_instances (service_id, environment_id, bucket_name, garage_bucket_id, access_key_id, secret_enc)
		VALUES ($1,$2,$3,$4,$5,$6)`, b.ServiceID, b.EnvironmentID, b.BucketName, b.GarageBucketID, b.AccessKeyID,
		s.box.Seal([]byte(b.Secret), bucketAAD(b.ServiceID, b.EnvironmentID)))
	return err
}

func (s *Store) SetBucketKey(ctx context.Context, serviceID, envID uuid.UUID, keyID, secret string) error {
	_, err := s.db.Exec(ctx, `UPDATE bucket_instances SET access_key_id=$3, secret_enc=$4, revoked_at=NULL WHERE service_id=$1 AND environment_id=$2`,
		serviceID, envID, keyID, s.box.Seal([]byte(secret), bucketAAD(serviceID, envID)))
	return err
}

// ---- provisioning -----------------------------------------------------------------------------

func (s *Server) storageEnabled() bool { return s.cfg.StorageAdminToken != "" }

// storageHost is the public S3 endpoint's host name.
func (s *Server) storageHost() string { return "s3." + s.baseDomain() }

// storageInside: apps reach their buckets at the edge inside their own networks (EdgeAliases), over
// plain HTTP. While the installation is private the name leads nowhere else; published at the free name
// it is the same name, so that goes on until it opens at Cloudflare and the apps are deployed again.
func (s *Server) storageInside() bool {
	if s.private() {
		return true
	}
	if d := s.doorNow.Load(); d != nil && d.Inside {
		return d.Switched == nil
	}
	if d := s.doorNow.Load(); !s.freeDoor() || !d.Redeploy || d.Switched != nil {
		return false
	}
	h, ok := s.tunnelHostStatus(s.storageHost())
	return !ok || !h.Routed
}

// storageEndpoint is the S3 endpoint apps use, through the edge.
func (s *Server) storageEndpoint() string {
	if s.cfg.StoragePublicURL != "" {
		return strings.TrimSuffix(s.cfg.StoragePublicURL, "/")
	}
	scheme := "https"
	if s.storageInside() || s.outsideTLS(s.storageHost()) == "none" {
		scheme = "http"
	}
	return scheme + "://" + s.storageHost()
}

// storagePrivateEndpoint is the S3 endpoint inside the environments' networks (ADR 0127).
const storagePrivateEndpoint = "http://" + protocol.StoragePrivateHost

// usesStorageName says whether a service was given the buckets' private address, which only a server
// whose agent knows the name serves.
func usesStorageName(env map[string]string) bool {
	for _, v := range env {
		if strings.Contains(v, protocol.StoragePrivateHost) {
			return true
		}
	}
	return false
}

var bucketNameRe = regexp.MustCompile(`[^a-z0-9-]+`)

// newBucketName is a valid, unique S3 bucket name: the service slug and a random suffix.
func newBucketName(slug string) string {
	base := strings.Trim(bucketNameRe.ReplaceAllString(strings.ToLower(slug), "-"), "-")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "-")
	}
	if len(base) < 3 {
		base = "bucket"
	}
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return base + "-" + string(b)
}

// ensureBucket returns the environment's bucket of a bucket service, creating the bucket and
// its key on first use.
func (s *Server) ensureBucket(ctx context.Context, sv Service, envID uuid.UUID) (BucketInstance, bool, error) {
	if b, err := s.store.GetBucketInstance(ctx, sv.ID, envID); err == nil {
		return b, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return b, false, err
	}
	if !s.storageEnabled() {
		return BucketInstance{}, false, errStorageDisabled
	}
	if err := s.garage.ensureLayout(ctx); err != nil {
		return BucketInstance{}, false, err
	}
	name := newBucketName(sv.Slug)
	id, err := s.garage.createBucket(ctx, name)
	if err != nil {
		return BucketInstance{}, false, err
	}
	key, err := s.garage.createKey(ctx, "servera "+name)
	if err != nil {
		_ = s.garage.deleteBucket(ctx, id)
		return BucketInstance{}, false, err
	}
	if err := s.garage.allow(ctx, id, key.AccessKeyID); err != nil {
		_ = s.garage.deleteKey(ctx, key.AccessKeyID)
		_ = s.garage.deleteBucket(ctx, id)
		return BucketInstance{}, false, err
	}
	b := BucketInstance{ServiceID: sv.ID, EnvironmentID: envID, BucketName: name, GarageBucketID: id,
		AccessKeyID: key.AccessKeyID, Secret: *key.SecretAccessKey}
	if err := s.store.CreateBucketInstance(ctx, b); err != nil {
		_ = s.garage.deleteKey(ctx, key.AccessKeyID)
		_ = s.garage.deleteBucket(ctx, id)
		return BucketInstance{}, false, err
	}
	return b, true, nil
}

// bucketVariables are the provided variables of a bucket service, named like Railway's.
func (s *Server) bucketVariables(b BucketInstance) map[string]string {
	return map[string]string{
		"BUCKET":              b.BucketName,
		"ACCESS_KEY_ID":       b.AccessKeyID,
		"SECRET_ACCESS_KEY":   b.Secret,
		"REGION":              storageRegion,
		"ENDPOINT":            s.storageEndpoint(),
		"PRIVATE_ENDPOINT":    storagePrivateEndpoint,
		"SERVERA_BUCKET_NAME": b.BucketName,
		"RAILWAY_BUCKET_NAME": b.BucketName,
	}
}

// deployBucket is a bucket service's whole deployment: the bucket exists, nothing runs. One that the
// storage lost with its disk is created again, empty and with a new key.
func (d *deployer) deployBucket(ctx context.Context, dep Deployment, sv Service) {
	b, created, err := d.srv.ensureBucket(ctx, sv, dep.EnvironmentID)
	again := false
	if err == nil && !created {
		b, again, err = d.srv.reprovisionBucket(ctx, b)
	}
	if err != nil {
		// The answer itself is for the log; the map, the list and the bucket's page show the reason.
		d.logf(dep.ID, "deploy", "%s", err)
		d.fail(dep, errors.New(upperFirst(storageReason(err.Error()))))
		return
	}
	switch {
	case created:
		d.logf(dep.ID, "deploy", "Created bucket %s", b.BucketName)
	case again:
		d.logf(dep.ID, "deploy", "The storage no longer had bucket %s: created it again, empty", b.BucketName)
		d.srv.redeployReferencing(ctx, sv, dep.EnvironmentID, "bucket-recreated")
	default:
		d.logf(dep.ID, "deploy", "Bucket %s is ready", b.BucketName)
	}
	if err := d.srv.applyBucketCORS(ctx, b, dep.Config); err != nil {
		d.fail(dep, fmt.Errorf("set the bucket's CORS rule: %w", err))
		return
	}
	if c := dep.Config.Bucket; c != nil && c.CORS {
		d.logf(dep.ID, "deploy", "Browsers on any site may use it with presigned URLs (CORS)")
	}
	if err := d.srv.store.ActivateDeployment(ctx, dep); err != nil {
		d.fail(dep, err)
		return
	}
	d.srv.reportStatus(dep, "success", "Bucket "+b.BucketName)
	d.srv.emitDeployment(dep, EventDeploymentSucceeded, "Bucket "+b.BucketName+" is ready")
}

// ---- deletion ---------------------------------------------------------------------------------

// reconcileBuckets revokes the keys of buckets whose service, environment or project was
// deleted, and removes their data once they can no longer be put back.
func (s *Server) reconcileBuckets(ctx context.Context) {
	if !s.storageEnabled() {
		return
	}
	rows, err := s.store.db.Query(ctx, `SELECT bi.service_id, bi.environment_id, bi.access_key_id FROM bucket_instances bi
		JOIN services sv ON sv.id=bi.service_id JOIN environments e ON e.id=bi.environment_id JOIN projects p ON p.id=sv.project_id
		WHERE bi.revoked_at IS NULL AND (sv.deleted_at IS NOT NULL OR e.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL)`)
	if err != nil {
		s.log.Error("buckets: list deleted", "err", err)
		return
	}
	type rev struct {
		svc, env uuid.UUID
		key      string
	}
	revoke, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rev, error) {
		var x rev
		return x, r.Scan(&x.svc, &x.env, &x.key)
	})
	if err != nil {
		s.log.Error("buckets: list deleted", "err", err)
		return
	}
	for _, x := range revoke {
		if err := s.garage.deleteKey(ctx, x.key); err != nil {
			s.log.Warn("buckets: revoke key", "err", err)
			continue
		}
		_, _ = s.store.db.Exec(ctx, `UPDATE bucket_instances SET revoked_at=now() WHERE service_id=$1 AND environment_id=$2`, x.svc, x.env)
	}

	if err := s.reviveBuckets(ctx); err != nil { // what was put back while the storage was away
		s.log.Warn("buckets: keys of restored buckets", "err", err)
	}
	if _, err := s.store.ExpireDeletions(ctx); err != nil {
		s.log.Warn("buckets: expired deletions", "err", err)
	}
	// Only a bucket that is still deleted is emptied, and one that can be put back (ADR 0100) waits.
	rows, err = s.store.db.Query(ctx, `SELECT bi.bucket_name, bi.garage_bucket_id FROM bucket_instances bi
		JOIN services sv ON sv.id=bi.service_id JOIN environments e ON e.id=bi.environment_id JOIN projects p ON p.id=sv.project_id
		LEFT JOIN LATERAL (SELECT bool_or(x.gone_at IS NULL) AS kept, count(*) > 0 AS recorded FROM deletions x
			WHERE x.id IN (sv.deletion_id, e.deletion_id, p.deletion_id)) d ON true
		WHERE bi.revoked_at IS NOT NULL AND (sv.deleted_at IS NOT NULL OR e.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL)
		AND CASE WHEN d.recorded THEN NOT d.kept ELSE bi.revoked_at <= now()-make_interval(secs => $1) END`, bucketPurgeDelay().Seconds())
	if err != nil {
		s.log.Error("buckets: list purgeable", "err", err)
		return
	}
	type purge struct{ name, id string }
	purges, _ := pgx.CollectRows(rows, func(r pgx.CollectableRow) (purge, error) {
		var p purge
		return p, r.Scan(&p.name, &p.id)
	})
	for _, p := range purges {
		if err := s.purgeBucket(ctx, p.name, p.id); err != nil {
			s.log.Warn("buckets: purge", "bucket", p.name, "err", err)
			continue
		}
		_, _ = s.store.db.Exec(ctx, `DELETE FROM bucket_instances WHERE bucket_name=$1`, p.name)
		s.log.Info("buckets: removed deleted bucket", "bucket", p.name)
	}
}

// reviveBuckets gives new keys to buckets that were put back: deleting them revoked the old ones.
func (s *Server) reviveBuckets(ctx context.Context) error {
	if !s.storageEnabled() {
		return nil
	}
	rows, err := s.store.db.Query(ctx, `SELECT bi.service_id, bi.environment_id, bi.bucket_name, bi.garage_bucket_id FROM bucket_instances bi
		JOIN services sv ON sv.id=bi.service_id JOIN environments e ON e.id=bi.environment_id JOIN projects p ON p.id=sv.project_id
		WHERE bi.revoked_at IS NOT NULL AND sv.deleted_at IS NULL AND e.deleted_at IS NULL AND p.deleted_at IS NULL`)
	if err != nil {
		return err
	}
	type revoked struct {
		service, env uuid.UUID
		name, id     string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (revoked, error) {
		var b revoked
		return b, r.Scan(&b.service, &b.env, &b.name, &b.id)
	})
	if err != nil {
		return err
	}
	for _, b := range list {
		key, err := s.garage.createKey(ctx, "servera "+b.name)
		if err != nil {
			return err
		}
		if err := s.garage.allow(ctx, b.id, key.AccessKeyID); err != nil {
			_ = s.garage.deleteKey(ctx, key.AccessKeyID)
			return err
		}
		if err := s.store.SetBucketKey(ctx, b.service, b.env, key.AccessKeyID, *key.SecretAccessKey); err != nil {
			_ = s.garage.deleteKey(ctx, key.AccessKeyID)
			return err
		}
	}
	return nil
}

// purgeBucket empties and deletes a bucket with a temporary key (its own key is gone).
func (s *Server) purgeBucket(ctx context.Context, name, id string) error {
	key, err := s.garage.createKey(ctx, "servera purge "+name)
	if err != nil {
		return err
	}
	defer func() { _ = s.garage.deleteKey(context.Background(), key.AccessKeyID) }()
	if err := s.garage.allow(ctx, id, key.AccessKeyID); err != nil {
		return err
	}
	mc, err := minio.New(s.cfg.StorageS3Addr, &minio.Options{
		Creds: credentials.NewStaticV4(key.AccessKeyID, *key.SecretAccessKey, ""), Region: storageRegion,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return err
	}
	// Garage has no object versioning: a plain listing covers every object.
	var listErr error
	objects := make(chan minio.ObjectInfo)
	go func() {
		defer close(objects)
		for o := range mc.ListObjects(ctx, name, minio.ListObjectsOptions{Recursive: true}) {
			if o.Err != nil {
				listErr = o.Err
				return
			}
			objects <- o
		}
	}()
	for e := range mc.RemoveObjects(ctx, name, objects, minio.RemoveObjectsOptions{}) {
		if e.Err != nil {
			return e.Err
		}
	}
	if listErr != nil {
		return listErr
	}
	return s.garage.deleteBucket(ctx, id)
}

// checkBuckets asks the storage which buckets it has: one it does not have is down, and while it does not
// answer nobody can say how any of them is (instanceStates).
func (s *Server) checkBuckets(ctx context.Context) {
	if !s.storageEnabled() {
		return
	}
	// Before the storage is asked: one that is created meanwhile is not taken for lost.
	rows, err := s.store.db.Query(ctx, `SELECT garage_bucket_id FROM bucket_instances WHERE revoked_at IS NULL`)
	if err != nil {
		return
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	ask, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var has map[string]bool
	if len(known) > 0 {
		has, err = s.garage.buckets(ask)
		// A storage on a new disk refuses everything until it has its role: then it says what it lost.
		if no := (garageError{}); errors.As(err, &no) && s.garage.newLayout(ask) == nil {
			has, err = s.garage.buckets(ask)
		}
	}
	if ctx.Err() != nil {
		return
	}
	pm := s.platform
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if no := (garageError{}); errors.As(err, &no) && no.status < http.StatusInternalServerError {
		pm.storageAway = time.Time{} // it refuses, and that is an answer: what is in the buckets is still served
		return
	}
	if err != nil {
		if pm.storageAway.IsZero() {
			s.log.Warn("buckets: the storage does not answer", "err", err)
			pm.storageAway = time.Now()
		}
		return
	}
	pm.storageAway, pm.bucketsGone = time.Time{}, map[string]bool{}
	for _, id := range known {
		if !has[id] {
			pm.bucketsGone[id] = true
		}
	}
}

// bucketTrouble says whether the storage has not answered for lostAfter, and which buckets it lost.
func (s *Server) bucketTrouble() (away bool, gone map[string]bool) {
	if s.platform == nil {
		return false, nil
	}
	s.platform.mu.Lock()
	defer s.platform.mu.Unlock()
	since := s.platform.storageAway
	return !since.IsZero() && time.Since(since) >= lostAfter, s.platform.bucketsGone
}

func (s *Server) runBucketJanitor(ctx context.Context) {
	s.reconcileBuckets(ctx) // catch up on what happened while the control plane was down
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.reconcileBuckets(ctx)
		}
	}
}

// ---- API ----------------------------------------------------------------------------------------

type bucketInfo struct {
	Bucket          string            `json:"bucket"`
	Endpoint        string            `json:"endpoint"`
	PrivateEndpoint string            `json:"privateEndpoint" description:"The endpoint for the installation's own services: it leads there only inside their private networks (ADR 0127)."`
	Region          string            `json:"region"`
	URLStyle        string            `json:"urlStyle" enum:"path"`
	CreatedAt       time.Time         `json:"createdAt"`
	AccessKeyID     *string           `json:"accessKeyId,omitempty" description:"Available to project members and admins."`
	SecretAccessKey *string           `json:"secretAccessKey,omitempty" description:"Available to project members and admins."`
	Gone            bool              `json:"gone,omitempty" description:"The storage no longer has it, as after its disk was lost. Restoring its copy, or deploying it, creates it again."`
	Objects         *int64            `json:"objects,omitempty"`
	SizeBytes       *int64            `json:"sizeBytes,omitempty"`
	Backup          *bucketBackupInfo `json:"backup,omitempty" description:"The off-site copy and the last restore from it."`
	CORS            *bool             `json:"cors,omitempty" description:"Whether browsers on any site may use the bucket (ADR 0080); absent when it has a CORS rule that was not set here."`
}

type resetBucketCredentialsResponse struct {
	AccessKeyID     string   `json:"accessKeyId"`
	SecretAccessKey string   `json:"secretAccessKey"`
	Redeployed      []string `json:"redeployed"`
}

// GET /services/{id}/bucket?environment=  credentials (members) and usage.
func (s *Server) getBucket(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if sv.Kind != "bucket" {
		writeError(w, http.StatusUnprocessableEntity, "this service is not a bucket")
		return
	}
	b, err := s.store.GetBucketInstance(r.Context(), sv.ID, env.ID)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "the bucket is not created in this environment yet: deploy it")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	out := bucketInfo{
		Bucket: b.BucketName, Endpoint: s.storageEndpoint(), PrivateEndpoint: storagePrivateEndpoint, Region: storageRegion,
		URLStyle: "path", CreatedAt: b.CreatedAt,
	}
	if s.authorizeProject(r, sv.ProjectID, "member") == nil {
		out.AccessKeyID, out.SecretAccessKey = &b.AccessKeyID, &b.Secret
	}
	// A storage that hangs does not hold up what is known without it.
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	info, err := s.garage.bucketInfo(ctx, b.GarageBucketID)
	if err == nil {
		out.Objects, out.SizeBytes = &info.Objects, &info.Bytes
	}
	out.Gone = notInStorage(err)
	if out.Backup = s.store.bucketBackupStatus(r.Context(), sv.ID, env.ID); out.Backup != nil {
		t, _ := s.backupTarget(r.Context())
		out.Backup.Offsite = t != nil
	}
	if inst, err := s.store.GetInstance(r.Context(), sv.ID, env.ID); err == nil {
		out.CORS = s.browsersMayUse(ctx, b, inst.Config)
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /services/{id}/bucket/credentials?environment=  issues a new key, revokes the old one
// and redeploys the services that reference the bucket.
func (s *Server) resetBucketCredentials(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if sv.Kind != "bucket" {
		writeError(w, http.StatusUnprocessableEntity, "this service is not a bucket")
		return
	}
	b, err := s.store.GetBucketInstance(r.Context(), sv.ID, env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	key, err := s.garage.createKey(r.Context(), "servera "+b.BucketName)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.garage.allow(r.Context(), b.GarageBucketID, key.AccessKeyID); err != nil {
		_ = s.garage.deleteKey(r.Context(), key.AccessKeyID)
		s.fail(w, err)
		return
	}
	if err := s.store.SetBucketKey(r.Context(), sv.ID, env.ID, key.AccessKeyID, *key.SecretAccessKey); err != nil {
		_ = s.garage.deleteKey(r.Context(), key.AccessKeyID)
		s.fail(w, err)
		return
	}
	if err := s.garage.deleteKey(r.Context(), b.AccessKeyID); err != nil {
		s.log.Warn("buckets: revoke old key", "err", err)
	}
	redeployed := s.redeployReferencing(r.Context(), sv, env.ID, "bucket-credentials")
	s.audit(r, &sv.ProjectID, "bucket.credentials.reset", "service", &sv.ID, map[string]any{"environment": env.ID, "redeployed": redeployed})
	writeJSON(w, http.StatusOK, resetBucketCredentialsResponse{
		AccessKeyID: key.AccessKeyID, SecretAccessKey: *key.SecretAccessKey, Redeployed: redeployed,
	})
}

// redeployReferencing redeploys the active services whose variables reference sv.
func (s *Server) redeployReferencing(ctx context.Context, sv Service, envID uuid.UUID, trigger string) []string {
	vars, err := s.store.ListVariables(ctx, envID, nil, true)
	if err != nil {
		return nil
	}
	svcs, _ := s.store.ListServices(ctx, sv.ProjectID)
	refRe := regexp.MustCompile(`(?i)\$\{\{\s*["']?\s*(` + regexp.QuoteMeta(sv.Slug) + `|` + regexp.QuoteMeta(sv.Name) + `)\s*["']?\s*\.`)
	dependents := map[uuid.UUID]bool{}
	for _, v := range vars {
		if !refRe.MatchString(v.Value) {
			continue
		}
		if v.ServiceID != nil {
			dependents[*v.ServiceID] = true
			continue
		}
		for _, o := range svcs { // a shared variable reaches every service
			dependents[o.ID] = true
		}
	}
	var out []string
	for _, o := range svcs {
		if o.ID == sv.ID || !dependents[o.ID] {
			continue
		}
		if err := s.redeployActive(ctx, o.ID, envID, trigger); err == nil {
			out = append(out, o.Name)
		}
	}
	return out
}

// bucketConfig is a bucket service's configuration: no source, nothing to build or run.
func bucketConfig() model.ServiceConfig { return model.ServiceConfig{} }
