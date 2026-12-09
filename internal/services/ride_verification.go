package services

import (
	"context"
	"strings"

	"mride-backend/internal/models"
	"mride-backend/internal/verification"
)

type RideDriverVerification struct {
	Verified              bool   `json:"verified"`
	VehicleModel          string `json:"vehicle_model,omitempty"`
	MaskedPlate           string `json:"masked_plate,omitempty"`
	LicenceExpiresOn      string `json:"licence_expires_on,omitempty"`
	RegistrationExpiresOn string `json:"registration_expires_on,omitempty"`
	InsuranceExpiresOn    string `json:"insurance_expires_on,omitempty"`
}

func (r *RideSvc) GetDriverVerification(ctx context.Context, rideID uint, passengerID int) (RideDriverVerification, error) {
	db := r.db.WithContext(ctx)
	membership := db.Model(&models.RidePassenger{}).Select("1").
		Where("ride_id = rides.id AND passenger_id = ? AND status = ?", passengerID, "active")
	var ride struct {
		UserID            uint
		CarModel          string
		CarNumber         string
		VerifiedVehicleID *uint
	}
	err := db.Model(&models.Ride{}).Select("user_id", "car_model", "car_number", "verified_vehicle_id").
		Where("rides.id = ? AND rides.status IN ?", rideID, []string{"active", "scheduled", "started"}).
		Where("EXISTS (?)", membership).Take(&ride).Error
	if err != nil {
		return RideDriverVerification{}, err
	}
	summary := RideDriverVerification{
		VehicleModel: strings.TrimSpace(ride.CarModel),
		MaskedPlate:  maskRidePlate(ride.CarNumber),
	}
	if ride.VerifiedVehicleID == nil {
		return summary, nil
	}
	licenceExpiry, vehicles, err := currentDriverApprovals(db, ride.UserID)
	if err != nil {
		return RideDriverVerification{}, err
	}
	vehicle, ok := vehicles[*ride.VerifiedVehicleID]
	plate := verification.NormalizePlate(ride.CarNumber)
	if !ok || plate == "" || verification.NormalizePlate(vehicle.Plate) != plate {
		return summary, nil
	}
	summary.Verified = vehicle.complete(licenceExpiry)
	summary.VehicleModel = strings.TrimSpace(vehicle.Model)
	summary.LicenceExpiresOn = licenceExpiry
	summary.RegistrationExpiresOn = vehicle.RegistrationExpiry
	summary.InsuranceExpiresOn = vehicle.InsuranceExpiry
	return summary, nil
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
