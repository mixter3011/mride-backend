package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCampusRoute(t *testing.T) {
	jwt := services.NewJWTSvc("fixture-signing-key", nil)
	token, err := jwt.GenToken(1, "fixture@example.test")
	require.NoError(t, err)
	call := func(point *models.PlacePoint, bearer string) *httptest.ResponseRecorder {
		router := gin.New()
		router.GET("/places/campus", middleware.AuthMiddleware(jwt), NewCampusHandler(point))
		req := httptest.NewRequest(http.MethodGet, "/places/campus", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	point := &models.PlacePoint{Address: "Test campus", Latitude: 0, Longitude: 77.3}
	require.Equal(t, http.StatusUnauthorized, call(point, "").Code)
	require.Equal(t, http.StatusNotFound, call(nil, token).Code)
	res := call(point, token)
	require.Equal(t, http.StatusOK, res.Code)
	require.JSONEq(t, `{"message":"Campus location retrieved successfully","data":{"address":"Test campus","latitude":0,"longitude":77.3}}`, res.Body.String())
}
