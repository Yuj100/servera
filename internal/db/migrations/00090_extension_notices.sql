-- An extension's line in "What needs you" is announced once (ADR 0129). Phones and channels keep the list
-- of what they are told: those that are told of trouble with Servera itself are told of this too.

-- +goose Up
UPDATE notification_channels SET events = array_append(events, 'extension.notice')
    WHERE 'platform.backup_failed' = ANY (events) AND NOT 'extension.notice' = ANY (events);
UPDATE device_notifications SET events = array_append(events, 'extension.notice')
    WHERE 'platform.backup_failed' = ANY (events) AND NOT 'extension.notice' = ANY (events);

-- +goose Down
UPDATE notification_channels SET events = array_remove(events, 'extension.notice');
UPDATE device_notifications SET events = array_remove(events, 'extension.notice');
