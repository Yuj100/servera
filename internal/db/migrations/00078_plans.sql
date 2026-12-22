-- What Servera makes of a dropped folder (ADR 0106): the plan, kept for an hour until somebody
-- presses Deploy. The folder itself is a file beside the database (DATA_DIR/plans).

-- +goose Up
CREATE TABLE plans (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- The plan and what it was made of, encrypted: a Compose file may have passwords in it. Empty
    -- once the plan is applied.
    sealed     bytea       NOT NULL,
    result     jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX plans_user_idx ON plans (user_id, created_at);

-- +goose Down
DROP TABLE plans;
