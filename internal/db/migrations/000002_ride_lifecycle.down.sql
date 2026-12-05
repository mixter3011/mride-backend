DROP TRIGGER rides_lifecycle_from_status ON rides;
DROP FUNCTION mride_sync_ride_lifecycle();
DROP INDEX rides_lifecycle_started_idx;
DROP INDEX rides_lifecycle_departure_idx;
ALTER TABLE rides DROP COLUMN lifecycle_status;
DROP FUNCTION mride_ride_lifecycle(text);
DROP TYPE ride_lifecycle_status;
