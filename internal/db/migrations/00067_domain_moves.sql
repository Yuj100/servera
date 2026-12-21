-- Moving the installation's domains (ADR 0095): a generated name renamed under a new apps domain
-- keeps the name it had, which goes on being served until the old names are retired. A name is
-- either a domain's current or its previous name, never both and never twice; the check runs at
-- commit so that a move can rename every row in one transaction.
-- Each node records the host its agent connected through, so a move knows when every server
-- follows the new dashboard address.

-- +goose Up
ALTER TABLE domains ADD COLUMN previous_hostname text;
CREATE UNIQUE INDEX domains_previous_hostname_key ON domains (lower(previous_hostname))
    WHERE previous_hostname IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION domains_names_disjoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Writers of the same name wait for each other, so two transactions cannot both pass.
    PERFORM pg_advisory_xact_lock(hashtextextended(lower(NEW.hostname), 7095));
    IF NEW.previous_hostname IS NOT NULL THEN
        PERFORM pg_advisory_xact_lock(hashtextextended(lower(NEW.previous_hostname), 7095));
        IF lower(NEW.previous_hostname) = lower(NEW.hostname) THEN
            RAISE EXCEPTION 'domain % would have the same current and previous name', NEW.hostname
                USING ERRCODE = 'unique_violation';
        END IF;
        IF EXISTS (SELECT 1 FROM domains WHERE id <> NEW.id AND lower(hostname) = lower(NEW.previous_hostname)) THEN
            RAISE EXCEPTION 'the name % is in use', NEW.previous_hostname USING ERRCODE = 'unique_violation';
        END IF;
    END IF;
    IF EXISTS (SELECT 1 FROM domains WHERE id <> NEW.id AND lower(previous_hostname) = lower(NEW.hostname)) THEN
        RAISE EXCEPTION 'the name % is in use', NEW.hostname USING ERRCODE = 'unique_violation';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER domains_names_disjoint
    AFTER INSERT OR UPDATE OF hostname, previous_hostname ON domains
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION domains_names_disjoint();

ALTER TABLE nodes ADD COLUMN connect_host text NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN connect_host_at timestamptz;

-- +goose Down
ALTER TABLE nodes DROP COLUMN connect_host_at;
ALTER TABLE nodes DROP COLUMN connect_host;
DROP TRIGGER domains_names_disjoint ON domains;
DROP FUNCTION domains_names_disjoint();
DROP INDEX domains_previous_hostname_key;
ALTER TABLE domains DROP COLUMN previous_hostname;
