CREATE TYPE ride_lifecycle_status AS ENUM ('scheduled', 'in_progress', 'completed', 'cancelled', 'expired');

ALTER TABLE rides ADD COLUMN lifecycle_status ride_lifecycle_status;

CREATE FUNCTION mride_ride_lifecycle(legacy text) RETURNS ride_lifecycle_status
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT CASE legacy
        WHEN 'active' THEN 'scheduled'::ride_lifecycle_status
        WHEN 'scheduled' THEN 'scheduled'::ride_lifecycle_status
        WHEN 'started' THEN 'in_progress'::ride_lifecycle_status
        WHEN 'in_progress' THEN 'in_progress'::ride_lifecycle_status
        WHEN 'completed' THEN 'completed'::ride_lifecycle_status
        WHEN 'cancelled' THEN 'cancelled'::ride_lifecycle_status
        WHEN 'expired' THEN 'expired'::ride_lifecycle_status
    END
$$;

CREATE FUNCTION mride_sync_ride_lifecycle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.lifecycle_status := mride_ride_lifecycle(NEW.status);
    RETURN NEW;
END;
$$;

CREATE TRIGGER rides_lifecycle_from_status
    BEFORE INSERT OR UPDATE OF status, lifecycle_status ON rides
    FOR EACH ROW EXECUTE FUNCTION mride_sync_ride_lifecycle();

CREATE INDEX rides_lifecycle_departure_idx ON rides (lifecycle_status, departure_time, id);
CREATE INDEX rides_lifecycle_started_idx ON rides (lifecycle_status, id)
    WHERE started_at IS NOT NULL AND completed_at IS NULL;
