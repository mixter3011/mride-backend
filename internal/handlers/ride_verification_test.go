package handlers

import (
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

func TestRideDriverVerification(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email, FullName: "Private Fixture Name"}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driverID, driverToken := account("private-driver@example.test")
	passengerID, passengerToken := account("passenger@example.test")
	otherID, otherToken := account("other@example.test")

	rideWithMember := func(state string, memberID uint, membership string) uint {
		t.Helper()
		ride := models.Ride{
			UserID: driverID, PassengerCount: 4, Status: state,
			CarNumber: "HR-51 AB 0123", CarModel: "Fixture Hatchback",
			FromLocation: "Private Origin", ToLocation: "Private Destination",
		}
		require.NoError(t, db.Create(&ride).Error)
		require.NoError(t, db.Create(&models.RidePassenger{
			RideID: ride.ID, PassengerID: memberID, Status: membership,
		}).Error)
		return ride.ID
	}
	joined := rideWithMember("scheduled", passengerID, "active")
	started := rideWithMember("started", passengerID, "active")
	unlinked := rideWithMember("active", passengerID, "active")
	otherRide := rideWithMember("active", otherID, "active")
	left := rideWithMember("active", passengerID, "left")
	cancelled := rideWithMember("cancelled", passengerID, "active")
	completed := rideWithMember("completed", passengerID, "completed")

	router := gin.New()
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.GET("/rides/:id/driver-verification", NewRideDriverVerificationHandler(services.NewRideSvc(db, nil, nil)))
	get := func(id, token string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/rides/"+id+"/driver-verification", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, code, response.Code, response.Body.String())
		return response
	}
	getRide := func(id uint, token string, code int) *httptest.ResponseRecorder {
		t.Helper()
		return get(fmt.Sprint(id), token, code)
	}

	for _, rideID := range []uint{joined, started} {
		allowed := getRide(rideID, passengerToken, http.StatusOK)
		require.Equal(t, "no-store", allowed.Header().Get("Cache-Control"))
		require.JSONEq(t, `{
			"message":"Driver verification summary retrieved successfully",
			"data":{"verified":false,"vehicle_model":"Fixture Hatchback","masked_plate":"****0123"}
		}`, allowed.Body.String())
	}
	unauthenticated := getRide(joined, "", http.StatusUnauthorized)
	require.JSONEq(t, `{"error":{"code":"token_invalid","message":"Authorization header required"}}`, unauthenticated.Body.String())
	for _, invalid := range []string{"not-a-ride", "0", "9223372036854775808"} {
		malformed := get(invalid, passengerToken, http.StatusBadRequest)
		require.JSONEq(t, `{"error":{"code":"invalid_ride_id","message":"Ride ID must be a positive integer"}}`, malformed.Body.String())
	}

	missing := getRide(9999, passengerToken, http.StatusNotFound)
	require.JSONEq(t, `{"error":{"code":"ride_not_found","message":"Ride not found"}}`, missing.Body.String())
	for _, id := range []uint{otherRide, left, cancelled, completed} {
		require.Equal(t, missing.Body.String(), getRide(id, passengerToken, http.StatusNotFound).Body.String())
	}
	require.Equal(t, missing.Body.String(), getRide(joined, otherToken, http.StatusNotFound).Body.String())
	require.Equal(t, missing.Body.String(), getRide(joined, driverToken, http.StatusNotFound).Body.String())

	setupRideApprovals(t, db)
	now := time.Date(2031, 3, 7, 18, 29, 59, 0, time.UTC)
	db.NowFunc = func() time.Time { return now }
	require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, status, created_at, updated_at) VALUES (?, 'verified', ?, ?)", driverID, now, now).Error)
	for _, vehicle := range []struct {
		id           int
		plate, model string
	}{{10, "HR51AB0123", "Approved Compact"}, {11, "HR51CD6789", "Other Approved Vehicle"}} {
		require.NoError(t, db.Exec("INSERT INTO vehicles (id, driver_user_id, registration_plate, model, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
			vehicle.id, driverID, vehicle.plate, vehicle.model, now, now).Error)
	}
	for _, document := range []struct {
		id           uint
		vehicle      any
		kind, expiry string
	}{
		{1, nil, "driving_licence", "2031-04-05"},
		{2, 10, "registration", "2031-04-04"}, {3, 10, "insurance", "2031-03-07"},
		{4, 11, "registration", "2031-04-02"}, {5, 11, "insurance", "2031-04-01"},
	} {
		require.NoError(t, db.Exec("INSERT INTO driver_documents (id, driver_user_id, vehicle_id, kind, object_key, number_ciphertext, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			document.id, driverID, document.vehicle, document.kind, fmt.Sprintf("private-document-%d", document.id), []byte("private-number-fixture"), now).Error)
		require.NoError(t, db.Exec("INSERT INTO driver_document_decisions (document_id, decision, expires_on, decided_at) VALUES (?, 'approved', ?, ?)",
			document.id, document.expiry, now).Error)
	}
	for _, id := range []uint{joined, started, otherRide} {
		require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", id).Update("verified_vehicle_id", 10).Error)
	}
	for _, id := range []uint{joined, started} {
		verified := getRide(id, passengerToken, http.StatusOK)
		require.Equal(t, "no-store", verified.Header().Get("Cache-Control"))
		require.JSONEq(t, `{
			"message":"Driver verification summary retrieved successfully",
			"data":{"verified":true,"vehicle_model":"Approved Compact","masked_plate":"****0123",
			"licence_expires_on":"2031-04-05","registration_expires_on":"2031-04-04","insurance_expires_on":"2031-03-07"}
		}`, verified.Body.String())
	}
	require.Equal(t, missing.Body.String(), getRide(otherRide, passengerToken, http.StatusNotFound).Body.String())
	require.Equal(t, missing.Body.String(), getRide(joined, otherToken, http.StatusNotFound).Body.String())
	const declaredSummary = `{
		"message":"Driver verification summary retrieved successfully",
		"data":{"verified":false,"vehicle_model":"Fixture Hatchback","masked_plate":"****0123"}
	}`
	require.JSONEq(t, declaredSummary, getRide(unlinked, passengerToken, http.StatusOK).Body.String())
	require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", started).Update("verified_vehicle_id", 11).Error)
	require.JSONEq(t, declaredSummary, getRide(started, passengerToken, http.StatusOK).Body.String())

	now = now.Add(time.Second) // Midnight in India, while the profile still says verified.
	require.JSONEq(t, `{
		"message":"Driver verification summary retrieved successfully",
		"data":{"verified":false,"vehicle_model":"Approved Compact","masked_plate":"****0123",
		"licence_expires_on":"2031-04-05","registration_expires_on":"2031-04-04"}
	}`, getRide(joined, passengerToken, http.StatusOK).Body.String())
	require.NoError(t, db.Exec("UPDATE driver_document_decisions SET decision = 'rejected', expires_on = NULL WHERE document_id = 2").Error)
	require.JSONEq(t, declaredSummary, getRide(joined, passengerToken, http.StatusOK).Body.String())
}
