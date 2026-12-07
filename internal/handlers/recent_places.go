package handlers

import (
	"net/http"
	"strconv"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

func NewRecentPlacesHandler(rides *services.RideSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "10"))
		if err != nil || limit < 1 || limit > 20 {
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
				"code": "invalid_limit", "message": "Limit must be an integer from 1 to 20",
			}})
			return
		}
		result, err := rides.RecentPlaces(c.Request.Context(), c.GetInt("user_id"), limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
				"code": "recent_places_failed", "message": "Could not retrieve recent places",
			}})
			return
		}
		utils.SuccJSON(c, "Recent places retrieved successfully", result)
	}
}
