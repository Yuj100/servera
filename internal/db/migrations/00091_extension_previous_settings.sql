-- What a person had filled in for settings that the version of an extension after it does not ask for: Go
-- Back gives them back (ADR 0129). Sealed, since some are secrets.

-- +goose Up
ALTER TABLE extensions ADD COLUMN previous_settings_enc bytea;

-- +goose Down
ALTER TABLE extensions DROP COLUMN previous_settings_enc;
