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
			svc.sendToDevice(initial, &models.Notification{ID: 1, Title: "Fixture"}, nil, "", nil)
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

func TestPushNotificationPayload(t *testing.T) {
	db := setupPushTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&models.Notification{}))
	out := make(chan *messaging.Message, 1)
	svc := &PushNotificationSvc{db: db, fcmClient: fixtureFCMSender(func(_ context.Context, message *messaging.Message) (string, error) {
		out <- message
		return "fixture-delivery", nil
	})}
	require.NoError(t, svc.RegisterDeviceToken(1, "fixture-fcm-token", "ios"))
	notice := models.Notification{UserID: 1, Type: "chat_message", Title: "Fixture", Message: "Synthetic alert",
		Data: []byte(`{"ride_id":22,"conversation_kind":"subscription","sender_id":2}`)}
	require.NoError(t, db.Create(&notice).Error)
	require.NoError(t, db.Create(&models.Notification{UserID: 2, Type: "chat_message"}).Error)
	require.NoError(t, svc.SendPushNotification(1, &notice))
	var msg *messaging.Message
	select {
	case msg = <-out:
	case <-time.After(3 * time.Second):
		t.Fatal("fixture push was not sent")
	}
	require.Equal(t, "Fixture", msg.Notification.Title)
	require.Equal(t, "Synthetic alert", msg.Notification.Body)
	require.Equal(t, map[string]string{
		"ride_id": "22", "subscription_id": "22", "chat_id": "22", "conversation_kind": "subscription",
		"sender_id": "2", "type": "chat_message", "notification_id": fmt.Sprint(notice.ID),
		"deep_link": "/subscriptions/22/chat",
	}, msg.Data)
	require.Equal(t, "high", msg.Android.Priority)
	require.Equal(t, "mride_default", msg.Android.Notification.ChannelID)
	require.Equal(t, "10", msg.APNS.Headers["apns-priority"])
	require.Equal(t, "alert", msg.APNS.Headers["apns-push-type"])
	require.Equal(t, "default", msg.APNS.Payload.Aps.Sound)
	require.Equal(t, "subscription-chat:22", msg.APNS.Payload.Aps.ThreadID)
	require.NotNil(t, msg.APNS.Payload.Aps.Badge)
	require.Equal(t, 1, *msg.APNS.Payload.Aps.Badge)
	require.Eventually(t, func() bool {
		var result PushNotificationLog
		return db.Take(&result).Error == nil && result.Status == "sent"
	}, time.Second, 10*time.Millisecond)

	for _, fixture := range []struct{ kind, raw, link, thread string }{
		{"ride_cancelled", `{"ride_id":42}`, "/rides/42", "ride:42"},
		{"chat_message", `{"ride_id":42,"conversation_kind":"ride"}`, "/rides/42/chat", "ride-chat:42"},
		{"test", "", "/notifications", "test"},
	} {
		data, thread := pushNotificationData(&models.Notification{Type: fixture.kind, Data: []byte(fixture.raw)})
		require.Equal(t, fixture.link, data["deep_link"])
		require.Equal(t, fixture.thread, thread)
	}
}

func TestPushInstallationTokenRotation(t *testing.T) {
	db := setupPushTestDB(t)
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.Notification{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.Exec("ALTER TABLE device_tokens ADD COLUMN auth_session_id text").Error)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX device_tokens_active_installation
		ON device_tokens (user_id, platform, device_id) WHERE device_id IS NOT NULL AND is_active`).Error)
	first := models.User{Email: "first@example.test"}
	other := models.User{Email: "second@example.test"}
	require.NoError(t, db.Create(&first).Error)
	require.NoError(t, db.Create(&other).Error)
	out := make(chan string, 2)
	ws := new(MockWebSocketSvc)
	svc := &PushNotificationSvc{db: db, webSocketSvc: ws, fcmClient: fixtureFCMSender(func(_ context.Context, msg *messaging.Message) (string, error) {
		out <- msg.Token
		return "fixture-sent", nil
	})}
	register := func(userID uint, token, platform string) {
		t.Helper()
		require.NoError(t, svc.RegisterDeviceTokenForInstallation(context.Background(), userID, "", token, platform, "fixture-installation"))
	}
	register(first.ID, "fixture-android-old", "android")
	register(first.ID, "fixture-ios", "ios")
	register(other.ID, "fixture-other", "android")
	register(first.ID, "fixture-android-new", "android")
	register(first.ID, "fixture-android-new", "android")
	require.NoError(t, svc.RegisterDeviceTokenForSession(context.Background(), first.ID, "", "fixture-android-new", "android"))
	var active []DeviceToken
	require.NoError(t, db.Where("user_id = ? AND is_active", first.ID).Find(&active).Error)
	require.Len(t, active, 2)
	for _, token := range active {
		require.NotNil(t, token.DeviceID)
		require.Equal(t, "fixture-installation", *token.DeviceID)
	}

	n, err := svc.SendOperatorTestPush(first.ID)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	var tokens []string
	for range n {
		select {
		case token := <-out:
			tokens = append(tokens, token)
		case <-time.After(3 * time.Second):
			t.Fatal("test push did not reach the fixture sender")
		}
	}
	require.ElementsMatch(t, []string{"fixture-android-new", "fixture-ios"}, tokens)
	require.Eventually(t, func() bool {
		var sent int64
		return db.Model(&PushNotificationLog{}).Where("status = ?", "sent").Count(&sent).Error == nil && sent == 2
	}, time.Second, 10*time.Millisecond)
}
