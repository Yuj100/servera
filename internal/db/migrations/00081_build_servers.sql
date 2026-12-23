-- Build servers (ADR 0120): a server marked for builds, which takes no new services.

-- +goose Up
ALTER TABLE nodes ADD COLUMN builder boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE nodes DROP COLUMN builder;
