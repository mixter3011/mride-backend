package handlers

import (
	"net/http"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

func NewDriverStatusHandler(service *services.DriverSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		status, err := service.Status(c.Request.Context(), c.GetInt("user_id"))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": gin.H{"code": "driver_status_failed", "message": "Could not retrieve driver status"},
			})
			return
		}
		utils.SuccJSON(c, "Driver status retrieved successfully", gin.H{"status": status})
	}
}
