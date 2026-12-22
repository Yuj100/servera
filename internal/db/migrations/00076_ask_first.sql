-- What would lose data or open it to strangers waits for a person's yes when it is asked for with an
-- API token (ADR 0108). A question is kept here until it is answered and used, so a restart of Servera
-- loses none; the activity log says which token, and which agent behind it, did what.

-- +goose Up
-- Tokens that exist keep working as they are; new ones are created with asks = true.
ALTER TABLE api_tokens ADD COLUMN asks boolean NOT NULL DEFAULT false;

ALTER TABLE audit_log ADD COLUMN token_id   uuid;
ALTER TABLE audit_log ADD COLUMN token_name text;  -- as it was then: a revoked token is gone
ALTER TABLE audit_log ADD COLUMN agent_name text;  -- what the caller says it is
-- Builds since the last release wrote the token's name into an entry's own data.
UPDATE audit_log SET token_name = data->>'byToken', data = data - 'byToken' WHERE data ? 'byToken';

CREATE TABLE approvals (
    id             uuid PRIMARY KEY,
    -- No reference: a question outlives its token, or revoking one would forget a no and how much was asked.
    token_id       uuid        NOT NULL,
    token_name     text        NOT NULL,
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,  -- whose token
    workspace_id   uuid        REFERENCES workspaces (id) ON DELETE CASCADE,      -- null: about the installation
    project_id     uuid        REFERENCES projects (id) ON DELETE CASCADE,        -- null: about the workspace
    environment_id uuid,
    service_id     uuid,
    -- once: the same call passes one time. database: the token works in this database for an hour.
    kind           text        NOT NULL DEFAULT 'once' CHECK (kind IN ('once', 'database')),
    binding        text        NOT NULL,                       -- what a yes is for: a hash of the call, or the database
    role           text        NOT NULL,                       -- the least role of who may answer
    asker          text        NOT NULL,                       -- as the question names it
    what           text        NOT NULL,                       -- after "wants to"
    facts          text[]      NOT NULL DEFAULT '{}',
    state          text        NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'allowed', 'used', 'refused', 'expired')),
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,                       -- waiting: for an answer; allowed: for its use; refused: until it may be asked again
    decided_at     timestamptz,
    decided_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    decided_on     text        NOT NULL DEFAULT '',            -- the paired app's name; empty: the dashboard
    notified_at    timestamptz                                 -- when a phone took it
);
CREATE INDEX approvals_binding ON approvals (binding, created_at DESC);
CREATE INDEX approvals_user ON approvals (user_id, created_at DESC);
CREATE INDEX approvals_waiting ON approvals (created_at) WHERE state = 'waiting';

-- What a question looks up in the log, which is never pruned: a former name, a protection just deleted.
CREATE INDEX audit_log_asked ON audit_log (created_at) WHERE action IN ('service.update', 'environment.rename', 'project.update', 'domain.delete');

-- Whether a paired app can answer; one that cannot is told where to.
ALTER TABLE device_notifications ADD COLUMN answers boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE device_notifications DROP COLUMN answers;
DROP INDEX audit_log_asked;
DROP TABLE approvals;
ALTER TABLE audit_log DROP COLUMN agent_name;
ALTER TABLE audit_log DROP COLUMN token_name;
ALTER TABLE audit_log DROP COLUMN token_id;
ALTER TABLE api_tokens DROP COLUMN asks;
