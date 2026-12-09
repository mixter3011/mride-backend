ALTER TABLE rides DROP CONSTRAINT IF EXISTS rides_verified_vehicle_owner_fk;
DROP INDEX IF EXISTS rides_verified_vehicle_idx;
ALTER TABLE rides DROP COLUMN IF EXISTS verified_vehicle_id;
