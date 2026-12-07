ALTER TABLE users ADD COLUMN normalized_email text;

CREATE INDEX users_email_lookup_idx ON users (lower(trim(email)));
CREATE UNIQUE INDEX users_normalized_email_uidx ON users (normalized_email);

CREATE FUNCTION mride_claim_normalized_email() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.email IS NOT DISTINCT FROM OLD.email THEN
        RETURN NEW;
    END IF;
    NEW.normalized_email := lower(trim(NEW.email));
    -- Rows from before this migration have no reservation. Keep them usable,
    -- while preventing any new account from claiming their address.
    IF EXISTS (
        SELECT 1 FROM users
        WHERE normalized_email IS NULL
          AND lower(trim(email)) = NEW.normalized_email
          AND id IS DISTINCT FROM NEW.id
    ) THEN
        RAISE unique_violation USING
            MESSAGE = 'email already registered',
            CONSTRAINT = 'users_normalized_email_uidx';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_claim_normalized_email
    BEFORE INSERT OR UPDATE OF email ON users
    FOR EACH ROW EXECUTE FUNCTION mride_claim_normalized_email();
