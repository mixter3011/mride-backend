package services

import (
	"context"
	"time"

	"mride-backend/internal/models"
)

// GetRideHistory fetches up to one extra row so the handler can detect another page.
func (r *RideSvc) GetRideHistory(ctx context.Context, userID uint, filter models.RideHistoryQuery) ([]models.RideHistoryItem, error) {
	now := time.Now()
	query := r.db.WithContext(ctx).Model(&models.Ride{}).
		Select("id", "from_location", "to_location", "departure_time", "status")
	if filter.Role == "created" {
		query = query.Where("rides.user_id = ?", userID)
	} else {
		membership := r.db.Model(&models.RidePassenger{}).Select("1").
			Where("ride_passengers.ride_id = rides.id AND passenger_id = ?", userID).
			Where("status IN ?", []string{"active", "completed"})
		query = query.Where("EXISTS (?)", membership)
	}

	switch filter.Status {
	case "":
		query = query.Where("(status IN ? OR (status IN ? AND departure_time < ?))",
			[]string{"completed", "cancelled", "expired"}, []string{"active", "scheduled"}, now)
	case "expired":
		query = query.Where("(status = ? OR (status IN ? AND departure_time < ?))",
			"expired", []string{"active", "scheduled"}, now)
	default:
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Before != nil {
		query = query.Where("(departure_time < ? OR (departure_time = ? AND id < ?))",
			filter.Before.DepartureTime, filter.Before.DepartureTime, filter.Before.ID)
	}

	rides := make([]models.RideHistoryItem, 0)
	err := query.Order("departure_time DESC, id DESC").Limit(filter.Limit + 1).Find(&rides).Error
	for i := range rides {
		if rides[i].Status == "active" || rides[i].Status == "scheduled" {
			rides[i].Status = "expired"
		}
	}
	return rides, err
}
