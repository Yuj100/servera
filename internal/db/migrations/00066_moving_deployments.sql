-- A move copying a service's data to its new server has a deployment of its own while it copies
-- ('moving'), whose detail says each step (ADR 0090).

-- +goose Up
ALTER TABLE deployments DROP CONSTRAINT deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('waiting', 'moving', 'queued', 'building', 'deploying', 'active',
                      'failed', 'crashed', 'removed', 'cancelled', 'skipped'));

-- +goose Down
UPDATE deployments SET status = 'failed', status_detail = 'moving when Servera went back to an older version'
    WHERE status = 'moving';
ALTER TABLE deployments DROP CONSTRAINT deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('waiting', 'queued', 'building', 'deploying', 'active',
                      'failed', 'crashed', 'removed', 'cancelled', 'skipped'));
