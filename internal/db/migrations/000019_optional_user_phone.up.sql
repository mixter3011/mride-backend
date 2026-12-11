-- Keep the existing nullable column and unique index. PostgreSQL permits
-- multiple NULLs while still enforcing uniqueness for supplied numbers.
CREATE FUNCTION mride_nullify_blank_user_phone() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.phone ~ '^[[:space:]]*$' THEN
        NEW.phone := NULL;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_nullify_blank_phone
    BEFORE INSERT OR UPDATE OF phone ON users
    FOR EACH ROW EXECUTE FUNCTION mride_nullify_blank_user_phone();
