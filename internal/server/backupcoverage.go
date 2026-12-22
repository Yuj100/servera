package server

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// backedUp is one thing that holds data (a database, an app's volume, a bucket) and what is kept of it.
type backedUp struct {
	Kind          string    `json:"kind" enum:"database,volume,bucket"`
	ProjectID     uuid.UUID `json:"projectId"`
	Project       string    `json:"project"`
	EnvironmentID uuid.UUID `json:"environmentId"`
	Environment   string    `json:"environment"`
	ServiceID     uuid.UUID `json:"serviceId"`
	// VolumeID is a volume's own id; its backups are its service's.
	VolumeID *uuid.UUID `json:"volumeId,omitempty"`
	Name     string     `json:"name"`
	// Schedule is when it is backed up, as cron in UTC; without one it is not backed up by itself.
	// A bucket has none: what changed in it is copied elsewhere every hour.
	Schedule string `json:"schedule,omitempty"`
	// Running is whether it runs: what does not is not backed up either.
	Running bool `json:"running"`
	// LastAt is its newest good backup; a bucket's newest copy elsewhere.
	LastAt *time.Time `json:"lastAt,omitempty"`
	// Elsewhere is whether that one is elsewhere too.
	Elsewhere bool `json:"elsewhere"`
	// Error is why the last try failed, until one works.
	Error string `json:"error,omitempty"`
}

// GET /settings/backups/coverage: everything that holds data, across every project. What was never
// deployed holds none yet, a standby's data is its database's, and a preview's goes with its pull
// request. Of an app with several volumes only the first is backed up, so the others have nothing.
func (s *Server) getBackupCoverage(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.db.Query(r.Context(), `
		WITH places AS (SELECT e.id AS env, e.name AS env_name, p.id AS project, p.name AS project_name
			FROM environments e JOIN projects p ON p.id = e.project_id AND p.deleted_at IS NULL
			WHERE e.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM previews x WHERE x.environment_id = e.id)),
		vols AS (SELECT id, name, service_id, environment_id, node_id,
			row_number() OVER (PARTITION BY service_id, environment_id ORDER BY created_at, name, id) = 1 AS first
			FROM volumes WHERE deleted_at IS NULL)
		SELECT CASE WHEN sv.kind = 'database' THEN 'database' ELSE 'volume' END, at.project, at.project_name, at.env, at.env_name, sv.id,
			CASE WHEN sv.kind <> 'database' THEN v.id END, CASE WHEN sv.kind = 'database' THEN sv.name ELSE v.name END,
			CASE WHEN v.first THEN coalesce(i.config->'backup'->>'schedule', '') ELSE '' END,
			EXISTS (SELECT 1 FROM deployments d WHERE d.service_id = sv.id AND d.environment_id = at.env AND d.status = 'active'),
			good.created_at, coalesce(good.offsite_status = 'uploaded', false),
			CASE WHEN last.status = 'failed' THEN coalesce(nullif(last.status_detail, ''), 'the server gave no reason') ELSE '' END
		FROM vols v
		JOIN services sv ON sv.id = v.service_id AND sv.deleted_at IS NULL AND sv.standby_of IS NULL
		JOIN places at ON at.env = v.environment_id
		JOIN service_instances i ON i.service_id = sv.id AND i.environment_id = at.env
		LEFT JOIN LATERAL (SELECT created_at, offsite_status FROM backups b WHERE v.first AND b.service_id = sv.id AND b.environment_id = at.env
			AND b.kind <> 'base' AND b.status = 'succeeded' ORDER BY created_at DESC LIMIT 1) good ON true
		LEFT JOIN LATERAL (SELECT status, status_detail FROM backups b WHERE v.first AND b.service_id = sv.id AND b.environment_id = at.env
			AND b.kind <> 'base' AND b.status IN ('succeeded', 'failed') ORDER BY created_at DESC LIMIT 1) last ON true
		WHERE v.node_id IS NOT NULL AND (v.first OR sv.kind <> 'database')
		UNION ALL
		SELECT 'bucket', at.project, at.project_name, at.env, at.env_name, sv.id, NULL, sv.name, '', true, b.mirrored_at, b.mirrored_at IS NOT NULL, b.mirror_error
		FROM bucket_instances b JOIN services sv ON sv.id = b.service_id AND sv.deleted_at IS NULL JOIN places at ON at.env = b.environment_id
		WHERE b.revoked_at IS NULL
		ORDER BY 3, 5, 8, 7`)
	if err != nil {
		s.fail(w, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (backedUp, error) {
		var b backedUp
		err := r.Scan(&b.Kind, &b.ProjectID, &b.Project, &b.EnvironmentID, &b.Environment, &b.ServiceID, &b.VolumeID, &b.Name, &b.Schedule, &b.Running, &b.LastAt, &b.Elsewhere, &b.Error)
		b.Error = backupFailure(b.Error)
		return b, err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
