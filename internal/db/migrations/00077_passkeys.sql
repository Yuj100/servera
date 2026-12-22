-- +goose Up
-- Passkeys (ADR 0111): one more way in to an account that has a password. A passkey belongs to the
-- host name the dashboard had when it was made. A session knows the passkey it began with, so that
-- removing one ends what it opened.
CREATE TABLE passkeys (
    id            uuid PRIMARY KEY,
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id bytea       NOT NULL UNIQUE,
    public_key    bytea       NOT NULL,                      -- COSE key
    host          text        NOT NULL,                      -- the relying party id
    name          text        NOT NULL,
    flags         smallint    NOT NULL,                      -- as the authenticator gave them last
    sign_count    bigint      NOT NULL DEFAULT 0,            -- 0: a synced passkey, which does not count
    transports    text[]      NOT NULL DEFAULT '{}',
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz
);
CREATE INDEX passkeys_user_idx ON passkeys (user_id);

ALTER TABLE sessions ADD COLUMN passkey_id uuid REFERENCES passkeys (id) ON DELETE CASCADE;
CREATE INDEX sessions_passkey_idx ON sessions (passkey_id) WHERE passkey_id IS NOT NULL;

-- +goose Down
ALTER TABLE sessions DROP COLUMN passkey_id;
DROP TABLE passkeys;
