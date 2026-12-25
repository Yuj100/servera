-- Extensions (ADR 0129): apps with the few rights a person agreed to, whose pages Servera draws.

-- +goose Up
-- The workspace the extensions' own projects are in. Administrators can look into it; nobody is ever a member,
-- whichever way members are added.
ALTER TABLE workspaces ADD COLUMN system boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX workspaces_system ON workspaces (system) WHERE system;

-- +goose StatementBegin
CREATE FUNCTION refuse_system_members() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id AND system) THEN
        RAISE EXCEPTION 'nobody can be a member of the system workspace' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER system_members BEFORE INSERT OR UPDATE ON workspace_members
    FOR EACH ROW EXECUTE FUNCTION refuse_system_members();

CREATE TABLE extensions (
    id             uuid PRIMARY KEY,
    name           text NOT NULL,
    about          text NOT NULL DEFAULT '',
    version        text NOT NULL DEFAULT '',
    contract       integer NOT NULL,
    level          integer NOT NULL,
    permissions    text[] NOT NULL DEFAULT '{}',
    links          text[] NOT NULL DEFAULT '{}',  -- hosts its pages may lead to, its own public one aside
    variable_names text[] NOT NULL DEFAULT '{}',  -- own-variables: the names it may use
    public_port    integer,
    -- development: it runs on somebody's computer and has no project here.
    development    boolean NOT NULL DEFAULT false,
    state          text NOT NULL DEFAULT 'installed' CHECK (state IN ('installed', 'leaving')),
    source         text NOT NULL DEFAULT '',      -- the address of its Compose file
    reviewed       boolean NOT NULL DEFAULT false,
    compose        text NOT NULL DEFAULT '',      -- the file as it was agreed to
    image          text NOT NULL DEFAULT '',      -- with its digest
    consent        text NOT NULL DEFAULT '',      -- the hash of the page that was agreed to
    previous       jsonb,                         -- the version before, for Go Back; no secret is in it
    project_id     uuid REFERENCES projects (id) ON DELETE SET NULL,
    environment_id uuid REFERENCES environments (id) ON DELETE SET NULL,
    service_id     uuid REFERENCES services (id) ON DELETE SET NULL,
    installed_by   uuid REFERENCES users (id) ON DELETE SET NULL,
    installed_at   timestamptz NOT NULL DEFAULT now(),
    heard_at       timestamptz,                   -- its last sign of life
    leaving_at     timestamptz
);
CREATE UNIQUE INDEX extensions_name ON extensions (lower(name));

-- The projects its permissions hold for.
CREATE TABLE extension_projects (
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    project_id   uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    PRIMARY KEY (extension_id, project_id)
);

-- One for each deployment, and one for a development installation, which has an end.
CREATE TABLE extension_tokens (
    id            uuid PRIMARY KEY,
    extension_id  uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    token_hash    bytea NOT NULL UNIQUE,
    deployment_id uuid REFERENCES deployments (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz
);
CREATE INDEX extension_tokens_extension ON extension_tokens (extension_id);

-- A removed extension waits with its project, whose data is kept for a while: what puts one back puts back
-- the other, with the projects it was given.
ALTER TABLE deletions ADD COLUMN extension jsonb;

CREATE TABLE extension_pages (
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    place        text NOT NULL DEFAULT 'extension', -- where it is shown; "service:<id>" may come later
    page         text NOT NULL,
    document     text NOT NULL,                     -- as the extension sent it, checked (internal/extui)
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (extension_id, place, page)
);

-- What was pressed. The answers of a dialog are not kept: they are in memory until the extension has them.
CREATE TABLE extension_presses (
    id           uuid PRIMARY KEY,
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    user_id      uuid REFERENCES users (id) ON DELETE SET NULL,
    key          text NOT NULL,                     -- made by the app: the same press sent twice is one
    page         text NOT NULL,
    block        text NOT NULL DEFAULT '',
    row          text NOT NULL DEFAULT '',
    action       text NOT NULL,
    label        text NOT NULL,
    state        text NOT NULL DEFAULT 'waiting'
                 CHECK (state IN ('waiting', 'taken', 'done', 'failed', 'not-taken', 'unknown')),
    say          text NOT NULL DEFAULT '',
    opens        text NOT NULL DEFAULT '',
    errors       jsonb,
    created_at   timestamptz NOT NULL DEFAULT now(),
    taken_at     timestamptz,
    ended_at     timestamptz
);
CREATE UNIQUE INDEX extension_presses_key ON extension_presses (extension_id, user_id, key);
CREATE INDEX extension_presses_open ON extension_presses (extension_id) WHERE ended_at IS NULL;

-- needs: its lines in "What needs you".
CREATE TABLE extension_needs (
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    key          text NOT NULL,
    rank         text NOT NULL CHECK (rank IN ('broken', 'waiting')),
    title        text NOT NULL,
    detail       text NOT NULL DEFAULT '',
    page         text NOT NULL DEFAULT 'home',
    project_id   uuid REFERENCES projects (id) ON DELETE CASCADE,
    since        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (extension_id, key)
);
-- When it notified, for its limit a day; a line that is taken back and put there again counts too.
CREATE TABLE extension_notified (
    extension_id uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX extension_notified_at ON extension_notified (extension_id, at);

-- own-variables: what it added to services. Not in variables, so that nobody edits it by mistake and
-- removing the extension removes all of it.
CREATE TABLE extension_variables (
    extension_id   uuid NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    service_id     uuid NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    key            text NOT NULL,
    value_enc      bytea NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, environment_id, key)
);
CREATE INDEX extension_variables_extension ON extension_variables (extension_id);

-- +goose Down
DROP TABLE extension_variables;
DROP TABLE extension_notified;
DROP TABLE extension_needs;
DROP TABLE extension_presses;
DROP TABLE extension_pages;
ALTER TABLE deletions DROP COLUMN extension;
DROP TABLE extension_tokens;
DROP TABLE extension_projects;
DROP TABLE extensions;
DROP TRIGGER system_members ON workspace_members;
DROP FUNCTION refuse_system_members();
ALTER TABLE workspaces DROP COLUMN system;
