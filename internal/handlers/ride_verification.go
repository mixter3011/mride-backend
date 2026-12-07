package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func NewRideDriverVerificationHandler(service *services.RideSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		id, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize-1)
		if err != nil || id == 0 {
			rideVerificationError(c, http.StatusBadRequest, "invalid_ride_id", "Ride ID must be a positive integer")
			return
		}

		summary, err := service.GetDriverVerification(c.Request.Context(), uint(id), c.GetInt("user_id"))
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			rideVerificationError(c, http.StatusNotFound, "ride_not_found", "Ride not found")
		case err != nil:
			rideVerificationError(c, http.StatusInternalServerError, "driver_verification_failed", "Could not retrieve driver verification")
		default:
			utils.SuccJSON(c, "Driver verification summary retrieved successfully", summary)
		}
	}
}

func rideVerificationError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
