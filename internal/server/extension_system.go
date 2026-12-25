package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
)

// The system workspace (ADR 0129) holds the project of each extension. Nobody is a member of it:
// administrators of the installation read it as viewers (ProjectRole, WorkspaceRole), so an extension is
// changed on its own page and nowhere else. Every list of workspaces and projects goes by membership and
// leaves it out; what names a workspace by its id asks workspaceForPeople.

// workspaceForPeople says whether a workspace is there and one that people can be members of.
func (s *Store) workspaceForPeople(ctx context.Context, id uuid.UUID) (ok bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspaces WHERE id=$1 AND deleted_at IS NULL AND NOT system)`, id).Scan(&ok)
	return ok, err
}

// systemWorkspace is the workspace of the extensions, made for the first one.
func (s *Store) systemWorkspace(ctx context.Context) (id uuid.UUID, err error) {
	find := func() error {
		return mapErr(s.db.QueryRow(ctx, `SELECT id FROM workspaces WHERE system`).Scan(&id))
	}
	if err = find(); !errors.Is(err, ErrNotFound) {
		return id, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		slug, err := uniqueSlug(ctx, tx, `SELECT 1 FROM workspaces WHERE $1::uuid IS NOT NULL AND slug=$2`, uuid.Nil, "extensions")
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug, system) VALUES ($1, 'Extensions', $2, true) ON CONFLICT DO NOTHING`, ids.New(), slug)
		return err
	})
	if err != nil {
		return id, err
	}
	return id, find()
}

// ownExtension is the extension whose own service this is; nil for every other.
func (s *Store) ownExtension(ctx context.Context, service uuid.UUID) (*extension, error) {
	rows, err := s.db.Query(ctx, `SELECT `+extensionColumns+` FROM extensions e WHERE e.service_id = $1 AND NOT e.development`, service)
	if err != nil {
		return nil, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scanExtension)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &e, err
}

// removeExtension forgets an extension: its tokens, pages, lines and variables go with its row. Its project
// is deleted as any other, and what was agreed to waits with it in the deletion.
func (s *Store) removeExtension(ctx context.Context, e *extension, d *deletion, anyway bool) (servers []Node, err error) {
	err = s.atomically(ctx, func(ctx context.Context) error {
		// Held, so that it adds no build server that would be forgotten with it.
		if err := s.db.QueryRow(ctx, `SELECT id FROM extensions WHERE id=$1 FOR UPDATE`, e.ID).Scan(new(uuid.UUID)); err != nil {
			return mapErr(err)
		}
		if servers, err = s.nodesWhere(ctx, `extension_id=$1`, e.ID); err != nil {
			return err
		}
		if len(servers) > 0 && !anyway {
			return conflictError{fmt.Errorf("%s has just added a build server: remove it again", e.Name)}
		}
		if e.ProjectID != nil {
			if err := s.SoftDeleteProject(ctx, *e.ProjectID, d); err != nil {
				return err
			}
			if _, err := s.db.Exec(ctx, `UPDATE deletions SET extension = (SELECT to_jsonb(e) || jsonb_build_object('projects', $2::uuid[]) FROM extensions e WHERE e.id=$3)
				WHERE subject_id=$1 AND restored_at IS NULL AND gone_at IS NULL`, *e.ProjectID, append([]uuid.UUID{}, e.Projects...), e.ID); err != nil {
				return err
			}
		}
		tag, err := s.db.Exec(ctx, `DELETE FROM extensions WHERE id=$1`, e.ID)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	return servers, err
}

// reviveExtension installs again what removeExtension wrote into a deletion, for the projects that are still
// there. Of any other deletion it does nothing.
func reviveExtension(ctx context.Context, tx pgx.Tx, deletion uuid.UUID) error {
	var id *uuid.UUID
	var name *string
	if err := tx.QueryRow(ctx, `SELECT (extension->>'id')::uuid, extension->>'name' FROM deletions WHERE id=$1`, deletion).Scan(&id, &name); err != nil || id == nil {
		return err
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM extensions WHERE lower(name)=lower($1))`, *name).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return conflictError{fmt.Errorf("%s is installed again: remove that one first", *name)}
	}
	var row json.RawMessage
	if err := tx.QueryRow(ctx, `SELECT extension || jsonb_build_object('state', 'installed', 'leaving_at', NULL, 'heard_at', NULL,
			'installed_by', (SELECT u.id FROM users u WHERE u.id=(extension->>'installed_by')::uuid))
		FROM deletions WHERE id=$1`, deletion).Scan(&row); err != nil {
		return err
	}
	if err := insertRecorded(ctx, tx, "extensions", row); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO extension_projects (extension_id, project_id)
		SELECT $2, p.id FROM deletions d, jsonb_array_elements_text(d.extension->'projects') x JOIN projects p ON p.id=x::uuid AND p.deleted_at IS NULL
		WHERE d.id=$1`, deletion, *id)
	return err
}
