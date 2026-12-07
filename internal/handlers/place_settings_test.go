package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPlaceSettingsUsesOwnedSavedPlaces(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.SavedPlace{}, &models.UserPlaceSettings{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()

	home := models.SavedPlace{ID: 1, UserID: 1, Label: "Home", PlacePoint: models.PlacePoint{Address: "Fixture address", Latitude: 28, Longitude: 77}}
	foreign := models.SavedPlace{ID: 2, UserID: 2, Label: "Other", PlacePoint: models.PlacePoint{Address: "Private address"}}
	require.NoError(t, db.Create(&home).Error)
	require.NoError(t, db.Create(&foreign).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(1, "fixture@example.test")
	require.NoError(t, err)
	router := gin.New()
	RegisterSavedPlaces(router.Group("/", middleware.AuthMiddleware(jwt)), services.NewSavedPlacesSvc(db))
	call := func(method, body, bearer string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/places/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, want, res.Code, res.Body.String())
		return res.Body.String()
	}
	call("GET", "", "", http.StatusUnauthorized)
	require.JSONEq(t, `{"message":"Place settings retrieved successfully","data":{"home":null,"work":null}}`,
		call("GET", "", token, http.StatusOK))
	call("PUT", `{"home_place_id":1,"work_place_id":2}`, token, http.StatusNotFound)
	call("PUT", `{"home_place_id":0}`, token, http.StatusBadRequest)
	call("PUT", `{"home_place_id":1,"work_place_id":null}`, token, http.StatusOK)
	require.NoError(t, db.Model(&home).Update("address", "Updated fixture address").Error)
	var result struct{ Data models.PlaceSettingsView }
	require.NoError(t, json.Unmarshal([]byte(call("GET", "", token, http.StatusOK)), &result))
	require.NotNil(t, result.Data.Home)
	require.Equal(t, "Updated fixture address", result.Data.Home.Address)
	require.Nil(t, result.Data.Work)
	call("PUT", `{"home_place_id":null,"work_place_id":null}`, token, http.StatusOK)
	require.JSONEq(t, `{"message":"Place settings retrieved successfully","data":{"home":null,"work":null}}`,
		call("GET", "", token, http.StatusOK))
}
