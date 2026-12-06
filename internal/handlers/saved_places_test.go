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

func TestSavedPlacesCRUD(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.SavedPlace{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	owner, other := models.User{Email: "owner@example.test"}, models.User{Email: "other@example.test"}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&other).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	ownerToken, err := jwt.GenToken(int(owner.ID), owner.Email)
	require.NoError(t, err)
	otherToken, err := jwt.GenToken(int(other.ID), other.Email)
	require.NoError(t, err)
	router := gin.New()
	RegisterSavedPlaces(router.Group("/", middleware.AuthMiddleware(jwt)), services.NewSavedPlacesSvc(db))

	const collection = "/places/saved"
	request := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equal(t, status, resp.Code, resp.Body.String())
		return resp
	}
	placeData := func(resp *httptest.ResponseRecorder) models.SavedPlace {
		t.Helper()
		var envelope struct{ Data models.SavedPlace }
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &envelope))
		return envelope.Data
	}

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		unauthorized := request(method, collection+"/1", "", "", http.StatusUnauthorized)
		require.Contains(t, unauthorized.Body.String(), "token_invalid")
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		request(method, collection, "", "", http.StatusUnauthorized)
	}
	empty := request(http.MethodGet, collection, ownerToken, "", http.StatusOK)
	require.JSONEq(t, `{"message":"Saved places retrieved successfully","data":[]}`, empty.Body.String())

	for _, body := range []string{
		`{"label":" ","address":"Address","latitude":0,"longitude":0}`,
		`{"label":"Home","address":" ","latitude":0,"longitude":0}`,
		`{"label":"Home","address":"Address","longitude":0}`,
		`{"label":"Home","address":"Address","latitude":91,"longitude":0}`,
		`{"label":"Home","address":"Address","latitude":0,"longitude":181}`,
	} {
		rejected := request(http.MethodPost, collection, ownerToken, body, http.StatusBadRequest)
		require.Contains(t, rejected.Body.String(), "invalid_place")
	}

	created := request(http.MethodPost, collection, ownerToken,
		`{"label":" Home ","address":" 1 Test Street ","latitude":0,"longitude":0,"user_id":2}`, http.StatusCreated)
	place := placeData(created)
	require.Positive(t, place.ID)
	require.Equal(t, "Home", place.Label)
	require.Equal(t, "1 Test Street", place.Address)
	require.Zero(t, place.Latitude)
	require.Zero(t, place.Longitude)
	require.Equal(t, "UTC", place.CreatedAt.Location().String())
	require.NotContains(t, created.Body.String(), "user_id")
	path := created.Header().Get("Location")
	require.True(t, strings.HasPrefix(path, collection+"/"))
	require.Equal(t, place.ID, placeData(request(http.MethodGet, path, ownerToken, "", http.StatusOK)).ID)
	listed := request(http.MethodGet, collection, ownerToken, "", http.StatusOK)
	require.Contains(t, listed.Body.String(), "1 Test Street")
	otherList := request(http.MethodGet, collection, otherToken, "", http.StatusOK)
	require.JSONEq(t, empty.Body.String(), otherList.Body.String())

	const replacement = `{"label":"Office","address":"2 Test Street","latitude":28.4,"longitude":77.3}`
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		missing := request(method, path, otherToken, replacement, http.StatusNotFound)
		require.Contains(t, missing.Body.String(), "place_not_found")
		request(method, collection+"/not-an-id", ownerToken, replacement, http.StatusBadRequest)
	}
	require.Equal(t, place, placeData(request(http.MethodGet, path, ownerToken, "", http.StatusOK)))
	updated := placeData(request(http.MethodPut, path, ownerToken, replacement, http.StatusOK))
	require.Equal(t, place.ID, updated.ID)
	require.Equal(t, "Office", updated.Label)
	require.Equal(t, "2 Test Street", updated.Address)
	require.Equal(t, 28.4, updated.Latitude)
	require.Equal(t, 77.3, updated.Longitude)
	require.Equal(t, updated, placeData(request(http.MethodGet, path, ownerToken, "", http.StatusOK)))
	require.Empty(t, request(http.MethodDelete, path, ownerToken, "", http.StatusNoContent).Body.String())
	request(http.MethodGet, path, ownerToken, "", http.StatusNotFound)
	request(http.MethodDelete, path, ownerToken, "", http.StatusNotFound)
}
