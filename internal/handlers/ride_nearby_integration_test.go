package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNearbyDiscoversRidesFromBothCreatePaths(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	now := time.Now().Truncate(time.Second)

	t.Setenv("GOOGLE_MAPS_API_KEY", "test-api-key")
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	http.DefaultClient = &http.Client{Transport: rideGeocodingTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "maps.googleapis.com", req.URL.Host)
		var location string
		switch req.URL.Query().Get("address") {
		case "Fixture Pickup":
			location = `"lat":28.4234,"lng":77.3056`
		case "Fixture Destination":
			location = `"lat":28.5201,"lng":77.4056`
		default:
			t.Fatalf("unexpected geocoding address")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			fmt.Sprintf(`{"status":"OK","results":[{"geometry":{"location":{%s}}}]}`, location)))}, nil
	})}

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (models.User, string) {
		t.Helper()
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user, token
	}
	driver, driverToken := account("driver@example.test")
	rider, riderToken := account("rider@example.test")
	handler := NewRideHandler(services.NewRideSvc(db, nil, nil))
	var logs bytes.Buffer
	router := gin.New()
	router.Use(middleware.AccessLog(slog.New(slog.NewJSONHandler(&logs, nil))))
	routes := router.Group("/", middleware.AuthMiddleware(jwt))
	routes.POST("/ride/create", handler.CreateRide)
	routes.POST("/rides", handler.CreateRide)
	routes.GET("/rides/nearby", handler.GetNearbyRides)

	request := func(method, path, token string, body []byte, etag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-None-Match", etag)
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	create := func(path string, departure time.Time) uint {
		t.Helper()
		price := 0.0
		body, err := json.Marshal(models.CreateRideReq{
			CarNumber: "HR51AB0123", CarModel: "Fixture car", PassengerCount: 3,
			Price: &price, FromLocation: "Fixture Pickup", ToLocation: "Fixture Destination",
			DepartureTime: departure,
		})
		require.NoError(t, err)
		resp := request(http.MethodPost, path, driverToken, body, "")
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var created struct{ Data models.RideResp }
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
		var stored models.Ride
		require.NoError(t, db.First(&stored, created.Data.Ride.ID).Error)
		require.Equal(t, driver.ID, stored.UserID)
		require.WithinDuration(t, departure, stored.DepartureTime, 0)
		require.Equal(t, "active", stored.Status)
		require.Equal(t, 3, stored.PassengerCount)
		require.Equal(t, &price, stored.Price)
		require.Zero(t, stored.EstimatedDuration)
		require.Nil(t, stored.VerifiedVehicleID)
		require.Equal(t, []float64{28.4234, 77.3056, 28.5201, 77.4056},
			[]float64{stored.FromLatitude, stored.FromLongitude, stored.ToLatitude, stored.ToLongitude})
		return stored.ID
	}
	legacy := create("/ride/create", now.Add(2*time.Minute))
	current := create("/rides", now.Add(2*time.Hour))
	later := create("/ride/create", now.Add(25*time.Hour))

	const pickup = "/rides/nearby?from_lat=28.4234&from_lng=77.3056"
	const route = pickup + "&to_lat=28.5201&to_lng=77.4056"
	for _, tc := range []struct {
		name, path string
		want       []uint
	}{
		{"exact_route", route + "&radius=1", []uint{legacy, current}},
		{"pickup_only_wide_radius_and_window", pickup + "&radius=100&window_hours=48", []uint{legacy, current, later}},
		{"pickup_only_still_applies_radius", strings.Replace(pickup, "28.4234", "28.4334", 1) + "&radius=1", nil},
		{"long_coordinate_and_radius_names", "/rides/nearby?from_latitude=28.4234&from_longitude=77.3056&radius_km=1", []uint{legacy, current}},
		{"long_destination_names", pickup + "&to_latitude=28.5201&to_longitude=77.4056", []uint{legacy, current}},
		{"kilometers_include", strings.Replace(route, "28.4234", "28.4334", 1) + "&radius=2", []uint{legacy, current}},
		{"kilometers_exclude", strings.Replace(route, "28.4234", "28.4334", 1) + "&radius=1", nil},
		{"radius_alias_excludes", strings.Replace(route, "28.4234", "28.4334", 1) + "&radius_km=1", nil},
		{"short_names_take_precedence", route + "&from_latitude=0&radius=2&radius_km=1", []uint{legacy, current}},
		{"destination_radius_still_applies", strings.Replace(route, "28.5201", "29.5201", 1) + "&radius=1", nil},
		{"explicit_zero_destination_still_applies", pickup + "&to_lat=0&to_lng=0&radius=100", nil},
		{"route_deviation_still_applies", strings.Replace(route, "28.4234", "28.4334", 1) + "&radius=2&max_route_deviation_km=0.1", nil},
		{"expanded_window", route + "&window_hours=48", []uint{legacy, current, later}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := request(http.MethodGet, tc.path, riderToken, nil, "")
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			var found struct{ Data []models.RideResp }
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &found))
			var ids []uint
			for _, result := range found.Data {
				require.Empty(t, result.MyRole)
				require.Equal(t, 3, result.AvailableSeats)
				ids = append(ids, result.Ride.ID)
			}
			assert.ElementsMatch(t, tc.want, ids)
		})
	}

	t.Run("access_log", func(t *testing.T) {
		logs.Reset()
		first := request(http.MethodGet, route, riderToken, nil, "")
		require.Equal(t, http.StatusOK, first.Code)
		cached := request(http.MethodGet, route, riderToken, nil, first.Header().Get("ETag"))
		require.Equal(t, http.StatusNotModified, cached.Code)
		lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
		require.Len(t, lines, 2)
		for _, line := range lines {
			var entry map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &entry))
			assert.Equal(t, "http_request", entry["msg"])
			assert.Equal(t, float64(rider.ID), entry["user_id"])
			assert.Equal(t, float64(2), entry["result_count"])
			assert.Equal(t, 28.42, entry["from_lat"])
			assert.Equal(t, 77.31, entry["from_lng"])
			assert.Equal(t, 28.52, entry["to_lat"])
			assert.Equal(t, 77.41, entry["to_lng"])
			assert.NotContains(t, line, riderToken)
		}
	})
}
