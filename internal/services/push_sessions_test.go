package services

import (
	"context"
	"testing"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/testutils"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPushSessionsFollowLogoutScope(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{}, &DeviceToken{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, db.Exec("ALTER TABLE device_tokens ADD COLUMN auth_session_id text").Error)
	first, other := models.User{Email: "first@example.test"}, models.User{Email: "other@example.test"}
	require.NoError(t, db.Create(&first).Error)
	require.NoError(t, db.Create(&other).Error)
	family := func(owner uint) string {
		t.Helper()
		id := uuid.NewString()
		require.NoError(t, db.Create(&models.AuthRefreshFamily{
			ID: id, UserID: owner, ExpiresAt: time.Now().UTC().Add(time.Hour),
		}).Error)
		return id
	}
	phoneSession, laptopSession, otherSession := family(first.ID), family(first.ID), family(other.ID)
	ctx := context.Background()
	push := &PushNotificationSvc{db: db}
	require.Error(t, push.RegisterDeviceTokenForSession(ctx, first.ID, otherSession, "invalid-fixture", "ios"))
	require.NoError(t, push.RegisterDeviceTokenForSession(ctx, first.ID, phoneSession, "phone-fixture", "ios"))
	require.NoError(t, push.RegisterDeviceTokenForSession(ctx, first.ID, laptopSession, "laptop-fixture", "web"))
	require.NoError(t, push.RegisterDeviceTokenForSession(ctx, first.ID, "", "legacy-fixture", "android"))
	require.NoError(t, push.RegisterDeviceTokenForSession(ctx, other.ID, otherSession, "other-fixture", "android"))

	auth := NewAuthSvc(db, nil)
	auth.EnableDeviceLogout()
	require.NoError(t, auth.Logout(ctx, int(first.ID), phoneSession))
	require.Error(t, push.RegisterDeviceTokenForSession(ctx, first.ID, phoneSession, "phone-fixture", "ios"))
	active, err := push.GetUserDeviceTokens(first.ID)
	require.NoError(t, err)
	require.Len(t, active, 2)
	for _, device := range active {
		require.NotEqual(t, "phone-fixture", device.Token)
	}
	require.NoError(t, auth.LogoutAll(ctx, int(first.ID)))
	active, err = push.GetUserDeviceTokens(first.ID)
	require.NoError(t, err)
	require.Empty(t, active)
	active, err = push.GetUserDeviceTokens(other.ID)
	require.NoError(t, err)
	require.Len(t, active, 1)
}
