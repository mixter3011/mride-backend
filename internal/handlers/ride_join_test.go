package handlers

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var joinTestPostgres = flag.String("join-test-postgres", "", "DSN for a disposable PostgreSQL join fixture")

func TestConcurrentRideJoin(t *testing.T) {
	for _, tc := range []struct {
		name          string
		capacity      int
		samePassenger bool
		rejection     string
	}{
		{"last seat", 1, false, "no available seats"},
		{"duplicate passenger", 2, true, "you have already joined this ride"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelsToMigrate := []interface{}{&models.User{}, &models.Ride{}, &models.RidePassenger{}}
			var db *gorm.DB
			if *joinTestPostgres == "" {
				db = testutils.SetupTestDB(t, modelsToMigrate...)
			} else {
				var err error
				db, err = gorm.Open(postgres.Open(*joinTestPostgres), &gorm.Config{
					Logger: logger.Default.LogMode(logger.Silent),
				})
				require.NoError(t, err)
				require.NoError(t, db.AutoMigrate(modelsToMigrate...))
			}
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			if *joinTestPostgres == "" {
				sqlDB.SetMaxOpenConns(1)
			}

			jwt := services.NewJWTSvc("fixture-signing-key", db)
			account := func(role string) (uint, string) {
				t.Helper()
				user := models.User{Email: fmt.Sprintf("%s-%d-%t@example.test", role, tc.capacity, tc.samePassenger)}
				require.NoError(t, db.Create(&user).Error)
				token, err := jwt.GenToken(int(user.ID), user.Email)
				require.NoError(t, err)
				return user.ID, token
			}
			driverID, _ := account("driver")
			_, firstToken := account("first")
			_, secondToken := account("second")
			if tc.samePassenger {
				secondToken = firstToken
			}
			ride := models.Ride{
				UserID: driverID, PassengerCount: tc.capacity, Status: "active",
				DepartureTime: time.Now().Add(time.Hour),
			}
			require.NoError(t, db.Create(&ride).Error)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			// If a capacity check runs outside the transaction, let both requests
			// observe the old seat count before either can write a membership.
			var unprotectedChecks atomic.Int32
			bothChecked := make(chan struct{})
			require.NoError(t, db.Callback().Query().After("gorm:query").
				Register("fixture:unprotected_seat_count", func(query *gorm.DB) {
					_, isCount := query.Statement.Dest.(*int64)
					_, inTransaction := query.Statement.ConnPool.(gorm.TxCommitter)
					if query.Statement.Context != ctx || query.Statement.Table != "ride_passengers" || !isCount || inTransaction {
						return
					}
					if unprotectedChecks.Add(1) == 2 {
						close(bothChecked)
					}
					select {
					case <-bothChecked:
					case <-ctx.Done():
						query.AddError(ctx.Err())
					}
				}))

			router := gin.New()
			handler := NewRideHandler(services.NewRideSvc(db.WithContext(ctx), nil, nil))
			router.POST("/ride/:id/join", middleware.AuthMiddleware(jwt), handler.JoinRide)
			path := fmt.Sprintf("/ride/%d/join", ride.ID)
			start := make(chan struct{})
			responses := make(chan *httptest.ResponseRecorder, 2)
			for _, token := range []string{firstToken, secondToken} {
				go func() {
					<-start
					request := httptest.NewRequest(http.MethodPost, path, nil)
					request.Header.Set("Authorization", "Bearer "+token)
					response := httptest.NewRecorder()
					router.ServeHTTP(response, request)
					responses <- response
				}()
			}
			close(start)
			first, second := <-responses, <-responses
			require.ElementsMatch(t, []int{http.StatusOK, http.StatusBadRequest}, []int{first.Code, second.Code},
				"first body: %s, second body: %s", first.Body.String(), second.Body.String())
			if first.Code == http.StatusBadRequest {
				first, second = second, first
			}
			require.JSONEq(t, `{"message":"Successfully joined the ride"}`, first.Body.String())
			require.JSONEq(t, fmt.Sprintf(`{"error":%q}`, tc.rejection), second.Body.String())
			var active int64
			require.NoError(t, db.Model(&models.RidePassenger{}).
				Where("ride_id = ? AND status = ?", ride.ID, "active").Count(&active).Error)
			require.EqualValues(t, 1, active)
		})
	}
}

func TestRideCancellation(t *testing.T) {
	var db *gorm.DB
	if *joinTestPostgres == "" {
		db = testutils.SetupTestDB(t, &models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.Notification{})
	} else {
		var err error
		db, err = gorm.Open(postgres.Open(*joinTestPostgres), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		require.NoError(t, db.AutoMigrate(&models.User{}, &models.Ride{}, &models.RidePassenger{}, &models.Notification{}))
	}
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	if *joinTestPostgres == "" {
		sqlDB.SetMaxOpenConns(1)
	}
	require.NoError(t, db.Exec(`CREATE TABLE ride_idempotency (
		user_id bigint NOT NULL, key_digest bytea NOT NULL, request_digest bytea NOT NULL,
		response bytea NOT NULL, expires_at timestamp NOT NULL, PRIMARY KEY (user_id,key_digest)
	)`).Error)

	jwt := services.NewJWTSvc("fixture-ride-cancel-key", db)
	account := func(name string) (uint, string) {
		t.Helper()
		user := models.User{FullName: name, Email: name + "@example.test"}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	driver, ownerToken := account("cancel-driver")
	member, memberToken := account("cancel-member")
	challenger, challengerToken := account("cancel-challenger")
	makeRide := func(status string) uint {
		t.Helper()
		ride := models.Ride{UserID: driver, PassengerCount: 2, Status: status, DepartureTime: time.Now().Add(time.Hour)}
		require.NoError(t, db.Create(&ride).Error)
		return ride.ID
	}
	ws := services.NewWebSocketSvc(db)
	t.Cleanup(ws.Shutdown)
	notify := services.NewNotificationSvc(db, ws)
	svc := services.NewRideSvc(db, notify, ws)
	h := NewRideHandler(svc)
	h.UseRideIdempotency(svc)
	router := gin.New()
	require.NoError(t, middleware.ConfigureTrustedProxies(router, "127.0.0.1"))
	router.GET("/ws", middleware.WebSocketAuthMiddleware(jwt), NewWebSocketHandler(ws, jwt).HandleWebSocket)
	routes := router.Group("/", middleware.AuthMiddleware(jwt))
	routes.POST("/rides/:id/cancel", h.CancelRide)
	routes.POST("/ride/:id/cancel", h.CancelRide)
	routes.POST("/ride/:id/join", h.JoinRide)
	post := func(path, token, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	id := makeRide("active")
	require.NoError(t, db.Create(&models.RidePassenger{RideID: id, PassengerID: member, Status: "active"}).Error)
	path := fmt.Sprintf("/rides/%d/cancel", id)

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	memberSocket := dialRealtimeFixture(t, server, memberToken, "192.0.2.40")
	ownerSocket := dialRealtimeFixture(t, server, ownerToken, "192.0.2.41")
	next := func(socket *websocket.Conn, kind string) services.WSMessage {
		t.Helper()
		require.NoError(t, socket.SetReadDeadline(time.Now().Add(5*time.Second)))
		var event services.WSMessage
		require.NoError(t, socket.ReadJSON(&event))
		require.Equal(t, kind, event.Type)
		return event
	}
	expectQuiet := func() {
		t.Helper()
		require.NoError(t, ws.SendToUser(int(member), services.WSMessage{Type: "checkpoint"}))
		next(memberSocket, "checkpoint")
	}

	require.Equal(t, http.StatusNotFound, post(path, memberToken, "").Code)
	require.Equal(t, http.StatusConflict, post(fmt.Sprintf("/rides/%d/cancel", makeRide("completed")), ownerToken, "").Code)

	var failResponse atomic.Bool
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("fixture:cancel_response", func(tx *gorm.DB) {
		if failResponse.Load() && tx.Statement.Table == "ride_idempotency" {
			tx.AddError(fmt.Errorf("fixture cancellation response failure"))
		}
	}))
	failResponse.Store(true)
	require.Equal(t, http.StatusServiceUnavailable, post(path, ownerToken, "cancel").Code)
	var ride models.Ride
	require.NoError(t, db.First(&ride, id).Error)
	require.Equal(t, "active", ride.Status)
	var memberRow models.RidePassenger
	require.NoError(t, db.Where("ride_id = ? AND passenger_id = ?", id, member).Take(&memberRow).Error)
	require.Equal(t, "active", memberRow.Status)
	var notices int64
	require.NoError(t, db.Model(&models.Notification{}).Count(&notices).Error)
	require.Zero(t, notices)
	expectQuiet()

	failResponse.Store(false)
	resp := post(path, ownerToken, "cancel")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	change := next(memberSocket, "ride_changed")
	require.Equal(t, map[string]any{"ride_id": float64(id), "reason": "cancelled"}, change.Data)
	event := next(memberSocket, "notification")
	data := event.Data.(map[string]any)
	require.Equal(t, float64(1), data["unread_count"])
	notification := data["notification"].(map[string]any)
	require.Equal(t, models.NotificationTypeRideCancelled, notification["type"])
	require.Equal(t, fmt.Sprintf("/rides/%d", id), notification["deep_link"])
	require.NoError(t, ws.SendToUser(int(driver), services.WSMessage{Type: "checkpoint"}))
	next(ownerSocket, "checkpoint")
	replayed := post(fmt.Sprintf("/ride/%d/cancel", id), ownerToken, "cancel")
	require.Equal(t, http.StatusOK, replayed.Code)
	require.JSONEq(t, resp.Body.String(), replayed.Body.String())
	expectQuiet()
	require.Equal(t, http.StatusConflict, post(path, ownerToken, "fresh").Code)
	require.NoError(t, db.Model(&models.Notification{}).Count(&notices).Error)
	require.EqualValues(t, 1, notices)

	for range 4 {
		racing := makeRide("active")
		start := make(chan struct{})
		joined, cancelled := make(chan int, 1), make(chan int, 1)
		go func() {
			<-start
			joined <- post(fmt.Sprintf("/ride/%d/join", racing), challengerToken, "").Code
		}()
		go func() {
			<-start
			cancelled <- post(fmt.Sprintf("/rides/%d/cancel", racing), ownerToken, "").Code
		}()
		close(start)
		joinStatus, cancelStatus := <-joined, <-cancelled
		require.Equal(t, http.StatusOK, cancelStatus)
		require.Contains(t, []int{http.StatusOK, http.StatusBadRequest}, joinStatus)
		var fresh models.Ride
		require.NoError(t, db.First(&fresh, racing).Error)
		require.Equal(t, "cancelled", fresh.Status)
		var active int64
		require.NoError(t, db.Model(&models.RidePassenger{}).Where("ride_id = ? AND status = ?", racing, "active").Count(&active).Error)
		require.Zero(t, active)
		var received []models.Notification
		require.NoError(t, db.Where("user_id = ? AND type = ?", challenger, models.NotificationTypeRideCancelled).
			Order("id DESC").Find(&received).Error)
		if joinStatus == http.StatusOK {
			require.NotEmpty(t, received)
			require.JSONEq(t, fmt.Sprintf(`{"ride_id":%d,"user_id":%d,"action_type":"cancel"}`, racing, driver), string(received[0].Data))
		}
	}
}
