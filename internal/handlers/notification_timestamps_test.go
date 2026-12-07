package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNotificationListTimestamps(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.Notification{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	created := time.Date(2025, 11, 2, 9, 0, 0, 0, time.FixedZone("fixture", 19800))
	updated := created.Add(time.Hour)
	require.NoError(t, db.Create(&models.Notification{
		UserID: 1, Type: "ride_started", Title: "Ride started", Message: "Fixture",
		Data: json.RawMessage(`{"ride_id":12}`), CreatedAt: created, UpdatedAt: updated,
	}).Error)
	require.NoError(t, db.Exec(
		"INSERT INTO notifications (user_id, type, title, message, read) VALUES (?, ?, ?, ?, ?)",
		1, "legacy", "Legacy row", "Fixture", false,
	).Error)
	require.NoError(t, db.Create(&models.Notification{
		UserID: 2, Type: "ride_started", Title: "Another account", Message: "Fixture",
	}).Error)

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(1, "fixture@example.test")
	require.NoError(t, err)
	router := gin.New()
	handler := NewNotificationHandler(services.NewNotificationSvc(db, nil))
	router.GET("/notifications", middleware.AuthMiddleware(jwt), handler.GetNotifications)
	req := httptest.NewRequest(http.MethodGet, "/notifications", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	var envelope struct {
		Data struct {
			Notifications []struct {
				CreatedAt        string          `json:"created_at"`
				UpdatedAt        string          `json:"updated_at"`
				Data             json.RawMessage `json:"data"`
				TimestampUnknown bool            `json:"timestamp_unknown"`
			}
			UnreadCount int `json:"unread_count"`
		}
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &envelope))
	rows := envelope.Data.Notifications
	require.Len(t, rows, 2)
	require.Equal(t, 2, envelope.Data.UnreadCount)
	require.Equal(t, "2025-11-02T03:30:00Z", rows[0].CreatedAt)
	require.Equal(t, "2025-11-02T04:30:00Z", rows[0].UpdatedAt)
	require.JSONEq(t, `{"ride_id":12}`, string(rows[0].Data))
	require.False(t, rows[0].TimestampUnknown)
	require.True(t, rows[1].TimestampUnknown)
	require.Equal(t, "0001-01-01T00:00:00Z", rows[1].CreatedAt)
}
