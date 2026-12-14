package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func dialRealtimeFixture(t *testing.T, server *httptest.Server, token, ip string, query ...string) *websocket.Conn {
	t.Helper()
	headers := http.Header{"Authorization": {"Bearer " + token}, "X-Forwarded-For": {ip}}
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	if len(query) > 0 {
		endpoint += "?" + query[0]
	}
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, headers)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	var connected services.WSMessage
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	require.NoError(t, conn.ReadJSON(&connected))
	require.Equal(t, "connected", connected.Type)
	return conn
}

func TestRideChangedRealtime(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.RideChat{})
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.Exec(`CREATE TABLE ride_idempotency (
		user_id integer NOT NULL, key_digest blob NOT NULL, request_digest blob NOT NULL,
		response blob NOT NULL, expires_at datetime NOT NULL, PRIMARY KEY (user_id, key_digest)
	)`).Error)
	failResponseStorage := false
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:response_storage", func(tx *gorm.DB) {
		if failResponseStorage && tx.Statement.Table == "ride_idempotency" {
			_ = tx.AddError(errors.New("fixture response storage failure"))
		}
	}))
	t.Setenv("GOOGLE_MAPS_API_KEY", "test-api-key")
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	http.DefaultClient = &http.Client{Transport: rideGeocodingTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"status":"OK","results":[{"geometry":{"location":{"lat":28.4,"lng":77.3}}}]}`))}, nil
	})}

	ws := services.NewWebSocketSvc(db)
	t.Cleanup(ws.Shutdown)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (int, string) {
		t.Helper()
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return int(user.ID), token
	}
	driver, driverToken := account("driver@example.test")
	rider, riderToken := account("rider@example.test")
	svc := services.NewRideSvc(db, nil, ws)
	handler := NewRideHandler(svc)
	handler.UseRideIdempotency(svc)
	router := gin.New()
	require.NoError(t, middleware.ConfigureTrustedProxies(router, "127.0.0.1"))
	router.GET("/ws", middleware.WebSocketAuthMiddleware(jwt), NewWebSocketHandler(ws, jwt).HandleWebSocket)
	routes := router.Group("/", middleware.AuthMiddleware(jwt))
	routes.POST("/ride/create", handler.CreateRide)
	routes.POST("/rides", handler.CreateRide)
	routes.POST("/ride/:id/join", handler.JoinRide)
	routes.DELETE("/ride/:id/leave", handler.LeaveRide)
	routes.DELETE("/ride/:id/delete", handler.DeleteRide)
	routes.POST("/ride/:id/start", handler.StartRide)
	routes.POST("/ride/:id/complete", handler.CompleteRide)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	driverSockets := []*websocket.Conn{
		dialRealtimeFixture(t, server, driverToken, "192.0.2.1"),
		dialRealtimeFixture(t, server, driverToken, "192.0.2.2"),
	}
	riderSocket := dialRealtimeFixture(t, server, riderToken, "192.0.2.3")

	request := func(method, path, token, key, body string, wantStatus int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, wantStatus, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	nextEvent := func(socket *websocket.Conn) services.WSMessage {
		t.Helper()
		require.NoError(t, socket.SetReadDeadline(time.Now().Add(3*time.Second)))
		for {
			var event services.WSMessage
			require.NoError(t, socket.ReadJSON(&event))
			if event.Type != "chat_room_update" {
				return event
			}
		}
	}
	expect := func(socket *websocket.Conn, id uint, reason string) {
		t.Helper()
		event := nextEvent(socket)
		require.Equal(t, "ride_changed", event.Type)
		require.Empty(t, event.Title)
		require.Empty(t, event.Message)
		require.Equal(t, map[string]any{"ride_id": float64(id), "reason": reason}, event.Data)
	}
	expectQuiet := func(user int, sockets ...*websocket.Conn) {
		t.Helper()
		require.NoError(t, ws.SendToUser(user, services.WSMessage{Type: "checkpoint"}))
		for _, socket := range sockets {
			require.Equal(t, "checkpoint", nextEvent(socket).Type)
		}
	}

	data, err := json.Marshal(models.CreateRideReq{CarNumber: "HR51AB0123", CarModel: "Fixture car", PassengerCount: 3,
		FromLocation: "Fixture Pickup", ToLocation: "Fixture Destination", DepartureTime: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	for _, path := range []string{"/ride/create", "/rides"} {
		raw := request(http.MethodPost, path, driverToken, strings.ReplaceAll(path[1:], "/", "-"), string(data), http.StatusOK)
		var created struct{ Data models.RideResp }
		require.NoError(t, json.Unmarshal(raw, &created))
		id := created.Data.Ride.ID
		expect(riderSocket, id, "created")
		expectQuiet(driver, driverSockets...)
		require.JSONEq(t, string(raw), string(request(http.MethodPost, path, driverToken, strings.ReplaceAll(path[1:], "/", "-"), string(data), http.StatusOK)))
		expectQuiet(rider, riderSocket)
	}

	var ride models.Ride
	require.NoError(t, db.First(&ride).Error)
	path := fmt.Sprintf("/ride/%d", ride.ID)
	failResponseStorage = true
	request(http.MethodPost, path+"/join", riderToken, "join", "", http.StatusServiceUnavailable)
	expectQuiet(driver, driverSockets...)
	failResponseStorage = false
	request(http.MethodPost, path+"/join", riderToken, "join", "", http.StatusOK)
	for _, socket := range driverSockets {
		expect(socket, ride.ID, "joined")
	}
	expectQuiet(rider, riderSocket)
	request(http.MethodDelete, path+"/leave", riderToken, "leave", "", http.StatusOK)
	for _, socket := range driverSockets {
		expect(socket, ride.ID, "left")
	}
	expectQuiet(rider, riderSocket)
	request(http.MethodPost, path+"/start", driverToken, "", `{"estimated_duration":20}`, http.StatusOK)
	expect(riderSocket, ride.ID, "updated")
	request(http.MethodPost, path+"/complete", driverToken, "", "", http.StatusOK)
	expect(riderSocket, ride.ID, "updated")
	request(http.MethodDelete, path+"/delete", driverToken, "", "", http.StatusOK)
	expect(riderSocket, ride.ID, "cancelled")
	expectQuiet(driver, driverSockets...)
}

func TestNotificationRealtime(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Notification{})
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	ws := services.NewWebSocketSvc(db)
	t.Cleanup(ws.Shutdown)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	recipient := models.User{Email: "member@example.test"}
	other := models.User{Email: "other@example.test"}
	for _, user := range []*models.User{&recipient, &other} {
		require.NoError(t, db.Create(user).Error)
	}
	token, err := jwt.GenToken(int(recipient.ID), recipient.Email)
	require.NoError(t, err)
	otherToken, err := jwt.GenToken(int(other.ID), other.Email)
	require.NoError(t, err)

	svc := services.NewNotificationSvc(db, ws)
	handler := NewNotificationHandler(svc)
	router := gin.New()
	require.NoError(t, middleware.ConfigureTrustedProxies(router, "127.0.0.1"))
	router.GET("/ws", middleware.WebSocketAuthMiddleware(jwt), NewWebSocketHandler(ws, jwt).HandleWebSocket)
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.PUT("/notifications/:id/read", handler.MarkAsRead)
	protected.PUT("/notifications/read-all", handler.MarkAllAsRead)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	first := dialRealtimeFixture(t, server, token, "192.0.2.11")
	second := dialRealtimeFixture(t, server, token, "192.0.2.12")
	unrelated := dialRealtimeFixture(t, server, otherToken, "192.0.2.13")

	read := func(socket *websocket.Conn, kind string) map[string]any {
		t.Helper()
		require.NoError(t, socket.SetReadDeadline(time.Now().Add(3*time.Second)))
		var event services.WSMessage
		require.NoError(t, socket.ReadJSON(&event))
		require.Equal(t, kind, event.Type)
		fields, _ := event.Data.(map[string]any)
		return fields
	}
	memberSockets := []*websocket.Conn{first, second}
	require.NoError(t, svc.CreateRideJoinNotification(recipient.ID, 12, other.ID, "Fixture passenger"))
	var notificationID uint
	for _, socket := range memberSockets {
		data := read(socket, "notification")
		require.Equal(t, float64(12), data["ride_id"])
		require.Equal(t, "join", data["action_type"])
		require.Equal(t, float64(1), data["unread_count"])
		item := data["notification"].(map[string]any)
		require.Equal(t, float64(recipient.ID), item["user_id"])
		require.Equal(t, "/rides/12", item["deep_link"])
		notificationID = uint(item["id"].(float64))
	}
	var persisted models.Notification
	require.NoError(t, db.First(&persisted, notificationID).Error)
	require.Equal(t, recipient.ID, persisted.UserID)

	for i, emit := range []func() error{
		func() error { return svc.CreateChatNotification(recipient.ID, 12, other.ID, "Fixture passenger") },
		func() error {
			return svc.CreateSubscriptionChatNotification(recipient.ID, 34, other.ID, "Fixture passenger")
		},
	} {
		require.NoError(t, emit())
		for _, socket := range memberSockets {
			data := read(socket, "notification")
			require.Equal(t, float64(i+2), data["unread_count"])
			require.Equal(t, []string{"ride", "subscription"}[i], data["conversation_kind"])
		}
	}

	put := func(path, bearer string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, path, nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	}
	readPath := fmt.Sprintf("/notifications/%d/read", notificationID)
	put(readPath, otherToken)
	require.NoError(t, ws.SendToUser(int(other.ID), services.WSMessage{Type: "checkpoint"}))
	read(unrelated, "checkpoint")
	put(readPath, token)
	for _, socket := range memberSockets {
		require.Equal(t, float64(2), read(socket, "unread_counts")["notifications"])
	}
	put("/notifications/read-all", token)
	for _, socket := range memberSockets {
		require.Equal(t, float64(0), read(socket, "unread_counts")["notifications"])
	}
}

func TestChatRealtime(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.RideSubscription{}, &models.SubscriptionSubscriber{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	ws := services.NewWebSocketSvc(db)
	t.Cleanup(ws.Shutdown)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email, FullName: "Fixture name"}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driver, driverToken := account("driver@example.test")
	rider, riderToken := account("rider@example.test")
	secondRider, secondRiderToken := account("second-rider@example.test")
	stranger, strangerToken := account("stranger@example.test")
	ride := models.Ride{UserID: driver, PassengerCount: 3, Status: "active", DepartureTime: time.Now().Add(time.Hour)}
	require.NoError(t, db.Create(&ride).Error)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: ride.ID, PassengerID: rider, Status: "active"}).Error)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: ride.ID, PassengerID: secondRider, Status: "active"}).Error)
	sub := models.RideSubscription{ID: 12, UserID: driver, Title: "Fixture", PassengerCount: 3, Status: "active",
		RecurringDays: models.StringArray{"Monday"}, StartDate: time.Now()}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&models.SubscriptionSubscriber{SubscriptionID: sub.ID, SubscriberID: rider, Status: "active"}).Error)
	require.NoError(t, db.Create(&models.SubscriptionSubscriber{SubscriptionID: sub.ID, SubscriberID: secondRider, Status: "active"}).Error)

	rideChat := NewChatHandler(services.NewChatSvc(db, ws, nil))
	subChat := NewSubscriptionChatHandler(services.NewSubscriptionChatSvc(db, ws, nil))
	router := gin.New()
	require.NoError(t, middleware.ConfigureTrustedProxies(router, "127.0.0.1"))
	router.GET("/ws", middleware.WebSocketAuthMiddleware(jwt), NewWebSocketHandler(ws, jwt).HandleWebSocket)
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.POST("/ride/:id/chat/send", rideChat.SendMessage)
	protected.POST("/ride/:id/chat/mark-read", rideChat.MarkChatAsRead)
	protected.POST("/subscription/:id/chat/send", subChat.SendMessage)
	protected.POST("/subscription/:id/chat/mark-read", subChat.MarkChatAsRead)
	protected.GET("/chat/active", rideChat.GetActiveChats)
	protected.GET("/subscription-chats", subChat.GetSubscriptionChats)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	legacy := dialRealtimeFixture(t, server, driverToken, "192.0.2.21")
	modern := dialRealtimeFixture(t, server, driverToken, "192.0.2.22", "events=v2")
	sender := dialRealtimeFixture(t, server, riderToken, "192.0.2.23", "events=v2")
	outsider := dialRealtimeFixture(t, server, strangerToken, "192.0.2.24", "events=v2")

	post := func(path, token, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	read := func(socket *websocket.Conn, kind string) map[string]any {
		t.Helper()
		require.NoError(t, socket.SetReadDeadline(time.Now().Add(3*time.Second)))
		var event services.WSMessage
		require.NoError(t, socket.ReadJSON(&event))
		require.Equal(t, kind, event.Type)
		fields, _ := event.Data.(map[string]any)
		return fields
	}
	for _, chat := range []struct {
		kind, legacyType string
		id               uint
	}{{"ride", "chat_message", ride.ID}, {"subscription", "subscription_chat_message", sub.ID}} {
		t.Run(chat.kind, func(t *testing.T) {
			path := fmt.Sprintf("/%s/%d/chat", chat.kind, chat.id)
			const body = `{"message":"Fixture chat","client_msg_id":"optimistic-1"}`
			post(path+"/send", strangerToken, body, http.StatusBadRequest)
			tooLong, err := json.Marshal(map[string]string{"message": "Fixture chat", "client_msg_id": strings.Repeat("x", 129)})
			require.NoError(t, err)
			require.Contains(t, string(post(path+"/send", riderToken, string(tooLong), http.StatusBadRequest)), "invalid_client_msg_id")
			var response struct{ Data models.ChatMessageResp }
			require.NoError(t, json.Unmarshal(post(path+"/send", riderToken, body, http.StatusOK), &response))
			require.Equal(t, "optimistic-1", response.Data.ClientMsgID)
			oldData := read(legacy, chat.legacyType)
			require.Equal(t, float64(chat.id), oldData["ride_id"])
			require.Equal(t, "Fixture chat", oldData["message"])
			modernData := read(modern, "chat_message")
			require.Equal(t, chat.kind, modernData["chat_kind"])
			require.Equal(t, float64(chat.id), modernData["chat_id"])
			message := modernData["message"].(map[string]any)
			require.Equal(t, float64(response.Data.ID), message["id"])
			require.Equal(t, "Fixture chat", message["message"])
			require.False(t, message["is_mine"].(bool))
			require.NotContains(t, message, "client_msg_id")
			require.Equal(t, float64(1), read(modern, "unread_counts")["chat_unread"])
			require.Equal(t, float64(0), read(sender, "unread_counts")["chat_unread"])
			post(path+"/mark-read", driverToken, "", http.StatusOK)
			require.Equal(t, float64(0), read(modern, "unread_counts")["chat_unread"])
			require.NoError(t, ws.SendToUser(int(stranger), services.WSMessage{Type: "checkpoint"}))
			read(outsider, "checkpoint")

			post(path+"/send", secondRiderToken, `{"message":"Another participant"}`, http.StatusOK)
			read(legacy, chat.legacyType)
			read(modern, "chat_message")
			require.Equal(t, float64(1), read(modern, "unread_counts")["chat_unread"])
			read(sender, "chat_message")
			require.Equal(t, float64(1), read(sender, "unread_counts")["chat_unread"])
			roomList := "/chat/active"
			if chat.kind == "subscription" {
				roomList = "/subscription-chats"
			}
			req := httptest.NewRequest(http.MethodGet, roomList, nil)
			req.Header.Set("Authorization", "Bearer "+driverToken)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			var listed struct {
				Data struct {
					ChatRooms []struct {
						UnreadCount int `json:"unread_count"`
					} `json:"chat_rooms"`
				}
			}
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &listed))
			require.Len(t, listed.Data.ChatRooms, 1)
			require.Equal(t, 1, listed.Data.ChatRooms[0].UnreadCount)
		})
	}
}
