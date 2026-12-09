package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestResourceAuthorization(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.RideChat{},
		&models.ChatReadStatus{}, &models.RideSubscription{}, &models.SubscriptionSubscriber{},
		&models.SubscriptionChat{}, &models.SubscriptionChatReadStatus{}, &models.Notification{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	jwt := services.NewJWTSvc("fixture-only-signing-key", db)
	account := func(name string) (uint, string) {
		t.Helper()
		user := models.User{FullName: name, Email: name + "@example.test"}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driverID, driverToken := account("driver")
	memberID, memberToken := account("roster-member")
	formerID, formerToken := account("former")
	_, outsiderToken := account("outsider")
	now := time.Now().UTC()
	ride := models.Ride{UserID: driverID, Status: "started", PassengerCount: 2, StartedAt: &now, EstimatedDuration: 30}
	require.NoError(t, db.Create(&ride).Error)
	require.NoError(t, db.Create(&[]models.RidePassenger{
		{RideID: ride.ID, PassengerID: memberID, Status: "active"}, {RideID: ride.ID, PassengerID: formerID, Status: "left"},
	}).Error)
	require.NoError(t, db.Create(&models.RideChat{RideID: ride.ID, SenderID: driverID, Message: "fixture chat"}).Error)
	sub := models.RideSubscription{UserID: driverID, Title: "Fixture subscription", PassengerCount: 2,
		RecurringDays: models.StringArray{"monday"}, StartDate: now, Status: "active"}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&models.SubscriptionSubscriber{SubscriptionID: sub.ID, SubscriberID: memberID, Status: "active"}).Error)
	notice := models.Notification{UserID: driverID, Type: "fixture"}
	require.NoError(t, db.Create(&notice).Error)
	ws := services.NewWebSocketSvc(db)
	require.NoError(t, db.Create(&services.ConnectionLog{UserID: int(driverID), IP: "192.0.2.1", ConnectedAt: now}).Error)

	rides := NewRideHandler(services.NewRideSvc(db, nil, nil))
	chat := NewChatHandler(services.NewChatSvc(db, nil, nil))
	subscriptions := NewSubscriptionHandler(services.NewSubscriptionSvc(db, nil))
	subChat := NewSubscriptionChatHandler(services.NewSubscriptionChatSvc(db, nil, nil))
	notifications := NewNotificationHandler(services.NewNotificationSvc(db, nil))
	router := gin.New()
	group := router.Group("/", middleware.AuthMiddleware(jwt))
	group.GET("/ride/:id/progress", rides.GetRideProgress)
	group.DELETE("/ride/:id/delete", rides.DeleteRide)
	group.DELETE("/ride/:id/leave", rides.LeaveRide)
	group.POST("/ride/:id/start", rides.StartRide)
	group.POST("/ride/:id/complete", rides.CompleteRide)
	group.GET("/ride/:id/chat/history", chat.GetChatHistory)
	group.POST("/ride/:id/chat/send", chat.SendMessage)
	group.POST("/ride/:id/chat/mark-read", chat.MarkChatAsRead)
	group.GET("/ride/:id/chat/can-send", chat.CheckCanSendMessage)
	group.GET("/subscription/:id", subscriptions.GetSubscription)
	group.PUT("/subscription/:id", subscriptions.UpdateSubscription)
	group.DELETE("/subscription/:id", subscriptions.DeleteSubscription)
	group.DELETE("/subscription/:id/unsubscribe", subscriptions.UnsubscribeFromRide)
	group.POST("/subscription/:id/notifications/toggle", subscriptions.ToggleNotifications)
	group.GET("/subscription/:id/chat/history", subChat.GetChatHistory)
	group.POST("/subscription/:id/chat/send", subChat.SendMessage)
	group.POST("/subscription/:id/chat/mark-read", subChat.MarkChatAsRead)
	group.GET("/subscription/:id/chat/can-send", subChat.CheckCanSendMessage)
	group.PUT("/notifications/:id/read", notifications.MarkAsRead)
	group.GET("/ws/history/:user_id", NewWebSocketHandler(ws, jwt).GetUserConnectionHistory)
	request := func(method, path, token, payload string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		return out.Body.String()
	}
	ridePath, subPath := fmt.Sprintf("/ride/%d", ride.ID), fmt.Sprintf("/subscription/%d", sub.ID)
	for _, token := range []string{driverToken, memberToken} {
		request(http.MethodGet, ridePath+"/progress", token, "", http.StatusOK)
		require.Contains(t, request(http.MethodGet, subPath, token, "", http.StatusOK), "roster-member")
	}
	for _, token := range []string{formerToken, outsiderToken} {
		require.JSONEq(t, `{"error":{"code":"ride_not_found","message":"Ride not found"}}`, request(http.MethodGet, ridePath+"/progress", token, "", http.StatusNotFound))
		require.NotContains(t, request(http.MethodGet, subPath, token, "", http.StatusOK), "roster-member")
		for _, path := range []string{ridePath, subPath} {
			request(http.MethodGet, path+"/chat/history", token, "", http.StatusBadRequest)
			request(http.MethodPost, path+"/chat/mark-read", token, "", http.StatusBadRequest)
			request(http.MethodPost, path+"/chat/send", token, `{"message":"fixture"}`, http.StatusBadRequest)
			require.Contains(t, request(http.MethodGet, path+"/chat/can-send", token, "", http.StatusOK), `"can_send":false`)
		}
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodDelete, ridePath + "/delete", ""}, {http.MethodDelete, ridePath + "/leave", ""},
		{http.MethodPost, ridePath + "/start", `{"estimated_duration":30}`}, {http.MethodPost, ridePath + "/complete", ""},
		{http.MethodPut, subPath, `{"title":"Fixture edit"}`}, {http.MethodDelete, subPath, ""},
		{http.MethodDelete, subPath + "/unsubscribe", ""}, {http.MethodPost, subPath + "/notifications/toggle", `{"enabled":false}`},
	} {
		request(tc.method, tc.path, outsiderToken, tc.body, http.StatusBadRequest)
	}
	history := fmt.Sprintf("/ws/history/%d", driverID)
	require.Contains(t, request(http.MethodGet, history, driverToken, "", http.StatusOK), "192.0.2.1")
	require.JSONEq(t, `{"error":{"code":"connection_history_not_found","message":"Connection history not found"}}`, request(http.MethodGet, history, outsiderToken, "", http.StatusNotFound))
	request(http.MethodPut, fmt.Sprintf("/notifications/%d/read", notice.ID), outsiderToken, "", http.StatusOK)
	require.NoError(t, db.First(&notice, notice.ID).Error)
	require.False(t, notice.Read)
}
