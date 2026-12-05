package services

import (
	"context"
	"testing"
	"time"

	"mride-backend/internal/models"

	"github.com/stretchr/testify/require"
)

func TestRideLifecycleWithFakeClock(t *testing.T) {
	db := setupRideTestDB(t)
	notifications := &MockNotificationSvc{}
	service := NewRideSvc(db, notifications, nil)
	driver := createTestUser(db, 1, "Driver")
	passenger := createTestUser(db, 2, "Passenger")
	now := time.Date(2026, time.December, 6, 12, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }
	started := now.Add(-30 * time.Minute)

	makeRide := func(status string, departure time.Time, start *time.Time, duration int) models.Ride {
		t.Helper()
		ride := models.Ride{UserID: driver.ID, PassengerCount: 2, Status: status,
			DepartureTime: departure, StartedAt: start, EstimatedDuration: duration}
		require.NoError(t, db.Create(&ride).Error)
		return ride
	}
	past := makeRide("active", now.Add(-time.Minute), nil, 0)
	scheduled := makeRide("scheduled", now.Add(-time.Minute), nil, 0)
	atDeparture := makeRide("active", now, nil, 0)
	future := makeRide("active", now.Add(time.Hour), nil, 0)
	due := makeRide("started", started, &started, 30)
	inProgress := makeRide("in_progress", started, &started, 30)
	notDue := makeRide("started", started, &started, 31)
	missingTiming := makeRide("started", started, nil, 30)
	invalidDuration := makeRide("started", started, &started, 0)
	cancelled := makeRide("cancelled", started, &started, 30)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: due.ID, PassengerID: passenger.ID, Status: "active"}).Error)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: due.ID, PassengerID: driver.ID, Status: "left"}).Error)
	require.NoError(t, db.Create(&models.RideChat{RideID: due.ID, SenderID: passenger.ID, Message: "fixture"}).Error)
	notifications.On("CreateRideCompletedNotification", passenger.ID, due.ID, driver.ID).Return(nil).Once()

	check := func(id uint, status string) models.Ride {
		t.Helper()
		var ride models.Ride
		require.NoError(t, db.First(&ride, id).Error)
		require.Equal(t, status, ride.Status)
		return ride
	}

	require.NoError(t, service.ReconcileRideLifecycle(context.Background(), clock()))
	completed := check(due.ID, "completed")
	require.NotNil(t, completed.CompletedAt)
	require.True(t, completed.CompletedAt.Equal(clock()))
	check(past.ID, "expired")
	check(scheduled.ID, "expired")
	check(inProgress.ID, "completed")
	check(atDeparture.ID, "active")
	check(future.ID, "active")
	check(notDue.ID, "started")
	check(missingTiming.ID, "started")
	check(invalidDuration.ID, "started")
	check(cancelled.ID, "cancelled")
	var memberships []models.RidePassenger
	require.NoError(t, db.Where("ride_id = ?", due.ID).Order("id").Find(&memberships).Error)
	require.Len(t, memberships, 2)
	require.Equal(t, "completed", memberships[0].Status)
	require.Equal(t, "left", memberships[1].Status)
	var messages int64
	require.NoError(t, db.Model(&models.RideChat{}).Where("ride_id = ?", due.ID).Count(&messages).Error)
	require.EqualValues(t, 1, messages)

	now = now.Add(time.Minute)
	require.NoError(t, service.ReconcileRideLifecycle(context.Background(), clock()))
	completed = check(due.ID, "completed")
	require.True(t, completed.CompletedAt.Equal(now.Add(-time.Minute)))
	check(atDeparture.ID, "expired")
	check(notDue.ID, "completed")
	notifications.AssertExpectations(t)
}

func TestRideLifecycleProcessesBatches(t *testing.T) {
	db := setupRideTestDB(t)
	service := NewRideSvc(db, nil, nil)
	driver := createTestUser(db, 1, "Driver")
	now := time.Date(2026, time.December, 6, 12, 0, 0, 0, time.Local)
	started := now.Add(-time.Hour)
	for i := 0; i <= rideLifecycleBatchSize; i++ {
		require.NoError(t, db.Create(&models.Ride{UserID: driver.ID, PassengerCount: 1,
			Status: "active", DepartureTime: started}).Error)
		require.NoError(t, db.Create(&models.Ride{UserID: driver.ID, PassengerCount: 1,
			Status: "started", DepartureTime: started, StartedAt: &started, EstimatedDuration: 30}).Error)
	}
	require.NoError(t, service.ReconcileRideLifecycle(context.Background(), now))
	for _, status := range []string{"expired", "completed"} {
		var count int64
		require.NoError(t, db.Model(&models.Ride{}).Where("status = ?", status).Count(&count).Error)
		require.EqualValues(t, rideLifecycleBatchSize+1, count)
	}
}

func TestAutomaticCompletionSkipsStaleEstimate(t *testing.T) {
	db := setupRideTestDB(t)
	service := NewRideSvc(db, nil, nil)
	driver := createTestUser(db, 1, "Driver")
	now := time.Date(2026, time.December, 6, 12, 0, 0, 0, time.Local)
	started := now.Add(-time.Hour)
	ride := models.Ride{UserID: driver.ID, PassengerCount: 1, Status: "started",
		DepartureTime: started, StartedAt: &started, EstimatedDuration: 30}
	require.NoError(t, db.Create(&ride).Error)
	require.NoError(t, db.Model(&models.Ride{}).Where("id = ?", ride.ID).Update("estimated_duration", 90).Error)
	changed, err := service.completeRide(context.Background(), ride, now, true)
	require.NoError(t, err)
	require.False(t, changed)
	require.NoError(t, db.First(&ride, ride.ID).Error)
	require.Equal(t, "started", ride.Status)
	require.Nil(t, ride.CompletedAt)
}
