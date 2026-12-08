package handlers

import (
	"encoding/json"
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
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestAvatarURLsInUserPayloads(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{},
		&models.RideSubscription{}, &models.SubscriptionSubscriber{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	urls, err := services.NewAvatarURLs("https://cdn.example.test/photos")
	require.NoError(t, err)
	require.NoError(t, urls.RegisterUserQueries(db))
	hash, err := bcrypt.GenerateFromPassword([]byte("fixture-password"), bcrypt.MinCost)
	require.NoError(t, err)
	driver := models.User{Email: "driver@example.test", FullName: "Driver", PasswordHash: string(hash)}
	passenger := models.User{Email: "passenger@example.test", FullName: "Passenger"}
	require.NoError(t, db.Create(&driver).Error)
	require.NoError(t, db.Create(&passenger).Error)
	key := fmt.Sprintf("avatars/%d/123.webp", driver.ID)
	require.NoError(t, db.Table("users").Where("id = ?", driver.ID).Updates(map[string]any{
		"avatar_key": key, "avatar_source": "upload", "avatar_updated_at": time.Now().UTC(),
	}).Error)
	wantURL := "https://cdn.example.test/photos/" + key
	ride := models.Ride{UserID: driver.ID, PassengerCount: 2, DepartureTime: time.Now().UTC().Add(time.Hour),
		FromLocation: "Campus", ToLocation: "Station"}
	expiredRide := models.Ride{UserID: driver.ID, PassengerCount: 2, Status: "expired", DepartureTime: time.Now().UTC().Add(-time.Hour),
		FromLocation: "Campus", ToLocation: "Station"}
	for _, entry := range []*models.Ride{&ride, &expiredRide} {
		require.NoError(t, db.Create(entry).Error)
		require.NoError(t, db.Create(&models.RidePassenger{RideID: entry.ID, PassengerID: passenger.ID}).Error)
	}
	subscription := models.RideSubscription{
		UserID: driver.ID, PassengerCount: 2, DepartureTime: "12:00", RecurringDays: models.StringArray{"monday"},
		FromLocation: "Campus", ToLocation: "Station",
	}
	require.NoError(t, db.Create(&subscription).Error)
	require.NoError(t, db.Create(&models.SubscriptionSubscriber{SubscriptionID: subscription.ID, SubscriberID: passenger.ID}).Error)

	policy, err := utils.NewEmailPolicy("example.test", "production", "")
	require.NoError(t, err)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	auth := NewAuthHandler(services.NewAuthSvc(db, jwt), nil, policy, urls)
	rideHandler := NewRideHandler(services.NewRideSvc(db, nil, nil))
	chat := NewChatHandler(services.NewChatSvc(db, nil, nil))
	sub := NewSubscriptionHandler(services.NewSubscriptionSvc(db, nil))
	subChat := NewSubscriptionChatHandler(services.NewSubscriptionChatSvc(db, nil, nil))
	router := gin.New()
	router.POST("/auth/signin", auth.SignIn)
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.GET("/rides/my", rideHandler.GetMyRides)
	protected.GET("/chat/active", chat.GetActiveChats)
	protected.GET("/chat/expired", chat.GetExpiredChats)
	protected.GET("/subscription/:id", sub.GetSubscription)
	protected.GET("/subscription-chats", subChat.GetSubscriptionChats)
	protected.POST("/ride/:id/chat/send", chat.SendMessage)
	protected.GET("/ride/:id/chat/history", chat.GetChatHistory)
	protected.POST("/subscription/:id/chat/send", subChat.SendMessage)
	protected.GET("/subscription/:id/chat/history", subChat.GetChatHistory)

	request := func(t *testing.T, user models.User, method, path, body string) string {
		t.Helper()
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.NotContains(t, res.Body.String(), `"avatar_key"`)
		require.NotContains(t, res.Body.String(), `"avatar_source"`)
		return res.Body.String()
	}
	userAvatar := `"avatar_url":"` + wantURL + `"`
	for _, route := range []struct {
		user models.User
		path string
		want string
	}{
		{driver, "/rides/my", userAvatar},
		{driver, "/rides/my", `"joined_users":[{"id":` + fmt.Sprint(passenger.ID)},
		{driver, "/rides/my", `"avatar_url":null`},
		{passenger, "/chat/active", userAvatar},
		{driver, "/chat/active", `"avatar_url":null`},
		{passenger, "/chat/expired", userAvatar},
		{passenger, "/subscription-chats", userAvatar},
		{driver, fmt.Sprintf("/subscription/%d", subscription.ID), userAvatar},
	} {
		require.Contains(t, request(t, route.user, "GET", route.path, ""), route.want)
	}
	for _, path := range []string{fmt.Sprintf("/ride/%d/chat", ride.ID), fmt.Sprintf("/subscription/%d/chat", subscription.ID)} {
		require.Contains(t, request(t, driver, "POST", path+"/send", `{"message":"Hello"}`), userAvatar)
		require.Contains(t, request(t, passenger, "GET", path+"/history", ""), userAvatar)
	}
	for _, route := range []struct {
		path, statusField, status string
		unread                    int
	}{
		{"/chat/active", "ride_status", "active", 1},
		{"/chat/expired", "ride_status", "expired", 0},
		{"/subscription-chats", "status", "active", 1},
	} {
		t.Run(route.path, func(t *testing.T) {
			var result struct {
				Data struct {
					Rooms []map[string]json.RawMessage `json:"chat_rooms"`
				}
			}
			body := request(t, passenger, "GET", route.path, "")
			require.NoError(t, json.Unmarshal([]byte(body), &result))
			require.Len(t, result.Data.Rooms, 1)
			room := result.Data.Rooms[0]
			require.Equal(t, `"Campus"`, string(room["from_location"]))
			require.Equal(t, `"Station"`, string(room["to_location"]))
			require.Equal(t, "false", string(room["is_driver"]))
			require.Equal(t, fmt.Sprintf("%q", route.status), string(room[route.statusField]))
			require.Equal(t, fmt.Sprint(route.unread), string(room["unread_count"]))
			require.Equal(t, `"Driver"`, string(room["other_user_name"]))
			require.Equal(t, fmt.Sprintf("%q", wantURL), string(room["avatar_url"]))
			var latest time.Time
			require.NoError(t, json.Unmarshal(room["last_message_time"], &latest))
			require.False(t, latest.IsZero())
			if route.path == "/subscription-chats" {
				require.Equal(t, `"12:00"`, string(room["departure_time"]))
			} else {
				var departure time.Time
				require.NoError(t, json.Unmarshal(room["departure_time"], &departure))
				require.False(t, departure.IsZero())
			}
		})
	}
	signedIn := request(t, driver, "POST", "/auth/signin",
		`{"email":"driver@example.test","password":"fixture-password","phone":"+15550100100"}`)
	var session struct {
		Data models.AuthResp
	}
	require.NoError(t, json.Unmarshal([]byte(signedIn), &session))
	require.NotNil(t, session.Data.User.AvatarURL)
	require.Equal(t, wantURL, *session.Data.User.AvatarURL)

	passengerKey := fmt.Sprintf("avatars/%d/456.webp", passenger.ID)
	require.NoError(t, db.Table("users").Where("id = ?", passenger.ID).Updates(map[string]any{
		"avatar_key": passengerKey, "avatar_source": "upload", "avatar_updated_at": time.Now().UTC(),
	}).Error)
	var rideCards struct{ Data []models.RideResp }
	response := request(t, driver, "GET", "/rides/my", "")
	require.NoError(t, json.Unmarshal([]byte(response), &rideCards))
	require.NotEmpty(t, rideCards.Data)
	for _, card := range rideCards.Data {
		require.Len(t, card.JoinedUsers, 1)
		passengerURL := card.JoinedUsers[0].AvatarURL
		require.NotNil(t, passengerURL)
		require.Equal(t, "https://cdn.example.test/photos/"+passengerKey, *passengerURL)
	}
}

func TestOptionalRideAvatarGate(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AccountEmailVerification{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	user := models.User{Email: "rider@example.test"}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&models.AccountEmailVerification{
		UserID: int(user.ID), Email: user.Email, LastVerifiedAt: time.Now().UTC(),
	}).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	auth := services.NewAuthSvc(db, jwt)
	token, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)
	rides := new(MockRideService)
	rides.On("CreateRide", user.ID, mock.Anything).Return(&models.RideResp{}, nil)
	rides.On("JoinRide", user.ID, uint(12)).Return(nil)
	handler := NewRideHandler(rides)
	check := func(required bool, expected int) {
		t.Helper()
		router := gin.New()
		protected := router.Group("/", middleware.AuthMiddleware(jwt), middleware.RequireRecentEmailVerification(auth, 0))
		avatarGate := RequireAvatar(auth, required)
		protected.POST("/ride/create", avatarGate, handler.CreateRide)
		protected.POST("/ride/:id/join", avatarGate, handler.JoinRide)
		for _, path := range []string{"/ride/create", "/ride/12/join"} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(
				`{"car_number":"ABC123","car_model":"Fixture","passenger_count":1,"from_location":"Campus","to_location":"Station","departure_time":"2030-01-01T12:00:00Z"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, expected, res.Code, res.Body.String())
			if expected == http.StatusForbidden {
				require.JSONEq(t, `{"error":{"code":"avatar_required","message":"Upload a profile photo to continue"}}`, res.Body.String())
			}
		}
	}
	check(false, http.StatusOK)
	check(true, http.StatusForbidden)
	setKey := func(key string) {
		require.NoError(t, db.Table("users").Where("id = ?", user.ID).Updates(map[string]any{
			"avatar_key": key, "avatar_source": "upload", "avatar_updated_at": time.Now().UTC(),
		}).Error)
	}
	setKey(fmt.Sprintf("avatars/%d/123.webp", user.ID+1))
	check(true, http.StatusForbidden)
	setKey(fmt.Sprintf("avatars/%d/123.webp", user.ID))
	check(true, http.StatusOK)
	rides.AssertNumberOfCalls(t, "CreateRide", 2)
	rides.AssertNumberOfCalls(t, "JoinRide", 2)
}
