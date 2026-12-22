-- When a domain last led here with everything in place. A name that did and does not any more is
-- broken; one that never did waits to be set up (ADR 0101). The certificate's date cannot tell them
-- apart: a check that finds the record gone has none, and a wildcard, a tunnel and Cloudflare's proxy
-- never give one.

-- +goose Up
ALTER TABLE domains ADD COLUMN reached_at timestamptz;
UPDATE domains SET reached_at = dns_checked_at WHERE dns_state = 'live';

-- +goose Down
ALTER TABLE domains DROP COLUMN reached_at;
