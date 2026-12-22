package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// settingRecoveryKitSaved records that an administrator said they saved the recovery kit.
const settingRecoveryKitSaved = "recovery_kit_saved"

// backupOverview is what the Backups settings say at the top: is everything copied off this
// server, when last, and what is covered.
type backupOverview struct {
	Configured bool `json:"configured"`
	// LastOffsite is the newest backup an off-site copy finished for, if any.
	LastOffsite *time.Time `json:"lastOffsite,omitempty"`
	// Waiting are the last two weeks' backups not yet copied off-site (the ones a new destination
	// takes); Failed, those whose copy failed this week since the latest copy that worked.
	Waiting int `json:"waiting"`
	Failed  int `json:"failed"`
	// LogsFailed is how many databases' latest changes did not arrive off-site.
	LogsFailed int `json:"logsFailed"`
	// FailedReason is why: of the newest of those backups, or else of a log.
	FailedReason string `json:"failedReason,omitempty"`
	// What there is to back up, across every project.
	Databases int `json:"databases"`
	Volumes   int `json:"volumes"`
	Buckets   int `json:"buckets"`
	// KitSavedAt is when an administrator said they saved the recovery kit.
	KitSavedAt *time.Time `json:"kitSavedAt,omitempty"`
	// OwnBackupSince is since when a backup of Servera's own database is being made, while one is.
	OwnBackupSince *time.Time `json:"ownBackupSince,omitempty"`
}

type recoveryKitSaved struct {
	At   time.Time `json:"at"`
	User string    `json:"user"`
}

type recoveryKitSavedResponse struct {
	KitSavedAt time.Time `json:"kitSavedAt"`
}

// GET /settings/backups/overview
func (s *Server) getBackupOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var o backupOverview
	t, err := s.backupTarget(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	o.Configured = t != nil
	if err := s.store.db.QueryRow(ctx, `WITH failed AS (SELECT created_at, offsite_detail FROM backups WHERE offsite_status='failed' AND created_at > now() - interval '7 days'
			AND created_at > coalesce((SELECT max(offsite_at) FROM backups WHERE offsite_status='uploaded'), '-infinity')),
		logs AS (SELECT w.updated_at, w.last_error FROM wal_shipping w JOIN deployments d ON d.service_id=w.service_id AND d.environment_id=w.environment_id AND d.status='active'
			WHERE w.last_error <> '' AND $1)
		SELECT
		(SELECT max(offsite_at) FROM backups WHERE offsite_status='uploaded'),
		(SELECT count(*) FROM backups WHERE status='succeeded' AND offsite_status='pending' AND created_at > now() - interval '14 days'),
		(SELECT count(*) FROM failed), (SELECT count(*) FROM logs),
		coalesce((SELECT offsite_detail FROM failed ORDER BY created_at DESC LIMIT 1), (SELECT last_error FROM logs ORDER BY updated_at DESC LIMIT 1), ''),
		(SELECT count(*) FROM services WHERE kind='database' AND deleted_at IS NULL AND standby_of IS NULL),
		(SELECT count(*) FROM volumes v JOIN services sv ON sv.id=v.service_id WHERE v.deleted_at IS NULL AND sv.deleted_at IS NULL AND sv.kind <> 'database'),
		(SELECT count(*) FROM services WHERE kind='bucket' AND deleted_at IS NULL)`, o.Configured).
		Scan(&o.LastOffsite, &o.Waiting, &o.Failed, &o.LogsFailed, &o.FailedReason, &o.Databases, &o.Volumes, &o.Buckets); err != nil {
		s.fail(w, err)
		return
	}
	var kit recoveryKitSaved
	if err := s.store.GetSetting(ctx, settingRecoveryKitSaved, &kit); err == nil {
		o.KitSavedAt = &kit.At
	}
	o.OwnBackupSince = s.ownBackup.Load()
	writeJSON(w, http.StatusOK, o)
}

// POST /settings/recovery-key/saved: the administrator says the recovery kit is kept somewhere
// off this server. Audited; the Backups settings then show when.
func (s *Server) markRecoveryKitSaved(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	p := principal(r.Context())
	kit := recoveryKitSaved{At: time.Now().UTC(), User: p.UserID.String()}
	if err := s.store.SetSetting(r.Context(), settingRecoveryKitSaved, kit); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "settings.recovery_kit.saved", "settings", nil, nil)
	writeJSON(w, http.StatusOK, recoveryKitSavedResponse{KitSavedAt: kit.At})
}

type sftpHostKeyRequest struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty" description:"22 when left out."`
}

// sftpHostKey is a server's host key as the off-site target pins it, with its fingerprint to
// compare with what the provider shows.
type sftpHostKey struct {
	HostKey     string `json:"hostKey"`     // authorized_keys format
	Type        string `json:"type"`        // ssh-ed25519, ecdsa-sha2-nistp256, …
	Fingerprint string `json:"fingerprint"` // SHA256:…, as ssh-keygen -l prints it
}

// errGotHostKey ends the handshake once the server has shown its key: nothing signs in.
var errGotHostKey = errors.New("host key received")

// POST /settings/backup-target/host-key {host, port}: connects to an SFTP server only as far as
// it shows its host key, and returns that key and its fingerprint, so the key can be pinned
// without running ssh-keyscan by hand. The administrator compares the fingerprint before saving
// (trust on first use, as ssh does); the save still proves the target with a write and read.
func (s *Server) fetchSFTPHostKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in sftpHostKeyRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	host := strings.TrimSpace(in.Host)
	if host == "" || strings.ContainsAny(host, " /@") {
		writeError(w, http.StatusUnprocessableEntity, "enter the server's host name")
		return
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		writeError(w, http.StatusUnprocessableEntity, "the port must be between 1 and 65535")
		return
	}
	key, err := hostKeyOf(r.Context(), net.JoinHostPort(host, strconv.Itoa(in.Port)))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "could not read the server's host key: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sftpHostKey{
		HostKey:     strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
		Type:        key.Type(),
		Fingerprint: fingerprint(key),
	})
}

// hostKeyOf starts an SSH handshake with addr and returns the key the server presents.
func hostKeyOf(ctx context.Context, addr string) (ssh.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	var got ssh.PublicKey
	cfg := &ssh.ClientConfig{
		User: "servera-host-key",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			got = key
			return errGotHostKey
		},
		Timeout: 10 * time.Second,
	}
	_, _, _, err = ssh.NewClientConn(conn, addr, cfg)
	if got != nil {
		return got, nil
	}
	if err == nil {
		err = errors.New("the server showed no host key")
	}
	return nil, err
}

// fingerprint is a key's SHA256 fingerprint as ssh-keygen -l prints it.
func fingerprint(key ssh.PublicKey) string {
	sum := sha256.Sum256(key.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}
