package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"

	"mride-backend/internal/models"
)

type fixtureFCMTransport func(*http.Request) (*http.Response, error)

func (t fixtureFCMTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t(req)
}

type fixtureFCMSender func(context.Context, *messaging.Message) (string, error)

func TestFirebaseServiceAccountProject(t *testing.T) {
	const fixture = `{"type":"service_account","project_id":"fixture"}`
	project, err := firebaseServiceAccountProject(fixture, "")
	require.NoError(t, err)
	require.Equal(t, "fixture", project)
	_, err = firebaseServiceAccountProject(fixture, "another-project")
	require.Error(t, err)
	_, err = firebaseServiceAccountProject(`{"type":"external_account","project_id":"fixture"}`, "fixture")
	require.Error(t, err)
}

func (s fixtureFCMSender) Send(ctx context.Context, msg *messaging.Message) (string, error) {
	return s(ctx, msg)
}

func TestPushPrunesOnlyCurrentUnregisteredToken(t *testing.T) {
	for _, tc := range []struct {
		name, fcmCode, status, reason string
		httpCode                      int
		refresh                       bool
		active                        bool
	}{
		{"unregistered", "UNREGISTERED", "NOT_FOUND", "unregistered", 404, false, false},
		{"newer registration", "UNREGISTERED", "NOT_FOUND", "unregistered", 404, true, true},
		{"payload error", "INVALID_ARGUMENT", "INVALID_ARGUMENT", "invalid_argument", 400, false, true},
		{"temporary failure", "", "", "send_failed", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupPushTestDB(t)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			defer sqlDB.Close()
			svc := &PushNotificationSvc{db: db}
			require.NoError(t, svc.RegisterDeviceToken(1, "fixture-fcm-token", "android"))
			var initial DeviceToken
			require.NoError(t, db.Take(&initial).Error)
			if tc.httpCode == 0 {
				svc.fcmClient = fixtureFCMSender(func(context.Context, *messaging.Message) (string, error) {
					return "", errors.New("fixture-fcm-token temporary request failure")
				})
			} else {
				transport := fixtureFCMTransport(func(_ *http.Request) (*http.Response, error) {
					if tc.refresh {
						require.NoError(t, svc.RegisterDeviceToken(1, initial.Token, "android"))
					}
					raw := fmt.Sprintf(`{"error":{"code":%d,"message":"fixture-fcm-token","status":"%s","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"%s"}]}}`,
						tc.httpCode, tc.status, tc.fcmCode)
					return &http.Response{StatusCode: tc.httpCode, Header: http.Header{"Content-Type": {"application/json"}},
						Body: io.NopCloser(strings.NewReader(raw))}, nil
				})
				app, err := firebase.NewApp(context.Background(), &firebase.Config{ProjectID: "fixture"},
					option.WithHTTPClient(&http.Client{Transport: transport}))
				require.NoError(t, err)
				svc.fcmClient, err = app.Messaging(context.Background())
				require.NoError(t, err)
			}
			svc.sendToDevice(initial, &models.Notification{ID: 1, Title: "Fixture"}, nil)
			var device DeviceToken
			require.NoError(t, db.First(&device, initial.ID).Error)
			require.Equal(t, tc.active, device.IsActive)
			var event PushNotificationLog
			require.NoError(t, db.Take(&event).Error)
			require.Equal(t, tc.reason, event.ErrorMessage)
		})
	}
}

func TestAccountPreferencesSuppressPush(t *testing.T) {
	db := setupPushTestDB(t)
	require.NoError(t, db.AutoMigrate(&models.User{}))
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	user := models.User{Email: "settings@example.test"}
	require.NoError(t, db.Create(&user).Error)
	auth := NewAuthSvc(db, nil)
	disabled := false
	prefs, err := auth.UpdateAccountPreferences(context.Background(), user.ID, AccountPreferenceUpdate{
		RideActivity: &disabled, ChatMessages: &disabled, RideReminders: &disabled,
	})
	require.NoError(t, err)
	require.False(t, prefs.RideActivity)
	require.False(t, prefs.ChatMessages)
	require.False(t, prefs.RideReminders)
	sent := make(chan *messaging.Message, 1)
	push := &PushNotificationSvc{db: db, fcmClient: fixtureFCMSender(func(_ context.Context, message *messaging.Message) (string, error) {
		sent <- message
		return "fixture-send", nil
	})}
	require.NoError(t, push.RegisterDeviceToken(user.ID, "fixture-fcm-token", "android"))
	for _, kind := range []string{models.NotificationTypeRideJoin, models.NotificationTypeRideDelete,
		"subscription_deleted", "chat_message", "subscription_chat_message", "subscription_ride_reminder"} {
		require.False(t, push.ShouldSendPushNotification(user.ID, kind), kind)
		require.NoError(t, push.SendPushNotification(user.ID, &models.Notification{Type: kind}))
	}
	enabled := true
	_, err = auth.UpdateAccountPreferences(context.Background(), user.ID, AccountPreferenceUpdate{ChatMessages: &enabled})
	require.NoError(t, err)
	require.NoError(t, push.SendPushNotification(user.ID, &models.Notification{Type: "chat_message", Title: "Chat fixture"}))
	select {
	case message := <-sent:
		require.Equal(t, "Chat fixture", message.Notification.Title)
	case <-time.After(3 * time.Second):
		t.Fatal("enabled chat push did not reach the mock sender")
	}
	require.Eventually(t, func() bool {
		var count int64
		return db.Model(&PushNotificationLog{}).Count(&count).Error == nil && count == 1
	}, 3*time.Second, 10*time.Millisecond)
	require.Empty(t, sent)
}
