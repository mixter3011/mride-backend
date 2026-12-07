package handlers

import (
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

func TestRecentPlacesIncludesOnlyAuthorizedRides(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	for _, email := range []string{"owner@example.test", "other@example.test", "empty@example.test"} {
		require.NoError(t, db.Create(&models.User{Email: email}).Error)
	}
	now := time.Now().UTC().Add(-time.Hour)
	ride := func(owner uint, pickup, dropoff, membership string) {
		t.Helper()
		now = now.Add(time.Minute)
		row := models.Ride{
			UserID: owner, FromLocation: pickup, ToLocation: dropoff, PassengerCount: 4,
			FromLatitude: 28, FromLongitude: 77, ToLatitude: 29, ToLongitude: 78, CreatedAt: now,
		}
		require.NoError(t, db.Create(&row).Error)
		if membership != "" {
			require.NoError(t, db.Create(&models.RidePassenger{RideID: row.ID, PassengerID: 1, Status: membership}).Error)
		}
	}
	ride(1, "Scope A", "Scope B", "")
	ride(2, "scope a", "Scope C", "completed")
	ride(2, "Abandoned", "Do not return", "left")
	ride(2, "Other account", "Private", "")

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	router := gin.New()
	router.GET("/places/recent", middleware.AuthMiddleware(jwt), NewRecentPlacesHandler(services.NewRideSvc(db, nil, nil)))
	call := func(userID, code int, query string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/places/recent"+query, nil)
		if userID > 0 {
			token, err := jwt.GenToken(userID, "fixture@example.test")
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, code, res.Code, res.Body.String())
		return res.Body.String()
	}
	call(0, http.StatusUnauthorized, "")
	call(1, http.StatusBadRequest, "?limit=21")
	require.JSONEq(t, `{"message":"Recent places retrieved successfully","data":[]}`, call(3, http.StatusOK, ""))
	require.JSONEq(t, `{"message":"Recent places retrieved successfully","data":[
		{"address":"scope a","latitude":28,"longitude":77},
		{"address":"Scope C","latitude":29,"longitude":78},
		{"address":"Scope B","latitude":29,"longitude":78}
	]}`, call(1, http.StatusOK, ""))
	require.JSONEq(t, `{"message":"Recent places retrieved successfully","data":[{"address":"scope a","latitude":28,"longitude":77}]}`,
		call(1, http.StatusOK, "?limit=1"))
}
