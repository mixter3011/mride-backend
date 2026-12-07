package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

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
}
