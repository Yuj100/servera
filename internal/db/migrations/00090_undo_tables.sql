-- Undo for dropped tables (ADR 0107). Once a minute the server lists the tables of the Postgres
-- databases it can recover to a point in time. table_census keeps the last complete list and, after a
-- round in which tables were missing, that one too: the next round decides. data_losses is what two
-- rounds in a row agree is gone: which tables, since when, what else happened then, and what was made
-- of it.

-- +goose Up
CREATE TABLE table_census (
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    doubtful       boolean     NOT NULL,
    since          timestamptz NOT NULL,                 -- when it was seen, or something was first missing, by the database's clock
    stored_at      timestamptz NOT NULL DEFAULT now(),   -- and by this one
    head           jsonb       NOT NULL,                 -- changes with every round …
    tables         jsonb       NOT NULL,                 -- … and this, which can be large, only when they do
    PRIMARY KEY (service_id, environment_id, doubtful)
);

-- While Servera itself writes a database anew (a restore, an import, a rebuild) nothing is compared.
CREATE TABLE table_census_holds (
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    since          timestamptz NOT NULL DEFAULT now(),
    until          timestamptz NOT NULL,
    PRIMARY KEY (service_id, environment_id)
);

CREATE TABLE data_losses (
    id              uuid        PRIMARY KEY,
    service_id      uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id  uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    state           text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'copied', 'dismissed')),
    quiet           boolean     NOT NULL DEFAULT false,  -- a deploy's own doing: a line, not an alarm
    tables          jsonb       NOT NULL,
    happened_at     timestamptz NOT NULL,
    exact           boolean     NOT NULL,                -- read from the write-ahead log
    target_at       timestamptz NOT NULL,                -- what the copy is recovered to: right before
    target_lsn      text        NOT NULL DEFAULT '',     -- this record, or else to this time
    noticed_at      timestamptz NOT NULL DEFAULT now(),
    cluster_bytes   bigint      NOT NULL DEFAULT 0,      -- all databases when last seen: what a copy needs
    during          jsonb       NOT NULL DEFAULT '[]',
    copy_state      text        NOT NULL DEFAULT '' CHECK (copy_state IN ('', 'preparing', 'ready', 'failed')),
    copy_service_id uuid        REFERENCES services (id) ON DELETE SET NULL,
    copy_detail     text        NOT NULL DEFAULT '',
    copy_by         uuid        REFERENCES users (id) ON DELETE SET NULL,
    copy_started_at timestamptz,
    copy_ready_at   timestamptz,
    copy_upto       timestamptz,                         -- the last commit that is in it
    looked_at       timestamptz,
    back_state      text        NOT NULL DEFAULT '' CHECK (back_state IN ('', 'running', 'done', 'failed')),
    back_tables     jsonb       NOT NULL DEFAULT '[]',   -- what it creates or fills: to see afterwards whether it did
    back_detail     text        NOT NULL DEFAULT '',
    back_by         uuid        REFERENCES users (id) ON DELETE SET NULL,
    back_started_at timestamptz,
    back_done_at    timestamptz,
    ended_at        timestamptz,
    ended_by        uuid        REFERENCES users (id) ON DELETE SET NULL,
    ended_why       text        NOT NULL DEFAULT ''
);
CREATE INDEX data_losses_service ON data_losses (service_id, environment_id, happened_at DESC);
CREATE INDEX data_losses_open ON data_losses (noticed_at) WHERE state = 'open';
CREATE INDEX data_losses_copy ON data_losses (copy_service_id) WHERE copy_service_id IS NOT NULL;

-- The container that holds a service's private address is named after the first twenty letters of its
-- name, so "postgres-restored-…", twice, took it from each other. From now on a long name gets one of its
-- own. The services that have an address keep it: clients hold on to it.
ALTER TABLE services ADD COLUMN own_address boolean NOT NULL DEFAULT true;
UPDATE services s SET own_address = false WHERE s.deleted_at IS NULL AND NOT EXISTS (
    SELECT 1 FROM services o WHERE o.project_id = s.project_id AND o.deleted_at IS NULL AND trim(both '-' from left(o.slug, 20)) = trim(both '-' from left(s.slug, 20))
        AND (o.created_at, o.id) < (s.created_at, s.id));

-- A new event. Those that are told of failed backups are told of tables that disappeared too.
UPDATE webhooks SET events = array_append(events, 'database.tables_gone')
    WHERE 'backup.failed' = ANY (events) AND NOT 'database.tables_gone' = ANY (events);
UPDATE notification_channels SET events = array_append(events, 'database.tables_gone')
    WHERE 'backup.failed' = ANY (events) AND NOT 'database.tables_gone' = ANY (events);
UPDATE device_notifications SET events = array_append(events, 'database.tables_gone')
    WHERE 'backup.failed' = ANY (events) AND NOT 'database.tables_gone' = ANY (events);

-- +goose Down
UPDATE webhooks SET events = array_remove(events, 'database.tables_gone');
UPDATE notification_channels SET events = array_remove(events, 'database.tables_gone');
UPDATE device_notifications SET events = array_remove(events, 'database.tables_gone');
ALTER TABLE services DROP COLUMN own_address;
DROP TABLE data_losses;
DROP TABLE table_census_holds;
DROP TABLE table_census;
