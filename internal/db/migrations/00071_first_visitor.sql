-- The first visitor of every deploy is Servera (ADR 0105): it opens the pages people open on the new
-- version and on the one that serves, before it switches.

-- +goose Up
-- What it saw, as the API sends it. Null where there was nothing to compare, and on every deployment
-- from before.
ALTER TABLE deployments ADD COLUMN page_check jsonb;

-- Names of variables a person said are meant to be public, so that they hold no deploy back.
ALTER TABLE services ADD COLUMN public_variables text[] NOT NULL DEFAULT '{}';

-- The pages people open, counted by the agents and saved every hour, so that a restart does not forget
-- them. Paths without their queries, and no visitor's address.
CREATE TABLE service_pages (
    service_id     uuid             NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid             NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    host           text             NOT NULL,
    path           text             NOT NULL,
    opened         double precision NOT NULL,  -- in the day before seen_at
    seen_at        timestamptz      NOT NULL,
    PRIMARY KEY (service_id, environment_id, host, path)
);
CREATE INDEX service_pages_environment ON service_pages (environment_id);

-- +goose Down
DROP TABLE service_pages;
ALTER TABLE services DROP COLUMN public_variables;
ALTER TABLE deployments DROP COLUMN page_check;
