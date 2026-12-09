package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type RideService interface {
	CreateRide(userID uint, req models.CreateRideReq) (*models.RideResp, error)
	DeleteRide(userID, rideID uint) error
	GetAllUserRides(userID uint) ([]models.RideResp, error)
	GetRideByID(rideID uint) (*models.RideResp, error)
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
	rideSvc RideService
}

func NewRideHandler(rideSvc RideService) *RideHandler {
	return &RideHandler{
		rideSvc: rideSvc,
	}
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

	resp, err := h.rideSvc.CreateRide(uint(userID.(int)), req)
	switch {
	case errors.Is(err, services.ErrDriverNotVerified):
		rideVerificationError(c, http.StatusForbidden, "driver_not_verified", "Use a vehicle with current driver document approvals to create a ride")
		return
	case errors.Is(err, services.ErrDriverVerificationUnavailable):
		rideVerificationError(c, http.StatusServiceUnavailable, "driver_verification_unavailable", "Could not check driver verification")
		return
	case err != nil:
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Ride created successfully", resp)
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
	rideIDStr := c.Param("id")
	rideID, err := strconv.Atoi(rideIDStr)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid ride ID")
		return
	}

	resp, err := h.rideSvc.GetRideByID(uint(rideID))
	if err != nil {
		utils.ErrJSON(c, http.StatusNotFound, "Ride not found")
		return
	}

	utils.SuccJSON(c, "Ride retrieved successfully", resp)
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
	for _, field := range []struct {
		name  string
		value *float64
		max   float64
	}{
		{"from_lat", &req.FromLatitude, 90},
		{"from_lng", &req.FromLongitude, 180},
		{"to_lat", &req.ToLatitude, 90},
		{"to_lng", &req.ToLongitude, 180},
		{"radius", &req.RadiusKM, math.MaxFloat64},
		{"max_route_deviation_km", &req.MaxRouteDeviationKM, math.MaxFloat64},
	} {
		if raw, ok := c.GetQuery(field.name); ok {
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(value) || math.Abs(value) > field.max {
				utils.ErrJSON(c, http.StatusBadRequest, "Invalid "+field.name)
				return
			}
			*field.value = value
		}
	}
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

	err = h.rideSvc.JoinRide(uint(userID.(int)), uint(rideID))
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Successfully joined the ride", nil)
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

	err = h.rideSvc.LeaveRide(uint(userID.(int)), uint(rideID))
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Successfully left the ride", nil)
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
