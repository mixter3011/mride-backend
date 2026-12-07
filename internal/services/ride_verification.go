package services

import (
	"context"
	"strings"

	"mride-backend/internal/models"
	"mride-backend/internal/verification"
)

type RideDriverVerification struct {
	Verified     bool   `json:"verified"`
	VehicleModel string `json:"vehicle_model,omitempty"`
	MaskedPlate  string `json:"masked_plate,omitempty"`
}

func (r *RideSvc) GetDriverVerification(ctx context.Context, rideID uint, passengerID int) (RideDriverVerification, error) {
	db := r.db.WithContext(ctx)
	membership := db.Model(&models.RidePassenger{}).Select("1").
		Where("ride_id = rides.id AND passenger_id = ? AND status = ?", passengerID, "active")
	var vehicle struct {
		CarModel  string
		CarNumber string
	}
	err := db.Model(&models.Ride{}).Select("car_model", "car_number").
		Where("rides.id = ? AND rides.status IN ?", rideID, []string{"active", "scheduled", "started"}).
		Where("EXISTS (?)", membership).Take(&vehicle).Error
	if err != nil {
		return RideDriverVerification{}, err
	}
	// A ride's declared vehicle details carry no proof of approval.
	return RideDriverVerification{
		VehicleModel: strings.TrimSpace(vehicle.CarModel),
		MaskedPlate:  maskRidePlate(vehicle.CarNumber),
	}, nil
}

func maskRidePlate(plate string) string {
	normalized := verification.NormalizePlate(plate)
	if len(normalized) <= 4 {
		return ""
	}
	suffix := normalized[len(normalized)-4:]
	if strings.ContainsFunc(suffix, func(char rune) bool { return char < '0' || char > '9' }) {
		return ""
	}
	return "****" + suffix
}
