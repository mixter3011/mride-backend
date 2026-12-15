package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestNearbyRidesIncludesCallerRides(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	now := time.Now()
	rider := models.User{Email: "rider@example.test"}
	driver := models.User{Email: "driver@example.test"}
	require.NoError(t, db.Create(&rider).Error)
	require.NoError(t, db.Create(&driver).Error)

	ride := func(owner uint, departure time.Time, status string, nearby bool) uint {
		entry := models.Ride{UserID: owner, PassengerCount: 1, DepartureTime: departure, Status: status,
			FromLatitude: 19.0, FromLongitude: 72.8, ToLatitude: 19.1, ToLongitude: 72.9}
		if nearby {
			entry.FromLatitude, entry.FromLongitude = 28.4, 77.3
			entry.ToLatitude, entry.ToLongitude = 28.5, 77.4
		}
		require.NoError(t, db.Create(&entry).Error)
		return entry.ID
	}
	nearbyID := ride(driver.ID, now.Add(time.Hour), "active", true)
	joinedID := ride(driver.ID, now.Add(2*time.Hour), "active", false)
	ownedID := ride(rider.ID, now.Add(3*time.Hour), "active", false)
	ride(rider.ID, now.Add(-time.Hour), "active", true)
	ride(rider.ID, now.Add(time.Hour), "cancelled", true)
	ride(driver.ID, now.Add(time.Hour), "expired", true)
	ride(driver.ID, now.Add(3*time.Hour), "active", true)
	corner := ride(driver.ID, now.Add(time.Hour), "active", true)
	require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", corner).
		Updates(map[string]any{"from_latitude": 28.408, "from_longitude": 77.308}).Error)
	inactiveID := ride(driver.ID, now.Add(time.Hour), "active", false)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: joinedID, PassengerID: rider.ID, Status: "active"}).Error)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: inactiveID, PassengerID: rider.ID, Status: "left"}).Error)

	jwt := services.NewJWTSvc("test-signing-key", db)
	token, err := jwt.GenToken(int(rider.ID), rider.Email)
	require.NoError(t, err)
	router := gin.New()
	handler := NewRideHandler(services.NewRideSvc(db, nil, nil))
	router.GET("/rides/nearby", middleware.AuthMiddleware(jwt), handler.GetNearbyRides)
	const query = "/rides/nearby?from_lat=28.4&from_lng=77.3&to_lat=28.5&to_lng=77.4&radius=1&window_hours=2"
	fetch := func(path, bearer, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("If-None-Match", etag)
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	resp := fetch(query, token, "")

	require.Equal(t, http.StatusOK, resp.Code)
	require.Contains(t, resp.Body.String(), `"avatar_url":null`)
	var body struct {
		Data []struct {
			Ride struct {
				ID uint `json:"id"`
			} `json:"ride"`
			AvailableSeats int      `json:"available_seats"`
			MyRole         string   `json:"my_role"`
			MyStatus       string   `json:"my_status"`
			HeadingDeg     *float64 `json:"heading_deg"`
			DistanceM      *int     `json:"distance_m"`
			IsLive         *bool    `json:"is_live"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	wantIDs := []uint{joinedID, ownedID, nearbyID}
	require.Len(t, body.Data, len(wantIDs))
	for i, id := range wantIDs {
		require.Equal(t, id, body.Data[i].Ride.ID)
	}
	require.Zero(t, body.Data[0].AvailableSeats)
	require.Equal(t, "passenger", body.Data[0].MyRole)
	require.Equal(t, "driver", body.Data[1].MyRole)
	require.Equal(t, "active", body.Data[0].MyStatus)
	require.Equal(t, "active", body.Data[1].MyStatus)
	require.Empty(t, body.Data[2].MyRole)
	require.Empty(t, body.Data[2].MyStatus)
	require.NotNil(t, body.Data[2].HeadingDeg)
	require.InDelta(t, 41, *body.Data[2].HeadingDeg, 2)
	require.NotNil(t, body.Data[2].DistanceM)
	require.Zero(t, *body.Data[2].DistanceM)
	require.NotNil(t, body.Data[2].IsLive)
	require.False(t, *body.Data[2].IsLive)

	etag := resp.Header().Get("ETag")
	require.NotEmpty(t, etag)
	require.Equal(t, "private, no-cache", resp.Header().Get("Cache-Control"))
	require.Contains(t, resp.Header().Values("Vary"), "Authorization")
	unchanged := fetch(query, token, `"other", W/`+etag)
	require.Equal(t, http.StatusNotModified, unchanged.Code)
	require.Equal(t, etag, unchanged.Header().Get("ETag"))
	require.Empty(t, unchanged.Body.String())
	require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", nearbyID).Update("status", "expired").Error)
	changed := fetch(query, token, etag)
	require.Equal(t, http.StatusOK, changed.Code)
	require.NotEqual(t, etag, changed.Header().Get("ETag"))

	for i := 0; i < 32; i++ {
		ride(driver.ID, now.Add(time.Hour), "active", true)
	}
	limited := fetch(query, token, "")
	require.Equal(t, http.StatusOK, limited.Code)
	require.NoError(t, json.Unmarshal(limited.Body.Bytes(), &body))
	require.Len(t, body.Data, 30)
	require.Equal(t, joinedID, body.Data[0].Ride.ID)
	require.Equal(t, ownedID, body.Data[1].Ride.ID)

	stranger := models.User{Email: "stranger@example.test"}
	require.NoError(t, db.Create(&stranger).Error)
	strangerToken, err := jwt.GenToken(int(stranger.ID), stranger.Email)
	require.NoError(t, err)
	empty := fetch("/rides/nearby?radius=1", strangerToken, etag)
	require.Equal(t, http.StatusOK, empty.Code)
	require.JSONEq(t, `{"message":"Nearby rides retrieved successfully","data":[]}`, empty.Body.String())
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type SuccessResponse struct {
	Message string      `json:"message"`
	Data    interface{} `json:"data"`
}

type MockRideService struct {
	mock.Mock
}

func (m *MockRideService) CreateRide(userID uint, req models.CreateRideReq) (*models.RideResp, error) {
	args := m.Called(userID, req)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.RideResp), args.Error(1)
}

func (m *MockRideService) DeleteRide(userID, rideID uint) error {
	args := m.Called(userID, rideID)
	return args.Error(0)
}

func (m *MockRideService) GetAllUserRides(userID uint) ([]models.RideResp, error) {
	args := m.Called(userID)
	return args.Get(0).([]models.RideResp), args.Error(1)
}

func (m *MockRideService) GetRideDetail(_ context.Context, userID, rideID uint) (models.RideDetail, error) {
	args := m.Called(userID, rideID)
	return args.Get(0).(models.RideDetail), args.Error(1)
}

func (m *MockRideService) CancelRide(_ context.Context, userID, rideID uint) error {
	return m.Called(userID, rideID).Error(0)
}

func (m *MockRideService) SearchRides(from, to string, locationReq *models.SearchByLocationReq) ([]models.RideResp, error) {
	args := m.Called(from, to, locationReq)
	return args.Get(0).([]models.RideResp), args.Error(1)
}

func (m *MockRideService) GetNearbyRides(userID uint, req models.NearbyRidesReq) ([]models.RideResp, error) {
	args := m.Called(userID, req)
	return args.Get(0).([]models.RideResp), args.Error(1)
}

func (m *MockRideService) JoinRide(userID, rideID uint) error {
	args := m.Called(userID, rideID)
	return args.Error(0)
}

func (m *MockRideService) LeaveRide(userID, rideID uint) error {
	args := m.Called(userID, rideID)
	return args.Error(0)
}

func (m *MockRideService) GetAllRides() ([]models.RideResp, error) {
	args := m.Called()
	return args.Get(0).([]models.RideResp), args.Error(1)
}

func (m *MockRideService) StartRide(userID, rideID uint, req models.StartRideReq) error {
	args := m.Called(userID, rideID, req)
	return args.Error(0)
}

func (m *MockRideService) CompleteRide(userID, rideID uint) error {
	args := m.Called(userID, rideID)
	return args.Error(0)
}

func (m *MockRideService) GetRideProgress(userID, rideID uint) (*models.RideProgressResp, error) {
	args := m.Called(userID, rideID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.RideProgressResp), args.Error(1)
}

func (m *MockRideService) GetActiveRidesForUser(userID uint) ([]models.RideProgressResp, error) {
	args := m.Called(userID)
	return args.Get(0).([]models.RideProgressResp), args.Error(1)
}

func setupRouter(handler *RideHandler) *gin.Engine {
	router := gin.Default()
	return router
}

func setAuthContext(c *gin.Context) {
	c.Set("user_id", 123)
}

func TestRideHandler_CreateRide(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.POST("/rides", handler.CreateRide)

	t.Run("Success", func(t *testing.T) {
		reqBody := models.CreateRideReq{
			CarNumber:      "ABC123",
			CarModel:       "Model S",
			PassengerCount: 3,
			FromLocation:   "New York",
			ToLocation:     "Boston",
			DepartureTime:  time.Now().Add(time.Hour),
		}
		mockResp := &models.RideResp{}

		mockSvc.On("CreateRide", uint(123), mock.MatchedBy(func(req models.CreateRideReq) bool {
			return req.CarNumber == "ABC123" &&
				req.CarModel == "Model S" &&
				req.PassengerCount == 3 &&
				req.FromLocation == "New York" &&
				req.ToLocation == "Boston"
		})).Return(mockResp, nil)

		body, _ := json.Marshal(reqBody)
		req, _ := http.NewRequest("POST", "/rides", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		mockSvc.AssertExpectations(t)
	})

	t.Run("ValidationError", func(t *testing.T) {
		testCases := []struct {
			name   string
			req    models.CreateRideReq
			errMsg string
		}{
			{"SameLocations", models.CreateRideReq{
				CarNumber:      "ABC123",
				CarModel:       "Model S",
				PassengerCount: 2,
				FromLocation:   "New York",
				ToLocation:     "New York",
				DepartureTime:  time.Now().Add(time.Hour),
			}, "From and to locations cannot be the same"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				body, _ := json.Marshal(tc.req)
				req, _ := http.NewRequest("POST", "/rides", bytes.NewBuffer(body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)

				assert.Equal(t, http.StatusBadRequest, w.Code)
				var errResp ErrorResponse
				if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
					t.Errorf("Failed to unmarshal error response: %v", err)
				}
				assert.Equal(t, tc.errMsg, errResp.Error)
			})
		}
	})

	t.Run("ServiceError", func(t *testing.T) {
		reqBody := models.CreateRideReq{
			CarNumber:      "ABC123",
			CarModel:       "Model S",
			PassengerCount: 3,
			FromLocation:   "New York",
			ToLocation:     "Boston",
			DepartureTime:  time.Now().Add(time.Hour),
		}

		mockSvc.Mock.ExpectedCalls = nil
		mockSvc.On("CreateRide", uint(123), mock.MatchedBy(func(req models.CreateRideReq) bool {
			return req.CarNumber == "ABC123"
		})).Return((*models.RideResp)(nil), errors.New("service error"))

		body, _ := json.Marshal(reqBody)
		req, _ := http.NewRequest("POST", "/rides", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestRideHandler_DeleteRide(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.DELETE("/rides/:id", handler.DeleteRide)

	t.Run("Success", func(t *testing.T) {
		mockSvc.On("DeleteRide", uint(123), uint(1)).Return(nil)

		req, _ := http.NewRequest("DELETE", "/rides/1", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("InvalidID", func(t *testing.T) {
		req, _ := http.NewRequest("DELETE", "/rides/abc", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("ServiceError", func(t *testing.T) {
		mockSvc.On("DeleteRide", uint(123), uint(2)).Return(errors.New("service error"))

		req, _ := http.NewRequest("DELETE", "/rides/2", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestRideHandler_GetMyRides(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.GET("/rides/me", handler.GetMyRides)

	t.Run("Success", func(t *testing.T) {
		mockResp := []models.RideResp{}
		mockSvc.On("GetAllUserRides", uint(123)).Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides/me", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("ServiceError", func(t *testing.T) {
		mockSvc.Mock.ExpectedCalls = nil
		mockSvc.On("GetAllUserRides", uint(123)).Return([]models.RideResp(nil), errors.New("service error"))

		req, _ := http.NewRequest("GET", "/rides/me", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestRideHandler_GetRide(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.GET("/rides/:id", handler.GetRide)

	t.Run("Success", func(t *testing.T) {
		mockResp := models.RideDetail{}
		mockSvc.On("GetRideDetail", uint(123), uint(1)).Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides/1", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("NotFound", func(t *testing.T) {
		mockSvc.On("GetRideDetail", uint(123), uint(2)).Return(models.RideDetail{}, gorm.ErrRecordNotFound)

		req, _ := http.NewRequest("GET", "/rides/2", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestRideHandler_SearchRides(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.GET("/rides/search", handler.SearchRides)

	t.Run("TextSearch_Success", func(t *testing.T) {
		mockResp := []models.RideResp{}
		mockSvc.On("SearchRides", "A", "B", (*models.SearchByLocationReq)(nil)).Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides/search?from=A&to=B", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("LocationSearch_Success", func(t *testing.T) {
		mockResp := []models.RideResp{}
		mockSvc.On("SearchRides", "", "", mock.MatchedBy(func(req *models.SearchByLocationReq) bool {
			return req != nil && req.FromLatitude == 19.0760
		})).Return(mockResp, nil)

		url := "/rides/search?from_lat=19.0760&from_lng=72.8777&to_lat=18.5204&to_lng=73.8567&radius=5"
		req, _ := http.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("MissingParams", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/rides/search", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("InvalidCoordinates", func(t *testing.T) {
		url := "/rides/search?from_lat=100&from_lng=72.8777&to_lat=18.5204&to_lng=73.8567"
		req, _ := http.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestRideHandler_GetNearbyRides(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.GET("/rides/nearby", handler.GetNearbyRides)

	validReq := models.NearbyRidesReq{
		FromLatitude:  40.0,
		FromLongitude: -74.0,
		ToLatitude:    41.0,
		ToLongitude:   -75.0,
		RadiusKM:      10,
	}

	t.Run("Success", func(t *testing.T) {
		mockResp := []models.RideResp{}
		mockSvc.On("GetNearbyRides", uint(0), validReq).Return(mockResp, nil)

		url := "/rides/nearby?from_lat=40&from_lng=-74&to_lat=41&to_lng=-75&radius=10"
		req, _ := http.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		mockSvc.AssertExpectations(t)
	})

	t.Run("InvalidCoordinates", func(t *testing.T) {
		testCases := []struct {
			name   string
			params string
		}{
			{"InvalidFromLat", "from_lat=100&from_lng=-74&to_lat=41&to_lng=-75"},
			{"InvalidToLng", "from_lat=40&from_lng=-74&to_lat=41&to_lng=200"},
			{"NaN", "from_lat=NaN"},
			{"InfiniteRadius", "radius=Inf"},
			{"MalformedCoordinate", "from_lng=bad"},
			{"InvalidWindow", "window_hours=169"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				req, _ := http.NewRequest("GET", "/rides/nearby?"+tc.params, nil)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)

				assert.Equal(t, http.StatusBadRequest, w.Code)
			})
		}
	})
}

func TestRideHandler_JoinLeaveRide(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)

	router.POST("/rides/:id/join", handler.JoinRide)
	router.POST("/rides/:id/leave", handler.LeaveRide)

	t.Run("JoinSuccess", func(t *testing.T) {
		mockSvc.On("JoinRide", uint(123), uint(1)).Return(nil)

		req, _ := http.NewRequest("POST", "/rides/1/join", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("LeaveSuccess", func(t *testing.T) {
		mockSvc.On("LeaveRide", uint(123), uint(1)).Return(nil)

		req, _ := http.NewRequest("POST", "/rides/1/leave", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("InvalidID", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/rides/abc/join", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestRideHandler_StartCompleteRide(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)

	router.POST("/rides/:id/start", handler.StartRide)
	router.POST("/rides/:id/complete", handler.CompleteRide)

	t.Run("StartSuccess", func(t *testing.T) {
		mockSvc.On("StartRide", uint(123), uint(1), mock.AnythingOfType("models.StartRideReq")).Return(nil)

		reqBody := models.StartRideReq{
			EstimatedDuration: 60,
			Latitude:          40.0,
			Longitude:         -74.0,
		}

		body, _ := json.Marshal(reqBody)
		req, _ := http.NewRequest("POST", "/rides/1/start", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		mockSvc.AssertExpectations(t)
	})

	t.Run("CompleteSuccess", func(t *testing.T) {
		mockSvc.On("CompleteRide", uint(123), uint(1)).Return(nil)

		req, _ := http.NewRequest("POST", "/rides/1/complete", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestRideHandler_GetRideProgress(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.GET("/rides/:id/progress", handler.GetRideProgress)

	t.Run("Success", func(t *testing.T) {
		mockResp := &models.RideProgressResp{}
		mockSvc.On("GetRideProgress", uint(123), uint(1)).Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides/1/progress", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestRideHandler_GetActiveRides(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.Use(setAuthContext)
	router.GET("/rides/active", handler.GetActiveRides)

	t.Run("Success", func(t *testing.T) {
		mockResp := []models.RideProgressResp{}
		mockSvc.On("GetActiveRidesForUser", uint(123)).Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides/active", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestRideHandler_GetAllRides(t *testing.T) {
	mockSvc := new(MockRideService)
	handler := NewRideHandler(mockSvc)
	router := setupRouter(handler)
	router.GET("/rides", handler.GetAllRides)

	t.Run("Success", func(t *testing.T) {
		mockResp := []models.RideResp{}
		mockSvc.On("GetAllRides").Return(mockResp, nil)

		req, _ := http.NewRequest("GET", "/rides", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("EmptyResponse", func(t *testing.T) {
		mockSvc.On("GetAllRides").Return([]models.RideResp{}, nil)

		req, _ := http.NewRequest("GET", "/rides", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		var resp SuccessResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Errorf("Failed to unmarshal response: %v", err)
		}
		assert.Empty(t, resp.Data.([]interface{}))
	})
}

func TestRideDetailsPrivacy(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	avatars, err := services.NewAvatarURLs("https://cdn.example.test/photos")
	require.NoError(t, err)
	require.NoError(t, avatars.RegisterUserQueries(db))
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(name string, phone *string) (uint, string) {
		t.Helper()
		user := models.User{Email: name + "@example.test", FullName: name, Phone: phone}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driverPhone, memberPhone := "+12025550101", "+12025550102"
	driver, driverToken := account("driver", &driverPhone)
	member, memberToken := account("member", &memberPhone)
	noPhone, noPhoneToken := account("no-phone", nil)
	left, leftToken := account("left", nil)
	_, outsiderToken := account("outsider", nil)
	avatarKey := fmt.Sprintf("avatars/%d/123.webp", driver)
	require.NoError(t, db.Table("users").Where("id = ?", driver).
		Updates(map[string]any{"avatar_key": avatarKey, "avatar_source": "upload"}).Error)
	ride := models.Ride{
		UserID: driver, Status: "active", PassengerCount: 3, CarNumber: "HR51AB1234", CarModel: "Fixture",
		DepartureTime: time.Now().Add(time.Hour), FromLocation: "Campus", ToLocation: "Station",
		FromLatitude: 28.1, ToLatitude: 29.3, FromLongitude: 77.2, ToLongitude: 78.4, Price: testutils.Float64Ptr(20),
	}
	require.NoError(t, db.Create(&ride).Error)
	for _, passenger := range []models.RidePassenger{
		{RideID: ride.ID, PassengerID: member, Status: "active"},
		{RideID: ride.ID, PassengerID: noPhone, Status: "active"},
		{RideID: ride.ID, PassengerID: left, Status: "left"},
	} {
		require.NoError(t, db.Create(&passenger).Error)
	}
	handler := NewRideHandler(services.NewRideSvc(db, nil, nil))
	router := gin.New()
	routes := router.Group("/", middleware.AuthMiddleware(jwt))
	routes.GET("/rides/:id", handler.GetRide)
	routes.GET("/ride/:id", handler.GetRide)
	routes.GET("/rides/:id/passengers", handler.GetRideRoster)
	routes.GET("/ride/:id/passengers", handler.GetRideRoster)
	routes.GET("/rides/all", handler.GetAllRides)
	routes.GET("/rides/my", handler.GetMyRides)

	get := func(route, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, route, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		return res
	}

	detail := func(route, token string) map[string]any {
		t.Helper()
		res := get(route, token, http.StatusOK)
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		var envelope struct{ Data map[string]any }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &envelope))
		return envelope.Data
	}
	for _, prefix := range []string{"/ride/", "/rides/"} {
		route := fmt.Sprintf("%s%d", prefix, ride.ID)
		t.Run(prefix, func(t *testing.T) {
			for _, token := range []string{outsiderToken, leftToken} {
				public := detail(route, token)
				require.Equal(t, "", public["my_role"])
				require.Equal(t, float64(1), public["available_seats"])
				require.NotContains(t, public, "roster")
				require.NotContains(t, public, "joined_users")
				driverRow := public["driver"].(map[string]any)
				require.NotContains(t, driverRow, "phone")
				require.NotContains(t, driverRow, "email")
				publicRide := public["ride"].(map[string]any)
				require.Equal(t, "****1234", publicRide["car_number"])
				require.Equal(t, float64(20), publicRide["price"])
				require.Equal(t, "Campus", publicRide["pickup"].(map[string]any)["address"])
				require.NotContains(t, publicRide["driver"].(map[string]any), "phone")
				get(route+"/passengers", token, http.StatusNotFound)
			}
			driverDetail := detail(route, driverToken)
			require.Equal(t, "driver", driverDetail["my_role"])
			driverRoster := driverDetail["roster"].([]any)
			require.Len(t, driverRoster, 3)
			require.NotContains(t, driverRoster[0].(map[string]any), "phone")
			require.Equal(t, memberPhone, driverRoster[1].(map[string]any)["phone"])
			require.Contains(t, driverRoster[2].(map[string]any), "phone")
			require.Nil(t, driverRoster[2].(map[string]any)["phone"])
			_, err := time.Parse(time.RFC3339, driverRoster[1].(map[string]any)["joined_at"].(string))
			require.NoError(t, err)

			for _, token := range []string{memberToken, noPhoneToken} {
				memberDetail := detail(route, token)
				require.Equal(t, "passenger", memberDetail["my_role"])
				publicDriver := memberDetail["driver"].(map[string]any)
				require.Equal(t, driverPhone, publicDriver["phone"])
				require.Equal(t, "https://cdn.example.test/photos/"+avatarKey, publicDriver["avatar_url"])
				require.Equal(t, driverPhone, memberDetail["ride"].(map[string]any)["driver"].(map[string]any)["phone"])
				memberRoster := memberDetail["roster"].([]any)
				require.Len(t, memberRoster, 3)
				require.Equal(t, driverPhone, memberRoster[0].(map[string]any)["phone"])
				require.NotContains(t, memberRoster[1].(map[string]any), "phone")
				require.NotContains(t, memberRoster[2].(map[string]any), "phone")
				roster := get(route+"/passengers", token, http.StatusOK)
				require.Contains(t, roster.Body.String(), driverPhone)
				require.NotContains(t, roster.Body.String(), memberPhone)
			}
		})
	}

	public := get("/rides/all", outsiderToken, http.StatusOK)
	require.NotContains(t, public.Body.String(), driverPhone)
	require.NotContains(t, public.Body.String(), memberPhone)
	memberCards := get("/rides/my", memberToken, http.StatusOK)
	require.Contains(t, memberCards.Body.String(), driverPhone)
	require.NotContains(t, memberCards.Body.String(), memberPhone)

	route := fmt.Sprintf("/rides/%d", ride.ID)
	get(route, "", http.StatusUnauthorized)
	get("/rides/0", memberToken, http.StatusBadRequest)
	require.NoError(t, db.Model(&ride).Update("status", "completed").Error)
	inaccessible := get(route, outsiderToken, http.StatusNotFound)
	missing := get("/rides/999999", outsiderToken, http.StatusNotFound)
	require.JSONEq(t, missing.Body.String(), inaccessible.Body.String())
	require.NotContains(t, detail(route, driverToken)["roster"].([]any)[1].(map[string]any), "phone")
}
