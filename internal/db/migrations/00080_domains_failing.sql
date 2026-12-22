-- Since when a domain's checks fail, one after the other; empty while they succeed. How long ago it
-- last led here (reached_at) cannot tell: after an upgrade or a night switched off that is hours ago,
-- and the first check that fails called a domain lost that answered a second later (ADR 0101).

-- +goose Up
ALTER TABLE domains ADD COLUMN failing_since timestamptz;

-- +goose Down
ALTER TABLE domains DROP COLUMN failing_since;
