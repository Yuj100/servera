-- The database a database was restored beside, so the services that use the one can be pointed to
-- the other.

-- +goose Up
ALTER TABLE services ADD COLUMN restored_from uuid REFERENCES services (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE services DROP COLUMN restored_from;
