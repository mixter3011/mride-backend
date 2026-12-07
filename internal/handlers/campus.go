package handlers

import (
	"net/http"

	"mride-backend/internal/models"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

func NewCampusHandler(point *models.PlacePoint) gin.HandlerFunc {
	return func(c *gin.Context) {
		if point == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
				"code": "campus_not_configured", "message": "Campus location is not configured",
			}})
			return
		}
		utils.SuccJSON(c, "Campus location retrieved successfully", point)
	}
}
