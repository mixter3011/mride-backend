package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type deletionStorageFixture struct {
	fail bool
	seen []string
}

func (s *deletionStorageFixture) DeleteDriverDocument(_ context.Context, key string) error {
	s.seen = append(s.seen, key)
	if s.fail {
		return errors.New("fixture object deletion failed")
	}
	return nil
}

func (s *deletionStorageFixture) DeleteAvatarObject(ctx context.Context, key string) error {
	return s.DeleteDriverDocument(ctx, key)
}

type deletionSocketFixture struct{ closed int }

func (s *deletionSocketFixture) DisconnectUser(id int) { s.closed = id }

func TestAccountDeletionAndPreferences(t *testing.T) {
	db := setupDeletedAccountFixture(t)
	now := time.Date(2031, 3, 7, 18, 30, 0, 0, time.UTC)
	db.NowFunc = func() time.Time { return now }
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	auth := services.NewAuthSvc(db, jwt)
	deletion := services.NewAccountDeletion(auth, nil)
	storage := &deletionStorageFixture{fail: true}
	deletion.UseDocumentStorage(storage)
	deletion.UseAvatarStorage(storage)
	socket := &deletionSocketFixture{}
	handler := NewAccountHandler(auth, deletion, socket)
	policy, err := utils.NewEmailPolicy("example.test", "production", "")
	require.NoError(t, err)
	authHandler := NewAuthHandler(auth, nil, policy, services.AvatarURLs{})
	router := gin.New()
	router.POST("/auth/signin", authHandler.SignIn)
	protected := router.Group("/", middleware.AuthMiddleware(jwt), handler.RequireActive)
	protected.GET("/me", authHandler.GetProfile)
	protected.DELETE("/me", handler.Delete)
	protected.GET("/me/notification-preferences", handler.GetPreferences)
	protected.PUT("/me/notification-preferences", handler.PutPreferences)
	password := "Fixture1Password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	actor := models.User{Email: "driver@example.test", FullName: "Fixture Driver", PasswordHash: string(hash)}
	other := models.User{Email: "passenger@example.test", FullName: "Fixture Passenger"}
	require.NoError(t, db.Create(&actor).Error)
	require.NoError(t, db.Create(&other).Error)
	legacy, err := jwt.GenToken(int(actor.ID), actor.Email)
	require.NoError(t, err)
	session, err := auth.SignIn(models.SignInReq{Email: actor.Email, Password: password, RotateRefresh: true})
	require.NoError(t, err)
	otherToken, err := jwt.GenToken(int(other.ID), other.Email)
	require.NoError(t, err)

	call := func(method, path, token, jsonBody string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		return out.Body.String()
	}
	const prefPath = "/me/notification-preferences"
	require.Contains(t, call(http.MethodGet, prefPath, legacy, "", http.StatusOK), `"reminder_lead_minutes":30`)
	require.Contains(t, call(http.MethodPut, prefPath, legacy, `{"reminder_lead_minutes":20}`, http.StatusBadRequest), `"validation_failed"`)
	changed := call(http.MethodPut, prefPath, legacy, `{"ride_activity":false,"chat_messages":false,"ride_reminders":false,"reminder_lead_minutes":15}`, http.StatusOK)
	require.JSONEq(t, `{"message":"Notification preferences retrieved","data":{"ride_activity":false,"chat_messages":false,"ride_reminders":false,"reminder_lead_minutes":15}}`, changed)
	require.Contains(t, call(http.MethodPut, prefPath, legacy, `{"ride_reminders":true}`, http.StatusOK), `"ride_reminders":true`)
	require.Contains(t, call(http.MethodGet, prefPath, otherToken, "", http.StatusOK), `"chat_messages":true`)

	rides := []models.Ride{
		{UserID: actor.ID, Status: "active", DepartureTime: now.Add(time.Hour), PassengerCount: 2, CarNumber: "TEST123"},
		{UserID: actor.ID, Status: "completed", DepartureTime: now.Add(-time.Hour), PassengerCount: 2},
		{UserID: other.ID, Status: "active", DepartureTime: now.Add(time.Hour), PassengerCount: 2},
	}
	require.NoError(t, db.Create(&rides).Error)
	require.NoError(t, db.Create(&[]models.RidePassenger{
		{RideID: rides[0].ID, PassengerID: other.ID, Status: "active"},
		{RideID: rides[2].ID, PassengerID: actor.ID, Status: "active"},
	}).Error)
	require.NoError(t, db.Create(&[]models.RideChat{
		{RideID: rides[0].ID, SenderID: actor.ID, Message: "Private message from driver"},
		{RideID: rides[0].ID, SenderID: other.ID, Message: "Passenger retains their message"},
	}).Error)
	require.NoError(t, db.Create(&[]models.Notification{
		{UserID: actor.ID, Type: "fixture", Title: "Owned", Message: "Erase"},
		{UserID: other.ID, Type: "fixture", Title: "Independent", Message: "Keep"},
	}).Error)
	require.NoError(t, db.Create(&services.DeviceToken{UserID: actor.ID, Token: "fixture-deleted", Platform: "android"}).Error)
	require.NoError(t, db.Create(&services.DeviceToken{UserID: other.ID, Token: "fixture-kept", Platform: "android"}).Error)
	avatarKey := fmt.Sprintf("avatars/%d/1234567890123456789012345.webp", actor.ID)
	require.NoError(t, db.Table("users").Where("id = ?", actor.ID).Updates(map[string]any{
		"avatar_key": avatarKey, "avatar_source": "upload", "avatar_updated_at": now,
	}).Error)
	require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, created_at, updated_at) VALUES (?, ?, ?)", actor.ID, now, now).Error)
	key := "driver-documents/fixture/private-image"
	require.NoError(t, db.Exec("INSERT INTO driver_documents (driver_user_id, kind, object_key, number_ciphertext, created_at) VALUES (?, 'driving_licence', ?, ?, ?)",
		actor.ID, key, []byte("encrypted fixture"), now).Error)

	call(http.MethodDelete, "/me", session.Token, `{"password":"incorrect"}`, http.StatusForbidden)
	require.Zero(t, socket.closed)
	call(http.MethodDelete, "/me", session.Token, `{"password":"Fixture1Password"}`, http.StatusNoContent)
	require.EqualValues(t, actor.ID, socket.closed)
	call(http.MethodGet, "/me", session.Token, "", http.StatusUnauthorized)
	call(http.MethodGet, "/me", legacy, "", http.StatusUnauthorized)
	call(http.MethodPost, "/auth/signin", "", `{"email":"driver@example.test","password":"Fixture1Password"}`, http.StatusUnauthorized)
	_, err = auth.Refresh(context.Background(), session.RefreshToken, true)
	require.ErrorIs(t, err, services.ErrTokenInvalid)
	_, err = auth.GetUserByID(int(actor.ID))
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = auth.FindUserByEmail(actor.Email)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.NoError(t, db.First(&actor, actor.ID).Error)
	require.Equal(t, "Deleted user", actor.FullName)
	require.Empty(t, actor.PasswordHash)
	require.Nil(t, actor.Phone)

	for idx, expected := range []string{"cancelled", "completed", "active"} {
		require.NoError(t, db.First(&rides[idx], rides[idx].ID).Error)
		require.Equal(t, expected, rides[idx].Status)
	}
	var chats []models.RideChat
	require.NoError(t, db.Order("id").Find(&chats).Error)
	require.Len(t, chats, 2)
	require.Equal(t, "Deleted user", chats[0].Message)
	require.Equal(t, "Passenger retains their message", chats[1].Message)
	var notices []models.Notification
	require.NoError(t, db.Order("id").Find(&notices).Error)
	require.Len(t, notices, 2)
	require.Equal(t, "Keep", notices[0].Message)
	require.Equal(t, models.NotificationTypeRideDelete, notices[1].Type)
	var data models.NotificationData
	require.NoError(t, json.Unmarshal(notices[1].Data, &data))
	require.Equal(t, rides[0].ID, data.RideID)
	require.Equal(t, other.ID, notices[1].UserID)

	count := func(table string, expected int64) {
		t.Helper()
		var n int64
		require.NoError(t, db.Table(table).Count(&n).Error)
		require.Equal(t, expected, n, table)
	}
	count("driver_documents", 0)
	count("device_tokens", 1)
	count("ride_passengers", 1)
	count("account_deletion_audits", 1)
	count("account_object_cleanup_jobs", 2)
	require.Error(t, deletion.CleanObjects(context.Background()))
	count("account_object_cleanup_jobs", 2)
	storage.fail = false
	require.NoError(t, deletion.CleanObjects(context.Background()))
	require.ElementsMatch(t, []string{key, avatarKey}, storage.seen)
	now = now.Add(5 * time.Minute)
	require.NoError(t, deletion.CleanObjects(context.Background()))
	require.ElementsMatch(t, []string{key, key, avatarKey, avatarKey}, storage.seen)
	count("account_object_cleanup_jobs", 0)
	resp, err := auth.SignUp(models.SignUpReq{Email: "driver@example.test", FullName: "New account", Password: password, ConfirmPassword: password})
	require.NoError(t, err)
	require.NotEqual(t, actor.ID, resp.User.ID)
}

func setupDeletedAccountFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{},
		&models.Ride{}, &models.RidePassenger{}, &models.RideChat{}, &models.ChatReadStatus{},
		&models.RideSubscription{}, &models.SubscriptionSubscriber{}, &models.SubscriptionNotification{},
		&models.SubscriptionChat{}, &models.SubscriptionChatReadStatus{}, &models.Notification{},
		&models.UploadIntent{}, &models.OTP{}, &models.OTPChallenge{}, &models.PendingPhoneUpdate{},
		&models.AccountEmailVerification{}, &models.SavedPlace{}, &models.UserPlaceSettings{},
		&services.DeviceToken{}, &services.NotificationPreference{}, &services.PushNotificationLog{},
		&services.UserConnection{}, &services.ConnectionLog{})
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.Exec(`
		PRAGMA foreign_keys = ON;
		ALTER TABLE users ADD COLUMN avatar_key text;
		ALTER TABLE users ADD COLUMN avatar_source text DEFAULT 'none';
		ALTER TABLE users ADD COLUMN avatar_updated_at datetime;
		CREATE TABLE ride_idempotency (user_id integer);
		CREATE TABLE account_deletion_audits (account_digest text PRIMARY KEY, deleted_at datetime);
		CREATE TABLE account_object_cleanup_jobs (storage_kind text, object_key text, delete_after datetime, PRIMARY KEY (storage_kind, object_key));
		CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, created_at datetime, updated_at datetime);
		CREATE TABLE driver_documents (driver_user_id integer REFERENCES driver_profiles(user_id) ON DELETE CASCADE,
			kind text, object_key text, number_ciphertext blob, created_at datetime);
		CREATE TABLE driver_admin_actions (actor_user_id integer);
	`).Error)
	return db
}
