-- +goose Up
-- A new event (ADR 0128): who administers the installation changed. Those that are told of the
-- installation's own events are told of it too.
UPDATE notification_channels SET events = array_append(events, 'platform.administrators')
    WHERE 'platform.backup_failed' = ANY (events) AND NOT 'platform.administrators' = ANY (events);
UPDATE device_notifications SET events = array_append(events, 'platform.administrators')
    WHERE 'platform.backup_failed' = ANY (events) AND NOT 'platform.administrators' = ANY (events);

-- +goose Down
UPDATE notification_channels SET events = array_remove(events, 'platform.administrators');
UPDATE device_notifications SET events = array_remove(events, 'platform.administrators');
