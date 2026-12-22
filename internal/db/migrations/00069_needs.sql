-- The one list of what needs a person (ADR 0101). The rows themselves are conditions, worked out
-- from what the server sees and kept in memory; stored are only when each was first true, so it
-- keeps its age over a restart, and who hid which row until when.

-- +goose Up
CREATE TABLE needs (
    id         text        PRIMARY KEY,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE need_snoozes (
    user_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    need_id text        NOT NULL,
    until   timestamptz NOT NULL,
    PRIMARY KEY (user_id, need_id)
);

-- +goose Down
DROP TABLE need_snoozes;
DROP TABLE needs;
