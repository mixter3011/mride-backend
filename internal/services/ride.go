package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/verification"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrDriverNotVerified             = errors.New("driver or vehicle lacks current approvals")
	ErrDriverVerificationUnavailable = errors.New("driver verification is unavailable")
	ErrRideProgressNotFound          = errors.New("ride not found")
	ErrRideCancellationConflict      = errors.New("ride cannot be cancelled in its current state")
	ErrRideCancellationFailed        = errors.New("could not cancel ride")
)

type RideSvc struct {
	db                         *gorm.DB
	notificationSvc            NotificationSvcInterface
	webSocketSvc               WebSocketInterface
	driverVerificationRequired bool
	rideAfterCommit            *[]func(*gorm.DB)
}

func NewRideSvc(db *gorm.DB, notificationSvc NotificationSvcInterface, webSocketSvc WebSocketInterface) *RideSvc {
	return &RideSvc{
		db:              db,
		notificationSvc: notificationSvc,
		webSocketSvc:    webSocketSvc,
	}
}

func (r *RideSvc) SetDriverVerificationRequired(required bool) {
	r.driverVerificationRequired = required
}

func (r *RideSvc) afterRideCommit(effect func(*gorm.DB)) {
	if r.rideAfterCommit != nil {
		*r.rideAfterCommit = append(*r.rideAfterCommit, effect)
		return
	}
	effect(r.db)
}

func (r *RideSvc) publishRideChange(actorID, rideID uint, reason string) {
	if r.webSocketSvc == nil {
		return
	}
	r.afterRideCommit(func(_ *gorm.DB) {
		event := WSMessage{Type: "ride_changed", Data: map[string]any{"ride_id": rideID, "reason": reason}}
		for _, userID := range r.webSocketSvc.GetOnlineUsers() {
			if userID != int(actorID) {
				if err := r.webSocketSvc.SendToUser(userID, event); err != nil {
					log.Printf("Failed to publish ride change for ride %d: %v", rideID, err)
				}
			}
		}
	})
}

func (r *RideSvc) CreateRide(userID uint, req models.CreateRideReq) (*models.RideResp, error) {
	if req.DepartureTime.Before(time.Now().UTC()) {
		return nil, fmt.Errorf("departure time must be in the future")
	}

	if req.Price != nil && *req.Price < 0 {
		return nil, fmt.Errorf("price cannot be negative")
	}

	if r.driverVerificationRequired {
		if _, err := approvedRideVehicle(r.db, userID, req.CarNumber); err != nil {
			return nil, err
		}
	}

	fromLat, fromLng, err := r.getCoordinates(req.FromLocation)
	if err != nil {
		return nil, fmt.Errorf("failed to get coordinates for from location: %v", err)
	}

	toLat, toLng, err := r.getCoordinates(req.ToLocation)
	if err != nil {
		return nil, fmt.Errorf("failed to get coordinates for to location: %v", err)
	}

	ride := models.Ride{
		UserID:         userID,
		CarNumber:      req.CarNumber,
		CarModel:       req.CarModel,
		PassengerCount: req.PassengerCount,
		Price:          req.Price,
		FromLocation:   req.FromLocation,
		ToLocation:     req.ToLocation,
		FromLatitude:   fromLat,
		FromLongitude:  fromLng,
		ToLatitude:     toLat,
		ToLongitude:    toLng,
		DepartureTime:  req.DepartureTime,
		Status:         "active",
	}

	if err := r.storeNewRide(&ride); err != nil {
		return nil, err
	}
	r.publishRideChange(userID, ride.ID, "created")

	var user models.User
	if err := r.db.First(&user, userID).Error; err != nil {
		return nil, err
	}

	return &models.RideResp{
		Ride:           ride,
		User:           user,
		AvailableSeats: ride.PassengerCount,
	}, nil
}

func (r *RideSvc) storeNewRide(ride *models.Ride) error {
	if !r.driverVerificationRequired {
		return r.db.Create(ride).Error
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		// Check again after geocoding, under the same lock used by admin decisions.
		if err := lockDriverProfile(tx, int(ride.UserID)); err != nil {
			if errors.Is(err, ErrDriverAdminTarget) {
				return ErrDriverNotVerified
			}
			return fmt.Errorf("%w: %w", ErrDriverVerificationUnavailable, err)
		}
		vehicleID, err := approvedRideVehicle(tx, ride.UserID, ride.CarNumber)
		if err != nil {
			return err
		}
		ride.VerifiedVehicleID = &vehicleID
		return tx.Create(ride).Error
	})
}

type rideVehicleApprovals struct {
	Plate              string
	Model              string
	RegistrationExpiry string
	InsuranceExpiry    string
}

func (v rideVehicleApprovals) complete(licenceExpiry string) bool {
	return licenceExpiry != "" && v.RegistrationExpiry != "" && v.InsuranceExpiry != ""
}

func currentDriverApprovals(db *gorm.DB, userID uint) (string, map[uint]rideVehicleApprovals, error) {
	var documents []struct {
		Kind      verification.DocumentKind
		VehicleID *uint
		Plate     string
		Model     string
		ExpiresOn time.Time
	}
	err := latestApprovedDriverDocuments(db).
		Select("d.kind, v.id AS vehicle_id, COALESCE(v.registration_plate, '') AS plate, COALESCE(v.model, '') AS model, a.expires_on").
		Joins("LEFT JOIN vehicles v ON v.id = d.vehicle_id AND v.driver_user_id = d.driver_user_id").
		Where("d.driver_user_id = ? AND a.expires_on >= ?", userID, driverReviewDay(db.NowFunc()).Format(time.DateOnly)).
		Find(&documents).Error
	if err != nil {
		return "", nil, err
	}
	var licenceExpiry string
	vehicles := make(map[uint]rideVehicleApprovals)
	for _, d := range documents {
		expiry := d.ExpiresOn.Format(time.DateOnly)
		if d.Kind == verification.DrivingLicence {
			licenceExpiry = expiry
			continue
		}
		if d.VehicleID == nil {
			continue
		}
		vehicle := vehicles[*d.VehicleID]
		vehicle.Plate, vehicle.Model = d.Plate, d.Model
		switch d.Kind {
		case verification.Registration:
			vehicle.RegistrationExpiry = expiry
		case verification.Insurance:
			vehicle.InsuranceExpiry = expiry
		}
		vehicles[*d.VehicleID] = vehicle
	}
	return licenceExpiry, vehicles, nil
}

func approvedRideVehicle(db *gorm.DB, userID uint, carNumber string) (uint, error) {
	plate := verification.NormalizePlate(carNumber)
	if plate == "" {
		return 0, ErrDriverNotVerified
	}
	licenceExpiry, vehicles, err := currentDriverApprovals(db, userID)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrDriverVerificationUnavailable, err)
	}
	var matched uint
	for id, vehicle := range vehicles {
		if id > matched && vehicle.complete(licenceExpiry) && verification.NormalizePlate(vehicle.Plate) == plate {
			matched = id
		}
	}
	if matched == 0 {
		return 0, ErrDriverNotVerified
	}
	return matched, nil
}

func (r *RideSvc) DeleteRide(userID, rideID uint) error {
	var ride models.Ride
	if err := r.db.First(&ride, rideID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("ride not found")
		}
		return err
	}

	if ride.UserID != userID {
		return fmt.Errorf("you can only delete your own rides")
	}

	var passengerIDs []uint
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", rideID, "active").
			Pluck("passenger_id", &passengerIDs).Error; err != nil {
			return err
		}
		if err := tx.Where("ride_id = ?", rideID).Delete(&models.RideChat{}).Error; err != nil {
			return err
		}

		if err := tx.Where("ride_id = ?", rideID).Delete(&models.RidePassenger{}).Error; err != nil {
			return err
		}

		result := tx.Delete(&ride)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("ride not found")
		}
		return nil
	}); err != nil {
		return err
	}
	r.publishRideChange(userID, rideID, "cancelled")
	r.afterRideCommit(func(_ *gorm.DB) {
		if r.notificationSvc != nil {
			for _, passengerID := range passengerIDs {
				if err := r.notificationSvc.CreateRideDeletedNotification(passengerID, rideID, userID); err != nil {
					log.Printf("Failed to create ride deleted notification: %v", err)
				}
			}
		}
	})
	return nil
}

func (r *RideSvc) CancelRide(ctx context.Context, userID, rideID uint) error {
	data, err := json.Marshal(models.NotificationData{RideID: rideID, UserID: userID, ActionType: "cancel"})
	if err != nil {
		return ErrRideCancellationFailed
	}
	var notices []models.Notification
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ride models.Ride
		// Join and cancel lock the same ride row before reading its active seats.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "status").Where("id = ? AND user_id = ?", rideID, userID).Take(&ride).Error; err != nil {
			return err
		}
		if !ride.SharesContactDetails() {
			return ErrRideCancellationConflict
		}
		if err := tx.Model(&ride).Update("status", "cancelled").Error; err != nil {
			return err
		}
		var passengers []models.RidePassenger
		if err := tx.Model(&passengers).Where("ride_id = ? AND status = ?", rideID, "active").
			Clauses(clause.Returning{Columns: []clause.Column{{Name: "passenger_id"}}}).
			Update("status", "cancelled").Error; err != nil {
			return err
		}
		recipients := make(map[uint]struct{}, len(passengers))
		for _, passenger := range passengers {
			if _, sent := recipients[passenger.PassengerID]; sent {
				continue
			}
			recipients[passenger.PassengerID] = struct{}{}
			notices = append(notices, models.Notification{
				UserID: passenger.PassengerID, Type: models.NotificationTypeRideCancelled, Title: "Ride cancelled",
				Message: "The driver cancelled the ride you joined.", Data: data,
			})
		}
		if len(notices) == 0 {
			return nil
		}
		return tx.CreateInBatches(&notices, 100).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrRideCancellationConflict) {
			return err
		}
		return fmt.Errorf("%w: %w", ErrRideCancellationFailed, err)
	}
	r.publishRideChange(userID, rideID, "cancelled")
	if notifier, ok := r.notificationSvc.(*NotificationSvc); ok && notifier != nil {
		r.afterRideCommit(func(_ *gorm.DB) {
			for i := range notices {
				notifier.deliverNotification(&notices[i])
			}
		})
	}
	return nil
}

func (r *RideSvc) GetRidesByUser(userID uint) ([]models.Ride, error) {
	var rides []models.Ride
	err := r.db.Where("user_id = ?", userID).Order("created_at DESC").Find(&rides).Error
	return rides, err
}

func (r *RideSvc) GetRideByID(rideID uint) (*models.RideResp, error) {
	var ride models.Ride
	if err := r.db.Preload("User").First(&ride, rideID).Error; err != nil {
		return nil, err
	}

	var joinedCount int64
	r.db.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", rideID, "active").Count(&joinedCount)

	joinedUsers, err := r.getJoinedUsers(rideID)
	if err != nil {
		joinedUsers = []models.User{}
	}

	return &models.RideResp{
		Ride:           ride,
		User:           ride.User,
		JoinedUsers:    joinedUsers,
		AvailableSeats: ride.PassengerCount - int(joinedCount),
	}, nil
}

func (r *RideSvc) GetRideDetail(ctx context.Context, userID, rideID uint) (models.RideDetail, error) {
	var detail models.RideDetail
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ride models.Ride
		if err := tx.Preload("User").Take(&ride, rideID).Error; err != nil {
			return err
		}
		if ride.User.ID == 0 || ride.User.AccountDeletedAt != nil {
			return gorm.ErrRecordNotFound
		}

		var passengers []models.RidePassenger
		if err := tx.Preload("Passenger").
			Where("ride_id = ? AND status = ?", rideID, "active").
			Order("created_at, id").Find(&passengers).Error; err != nil {
			return err
		}
		for _, p := range passengers {
			if p.PassengerID == userID && p.Passenger.AccountDeletedAt == nil {
				detail.MyRole = "passenger"
				break
			}
		}
		if ride.UserID == userID {
			detail.MyRole = "driver"
		}
		if detail.MyRole == "" && ((ride.Status != "active" && ride.Status != "scheduled") ||
			ride.DepartureTime.Before(tx.NowFunc())) {
			return gorm.ErrRecordNotFound
		}

		share := ride.SharesContactDetails()
		detail.Driver = rideContact(ride.User, "driver", ride.CreatedAt, share && detail.MyRole == "passenger")
		plate := maskRidePlate(ride.CarNumber)
		detail.Ride = models.RideDetailSummary{
			ID: ride.ID, UserID: ride.UserID, CarNumber: plate, MaskedPlate: plate, CarModel: ride.CarModel,
			PassengerCount: ride.PassengerCount, Price: ride.Price,
			FromLocation: ride.FromLocation, FromLatitude: ride.FromLatitude, FromLongitude: ride.FromLongitude,
			ToLocation: ride.ToLocation, ToLatitude: ride.ToLatitude, ToLongitude: ride.ToLongitude,
			Pickup: ride.PickupPoint(), Destination: ride.DestinationPoint(), DepartureTime: ride.DepartureTime.UTC(),
			Status: ride.Status, Driver: detail.Driver,
		}
		detail.AvailableSeats = max(0, ride.PassengerCount-len(passengers))
		detail.HasPassengers = len(passengers) > 0
		if detail.MyRole != "" {
			detail.Roster = append(detail.Roster, detail.Driver)
			for _, p := range passengers {
				if p.Passenger.ID != 0 && p.Passenger.AccountDeletedAt == nil {
					contact := rideContact(p.Passenger, "passenger", p.CreatedAt, share && detail.MyRole == "driver")
					detail.Roster = append(detail.Roster, contact)
					detail.JoinedUsers = append(detail.JoinedUsers, contact)
				}
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return detail, err
}

func rideContact(user models.User, role string, joinedAt time.Time, phoneVisible bool) models.RideContact {
	contact := models.RideContact{
		ID: user.ID, FullName: user.FullName, AvatarURL: user.AvatarURL, Role: role, JoinedAt: joinedAt.UTC(),
	}
	if phoneVisible {
		contact.Phone = &user.Phone
	}
	return contact
}

func (r *RideSvc) SearchRides(from, to string, req *models.SearchByLocationReq) ([]models.RideResp, error) {
	now := time.Now()
	var rides []models.Ride
	var err error

	if req != nil && req.FromLatitude != 0 && req.ToLatitude != 0 {
		if req.RadiusKM <= 0 {
			req.RadiusKM = 5.0
		}

		err = r.db.Preload("User").
			Where("departure_time >= ? AND status = ?", now, "active").
			Order("departure_time ASC").
			Find(&rides).Error
		if err != nil {
			return nil, err
		}

		var filteredRides []models.RideResp
		for _, ride := range rides {
			var joinedCount int64
			r.db.Model(&models.RidePassenger{}).
				Where("ride_id = ? AND status = ?", ride.ID, "active").
				Count(&joinedCount)

			fromDistance := r.calculateDistance(
				req.FromLatitude, req.FromLongitude,
				ride.FromLatitude, ride.FromLongitude,
			)
			toDistance := r.calculateDistance(
				req.ToLatitude, req.ToLongitude,
				ride.ToLatitude, ride.ToLongitude,
			)

			if fromDistance <= req.RadiusKM && toDistance <= req.RadiusKM {
				filteredRides = append(filteredRides, models.RideResp{
					Ride:           ride,
					User:           ride.User,
					AvailableSeats: ride.PassengerCount - int(joinedCount),
					HasPassengers:  joinedCount > 0,
				})
			}
		}
		return filteredRides, nil
	}

	err = r.db.Preload("User").
		Where("status = ? AND departure_time > ? AND UPPER(from_location) LIKE UPPER(?) AND UPPER(to_location) LIKE UPPER(?)",
			"active", now, "%"+from+"%", "%"+to+"%").
		Find(&rides).Error
	if err != nil {
		return nil, err
	}

	var rideResponses []models.RideResp
	for _, ride := range rides {
		var joinedCount int64
		r.db.Model(&models.RidePassenger{}).
			Where("ride_id = ? AND status = ?", ride.ID, "active").
			Count(&joinedCount)

		rideResponses = append(rideResponses, models.RideResp{
			Ride:           ride,
			User:           ride.User,
			AvailableSeats: ride.PassengerCount - int(joinedCount),
		})
	}

	return rideResponses, nil
}

func (r *RideSvc) GetNearbyRides(userID uint, req models.NearbyRidesReq) ([]models.RideResp, error) {
	if req.RadiusKM <= 0 {
		req.RadiusKM = 10
	}
	if req.MaxRouteDeviationKM <= 0 {
		req.MaxRouteDeviationKM = 3.0
	}
	if req.WindowHours == 0 {
		req.WindowHours = 24
	}

	now := time.Now()
	fromBox, fromArgs := nearbyBox("from", req.FromLatitude, req.FromLongitude, req.RadiusKM)
	match := "departure_time <= ? AND " + fromBox
	args := append([]any{now.Add(time.Duration(req.WindowHours) * time.Hour)}, fromArgs...)
	if !req.PickupOnly {
		toBox, toArgs := nearbyBox("to", req.ToLatitude, req.ToLongitude, req.RadiusKM)
		match += " AND " + toBox
		args = append(args, toArgs...)
	}
	match = "(" + match + ")"
	if userID != 0 {
		membership := r.db.Model(&models.RidePassenger{}).Select("1").
			Where("ride_passengers.ride_id = rides.id AND passenger_id = ? AND status = ?", userID, "active")
		match = "(user_id = ? OR EXISTS (?) OR " + match + ")"
		args = append([]any{userID, membership}, args...)
	}

	var rides []models.Ride
	err := r.db.Preload("User").
		Where("departure_time >= ? AND status IN ?", now, []string{"active", "scheduled"}).
		Where(match, args...).
		Order("created_at DESC, id DESC").
		Find(&rides).Error
	if err != nil {
		return nil, err
	}

	rideResponses := make([]models.RideResp, 0)
	isLive := false
	for _, ride := range rides {
		var passengers struct {
			JoinedCount int
			CallerCount int
		}
		if err := r.db.Model(&models.RidePassenger{}).
			Select("COUNT(*) AS joined_count, COUNT(CASE WHEN passenger_id = ? THEN 1 END) AS caller_count", userID).
			Where("ride_id = ? AND status = ?", ride.ID, "active").
			Scan(&passengers).Error; err != nil {
			return nil, err
		}

		response := models.RideResp{
			Ride:           ride,
			User:           ride.User,
			AvailableSeats: ride.PassengerCount - passengers.JoinedCount,
			HasPassengers:  passengers.JoinedCount > 0,
		}
		switch {
		case userID != 0 && ride.UserID == userID:
			response.MyRole, response.MyStatus = "driver", ride.Status
		case userID != 0 && passengers.CallerCount > 0:
			response.MyRole, response.MyStatus = "passenger", "active"
		}

		var ms MatchScore
		if req.PickupOnly {
			ms.PickupDistance = haversineDistance(req.FromLatitude, req.FromLongitude, ride.FromLatitude, ride.FromLongitude)
			ms.Score = ms.PickupDistance
		} else {
			ms = CalculateMatchScore(
				req.FromLatitude, req.FromLongitude, req.ToLatitude, req.ToLongitude,
				ride.FromLatitude, ride.FromLongitude, ride.ToLatitude, ride.ToLongitude,
			)
		}
		withinRadius := ms.PickupDistance <= req.RadiusKM && ms.DropoffDistance <= req.RadiusKM
		if response.MyRole == "" && (!withinRadius || ms.RouteDeviation > req.MaxRouteDeviationKM) {
			continue
		}
		response.MatchScore = ms.Score
		response.PickupDistanceKm = ms.PickupDistance
		response.DropoffDistanceKm = ms.DropoffDistance
		if math.IsNaN(ms.Score) {
			// Legacy owned rides can be shown even if their stored coordinates are invalid.
			response.MatchScore, response.PickupDistanceKm, response.DropoffDistanceKm = 0, 0, 0
		} else {
			heading := rideHeading(ride.FromLatitude, ride.FromLongitude, ride.ToLatitude, ride.ToLongitude)
			distance := int(math.Round(ms.PickupDistance * 1000))
			response.HeadingDeg, response.DistanceM = &heading, &distance
		}
		response.IsLive = &isLive
		rideResponses = append(rideResponses, response)
	}

	sort.SliceStable(rideResponses, func(i, j int) bool {
		first, second := rideResponses[i], rideResponses[j]
		if (first.MyRole == "") != (second.MyRole == "") {
			return first.MyRole != ""
		}
		if first.MyRole != "" {
			return first.Ride.DepartureTime.Before(second.Ride.DepartureTime)
		}
		return first.MatchScore < second.MatchScore
	})

	if len(rideResponses) > 30 {
		rideResponses = rideResponses[:30]
	}
	return rideResponses, nil
}

func (r *RideSvc) JoinRide(userID, rideID uint) error {
	var ride models.Ride
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// The ride row serializes all attempts to reserve a seat on this ride.
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "user_id", "status", "passenger_count").
			Where("id = ?", rideID).Take(&ride).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("ride not found")
		}
		if err != nil {
			return err
		}

		if ride.UserID == userID {
			return fmt.Errorf("cannot join your own ride")
		}

		if ride.Status != "active" {
			return fmt.Errorf("ride is not active")
		}

		var existing models.RidePassenger
		err = tx.Where("ride_id = ? AND passenger_id = ? AND status = ?", rideID, userID, "active").Take(&existing).Error
		if err == nil {
			return fmt.Errorf("you have already joined this ride")
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var joinedCount int64
		if err := tx.Model(&models.RidePassenger{}).
			Where("ride_id = ? AND status = ?", rideID, "active").Count(&joinedCount).Error; err != nil {
			return err
		}

		if joinedCount >= int64(ride.PassengerCount) {
			return fmt.Errorf("no available seats")
		}

		return tx.Create(&models.RidePassenger{
			RideID:      rideID,
			PassengerID: userID,
			Status:      "active",
		}).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	r.afterRideCommit(func(db *gorm.DB) { r.rideJoined(db, ride.UserID, rideID, userID) })
	r.publishRideChange(userID, rideID, "joined")
	return nil
}

func (r *RideSvc) rideJoined(db *gorm.DB, driverID, rideID, userID uint) {
	if r.notificationSvc != nil {
		var user models.User
		passengerName := "Unknown User"
		if err := db.First(&user, userID).Error; err == nil {
			passengerName = user.FullName
		}
		if err := r.notificationSvc.CreateRideJoinNotification(driverID, rideID, userID, passengerName); err != nil {
			log.Printf("Failed to create ride join notification: %v", err)
		}
	}

	if r.webSocketSvc != nil {
		wsMsg := WSMessage{
			Type:    "chat_room_update",
			Title:   "Chat Available",
			Message: "New chat available",
			Data: map[string]interface{}{
				"ride_id": rideID,
				"action":  "passenger_joined",
			},
		}

		if err := r.webSocketSvc.SendToUser(int(driverID), wsMsg); err != nil {
			log.Printf("Failed to notify driver about new chat: %v", err)
		}

		if err := r.webSocketSvc.SendToUser(int(userID), wsMsg); err != nil {
			log.Printf("Failed to notify passenger about new chat: %v", err)
		}
	}
}

func (r *RideSvc) LeaveRide(userID, rideID uint) error {
	var ride models.Ride
	if err := r.db.First(&ride, rideID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("ride not found")
		}
		return err
	}

	if ride.UserID == userID {
		return fmt.Errorf("you cannot leave your own ride, use delete instead")
	}

	var passenger models.RidePassenger
	err := r.db.Where("ride_id = ? AND passenger_id = ? AND status = ?", rideID, userID, "active").First(&passenger).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("you have not joined this ride")
		}
		return err
	}

	if err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("status = ?", "active").Delete(&passenger)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("you have not joined this ride")
		}

		return nil
	}); err != nil {
		return err
	}
	r.afterRideCommit(func(db *gorm.DB) { r.rideLeft(db, ride.UserID, rideID, userID) })
	r.publishRideChange(userID, rideID, "left")
	return nil
}

func (r *RideSvc) rideLeft(db *gorm.DB, driverID, rideID, userID uint) {
	if r.notificationSvc != nil {
		var user models.User
		userName := "Unknown User"
		if err := db.First(&user, userID).Error; err == nil {
			userName = user.FullName
		}
		if err := r.notificationSvc.CreateRideLeaveNotification(driverID, rideID, userID, userName); err != nil {
			log.Printf("Failed to create ride leave notification: %v", err)
		}
	}

	if r.webSocketSvc != nil {
		wsMsg := WSMessage{
			Type:    "chat_room_update",
			Title:   "Chat Removed",
			Message: "Chat no longer available",
			Data: map[string]interface{}{
				"ride_id": rideID,
				"action":  "passenger_left",
			},
		}

		if err := r.webSocketSvc.SendToUser(int(driverID), wsMsg); err != nil {
			log.Printf("Failed to notify driver: %v", err)
		}

		if err := r.webSocketSvc.SendToUser(int(userID), wsMsg); err != nil {
			log.Printf("Failed to notify passenger: %v", err)
		}
	}
}

func (r *RideSvc) GetAllUserRides(userID uint) ([]models.RideResp, error) {
	createdRides, err := r.getCreatedRidesDetailed(userID)
	if err != nil {
		return nil, err
	}
	joinedRides, err := r.getJoinedRidesDetailed(userID)
	if err != nil {
		return nil, err
	}

	allRides := append(createdRides, joinedRides...)
	return allRides, nil
}

func (r *RideSvc) GetAllRides() ([]models.RideResp, error) {
	var rides []models.Ride
	err := r.db.Preload("User").Order("created_at DESC").Find(&rides).Error
	if err != nil {
		return nil, err
	}

	var rideResponses []models.RideResp
	for _, ride := range rides {
		var joinedCount int64
		r.db.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", ride.ID, "active").Count(&joinedCount)

		rideResponses = append(rideResponses, models.RideResp{
			Ride:           ride,
			User:           ride.User,
			AvailableSeats: ride.PassengerCount - int(joinedCount),
		})
	}

	return rideResponses, nil
}

func (r *RideSvc) getCreatedRidesDetailed(userID uint) ([]models.RideResp, error) {
	var rides []models.Ride
	err := r.db.Preload("User").Where("user_id = ?", userID).Order("created_at DESC").Find(&rides).Error
	if err != nil {
		return nil, err
	}

	var rideResponses []models.RideResp
	for _, ride := range rides {
		var joinedCount int64
		r.db.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", ride.ID, "active").Count(&joinedCount)

		joinedUsers, err := r.getJoinedUsers(ride.ID)
		if err != nil {
			joinedUsers = []models.User{}
		}

		rideResponses = append(rideResponses, models.RideResp{
			Ride:           ride,
			User:           ride.User,
			JoinedUsers:    joinedUsers,
			AvailableSeats: ride.PassengerCount - int(joinedCount),
			HasPassengers:  joinedCount > 0,
			MyRole:         "driver",
		})
	}

	return rideResponses, nil
}

func (r *RideSvc) getJoinedRidesDetailed(userID uint) ([]models.RideResp, error) {
	var rides []models.Ride
	err := r.db.Preload("User").
		Joins("JOIN ride_passengers ON rides.id = ride_passengers.ride_id").
		Where("ride_passengers.passenger_id = ? AND ride_passengers.status = ?", userID, "active").
		Order("rides.created_at DESC").
		Find(&rides).Error

	if err != nil {
		return nil, err
	}

	var rideResponses []models.RideResp
	for _, ride := range rides {
		var joinedCount int64
		r.db.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", ride.ID, "active").Count(&joinedCount)

		rideResponses = append(rideResponses, models.RideResp{
			Ride:           ride,
			User:           ride.User,
			AvailableSeats: ride.PassengerCount - int(joinedCount),
			HasPassengers:  joinedCount > 0,
			MyRole:         "passenger",
		})
	}

	return rideResponses, nil
}

func (r *RideSvc) getJoinedUsers(rideID uint) ([]models.User, error) {
	var users []models.User
	err := r.db.Select("users.*").Joins("JOIN ride_passengers ON users.id = ride_passengers.passenger_id").
		Where("ride_passengers.ride_id = ? AND ride_passengers.status = ?", rideID, "active").
		Find(&users).Error

	return users, err
}

func (r *RideSvc) calculateDistance(lat1, lon1, lat2, lon2 float64) float64 {
	return haversineDistance(lat1, lon1, lat2, lon2)
}

func (r *RideSvc) getCoordinates(address string) (float64, float64, error) {
	apiKey := os.Getenv("GOOGLE_MAPS_API_KEY")
	if apiKey == "" {
		return 0, 0, fmt.Errorf("google Maps API key not configured")
	}

	baseURL := "https://maps.googleapis.com/maps/api/geocode/json"
	params := url.Values{}
	params.Add("address", address)
	params.Add("key", apiKey)
	params.Add("region", "in")

	ctx := context.Background()
	if r.rideAfterCommit != nil {
		bounded, cancel := context.WithTimeout(r.db.Statement.Context, 5*time.Second)
		defer cancel()
		ctx = bounded
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"?"+params.Encode(), nil)
	if err != nil {
		return 0, 0, err
	}
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		if requestError, ok := err.(*url.Error); ok {
			return 0, 0, requestError.Err
		}
		return 0, 0, err
	}
	defer resp.Body.Close()

	var result struct {
		Status  string `json:"status"`
		Results []struct {
			Geometry struct {
				Location struct {
					Lat float64 `json:"lat"`
					Lng float64 `json:"lng"`
				} `json:"location"`
			} `json:"geometry"`
		} `json:"results"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, 0, err
	}

	if result.Status != "OK" || len(result.Results) == 0 {
		return 0, 0, fmt.Errorf("location not found: %s", address)
	}

	location := result.Results[0].Geometry.Location
	return location.Lat, location.Lng, nil
}

func (r *RideSvc) StartRide(userID, rideID uint, req models.StartRideReq) error {
	var ride models.Ride
	if err := r.db.First(&ride, rideID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("ride not found")
		}
		return err
	}

	if ride.UserID != userID {
		return fmt.Errorf("only the ride creator can start the ride")
	}

	if ride.Status != "active" {
		return fmt.Errorf("ride is not in active state")
	}

	if ride.StartedAt != nil {
		return fmt.Errorf("ride has already been started")
	}

	now := time.Now()

	var passengers []models.RidePassenger
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ride).Where("status = ? AND started_at IS NULL", "active").Updates(map[string]interface{}{
			"status":             "started",
			"started_at":         &now,
			"estimated_duration": req.EstimatedDuration,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("ride is not in active state")
		}

		return tx.Where("ride_id = ? AND status = ?", rideID, "active").Find(&passengers).Error
	}); err != nil {
		return err
	}
	r.publishRideChange(userID, rideID, "updated")
	r.afterRideCommit(func(_ *gorm.DB) {
		if r.notificationSvc != nil {
			for _, passenger := range passengers {
				if err := r.notificationSvc.CreateRideStartedNotification(passenger.PassengerID, rideID, userID); err != nil {
					log.Printf("Failed to create ride started notification: %v", err)
				}
			}
		}
	})
	return nil
}

func (r *RideSvc) CompleteRide(userID, rideID uint) error {
	var ride models.Ride
	if err := r.db.First(&ride, rideID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("ride not found")
		}
		return err
	}

	if ride.UserID != userID {
		return fmt.Errorf("only the ride creator can complete the ride")
	}

	if ride.Status != "started" {
		return fmt.Errorf("ride must be started before it can be completed")
	}

	if ride.CompletedAt != nil {
		return fmt.Errorf("ride has already been completed")
	}

	changed, err := r.completeRide(context.Background(), ride, time.Now(), false)
	if err != nil {
		return err
	}
	if !changed {
		return fmt.Errorf("ride must be started before it can be completed")
	}
	r.publishRideChange(userID, rideID, "updated")
	return nil
}

func (r *RideSvc) GetRideProgress(userID, rideID uint) (*models.RideProgressResp, error) {
	membership := r.db.Model(&models.RidePassenger{}).Select("1").
		Where("ride_id = rides.id AND passenger_id = ? AND status = ?", userID, "active")
	var ride models.Ride
	if err := r.db.Where("(rides.user_id = ? OR EXISTS (?))", userID, membership).First(&ride, rideID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRideProgressNotFound
		}
		return nil, err
	}

	if ride.Status != "started" {
		return nil, fmt.Errorf("ride is not currently active")
	}

	if ride.StartedAt == nil {
		return nil, fmt.Errorf("ride start time not available")
	}

	elapsedMinutes := int(time.Since(*ride.StartedAt).Minutes())
	remainingTime := ride.EstimatedDuration - elapsedMinutes
	if remainingTime < 0 {
		remainingTime = 0
	}

	progressPercent := 0.0
	if ride.EstimatedDuration > 0 {
		progressPercent = float64(elapsedMinutes) / float64(ride.EstimatedDuration) * 100
		if progressPercent > 100 {
			progressPercent = 100
		}
	}

	return &models.RideProgressResp{
		RideID:            ride.ID,
		Status:            ride.Status,
		StartedAt:         ride.StartedAt,
		EstimatedDuration: ride.EstimatedDuration,
		RemainingTime:     remainingTime,
		ProgressPercent:   progressPercent,
	}, nil
}

func (r *RideSvc) GetActiveRidesForUser(userID uint) ([]models.RideProgressResp, error) {
	var rides []models.Ride
	err := r.db.Joins("JOIN ride_passengers ON rides.id = ride_passengers.ride_id").
		Where("ride_passengers.passenger_id = ? AND rides.status = ? AND ride_passengers.status = ?",
			userID, "started", "active").
		Find(&rides).Error

	if err != nil {
		return nil, err
	}

	var progressList []models.RideProgressResp
	for _, ride := range rides {
		if ride.StartedAt == nil {
			continue
		}

		elapsedMinutes := int(time.Since(*ride.StartedAt).Minutes())
		remainingTime := ride.EstimatedDuration - elapsedMinutes
		if remainingTime < 0 {
			remainingTime = 0
		}

		progressPercent := 0.0
		if ride.EstimatedDuration > 0 {
			progressPercent = float64(elapsedMinutes) / float64(ride.EstimatedDuration) * 100
			if progressPercent > 100 {
				progressPercent = 100
			}
		}

		progressList = append(progressList, models.RideProgressResp{
			RideID:            ride.ID,
			Status:            ride.Status,
			StartedAt:         ride.StartedAt,
			EstimatedDuration: ride.EstimatedDuration,
			RemainingTime:     remainingTime,
			ProgressPercent:   progressPercent,
		})
	}

	return progressList, nil
}

func (r *RideSvc) CleanupExpiredRides() error {
	return r.expireUnstartedRides(context.Background(), time.Now())
}
