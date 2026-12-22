package server

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Where point-in-time recovery can start (ADR 0047): the base backups of a Postgres database that
// are of use now, the earliest moment they reach, and the first one of a database that has none.

// ended is the first moment a base backup can be recovered to: replay has to pass its end.
func (b Backup) ended() time.Time {
	if b.FinishedAt != nil {
		return *b.FinishedAt
	}
	return b.CreatedAt
}

// baseBackups are the base backups a database can be recovered from now, oldest first. Left out are
// those whose WAL is gone (taken before the deployment that turned archiving on again: while it is off
// the archive is deleted; when a deployment ended is no measure, one with a volume is noted early),
// those on a server the database left, and, with nothing kept elsewhere, those of a former cluster
// (ADR 0027), whose WAL is only there.
func (s *Store) baseBackups(ctx context.Context, serviceID, envID uuid.UUID, elsewhere bool) ([]Backup, error) {
	var node *uuid.UUID
	if d, err := s.ActiveDeployment(ctx, serviceID, envID); err == nil {
		node = d.NodeID
	} else if si, err := s.GetInstance(ctx, serviceID, envID); err == nil {
		node = si.NodeID
	}
	rows, err := s.db.Query(ctx, `SELECT `+backupCols+` FROM backups WHERE service_id=$1 AND environment_id=$2 AND kind='base' AND status='succeeded'
		AND created_at > (SELECT CASE WHEN max(d.live_at) IS NULL THEN '-infinity' ELSE coalesce((SELECT min(n.live_at) FROM deployments n
				WHERE n.service_id=$1 AND n.environment_id=$2 AND n.live_at > max(d.live_at)), 'infinity') END FROM deployments d
			WHERE d.service_id=$1 AND d.environment_id=$2 AND strpos(coalesce(d.config->'deploy'->>'startCommand', ''), 'archive_mode=') = 0)
		AND (node_id IS NULL OR $3::uuid IS NULL OR node_id = $3 OR ($4 AND offsite_status = 'uploaded'))
		AND ($4 OR wal_prefix = '' OR wal_prefix = $5)
		ORDER BY coalesce(finished_at, created_at)`, serviceID, envID, node, elsewhere, s.WALPrefix(ctx, serviceID, envID))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Backup, error) { return scanBackup(r) })
}

// windowStart is the earliest moment the base backups reach, their WAL kept for days: the newest
// that ended before the window began, or the first one while the archive is younger than that.
func windowStart(bases []Backup, days int, now time.Time) *time.Time {
	var earliest *time.Time
	for _, b := range bases {
		if end := b.ended(); earliest == nil || !end.After(now.AddDate(0, 0, -days)) {
			earliest = &end
		}
	}
	return earliest
}

// basesUpToNow are the base backups from which any moment up to now can be reached, oldest first: not
// those followed by a gap in the archive.
func (s *Server) basesUpToNow(ctx context.Context, serviceID, envID uuid.UUID) ([]Backup, error) {
	target, _ := s.backupTarget(ctx)
	bases, err := s.store.baseBackups(ctx, serviceID, envID, target != nil)
	if since, ok := s.wholeSince.Load(serviceID.String() + "/" + envID.String()); ok {
		bases = slices.DeleteFunc(bases, func(b Backup) bool { return b.CreatedAt.Before(since.(time.Time)) })
	}
	return bases, err
}

// pitrEarliest is the earliest moment point-in-time recovery reaches; nil when there is none.
func (s *Server) pitrEarliest(ctx context.Context, serviceID, envID uuid.UUID, days int) *time.Time {
	bases, err := s.basesUpToNow(ctx, serviceID, envID)
	if err != nil {
		s.log.Error("point-in-time recovery: read base backups", "service", serviceID, "err", err)
		return nil
	}
	return windowStart(bases, days, time.Now())
}

var errNoBase = errors.New("no backup to start from was made before that moment: choose a later one")

// baseFor is the base backup a recovery to target starts from: the newest that ended before it, of
// the cluster the database ran on then (a rebuilt or rolled-back database has had several).
func (s *Server) baseFor(ctx context.Context, serviceID, envID uuid.UUID, target time.Time) (Backup, error) {
	bases, err := s.basesUpToNow(ctx, serviceID, envID)
	if err != nil {
		return Backup{}, err
	}
	prefix := s.store.walPrefixAt(ctx, serviceID, envID, target)
	for i := len(bases) - 1; i >= 0; i-- {
		if b := bases[i]; !b.ended().After(target) && (prefix == "" || b.WALPrefix == prefix) {
			return b, nil
		}
	}
	return Backup{}, errNoBase
}

// How long a database runs before its first backup, and how long one that failed is let be.
const (
	firstBaseAfter = time.Minute
	firstBaseRetry = 6 * time.Hour
	dailyBase      = 26 * time.Hour
)

// startingRecovery: these backups run one at a time, beside the scheduled ones.
var startingRecovery sync.Mutex

// startRecovery takes the base backup of a Postgres that archives its WAL but has none to recover
// from: a new one, one whose point-in-time recovery was just turned on, one that moved, one whose
// archive lost a part. Otherwise it could go back to no moment before its first night. With scheduled
// backups off, which bring the daily base backup, that comes from here too: the archive is pruned up to it.
func (s *Server) startRecovery(ctx context.Context, d Deployment, scheduled bool) {
	bases, err := s.basesUpToNow(ctx, d.ServiceID, d.EnvironmentID)
	if err != nil || len(bases) > 0 && (scheduled || time.Since(bases[len(bases)-1].ended()) < dailyBase) {
		return
	}
	s.firstBackup(ctx, d.ServiceID, d.EnvironmentID, d.LiveAt, "base", func() bool { return !s.replaying(ctx, d) })
}

var notYetOpen = regexp.MustCompile(`starting up|not (yet )?accepting connections`)

// replaying: a Postgres that was just restored is still on its way to its moment. A base backup would
// fail then, and stand as its last one for hours.
func (s *Server) replaying(ctx context.Context, d Deployment) bool {
	sv, err := s.store.GetService(ctx, d.ServiceID)
	if err != nil {
		return false
	}
	out, _, err := s.pgRun(ctx, &dbTarget{sv: sv, dep: d, engine: "postgres"}, "\\pset tuples_only on\nSELECT pg_is_in_recovery();\n", 10*time.Second)
	return err != nil && notYetOpen.MatchString(err.Error()) || strings.TrimSpace(out) == "t"
}

// firstBackup makes a backup now for a database that point-in-time recovery cannot start without,
// once it has run for a moment and is ready; one that failed is not tried again at once.
func (s *Server) firstBackup(ctx context.Context, serviceID, envID uuid.UUID, liveAt *time.Time, kind string, ready func() bool) {
	if liveAt == nil || time.Since(*liveAt) < firstBaseAfter {
		return
	}
	if s.exists(ctx, `SELECT 1 FROM backups WHERE service_id=$1 AND environment_id=$2 AND kind=$3
		AND (status IN ('pending','running') OR (status='failed' AND created_at > now() - make_interval(secs => $4)))`,
		serviceID, envID, kind, firstBaseRetry.Seconds()) {
		return
	}
	if !startingRecovery.TryLock() {
		return // the next round
	}
	go func() {
		defer startingRecovery.Unlock()
		if !ready() {
			return
		}
		if _, err := s.runBackupKind(ctx, serviceID, envID, kind, "schedule"); err != nil {
			s.log.Warn("the first backup for point-in-time recovery failed", "service", serviceID, "err", err)
		}
	}()
}
