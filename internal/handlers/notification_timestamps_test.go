package handlers

import (
	"encoding/json"
	"fmt"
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

func TestNotificationMetadataAndAccountScope(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.Notification{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	svc := services.NewNotificationSvc(db, nil)
	require.NoError(t, svc.CreateChatNotification(1, 9, 3, "Driver"))
	require.NoError(t, svc.CreateSubscriptionChatNotification(1, 9, 3, "Driver"))
	fixtures := []models.Notification{
		{UserID: 1, Type: "ride_join", Data: json.RawMessage(`{"ride_id":9,"user_id":3,"user_name":"Driver","action_type":"join"}`)},
		{UserID: 1, Type: "chat_message", Data: json.RawMessage(`{"ride_id":9,"sender_id":3}`)},
		{UserID: 1, Type: "ride_join", Data: json.RawMessage(`{"ride_id":"bad"}`)},
		{UserID: 1, Type: "ride_join", Data: json.RawMessage(`{`)},
		{UserID: 2, Type: "ride_join", Data: json.RawMessage(`{"ride_id":10}`)},
	}
	for i := range fixtures {
		require.NoError(t, db.Create(&fixtures[i]).Error)
	}
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(1, "fixture@example.test")
	require.NoError(t, err)
	router := gin.New()
	group := router.Group("/notifications", middleware.AuthMiddleware(jwt))
	h := NewNotificationHandler(svc)
	group.GET("", h.GetNotifications)
	group.PUT("/:id/read", h.MarkAsRead)
	group.PUT("/read-all", h.MarkAllAsRead)
	group.GET("/unread-count", h.GetUnreadCount)
	call := func(method, path string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/notifications"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	var list struct{ Data models.NotificationsResp }
	require.NoError(t, json.Unmarshal(call("GET", ""), &list))
	require.Len(t, list.Data.Notifications, 6)
	rows := list.Data.Notifications
	require.JSONEq(t, "null", string(rows[0].Data))
	require.Nil(t, rows[1].Metadata)
	require.Empty(t, rows[2].DeepLink)
	require.Equal(t, "/rides/9", rows[3].DeepLink)
	require.EqualValues(t, 3, rows[3].Metadata.ActorID)
	require.Equal(t, "/subscriptions/9/chat", rows[4].DeepLink)
	require.EqualValues(t, 9, rows[4].Metadata.SubscriptionID)
	require.Equal(t, "/rides/9/chat", rows[5].DeepLink)
	call("PUT", fmt.Sprintf("/%d/read", fixtures[4].ID))
	require.JSONEq(t, `{"message":"Unread count retrieved successfully","data":{"unread_count":6}}`, string(call("GET", "/unread-count")))
	call("PUT", fmt.Sprintf("/%d/read", fixtures[0].ID))
	require.Contains(t, string(call("GET", "/unread-count")), `"unread_count":5`)
	call("PUT", "/read-all")
	require.Contains(t, string(call("GET", "/unread-count")), `"unread_count":0`)
	count, err := svc.GetUnreadCount(2)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestGroupedChatNotifications(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.Notification{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	svc := services.NewNotificationSvc(db, nil)
	// Insert oldest first. The newest pair groups across a raw page boundary.
	ride := json.RawMessage(`{"ride_id":8,"conversation_kind":"ride"}`)
	subscription := json.RawMessage(`{"ride_id":8,"conversation_kind":"subscription"}`)
	otherRide := json.RawMessage(`{"ride_id":9,"conversation_kind":"ride"}`)
	fixtures := []models.Notification{
		{Type: "chat_message", Data: ride},
		{Type: "ride_started", Data: ride},
		{Type: "chat_message", Data: ride},
		{Type: "chat_message", Data: ride, Read: true},
		{Type: "chat_message", Data: ride},
		{Type: "chat_message", Data: subscription},
		{Type: "chat_message", Data: otherRide},
		{Type: "chat_message", Data: ride},
		{Type: "chat_message", Data: ride},
	}
	now := time.Now().UTC()
	for i := range fixtures {
		fixtures[i].UserID = 1
		fixtures[i].CreatedAt = now.Add(time.Duration(i) * time.Second)
		require.NoError(t, db.Create(&fixtures[i]).Error)
	}
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(1, "fixture@example.test")
	require.NoError(t, err)
	router := gin.New()
	group := router.Group("/notifications", middleware.AuthMiddleware(jwt))
	h := NewNotificationHandler(svc)
	group.GET("", h.GetNotifications)
	group.PUT("/:id/read", h.MarkAsRead)
	group.PUT("/read-all", h.MarkAllAsRead)
	group.GET("/unread-count", h.GetUnreadCount)
	call := func(method, path string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/notifications"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	fetch := func(query string) models.NotificationsResp {
		t.Helper()
		var envelope struct{ Data models.NotificationsResp }
		require.NoError(t, json.Unmarshal(call("GET", query), &envelope))
		return envelope.Data
	}
	all := fetch("?group_chat=true")
	require.Len(t, all.Notifications, 8)
	require.Equal(t, 8, all.UnreadCount)
	require.Equal(t, []uint{fixtures[8].ID, fixtures[7].ID}, all.Notifications[0].GroupedIDs)
	for i, item := range all.Notifications[1:] {
		require.Empty(t, item.GroupedIDs)
		require.Equal(t, fixtures[6-i].ID, item.ID)
	}
	page := fetch("?group_chat=true&limit=1")
	require.Equal(t, all.Notifications[:1], page.Notifications)
	page = fetch("?group_chat=true&limit=1&offset=1")
	require.Equal(t, all.Notifications[1:2], page.Notifications)
	require.Len(t, fetch("").Notifications, 9)
	call("PUT", fmt.Sprintf("/%d/read", fixtures[8].ID))
	all = fetch("?group_chat=true")
	require.Len(t, all.Notifications, 9)
	require.Equal(t, 7, all.UnreadCount)
	require.Contains(t, string(call("GET", "/unread-count")), `"unread_count":7`)
	call("PUT", "/read-all")
	require.Zero(t, fetch("?group_chat=true").UnreadCount)
}
