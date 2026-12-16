package handlers

import (
	"bytes"
	"encoding/json"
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
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type rideGeocodingTransport func(*http.Request) (*http.Response, error)

func (f rideGeocodingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func setupRideApprovals(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text, created_at datetime, updated_at datetime);
		CREATE TABLE vehicles (id integer PRIMARY KEY, driver_user_id integer, registration_plate text, model text, created_at datetime, updated_at datetime);
		CREATE TABLE driver_documents (id integer PRIMARY KEY, driver_user_id integer, vehicle_id integer, kind text, object_key text, number_ciphertext blob, created_at datetime);
		CREATE TABLE driver_document_decisions (document_id integer PRIMARY KEY, decision text, expires_on date, decided_at datetime, reason_code text);
	`).Error)
}

func TestRideCreationDriverApproval(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	setupRideApprovals(t, db)
	now := time.Date(2031, 3, 7, 18, 30, 0, 0, time.UTC)
	db.NowFunc = func() time.Time { return now }
	const valid = "2031-03-08" // Current civil day in India.
	const expired = "2031-03-07"
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (uint, string) {
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driver, driverToken := account("driver@example.test")
	other, otherToken := account("other@example.test")
	for _, owner := range []uint{driver, other} {
		// A profile's cached status cannot replace valid document decisions.
		require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, status, created_at, updated_at) VALUES (?, 'verified', ?, ?)", owner, now, now).Error)
	}
	for _, v := range []struct {
		id    uint
		owner uint
		plate string
	}{{10, driver, "HR51AB0123"}, {11, driver, "HR51CD0123"}, {12, other, "HR51EF0123"}} {
		require.NoError(t, db.Exec("INSERT INTO vehicles (id, driver_user_id, registration_plate, model, created_at, updated_at) VALUES (?, ?, ?, 'Fixture Hatchback', ?, ?)", v.id, v.owner, v.plate, now, now).Error)
	}
	addDocument := func(id uint, owner uint, vehicle any, kind, expiry string) {
		require.NoError(t, db.Exec("INSERT INTO driver_documents (id, driver_user_id, vehicle_id, kind, object_key, created_at) VALUES (?, ?, ?, ?, ?, ?)", id, owner, vehicle, kind, "private-fixture-"+kind+"-"+expiry, now).Error)
		if expiry != "" {
			require.NoError(t, db.Exec("INSERT INTO driver_document_decisions (document_id, decision, expires_on, decided_at) VALUES (?, 'approved', ?, ?)", id, expiry, now).Error)
		}
	}
	addDocument(1, driver, nil, "driving_licence", valid)
	addDocument(2, driver, 10, "registration", valid)
	addDocument(3, driver, 10, "insurance", valid)
	addDocument(4, driver, 11, "registration", expired)
	addDocument(5, other, 12, "registration", "2031-04-01")
	addDocument(6, other, 12, "insurance", "2031-04-01")

	geocodes := 0
	var whileGeocoding func()
	t.Setenv("GOOGLE_MAPS_API_KEY", "test-api-key")
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	http.DefaultClient = &http.Client{Transport: rideGeocodingTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "maps.googleapis.com", req.URL.Host)
		geocodes++
		if whileGeocoding != nil {
			whileGeocoding()
			whileGeocoding = nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"status":"OK","results":[{"geometry":{"location":{"lat":28.4,"lng":77.3}}}]}`))}, nil
	})}
	svc := services.NewRideSvc(db, nil, nil)
	handler := NewRideHandler(svc)
	router := gin.New()
	routes := router.Group("/", middleware.AuthMiddleware(jwt))
	paths := []string{"/rides", "/ride/create"}
	for _, path := range paths {
		routes.POST(path, handler.CreateRide)
	}
	post := func(path, token, plate string, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(models.CreateRideReq{CarNumber: plate, CarModel: "Declared car", PassengerCount: 2,
			FromLocation: "Fixture Origin", ToLocation: "Fixture Destination", DepartureTime: time.Now().UTC().Add(time.Hour)})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, status, response.Code, response.Body.String())
		return response
	}
	for _, path := range paths {
		post(path, otherToken, "HR51EF0123", http.StatusOK) // The rollout flag defaults to false.
	}
	svc.SetDriverVerificationRequired(true)
	for _, path := range paths {
		post(path, "", "HR51AB0123", http.StatusUnauthorized)
		for _, tc := range []struct{ token, plate string }{
			{driverToken, "HR51XX9999"}, {driverToken, "HR51CD0123"}, // Mismatch and expired RC.
			{driverToken, "HR51EF0123"}, {otherToken, "HR51EF0123"}, // Foreign RC and missing licence.
		} {
			response := post(path, tc.token, tc.plate, http.StatusForbidden)
			require.JSONEq(t, `{"error":{"code":"driver_not_verified","message":"Use a vehicle with current driver document approvals to create a ride"}}`, response.Body.String())
		}
		created := post(path, driverToken, " hr-51 ab 0123 ", http.StatusOK)
		require.NotContains(t, created.Body.String(), "verified_vehicle_id")
	}
	addDocument(7, driver, 11, "insurance", "2031-04-02")
	require.NoError(t, db.Exec("UPDATE driver_document_decisions SET expires_on = ? WHERE document_id = 4", valid).Error)
	addDocument(8, driver, 10, "insurance", "") // Supersedes the approved insurance; vehicle 11 remains eligible.
	post("/rides", driverToken, "HR51AB0123", http.StatusForbidden)
	whileGeocoding = func() {
		require.NoError(t, db.Exec("UPDATE driver_document_decisions SET decision = 'rejected', expires_on = NULL WHERE document_id = 4").Error)
	}
	post("/ride/create", driverToken, "HR51CD0123", http.StatusForbidden)
	require.Equal(t, 10, geocodes)

	var rides []models.Ride
	require.NoError(t, db.Order("id").Find(&rides).Error)
	require.Len(t, rides, 4)
	for _, ride := range rides[:2] {
		require.Nil(t, ride.VerifiedVehicleID)
	}
	for _, ride := range rides[2:] {
		require.Equal(t, driver, ride.UserID)
		require.NotNil(t, ride.VerifiedVehicleID)
		require.EqualValues(t, 10, *ride.VerifiedVehicleID)
	}
}
