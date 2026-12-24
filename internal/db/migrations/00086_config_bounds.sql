-- Settings that had no bound, or got one after they could be saved: what is outside is brought to the nearest
-- value that counts, and a negative one to its default, so that a service's other settings can be saved and
-- its earlier deployments put back.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION pg_temp.within(cfg jsonb, path text[], low numeric, high numeric) RETURNS jsonb LANGUAGE sql AS $$
    SELECT CASE WHEN (cfg #>> path)::numeric > high THEN jsonb_set(cfg, path, to_jsonb(high))
                WHEN (cfg #>> path)::numeric < low THEN cfg #- path
                ELSE cfg END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION pg_temp.bounded(cfg jsonb) RETURNS jsonb LANGUAGE sql AS $$
    SELECT pg_temp.within(pg_temp.within(pg_temp.within(pg_temp.within(pg_temp.within(cfg,
        '{backup,retentionDays}', 0, 3650),
        '{deploy,healthcheckTimeout}', 0, 86400),
        '{deploy,drainSeconds}', 0, 3600),
        '{deploy,scale,pauseAfterSeconds}', -1, 86400),
        '{deploy,scale,stopAfterSeconds}', 0, 604800)
$$;
-- +goose StatementEnd

UPDATE service_instances SET config = pg_temp.bounded(config) WHERE config <> pg_temp.bounded(config);
UPDATE deployments SET config = pg_temp.bounded(config), settings_config = pg_temp.bounded(settings_config)
    WHERE config <> pg_temp.bounded(config) OR settings_config <> pg_temp.bounded(settings_config);

DROP FUNCTION pg_temp.bounded;
DROP FUNCTION pg_temp.within;

-- +goose Down
SELECT 1; -- a version before reads these values as they are
