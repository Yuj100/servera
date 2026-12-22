package server

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/offsite"
)

// Where the copies made so far are. A copy counts only where Servera can read it back from: once
// another storage is set, what went to the old one is not there, and nothing may say that it is.

// settingBackupPlace names that storage, without its secrets. It outlives removing the storage, so
// that setting the same one again finds its copies.
const settingBackupPlace = "backup_place"

// placeOf names where a target keeps its files: another password or port leads to the same ones.
func placeOf(t offsite.Target) string {
	folder := "/" + strings.Trim(t.Prefix, "/")
	if t.SFTP != nil {
		return "sftp://" + t.SFTP.User + "@" + strings.ToLower(t.SFTP.Host) + folder
	}
	if t.S3 != nil {
		return "s3://" + strings.ToLower(t.S3.Endpoint) + "/" + t.S3.Bucket + folder
	}
	return ""
}

// startPlace is called once a target is saved; before is the one it replaces. What is not there yet
// is copied by the retry loop, two weeks back.
func (s *Server) startPlace(ctx context.Context, t offsite.Target, before *offsite.Target) error {
	var last string
	if err := s.store.GetSetting(ctx, settingBackupPlace, &last); err != nil && before != nil {
		last = placeOf(*before) // saved by a version that did not remember it
	}
	place := placeOf(t)
	if last != "" && last != place {
		if err := s.forgetCopies(ctx); err != nil {
			return err
		}
	}
	if err := s.store.SetSetting(ctx, settingBackupPlace, place); err != nil {
		return err
	}
	_, err := s.store.db.Exec(ctx, `UPDATE backups SET offsite_status='pending' WHERE status='succeeded' AND offsite_status='none' AND created_at > now() - interval '14 days'`)
	return err
}

// forgetCopies says of everything that was copied that it is on its own server only. The files stay
// where they are.
func (s *Server) forgetCopies(ctx context.Context) error {
	var own []controlPlaneBackup
	if s.store.GetSetting(ctx, settingControlPlaneBackups, &own) == nil && len(own) > 0 {
		for i := range own {
			if own[i].Offsite == "failed" {
				own[i].Error = "" // it was the copy's
			}
			own[i].Offsite, own[i].OffsiteKey = "none", ""
		}
		if err := s.store.SetSetting(ctx, settingControlPlaneBackups, own); err != nil {
			return err
		}
	}
	return s.store.tx(ctx, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`UPDATE backups SET offsite_status='none', offsite_key='', offsite_detail='', offsite_at=NULL WHERE offsite_status <> 'none'`,
			`UPDATE binlog_files SET offsite_status='', offsite_key='' WHERE offsite_key <> ''`,
			`UPDATE wal_shipping SET last_error='' WHERE last_error <> ''`,
			`UPDATE bucket_instances SET mirrored_at=NULL, mirror_error='', mirror_objects=0`,
		} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	})
}
