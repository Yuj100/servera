-- A run a person stopped did not fail.

-- +goose Up
ALTER TABLE cron_runs DROP CONSTRAINT cron_runs_status_check;
ALTER TABLE cron_runs ADD CONSTRAINT cron_runs_status_check CHECK (status IN ('running', 'succeeded', 'failed', 'skipped', 'stopped'));

-- +goose Down
UPDATE cron_runs SET status = 'failed' WHERE status = 'stopped';
ALTER TABLE cron_runs DROP CONSTRAINT cron_runs_status_check;
ALTER TABLE cron_runs ADD CONSTRAINT cron_runs_status_check CHECK (status IN ('running', 'succeeded', 'failed', 'skipped'));
