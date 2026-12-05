package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"

	"mride-backend/internal/models"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type rideHistoryService interface {
	GetRideHistory(context.Context, uint, models.RideHistoryQuery) ([]models.RideHistoryItem, error)
}

type rideHistoryCursor struct {
	models.RideHistoryPosition
	Role   string `json:"role"`
	Status string `json:"status"`
}

func NewRideHistoryHandler(service rideHistoryService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetInt("user_id")
		if userID <= 0 {
			rideHistoryError(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}

		filter := models.RideHistoryQuery{Role: c.Query("role"), Status: c.Query("status"), Limit: 20}
		if filter.Role != "created" && filter.Role != "joined" {
			rideHistoryError(c, http.StatusBadRequest, "invalid_role", "Role must be created or joined")
			return
		}
		switch filter.Status {
		case "", "completed", "cancelled", "expired":
		default:
			rideHistoryError(c, http.StatusBadRequest, "invalid_status", "Status must be completed, cancelled, or expired")
			return
		}
		if value, present := c.GetQuery("limit"); present {
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 100 {
				rideHistoryError(c, http.StatusBadRequest, "invalid_limit", "Limit must be an integer from 1 to 100")
				return
			}
			filter.Limit = limit
		}
		if value := c.Query("cursor"); value != "" {
			cursor, valid := decodeRideHistoryCursor(value, filter)
			if !valid {
				rideHistoryError(c, http.StatusBadRequest, "invalid_cursor", "Cursor is invalid for these history filters")
				return
			}
			filter.Before = &cursor.RideHistoryPosition
		}

		rides, err := service.GetRideHistory(c.Request.Context(), uint(userID), filter)
		if err != nil {
			rideHistoryError(c, http.StatusInternalServerError, "ride_history_failed", "Failed to fetch ride history")
			return
		}

		nextCursor := ""
		if len(rides) > filter.Limit {
			rides = rides[:filter.Limit]
			last := rides[len(rides)-1]
			cursor, err := json.Marshal(rideHistoryCursor{
				RideHistoryPosition: models.RideHistoryPosition{DepartureTime: last.DepartureTime, ID: last.ID},
				Role:                filter.Role,
				Status:              filter.Status,
			})
			if err != nil {
				rideHistoryError(c, http.StatusInternalServerError, "ride_history_failed", "Failed to encode ride history cursor")
				return
			}
			nextCursor = base64.RawURLEncoding.EncodeToString(cursor)
		}
		for i := range rides {
			rides[i].DepartureTime = rides[i].DepartureTime.UTC()
		}
		utils.SuccJSON(c, "Ride history retrieved successfully", gin.H{"rides": rides, "next_cursor": nextCursor})
	}
}

func decodeRideHistoryCursor(value string, filter models.RideHistoryQuery) (rideHistoryCursor, bool) {
	var cursor rideHistoryCursor
	if len(value) > 512 {
		return cursor, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(raw, &cursor) != nil {
		return cursor, false
	}
	return cursor, cursor.ID > 0 && !cursor.DepartureTime.IsZero() &&
		cursor.Role == filter.Role && cursor.Status == filter.Status
}

func rideHistoryError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
