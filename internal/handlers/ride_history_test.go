package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRideHistory(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	caller := models.User{Email: "caller@example.test"}
	other := models.User{Email: "other@example.test"}
	require.NoError(t, db.Create(&caller).Error)
	require.NoError(t, db.Create(&other).Error)
	now := time.Now().Truncate(time.Second)
	ride := func(owner uint, status string, departure time.Time) uint {
		row := models.Ride{UserID: owner, Status: status, DepartureTime: departure, PassengerCount: 1}
		require.NoError(t, db.Create(&row).Error)
		return row.ID
	}
	membership := func(id uint, status string) {
		row := models.RidePassenger{RideID: id, PassengerID: caller.ID, Status: status}
		require.NoError(t, db.Create(&row).Error)
	}
	tied := now.Add(-time.Hour)
	completed := ride(caller.ID, "completed", tied)
	cancelled := ride(caller.ID, "cancelled", tied)
	legacyExpired := ride(caller.ID, "active", now.Add(-2*time.Hour))
	ride(caller.ID, "active", now.Add(time.Hour))
	started := ride(caller.ID, "started", tied)
	require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", started).
		Updates(map[string]any{"started_at": tied, "estimated_duration": 30}).Error)
	joinedCompleted := ride(other.ID, "completed", tied)
	membership(joinedCompleted, "completed")
	membership(joinedCompleted, "completed")
	joinedCancelled := ride(other.ID, "cancelled", now.Add(-2*time.Hour))
	membership(joinedCancelled, "active")
	joinedExpired := ride(other.ID, "expired", now.Add(-3*time.Hour))
	membership(joinedExpired, "active")
	membership(ride(other.ID, "completed", tied), "left")
	ride(other.ID, "completed", tied)

	jwt := services.NewJWTSvc("test-signing-key", db)
	token, err := jwt.GenToken(int(caller.ID), caller.Email)
	require.NoError(t, err)
	router := gin.New()
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	service := services.NewRideSvc(db, nil, nil)
	protected.GET("/rides/history", NewRideHistoryHandler(service))

	get := func(query, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/rides/history?"+query, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	type item struct {
		ID        uint   `json:"id"`
		Status    string `json:"status"`
		Departure string `json:"departure_time"`
	}
	type page struct {
		Rides      []item `json:"rides"`
		NextCursor string `json:"next_cursor"`
	}
	fetch := func(query string) page {
		t.Helper()
		resp := get(query, token)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var result struct {
			Data page `json:"data"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
		return result.Data
	}

	first := fetch("role=created&limit=1")
	require.Equal(t, []item{{cancelled, "cancelled", tied.UTC().Format(time.RFC3339)}}, first.Rides)
	require.NotEmpty(t, first.NextCursor)
	next := fetch("role=created&limit=2&cursor=" + url.QueryEscape(first.NextCursor))
	require.Equal(t, []item{
		{completed, "completed", tied.UTC().Format(time.RFC3339)},
		{legacyExpired, "expired", now.Add(-2 * time.Hour).UTC().Format(time.RFC3339)},
	}, next.Rides)
	require.Empty(t, next.NextCursor)

	joined := fetch("role=joined")
	require.Equal(t, []item{
		{joinedCompleted, "completed", tied.UTC().Format(time.RFC3339)},
		{joinedCancelled, "cancelled", now.Add(-2 * time.Hour).UTC().Format(time.RFC3339)},
		{joinedExpired, "expired", now.Add(-3 * time.Hour).UTC().Format(time.RFC3339)},
	}, joined.Rides)
	require.Equal(t, next.Rides[1:], fetch("role=created&status=expired").Rides)
	require.Equal(t, joined.Rides[1:2], fetch("role=joined&status=cancelled").Rides)
	require.Equal(t, joined.Rides[:1], fetch("role=joined&status=completed").Rides)

	for _, query := range []string{"", "role=other", "role=created&status=active",
		"role=created&limit=0", "role=created&limit=101", "role=created&cursor=broken",
		"role=joined&cursor=" + url.QueryEscape(first.NextCursor)} {
		require.Equal(t, http.StatusBadRequest, get(query, token).Code, query)
	}
	require.Equal(t, http.StatusUnauthorized, get("role=created", "").Code)

	require.NoError(t, service.ReconcileRideLifecycle(context.Background(), now))
	require.Equal(t, []item{
		{started, "completed", tied.UTC().Format(time.RFC3339)},
		{completed, "completed", tied.UTC().Format(time.RFC3339)},
	}, fetch("role=created&status=completed").Rides)
}
