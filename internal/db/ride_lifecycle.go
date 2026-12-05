package db

import "gorm.io/gorm"

const rideLifecycleBackfillBatch = 1000

// backfillRideLifecycle leaves timestamps and legacy status untouched.
func backfillRideLifecycle(db *gorm.DB) error {
	for {
		result := db.Exec(`
			WITH batch AS (
				SELECT id FROM rides
				WHERE lifecycle_status IS NULL AND mride_ride_lifecycle(status) IS NOT NULL
				ORDER BY id LIMIT ? FOR UPDATE
			)
			UPDATE rides SET lifecycle_status = mride_ride_lifecycle(rides.status)
			FROM batch WHERE rides.id = batch.id AND rides.lifecycle_status IS NULL
		`, rideLifecycleBackfillBatch)
		if result.Error != nil || result.RowsAffected < rideLifecycleBackfillBatch {
			return result.Error
		}
	}
}
