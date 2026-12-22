-- +goose Up
-- An invitation whose email could not be sent reached nobody: the list of people says so until a new
-- link is made.
ALTER TABLE workspace_invites ADD COLUMN mail_failed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE workspace_invites DROP COLUMN mail_failed;
