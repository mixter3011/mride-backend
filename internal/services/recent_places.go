package services

import (
	"context"
	"strings"

	"mride-backend/internal/models"
)

func (r *RideSvc) RecentPlaces(ctx context.Context, userID int, limit int) ([]models.PlacePoint, error) {
	db := r.db.WithContext(ctx)
	membership := db.Model(&models.RidePassenger{}).Select("1").
		Where("ride_id = rides.id AND passenger_id = ? AND status IN ?", userID, []string{"active", "completed"})
	var rides []models.Ride
	err := db.Model(&models.Ride{}).
		Select("from_location, from_latitude, from_longitude, to_location, to_latitude, to_longitude").
		Where("user_id = ? OR EXISTS (?)", userID, membership).
		Order("created_at DESC, id DESC").Limit(50).Find(&rides).Error
	if err != nil {
		return nil, err
	}

	places := make([]models.PlacePoint, 0, limit)
	seen := make(map[models.PlacePoint]struct{}, limit)
	for _, ride := range rides {
		for _, point := range []models.PlacePoint{
			{Address: strings.TrimSpace(ride.FromLocation), Latitude: ride.FromLatitude, Longitude: ride.FromLongitude},
			{Address: strings.TrimSpace(ride.ToLocation), Latitude: ride.ToLatitude, Longitude: ride.ToLongitude},
		} {
			if point.Address == "" || !(point.Latitude >= -90 && point.Latitude <= 90 && point.Longitude >= -180 && point.Longitude <= 180) {
				continue
			}
			key := point
			key.Address = strings.ToLower(point.Address)
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			places = append(places, point)
			if len(places) == limit {
				return places, nil
			}
		}
	}
	return places, nil
}
