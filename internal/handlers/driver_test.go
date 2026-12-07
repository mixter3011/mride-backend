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

func TestDriverStatus(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.Exec("CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text NOT NULL)").Error)

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	tokenFor := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	ownerID, ownerToken := tokenFor("driver@example.test")
	_, passengerToken := tokenFor("passenger@example.test")
	require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, status) VALUES (?, ?)", ownerID, "submitted").Error)

	router := gin.New()
	router.Group("/", middleware.AuthMiddleware(jwt)).
		GET("/driver/status", NewDriverStatusHandler(services.NewDriverSvc(db)))
	request := func(path, token string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, code, response.Code, response.Body.String())
		return response
	}

	unauthorized := request("/driver/status", "", http.StatusUnauthorized)
	require.JSONEq(t, `{"error":{"code":"token_invalid","message":"Authorization header required"}}`, unauthorized.Body.String())

	owner := request("/driver/status", ownerToken, http.StatusOK)
	require.Equal(t, "no-store", owner.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"message":"Driver status retrieved successfully","data":{"status":"submitted"}}`, owner.Body.String())

	passenger := request(fmt.Sprintf("/driver/status?user_id=%d", ownerID), passengerToken, http.StatusOK)
	require.JSONEq(t, `{"message":"Driver status retrieved successfully","data":{"status":"not_started"}}`, passenger.Body.String())

	require.NoError(t, sqlDB.Close())
	failed := request("/driver/status", ownerToken, http.StatusInternalServerError)
	require.JSONEq(t, `{"error":{"code":"driver_status_failed","message":"Could not retrieve driver status"}}`, failed.Body.String())
}
