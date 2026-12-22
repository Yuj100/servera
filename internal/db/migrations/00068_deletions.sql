-- Deleted things can be put back (ADR 0100). Deleting a project, an environment, a service or a
-- volume records what went with it: the rows it marked deleted carry the deletion's id, and what is
-- removed for good at that moment (domains and TCP ports, so their names are free again) is kept
-- here as it was, with the deployments that were live.

-- +goose Up
CREATE TABLE deletions (
    id             uuid PRIMARY KEY,
    workspace_id   uuid        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    project_id     uuid        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind           text        NOT NULL CHECK (kind IN ('project', 'environment', 'service', 'volume')),
    subject_id     uuid        NOT NULL,
    name           text        NOT NULL,
    deleted_at     timestamptz NOT NULL DEFAULT now(),
    deleted_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    actor_kind     text        NOT NULL DEFAULT '',
    keep_until     timestamptz NOT NULL,
    domains        jsonb       NOT NULL DEFAULT '[]',
    tcp_proxies    jsonb       NOT NULL DEFAULT '[]',
    live           uuid[]      NOT NULL DEFAULT '{}',  -- deployments that were live
    restored_at    timestamptz,
    gone_at        timestamptz                         -- its data may be removed from now on
);
CREATE INDEX deletions_project ON deletions (project_id);
CREATE UNIQUE INDEX deletions_open ON deletions (subject_id) WHERE restored_at IS NULL AND gone_at IS NULL;

ALTER TABLE projects ADD COLUMN deletion_id uuid REFERENCES deletions (id) ON DELETE SET NULL;
ALTER TABLE environments ADD COLUMN deletion_id uuid REFERENCES deletions (id) ON DELETE SET NULL;
ALTER TABLE services ADD COLUMN deletion_id uuid REFERENCES deletions (id) ON DELETE SET NULL;
ALTER TABLE volumes ADD COLUMN deletion_id uuid REFERENCES deletions (id) ON DELETE SET NULL;
CREATE INDEX services_deletion ON services (deletion_id) WHERE deletion_id IS NOT NULL;
CREATE INDEX volumes_deletion ON volumes (deletion_id) WHERE deletion_id IS NOT NULL;

-- +goose Down
ALTER TABLE volumes DROP COLUMN deletion_id;
ALTER TABLE services DROP COLUMN deletion_id;
ALTER TABLE environments DROP COLUMN deletion_id;
ALTER TABLE projects DROP COLUMN deletion_id;
DROP TABLE deletions;
