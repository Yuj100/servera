-- The permission build-servers (ADR 0133): an extension adds servers that only build.

-- +goose Up
-- Whose build server it is, and what that extension calls it. It takes part in the private network, and in
-- nothing else. One that is retired is no build_server any more.
ALTER TABLE nodes ADD COLUMN extension_id uuid REFERENCES extensions (id) ON DELETE CASCADE;
ALTER TABLE nodes ADD COLUMN extension_key text;
ALTER TABLE nodes ADD CONSTRAINT nodes_extension_key CHECK ((extension_id IS NULL) = (extension_key IS NULL));
CREATE UNIQUE INDEX nodes_extension ON nodes (extension_id, extension_key);

-- What a person agreed to: how many there can be at any time, and how many new ones an hour.
ALTER TABLE extensions ADD COLUMN build_servers integer NOT NULL DEFAULT 2;
ALTER TABLE extensions ADD COLUMN build_servers_hourly integer NOT NULL DEFAULT 2;

-- When it added one, for the limit an hour: one that is gone again counts too.
CREATE TABLE extension_servers_added (
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX extension_servers_added_at ON extension_servers_added (extension_id, at);

-- +goose Down
DROP TABLE extension_servers_added;
ALTER TABLE extensions DROP COLUMN build_servers_hourly;
ALTER TABLE extensions DROP COLUMN build_servers;
DELETE FROM nodes WHERE extension_id IS NOT NULL;
ALTER TABLE nodes DROP COLUMN extension_key;
ALTER TABLE nodes DROP COLUMN extension_id;
