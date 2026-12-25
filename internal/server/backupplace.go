package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/offsite"
)

// Where the copies made so far are. A copy counts only where Servera can read it back from: once
// another storage is set, what went to the old one is not there, and nothing may say that it is.

// settingBackupPlace names that storage, without its secrets. It outlives removing the storage, so
// that setting the same one again finds its copies.
const settingBackupPlace = "backup_place"

// inPlace runs write in one transaction with whether the copies are still kept at place, and holds
// off a change of the storage until it is done: a copy under way while the storage changes went to
// the old one, and is no copy any more.
func (s *Store) inPlace(ctx context.Context, place string, write func(tx pgx.Tx, still bool) error) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		// None is noted by an installation that has not saved its storage since it could be.
		err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1 FOR SHARE`, settingBackupPlace).Scan(&raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return write(tx, true)
		} else if err != nil {
			return err
		}
		var now string
		if err := json.Unmarshal(raw, &now); err != nil {
			return err
		}
		return write(tx, now == place)
	})
}

// startPlace is called once a target is saved; before is the one it replaces. What is not there yet
// is copied by the retry loop, two weeks back.
func (s *Server) startPlace(ctx context.Context, t offsite.Target, before *offsite.Target) error {
	var last string
	if err := s.store.GetSetting(ctx, settingBackupPlace, &last); err != nil && before != nil {
		last = before.Place() // saved by a version that did not remember it
	}
	place := t.Place()
	return s.store.tx(ctx, func(tx pgx.Tx) error {
		// The place first: what is written for the old one waits for it, and is not written then.
		raw, err := json.Marshal(place)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2) ON CONFLICT (key) DO UPDATE SET value=excluded.value, updated_at=now()`, settingBackupPlace, raw); err != nil {
			return err
		}
		if last != "" && last != place {
			if err := s.forgetCopies(ctx, tx, last); err != nil {
				return err
			}
		}
		for _, sql := range []string{
			// Back at a storage that was left: what it still has counts again.
			`UPDATE backups b SET offsite_status='uploaded', offsite_key=l.key, offsite_at=l.left_at FROM left_copies l WHERE l.place=$1 AND l.backup_id=b.id AND b.status='succeeded'`,
			`DELETE FROM left_copies l USING backups b WHERE l.place=$1 AND l.backup_id=b.id`,
			// A log file that is still here is copied again, over what is there.
			`DELETE FROM left_copies l USING binlog_files f WHERE l.place=$1 AND l.key=` + binlogKeySQL,
		} {
			if _, err := tx.Exec(ctx, sql, place); err != nil {
				return err
			}
		}
		if err := s.ownCopiesAgain(ctx, tx, place); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE backups SET offsite_status='pending' WHERE status='succeeded' AND offsite_status='none' AND created_at > now() - interval '14 days'`)
		return err
	})
}

// forgetCopies says of everything that was copied to a place that it is on its own server only. The
// files stay where they are; which they were is kept, to delete them if that storage is set again.
func (s *Server) forgetCopies(ctx context.Context, tx pgx.Tx, place string) error {
	var ownKeys []string
	if err := s.changeOwnBackupsIn(ctx, tx, func(own []controlPlaneBackup) []controlPlaneBackup {
		for i := range own {
			if own[i].Offsite == "failed" {
				own[i].Error = "" // it was the copy's
			} else if own[i].OffsiteKey != "" {
				ownKeys = append(ownKeys, own[i].OffsiteKey)
			}
			own[i].Offsite, own[i].OffsiteKey = "none", ""
		}
		return own
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO left_copies (place, key, backup_id, left_at)
		SELECT $1, offsite_key, id, coalesce(offsite_at, now()) FROM backups WHERE offsite_status='uploaded' AND offsite_key <> ''
		UNION ALL SELECT $1, offsite_key, NULL, now() FROM binlog_files WHERE offsite_status='uploaded' AND offsite_key <> ''
		UNION ALL SELECT $1, unnest($2::text[]), NULL, now() ON CONFLICT DO NOTHING`, place, ownKeys); err != nil {
		return err
	}
	for _, sql := range []string{
		`UPDATE backups SET offsite_status='none', offsite_key='', offsite_detail='', offsite_at=NULL WHERE offsite_status <> 'none'`,
		`UPDATE binlog_files SET offsite_status='', offsite_key='' WHERE offsite_key <> ''`,
		`UPDATE wal_shipping SET last_shipped='', last_shipped_at=NULL, last_error=''`,
		`UPDATE bucket_instances SET mirrored_at=NULL, mirror_error='', mirror_objects=0`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// ownCopiesAgain counts the copies of Servera's own backups that a storage still has.
func (s *Server) ownCopiesAgain(ctx context.Context, tx pgx.Tx, place string) error {
	rows, err := tx.Query(ctx, `DELETE FROM left_copies WHERE place=$1 AND key IN (SELECT b->>'location' || '.age' FROM settings, jsonb_array_elements(value) b WHERE settings.key=$2) RETURNING key`,
		place, settingControlPlaneBackups)
	if err != nil {
		return err
	}
	there, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(there) == 0 {
		return err
	}
	return s.changeOwnBackupsIn(ctx, tx, func(own []controlPlaneBackup) []controlPlaneBackup {
		for i := range own {
			if key := own[i].Location + ".age"; slices.Contains(there, key) {
				own[i].Offsite, own[i].OffsiteKey = "uploaded", key
			}
		}
		return own
	})
}

// leaveCopy notes a copy whose backup goes while its storage is not set.
func (s *Server) leaveCopy(ctx context.Context, key string) error {
	var place string
	if err := s.store.GetSetting(ctx, settingBackupPlace, &place); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	_, err := s.store.db.Exec(ctx, `INSERT INTO left_copies (place, key) VALUES ($1,$2) ON CONFLICT DO NOTHING`, place, key)
	return err
}

// leftCopies are the copies at a place whose backup or log file is gone. One of what is still here is
// not among them: it is that one's copy.
func (s *Server) leftCopies(ctx context.Context, place string) ([]string, error) {
	rows, err := s.store.db.Query(ctx, `SELECT key FROM left_copies l WHERE place=$1
		AND NOT EXISTS (SELECT 1 FROM backups b WHERE b.id=l.backup_id OR b.offsite_key=l.key)
		AND NOT EXISTS (SELECT 1 FROM binlog_files f WHERE l.key=`+binlogKeySQL+`) ORDER BY key LIMIT 500`, place)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// pruneLeftCopies deletes from the storage that is set the copies of what went while it was not.
func (s *Server) pruneLeftCopies(ctx context.Context, target offsite.Target) {
	place := target.Place()
	left, err := s.leftCopies(ctx, place)
	if err != nil {
		s.log.Error("prune copies left elsewhere", "err", err)
	}
	if len(left) == 0 {
		return
	}
	st, err := offsite.Open(ctx, target)
	if err != nil {
		return // the storage's own trouble is said where it is set
	}
	defer st.Close()
	for _, key := range left {
		if err := st.Delete(ctx, key); err != nil {
			s.log.Warn("a copy left elsewhere could not be deleted", "key", key, "err", err)
			return
		}
		_, _ = s.store.db.Exec(ctx, `DELETE FROM left_copies WHERE place=$1 AND key=$2`, place, key)
	}
}
