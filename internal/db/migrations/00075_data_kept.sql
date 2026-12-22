-- A database being made with another one's data as it was at a moment: until that data is there, what
-- it is being restored to and where. A restart finds by it what it broke off.
-- The volume a backup is of: a service can have several.
-- Copies whose storage was removed or replaced before they were: they are deleted once it is set again.

-- +goose Up
ALTER TABLE services ADD COLUMN restoring_to timestamptz, ADD COLUMN restoring_in uuid REFERENCES environments (id) ON DELETE SET NULL;

ALTER TABLE backups ADD COLUMN volume_id uuid REFERENCES volumes (id) ON DELETE SET NULL;
UPDATE backups b SET volume_id = (SELECT v.id FROM volumes v WHERE v.service_id = b.service_id AND v.environment_id = b.environment_id
	ORDER BY v.deleted_at IS NOT NULL, v.created_at, v.name, v.id LIMIT 1) WHERE b.kind = 'volume';

CREATE TABLE left_copies (
	place     text NOT NULL,
	key       text NOT NULL,
	backup_id uuid,
	left_at   timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (place, key)
);

-- +goose Down
DROP TABLE left_copies;
ALTER TABLE backups DROP COLUMN volume_id;
ALTER TABLE services DROP COLUMN restoring_to, DROP COLUMN restoring_in;
