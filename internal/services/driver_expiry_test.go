package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/testutils"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDriverExpiryNightlyRemindersAndExpiry(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.Notification{}, &driverDocument{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.Exec(`
		CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text, created_at datetime, updated_at datetime);
		CREATE TABLE driver_document_decisions (document_id integer PRIMARY KEY, decision text, expires_on date, decided_at datetime);
		CREATE TABLE driver_expiry_reminders (document_id integer, expires_on date, lead_days integer, created_at datetime, PRIMARY KEY (document_id, expires_on, lead_days));
	`).Error)
	ctx := context.Background()
	anchor := time.Date(2031, 3, 7, 18, 30, 0, 0, time.UTC) // Midnight in India.
	day := driverReviewDay(anchor)
	require.Equal(t, "2031-03-08", day.Format(time.DateOnly))

	seed := func(id, user int, vehicle *uint, kind, date string) {
		t.Helper()
		require.NoError(t, db.Create(&driverDocument{ID: uint(id), DriverUserID: user, VehicleID: vehicle,
			Kind: kind, ObjectKey: "private-fixture-" + time.Unix(int64(id), 0).UTC().Format("150405"), CreatedAt: anchor}).Error)
		require.NoError(t, db.Exec("INSERT INTO driver_document_decisions VALUES (?, 'approved', ?, ?)", id, date, anchor).Error)
	}
	for _, user := range []models.User{{ID: 1, Email: "owner@example.test"}, {ID: 2, Email: "alternate@example.test"}} {
		require.NoError(t, db.Create(&user).Error)
		require.NoError(t, db.Exec("INSERT INTO driver_profiles VALUES (?, 'verified', ?, ?)", user.ID, anchor, anchor).Error)
	}
	vehicle1, vehicle2, vehicle3 := uint(7), uint(8), uint(9)
	const expires = "2031-03-22"
	const later = "2031-06-30"
	seed(1, 1, nil, "driving_licence", expires) // Superseded by document 2.
	seed(2, 1, nil, "driving_licence", expires)
	seed(3, 1, &vehicle1, "registration", later)
	seed(4, 1, &vehicle1, "insurance", later)
	seed(5, 2, nil, "driving_licence", later)
	seed(6, 2, &vehicle2, "registration", "2031-03-01")
	seed(7, 2, &vehicle2, "insurance", later)
	seed(8, 2, &vehicle3, "registration", later)
	seed(9, 2, &vehicle3, "insurance", later)

	socket := new(MockWebSocketSvc)
	socket.On("IsUserOnline", 1).Return(true).Times(3)
	socket.On("SendToUser", 1, mock.Anything).Return(nil).Times(3)
	notifications := NewNotificationSvc(db, socket)
	worker := NewDriverExpiry(db, notifications)
	unread := func(owner uint, want int) {
		t.Helper()
		count, err := notifications.GetUnreadCount(owner)
		require.NoError(t, err)
		require.Equal(t, want, count)
	}
	status := func(owner int, want string) {
		t.Helper()
		value, err := NewDriverSvc(db).Status(ctx, owner)
		require.NoError(t, err)
		require.Equal(t, want, value)
	}

	require.NoError(t, worker.Sweep(ctx, anchor.Add(-time.Second)))
	unread(1, 0)
	status(2, "verified") // Its other vehicle still has a valid complete set.

	failNotification := true
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("fixture:reject_notification", func(tx *gorm.DB) {
		if failNotification && tx.Statement.Table == "notifications" {
			_ = tx.AddError(errors.New("fixture notification failure"))
		}
	}))
	require.Error(t, worker.Sweep(ctx, anchor))
	var markers int64
	require.NoError(t, db.Model(&driverExpiryReminder{}).Count(&markers).Error)
	require.Zero(t, markers)
	unread(1, 0)
	failNotification = false

	for i, days := range []int{0, 7, 13} {
		sweepAt := anchor.AddDate(0, 0, days)
		require.NoError(t, worker.Sweep(ctx, sweepAt))
		require.NoError(t, worker.Sweep(ctx, sweepAt.Add(time.Hour)))
		unread(1, i+1)
	}
	require.NoError(t, worker.Sweep(ctx, anchor.AddDate(0, 0, 14)))
	status(1, "verified") // The expiry date itself remains valid.
	require.NoError(t, worker.Sweep(ctx, anchor.AddDate(0, 0, 15)))
	status(1, "expired")
	status(2, "verified")
	unread(2, 0)

	list, err := notifications.GetUserNotifications(1, 20, 0)
	require.NoError(t, err)
	require.Len(t, list.Notifications, 3)
	for i, days := range []int{1, 7, 14} {
		notice := list.Notifications[i]
		require.Equal(t, driverExpiryNotificationType, notice.Type)
		expected, err := json.Marshal(map[string]any{"document_kind": "driving_licence", "expires_on": expires, "days_remaining": days})
		require.NoError(t, err)
		require.JSONEq(t, string(expected), string(notice.Data))
	}
	require.NoError(t, db.Model(&driverExpiryReminder{}).Where("document_id = ?", 2).Count(&markers).Error)
	require.EqualValues(t, 3, markers)
	socket.AssertExpectations(t)
}
