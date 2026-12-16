package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type RideService interface {
	CreateRide(userID uint, req models.CreateRideReq) (*models.RideResp, error)
	DeleteRide(userID, rideID uint) error
	CancelRide(ctx context.Context, userID, rideID uint) error
	GetAllUserRides(userID uint) ([]models.RideResp, error)
	GetRideDetail(ctx context.Context, userID, rideID uint) (models.RideDetail, error)
	SearchRides(from, to string, locationReq *models.SearchByLocationReq) ([]models.RideResp, error)
	GetNearbyRides(userID uint, req models.NearbyRidesReq) ([]models.RideResp, error)
	JoinRide(userID, rideID uint) error
	LeaveRide(userID, rideID uint) error
	GetAllRides() ([]models.RideResp, error)
	StartRide(userID, rideID uint, req models.StartRideReq) error
	CompleteRide(userID, rideID uint) error
	GetRideProgress(userID, rideID uint) (*models.RideProgressResp, error)
	GetActiveRidesForUser(userID uint) ([]models.RideProgressResp, error)
}
type RideHandler struct {
	rideSvc     RideService
	idempotency func(context.Context, uint, string, [32]byte, func(*services.RideSvc) ([]byte, error)) ([]byte, error)
}

func NewRideHandler(rideSvc RideService) *RideHandler {
	return &RideHandler{
		rideSvc: rideSvc,
	}
}

func (h *RideHandler) UseRideIdempotency(service *services.RideSvc) {
	h.idempotency = service.RunIdempotentRideMutation
}

func (h *RideHandler) CreateRide(c *gin.Context) {
	var req models.CreateRideReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	if req.FromLocation == req.ToLocation {
		utils.ErrJSON(c, http.StatusBadRequest, "From and to locations cannot be the same")
		return
	}

	caller := uint(userID.(int))
	fingerprintInput := req
	fingerprintInput.DepartureTime = req.DepartureTime.UTC()
	h.writeRideMutation(c, caller, "create", fingerprintInput, "Ride created successfully", func(service RideService) (any, error) {
		return service.CreateRide(caller, req)
	})
}

func (h *RideHandler) writeRideMutation(c *gin.Context, caller uint, operation string, input any, message string, mutate func(RideService) (any, error)) {
	keys := c.Request.Header.Values("Idempotency-Key")
	if len(keys) == 0 {
		data, err := mutate(h.rideSvc)
		if err != nil {
			writeRideMutationError(c, err)
			return
		}
		utils.SuccJSON(c, message, data)
		return
	}
	if len(keys) != 1 || !validRideIdempotencyKey(keys[0]) {
		rideVerificationError(c, http.StatusBadRequest, "invalid_idempotency_key", "Supply one Idempotency-Key of 1 to 128 ASCII letters, digits, dots, dashes, underscores, or colons")
		return
	}
	if h.idempotency == nil {
		writeRideMutationError(c, services.ErrRideIdempotencyUnavailable)
		return
	}
	fingerprint, err := json.Marshal(struct {
		Operation string
		Input     any
	}{operation, input})
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride request")
		return
	}
	body, err := h.idempotency(c.Request.Context(), caller, keys[0], sha256.Sum256(fingerprint), func(service *services.RideSvc) ([]byte, error) {
		data, err := mutate(service)
		if err != nil {
			return nil, err
		}
		return json.Marshal(utils.SuccResp{Message: message, Data: data})
	})
	if err != nil {
		writeRideMutationError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

func validRideIdempotencyKey(key string) bool {
	return len(key) >= 1 && len(key) <= 128 && !strings.ContainsFunc(key, func(ch rune) bool {
		return !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || strings.ContainsRune("._-:", ch))
	})
}

func writeRideMutationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrRideIdempotencyConflict):
		rideVerificationError(c, http.StatusConflict, "idempotency_key_conflict", "Idempotency key already used for a different ride request")
	case errors.Is(err, services.ErrRideIdempotencyUnavailable):
		rideVerificationError(c, http.StatusServiceUnavailable, "idempotency_unavailable", "Ride idempotency is temporarily unavailable")
	case errors.Is(err, services.ErrDriverNotVerified):
		rideVerificationError(c, http.StatusForbidden, "driver_not_verified", "Use a vehicle with current driver document approvals to create a ride")
	case errors.Is(err, services.ErrDriverVerificationUnavailable):
		rideVerificationError(c, http.StatusServiceUnavailable, "driver_verification_unavailable", "Could not check driver verification")
	case errors.Is(err, gorm.ErrRecordNotFound):
		rideVerificationError(c, http.StatusNotFound, "ride_not_found", "Ride not found")
	case errors.Is(err, services.ErrRideCancellationConflict):
		rideVerificationError(c, http.StatusConflict, "ride_not_cancellable", "Ride cannot be cancelled in its current state")
	case errors.Is(err, services.ErrRideCancellationFailed):
		rideVerificationError(c, http.StatusInternalServerError, "ride_cancel_failed", "Could not cancel ride")
	default:
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
	}
}

func (h *RideHandler) CancelRide(c *gin.Context) {
	caller := c.GetInt("user_id")
	if caller <= 0 {
		rideVerificationError(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	rideID, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize-1)
	if err != nil || rideID == 0 {
		rideVerificationError(c, http.StatusBadRequest, "invalid_ride_id", "Ride ID must be a positive integer")
		return
	}
	h.writeRideMutation(c, uint(caller), "cancel", rideID, "Ride cancelled successfully", func(service RideService) (any, error) {
		return nil, service.CancelRide(c.Request.Context(), uint(caller), uint(rideID))
	})
}

func (h *RideHandler) DeleteRide(c *gin.Context) {
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	err = h.rideSvc.DeleteRide(uint(userID.(int)), uint(rideID))
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Ride deleted successfully", nil)
}

func (h *RideHandler) GetMyRides(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	resp, err := h.rideSvc.GetAllUserRides(uint(userID.(int)))
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to fetch user rides")
		return
	}

	utils.SuccJSON(c, "User rides retrieved successfully", resp)
}

func (h *RideHandler) GetRide(c *gin.Context) {
	if detail, ok := h.readRideDetail(c); ok {
		utils.SuccJSON(c, "Ride retrieved successfully", detail)
	}
}

func (h *RideHandler) GetRideRoster(c *gin.Context) {
	detail, ok := h.readRideDetail(c)
	if !ok {
		return
	}
	if detail.MyRole == "" {
		rideVerificationError(c, http.StatusNotFound, "ride_not_found", "Ride not found")
		return
	}
	utils.SuccJSON(c, "Ride roster retrieved successfully", detail.Roster)
}

func (h *RideHandler) readRideDetail(c *gin.Context) (models.RideDetail, bool) {
	c.Header("Cache-Control", "no-store")
	caller := c.GetInt("user_id")
	if caller <= 0 {
		rideVerificationError(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return models.RideDetail{}, false
	}
	rideID, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize-1)
	if err != nil || rideID == 0 {
		rideVerificationError(c, http.StatusBadRequest, "invalid_ride_id", "Ride ID must be a positive integer")
		return models.RideDetail{}, false
	}
	detail, err := h.rideSvc.GetRideDetail(c.Request.Context(), uint(caller), uint(rideID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		rideVerificationError(c, http.StatusNotFound, "ride_not_found", "Ride not found")
	} else if err != nil {
		rideVerificationError(c, http.StatusInternalServerError, "ride_detail_failed", "Could not retrieve ride")
	}
	return detail, err == nil
}

func (h *RideHandler) SearchRides(c *gin.Context) {
	from := c.Query("from")
	to := c.Query("to")

	fromLat := c.Query("from_lat")
	toLat := c.Query("to_lat")

	var rides []models.RideResp
	var err error

	if fromLat != "" && toLat != "" {
		var req models.SearchByLocationReq
		if err := c.ShouldBindQuery(&req); err != nil {
			utils.ErrJSON(c, http.StatusBadRequest, err.Error())
			return
		}

		if req.FromLatitude < -90 || req.FromLatitude > 90 ||
			req.FromLongitude < -180 || req.FromLongitude > 180 ||
			req.ToLatitude < -90 || req.ToLatitude > 90 ||
			req.ToLongitude < -180 || req.ToLongitude > 180 {
			utils.ErrJSON(c, http.StatusBadRequest, "Invalid coordinates")
			return
		}

		rides, err = h.rideSvc.SearchRides("", "", &req)
	} else {
		if from == "" && to == "" {
			utils.ErrJSON(c, http.StatusBadRequest, "At least one search parameter required")
			return
		}
		rides, err = h.rideSvc.SearchRides(from, to, nil)
	}

	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to search rides")
		return
	}

	utils.SuccJSON(c, "Rides retrieved successfully", rides)
}

func (h *RideHandler) GetNearbyRides(c *gin.Context) {
	req := models.NearbyRidesReq{RadiusKM: 10}
	var pickupCoordinates, destinationCoordinates int
	logFields := make([]slog.Attr, 0, 5)
	for _, field := range []struct {
		name, alias string
		value       *float64
		max         float64
		coordinates *int
	}{
		{"from_lat", "from_latitude", &req.FromLatitude, 90, &pickupCoordinates},
		{"from_lng", "from_longitude", &req.FromLongitude, 180, &pickupCoordinates},
		{"to_lat", "to_latitude", &req.ToLatitude, 90, &destinationCoordinates},
		{"to_lng", "to_longitude", &req.ToLongitude, 180, &destinationCoordinates},
		{"radius", "radius_km", &req.RadiusKM, math.MaxFloat64, nil},
		{"max_route_deviation_km", "", &req.MaxRouteDeviationKM, math.MaxFloat64, nil},
	} {
		raw, ok := c.GetQuery(field.name)
		if !ok && field.alias != "" {
			raw, ok = c.GetQuery(field.alias)
		}
		if ok {
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(value) || math.Abs(value) > field.max {
				utils.ErrJSON(c, http.StatusBadRequest, "Invalid "+field.name)
				return
			}
			*field.value = value
			if field.coordinates != nil {
				*field.coordinates++
				logFields = append(logFields, slog.Float64(field.name, math.Round(value*100)/100))
			}
		}
	}
	req.PickupOnly = pickupCoordinates == 2 && destinationCoordinates == 0
	middleware.SetNearbyLogFields(c, logFields)
	if req.RadiusKM <= 0 {
		req.RadiusKM = 10
	}
	if raw, ok := c.GetQuery("window_hours"); ok {
		hours, err := strconv.Atoi(raw)
		if err != nil || hours < 1 || hours > 168 {
			utils.ErrJSON(c, http.StatusBadRequest, "window_hours must be an integer from 1 to 168")
			return
		}
		req.WindowHours = hours
	}

	rides, err := h.rideSvc.GetNearbyRides(uint(c.GetInt("user_id")), req)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to fetch nearby rides")
		return
	}
	if rides == nil {
		rides = []models.RideResp{}
	}
	body, err := json.Marshal(utils.SuccResp{Message: "Nearby rides retrieved successfully", Data: rides})
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to encode nearby rides")
		return
	}
	middleware.SetNearbyLogFields(c, append(logFields, slog.Int("result_count", len(rides))))

	digest := sha256.Sum256(body)
	etag := "\"" + hex.EncodeToString(digest[:]) + "\""
	c.Header("ETag", etag)
	c.Header("Cache-Control", "private, no-cache")
	c.Writer.Header().Add("Vary", "Authorization")
	for _, header := range c.Request.Header.Values("If-None-Match") {
		for _, value := range strings.Split(header, ",") {
			tag := strings.TrimSpace(value)
			if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
				c.Status(http.StatusNotModified)
				return
			}
		}
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

func (h *RideHandler) JoinRide(c *gin.Context) {
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	caller, id := uint(userID.(int)), uint(rideID)
	h.writeRideMutation(c, caller, "join", id, "Successfully joined the ride", func(service RideService) (any, error) {
		return nil, service.JoinRide(caller, id)
	})
}

func (h *RideHandler) LeaveRide(c *gin.Context) {
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	caller, id := uint(userID.(int)), uint(rideID)
	h.writeRideMutation(c, caller, "leave", id, "Successfully left the ride", func(service RideService) (any, error) {
		return nil, service.LeaveRide(caller, id)
	})
}

func (h *RideHandler) GetAllRides(c *gin.Context) {
	rides, err := h.rideSvc.GetAllRides()
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to fetch rides")
		return
	}

	if rides == nil {
		rides = []models.RideResp{}
	}

	utils.SuccJSON(c, "All rides retrieved successfully", rides)
}

func (h *RideHandler) StartRide(c *gin.Context) {
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	var req models.StartRideReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	err = h.rideSvc.StartRide(uint(userID.(int)), uint(rideID), req)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Ride started successfully", nil)
}

func (h *RideHandler) CompleteRide(c *gin.Context) {
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	err = h.rideSvc.CompleteRide(uint(userID.(int)), uint(rideID))
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Ride completed successfully", nil)
}

func (h *RideHandler) GetRideProgress(c *gin.Context) {
	userID := c.GetInt("user_id")
	if userID <= 0 {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil || rideID <= 0 {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	progress, err := h.rideSvc.GetRideProgress(uint(userID), uint(rideID))
	if errors.Is(err, services.ErrRideProgressNotFound) {
		rideVerificationError(c, http.StatusNotFound, "ride_not_found", "Ride not found")
		return
	}
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Ride progress retrieved successfully", progress)
}

func (h *RideHandler) GetActiveRides(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	rides, err := h.rideSvc.GetActiveRidesForUser(uint(userID.(int)))
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to fetch active rides")
		return
	}

	if rides == nil {
		rides = []models.RideProgressResp{}
	}

	utils.SuccJSON(c, "Active rides retrieved successfully", rides)
}
