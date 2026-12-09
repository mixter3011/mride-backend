package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRideIdempotency(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.Notification{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	// In-memory SQLite uses one connection. The PostgreSQL fixture exercises contention across connections.
	conn.SetMaxOpenConns(1)
	require.NoError(t, db.Exec(`CREATE TABLE ride_idempotency (
		user_id integer NOT NULL, key_digest blob NOT NULL, request_digest blob NOT NULL,
		response blob NOT NULL, expires_at datetime NOT NULL, PRIMARY KEY (user_id, key_digest)
	)`).Error)
	now := time.Now().UTC()
	db.NowFunc = func() time.Time { return now }
	jwt := services.NewJWTSvc("fixture-only-signing-key", db)
	account := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email, FullName: "Fixture Member"}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driverID, driverToken := account("driver@example.test")
	_, passengerToken := account("passenger@example.test")
	notifications := services.NewNotificationSvc(db, nil)
	service := services.NewRideSvc(db, notifications, nil)
	newRouter := func(svc *services.RideSvc) *gin.Engine {
		handler := NewRideHandler(svc)
		handler.UseRideIdempotency(svc)
		router := gin.New()
		router.Use(middleware.CORSMiddleware("https://app.example.test"))
		routes := router.Group("/", middleware.AuthMiddleware(jwt))
		routes.POST("/rides", handler.CreateRide)
		routes.POST("/ride/create", handler.CreateRide)
		routes.POST("/ride/:id/join", handler.JoinRide)
		routes.DELETE("/ride/:id/leave", handler.LeaveRide)
		return router
	}
	router := newRouter(service)
	request := func(router *gin.Engine, method, path, token, body string, keys ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://app.example.test")
		for _, key := range keys {
			req.Header.Add("Idempotency-Key", key)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	status := func(response *httptest.ResponseRecorder, expected int) string {
		t.Helper()
		require.Equal(t, expected, response.Code, response.Body.String())
		return response.Body.String()
	}
	parallel := func(method, firstPath, secondPath, token, body, key string) string {
		t.Helper()
		results := make(chan *httptest.ResponseRecorder, 2)
		start := make(chan struct{})
		for _, path := range []string{firstPath, secondPath} {
			go func() {
				<-start
				results <- request(router, method, path, token, body, key)
			}()
		}
		close(start)
		first, second := status(<-results, http.StatusOK), status(<-results, http.StatusOK)
		require.Equal(t, first, second)
		return first
	}
	count := func(model any, want int64) {
		t.Helper()
		var number int64
		require.NoError(t, db.Model(model).Count(&number).Error)
		require.Equal(t, want, number)
	}
	var geocodes atomic.Int32
	t.Setenv("GOOGLE_MAPS_API_KEY", "test-api-key")
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	http.DefaultClient = &http.Client{Transport: rideGeocodingTransport(func(req *http.Request) (*http.Response, error) {
		geocodes.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"status":"OK","results":[{"geometry":{"location":{"lat":28.4,"lng":77.3}}}]}`))}, nil
	})}
	var failSave atomic.Bool
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("fixture:ride_idempotency", func(tx *gorm.DB) {
		if tx.Statement.Table == "ride_idempotency" {
			time.Sleep(25 * time.Millisecond) // Let the other request contend before commit.
			if failSave.Load() {
				_ = tx.AddError(errors.New("fixture response storage failure"))
			}
		}
	}))
	input := models.CreateRideReq{CarNumber: "HR51AB0123", CarModel: "Fixture Compact", PassengerCount: 2,
		FromLocation: "Fixture Origin", ToLocation: "Fixture Destination", DepartureTime: now.Add(2 * time.Hour)}
	body, err := json.Marshal(input)
	require.NoError(t, err)
	status(request(router, http.MethodPost, "/rides", driverToken, string(body), "invalid key"), http.StatusBadRequest)
	status(request(router, http.MethodPost, "/rides", driverToken, string(body), "duplicate", "duplicate"), http.StatusBadRequest)
	preflight := request(router, http.MethodOptions, "/rides", "", "")
	require.Contains(t, preflight.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key")
	created := parallel(http.MethodPost, "/rides", "/ride/create", driverToken, string(body), "fixture-create")
	count(&models.Ride{}, 1)
	require.EqualValues(t, 2, geocodes.Load())
	restarted := newRouter(services.NewRideSvc(db, notifications, nil))
	require.Equal(t, created, status(request(restarted, http.MethodPost, "/rides", driverToken, string(body), "fixture-create"), http.StatusOK))
	input.PassengerCount++
	changed, err := json.Marshal(input)
	require.NoError(t, err)
	conflict := request(router, http.MethodPost, "/rides", driverToken, string(changed), "fixture-create")
	require.Contains(t, status(conflict, http.StatusConflict), `"idempotency_key_conflict"`)
	status(request(router, http.MethodPost, "/rides", passengerToken, string(body), "fixture-create"), http.StatusOK)
	count(&models.Ride{}, 2)
	var ride models.Ride
	require.NoError(t, db.Where("user_id = ?", driverID).First(&ride).Error)
	var otherRide models.Ride
	require.NoError(t, db.Where("user_id <> ?", driverID).First(&otherRide).Error)
	join, leave := fmt.Sprintf("/ride/%d/join", ride.ID), fmt.Sprintf("/ride/%d/leave", ride.ID)
	failSave.Store(true)
	status(request(router, http.MethodPost, join, passengerToken, "", "fixture-join"), http.StatusServiceUnavailable)
	count(&models.RidePassenger{}, 0)
	count(&models.Notification{}, 0)
	failSave.Store(false)
	parallel(http.MethodPost, join, join, passengerToken, "", "fixture-join")
	count(&models.RidePassenger{}, 1)
	count(&models.Notification{}, 1)
	status(request(router, http.MethodPost, fmt.Sprintf("/ride/%d/join", otherRide.ID), passengerToken, "", "fixture-join"), http.StatusConflict)
	status(request(router, http.MethodDelete, leave, passengerToken, "", "fixture-join"), http.StatusConflict)
	parallel(http.MethodDelete, leave, leave, passengerToken, "", "fixture-leave")
	count(&models.RidePassenger{}, 0)
	count(&models.Notification{}, 2)
	status(request(router, http.MethodPost, join, passengerToken, "", "fixture-join"), http.StatusOK)
	count(&models.RidePassenger{}, 0) // A retry after a successful leave cannot rejoin the ride.
	status(request(router, http.MethodPost, join, passengerToken, ""), http.StatusOK)
	count(&models.RidePassenger{}, 1)
	now = now.Add(25 * time.Hour)
	status(request(router, http.MethodDelete, leave, passengerToken, "", "fixture-join"), http.StatusOK)
	count(&models.RidePassenger{}, 0) // The expired key can be used for a new operation.
	require.NoError(t, service.PruneRideIdempotency(context.Background()))
	var records int64
	require.NoError(t, db.Table("ride_idempotency").Count(&records).Error)
	require.EqualValues(t, 1, records)
}
