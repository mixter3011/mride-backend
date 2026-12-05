package services

import (
	"context"
	"errors"
	"log"
	"time"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const rideLifecycleBatchSize = 100

// ReconcileRideLifecycle applies the time-based transitions using one clock
// reading for the entire sweep.
func (r *RideSvc) ReconcileRideLifecycle(ctx context.Context, now time.Time) error {
	expireErr := r.expireUnstartedRides(ctx, now)
	return errors.Join(expireErr, r.completeOverdueRides(ctx, now))
}

func (r *RideSvc) expireUnstartedRides(ctx context.Context, now time.Time) error {
	db := r.db.WithContext(ctx)
	const pastDeparture = "status = ? AND departure_time < ? AND started_at IS NULL AND completed_at IS NULL"
	for {
		ids := db.Model(&models.Ride{}).Select("id").Where(pastDeparture, "active", now).Order("id").Limit(rideLifecycleBatchSize)
		result := db.Model(&models.Ride{}).Where("id IN (?)", ids).Where(pastDeparture, "active", now).
			Updates(map[string]any{"status": "expired", "updated_at": now.UTC()})
		if result.Error != nil || result.RowsAffected < rideLifecycleBatchSize {
			return result.Error
		}
	}
}

func (r *RideSvc) completeOverdueRides(ctx context.Context, now time.Time) error {
	var lastID uint
	var firstErr error
	for {
		var rides []models.Ride
		err := r.db.WithContext(ctx).
			Select("id", "user_id", "started_at", "estimated_duration").
			Where("id > ? AND status = ? AND completed_at IS NULL", lastID, "started").
			Where("started_at <= ? AND estimated_duration BETWEEN ? AND ?", now, 1, 600).
			Order("id").Limit(rideLifecycleBatchSize).Find(&rides).Error
		if err != nil {
			return errors.Join(firstErr, err)
		}
		for _, ride := range rides {
			if now.Before(ride.StartedAt.Add(time.Duration(ride.EstimatedDuration) * time.Minute)) {
				continue
			}
			if _, err := r.completeRide(ctx, ride, now, true); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if len(rides) < rideLifecycleBatchSize {
			return firstErr
		}
		lastID = rides[len(rides)-1].ID
	}
}

func (r *RideSvc) completeRide(ctx context.Context, ride models.Ride, now time.Time, automatic bool) (bool, error) {
	var changed bool
	var passengers []models.RidePassenger
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		update := tx.Model(&models.Ride{}).Where("id = ? AND status = ? AND completed_at IS NULL", ride.ID, "started")
		if automatic {
			// The estimate must still match the snapshot used to decide the ride was due.
			update = update.Where("started_at = ? AND estimated_duration = ?", *ride.StartedAt, ride.EstimatedDuration)
		}
		result := update.Updates(map[string]any{
			"status": "completed", "completed_at": now.UTC(), "updated_at": now.UTC(),
		})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		changed = true
		if !automatic {
			// Preserve the existing manual completion behavior. The worker keeps chat history.
			if err := tx.Where("ride_id = ?", ride.ID).Delete(&models.RideChat{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("ride_id = ? AND status = ?", ride.ID, "active").Find(&passengers).Error; err != nil {
			return err
		}
		memberships := tx.Model(&models.RidePassenger{}).Where("ride_id = ?", ride.ID)
		if automatic {
			memberships = memberships.Where("status = ?", "active")
		}
		return memberships.Updates(map[string]any{"status": "completed", "updated_at": now.UTC()}).Error
	})
	if err != nil || !changed {
		return false, err
	}
	if r.notificationSvc != nil {
		for _, passenger := range passengers {
			if err := r.notificationSvc.CreateRideCompletedNotification(passenger.PassengerID, ride.ID, ride.UserID); err != nil {
				log.Printf("Failed to create ride completed notification: %v", err)
			}
		}
	}
	return true, nil
}
