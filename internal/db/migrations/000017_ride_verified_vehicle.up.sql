ALTER TABLE rides ADD COLUMN IF NOT EXISTS verified_vehicle_id bigint;

ALTER TABLE rides ADD CONSTRAINT rides_verified_vehicle_owner_fk
    FOREIGN KEY (user_id, verified_vehicle_id) REFERENCES vehicles (driver_user_id, id)
    ON DELETE SET NULL (verified_vehicle_id);

CREATE INDEX rides_verified_vehicle_idx ON rides (verified_vehicle_id)
    WHERE verified_vehicle_id IS NOT NULL;
