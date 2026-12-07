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
