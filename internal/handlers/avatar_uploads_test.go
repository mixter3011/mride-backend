package handlers

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type avatarSignerFunc func(context.Context, string, string, int64, time.Duration) (string, map[string]string, error)

func (s avatarSignerFunc) SignUpload(ctx context.Context, key, media string, size int64, ttl time.Duration) (string, map[string]string, error) {
	return s(ctx, key, media, size, ttl)
}

type avatarFixtureStore struct {
	data map[string][]byte
}

func (s avatarFixtureStore) ReadUpload(_ context.Context, key string, _ int64) ([]byte, string, error) {
	return s.data[key], "image/png", nil
}

func (s avatarFixtureStore) PutAvatar(_ context.Context, key string, source io.Reader) error {
	body, err := io.ReadAll(source)
	s.data[key] = body
	return err
}

func (s avatarFixtureStore) DeleteAvatarObject(_ context.Context, key string) error {
	delete(s.data, key)
	return nil
}

func TestAvatarPublicationAndCleanup(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.UploadIntent{}, &models.AccountEmailVerification{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	dbConn, err := db.DB()
	require.NoError(t, err)
	defer dbConn.Close()
	require.NoError(t, db.Exec("CREATE TABLE avatar_cleanup_jobs (object_key text PRIMARY KEY, delete_after datetime NOT NULL)").Error)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	db = db.Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	owner, other := models.User{Email: "owner@mriu.edu.in"}, models.User{Email: "other@mriu.edu.in"}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&other).Error)
	oldKey := "avatars/1/123.webp"
	require.NoError(t, db.Table("users").Where("id = ?", owner.ID).Updates(map[string]any{
		"avatar_key": oldKey, "avatar_source": "upload", "avatar_updated_at": now,
	}).Error)
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 300, 270))))
	uploadID := uuid.NewString()
	stageKey := "avatar-uploads/1/" + uploadID
	require.NoError(t, db.Create(&models.UploadIntent{
		ID: uploadID, UserID: int(owner.ID), ObjectKey: stageKey, Kind: "avatar",
		SizeBytes: int64(pngData.Len()), ContentType: "image/png", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute),
	}).Error)
	store := avatarFixtureStore{data: map[string][]byte{oldKey: []byte("old"), stageKey: pngData.Bytes()}}
	cdn, err := services.NewAvatarURLs("https://cdn.example.test")
	require.NoError(t, err)
	publisher := services.NewAvatarPublisher(db, store, cdn)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	router := gin.New()
	RegisterAvatarPublication(router.Group("/", middleware.AuthMiddleware(jwt)), publisher)

	call := func(method, path, body string, user models.User, want int) {
		t.Helper()
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, want, res.Code, res.Body.String())
	}
	body := `{"upload_id":"` + uploadID + `"}`
	call("POST", "/me/avatar/confirm", body, owner, http.StatusForbidden)
	for _, user := range []models.User{owner, other} {
		require.NoError(t, db.Create(&models.AccountEmailVerification{
			UserID: int(user.ID), Email: user.Email, LastVerifiedAt: now,
		}).Error)
	}
	call("POST", "/me/avatar/confirm", body, other, http.StatusNotFound)
	store.data[stageKey] = make([]byte, pngData.Len())
	call("POST", "/me/avatar/confirm", body, owner, http.StatusBadRequest)
	store.data[stageKey] = pngData.Bytes()
	call("POST", "/me/avatar/confirm", body, owner, http.StatusOK)
	call("POST", "/me/avatar/confirm", body, owner, http.StatusOK)
	var profile models.UserProfile
	require.NoError(t, db.Model(&models.User{}).First(&profile, owner.ID).Error)
	require.NotNil(t, profile.AvatarKey)
	key := *profile.AvatarKey
	cfg, format, err := image.DecodeConfig(bytes.NewReader(store.data[key]))
	require.NoError(t, err)
	require.Equal(t, "webp", format)
	require.Equal(t, 256, cfg.Width)
	require.Equal(t, 256, cfg.Height)

	require.NoError(t, publisher.CleanAvatarObjects(context.Background()))
	require.NotContains(t, store.data, oldKey)
	require.Contains(t, store.data, stageKey)
	call("DELETE", "/me/avatar", "", owner, http.StatusNoContent)
	now = now.Add(5 * time.Minute)
	require.NoError(t, publisher.CleanAvatarObjects(context.Background()))
	require.Empty(t, store.data)
}

func TestAuthorizeAvatarUpload(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AccountEmailVerification{}, &models.UploadIntent{})
	dbConn, err := db.DB()
	require.NoError(t, err)
	defer dbConn.Close()
	user := models.User{Email: "fixture@mriu.edu.in"}
	require.NoError(t, db.Create(&user).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)
	var calls int
	signer := avatarSignerFunc(func(_ context.Context, key, media string, size int64, ttl time.Duration) (string, map[string]string, error) {
		calls++
		require.Contains(t, key, "avatar-uploads/1/")
		require.EqualValues(t, 1024, size)
		require.Equal(t, "image/png", media)
		require.Equal(t, 5*time.Minute, ttl)
		return "https://uploads.example.test", map[string]string{"key": key}, nil
	})
	router := gin.New()
	router.POST("/me/avatar/upload-url", middleware.AuthMiddleware(jwt), NewAvatarUploadHandler(services.NewAvatarUploads(db, signer)))
	call := func(body, bearer string, expected int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/me/avatar/upload-url", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, expected, res.Code, res.Body.String())
	}
	const valid = `{"content_type":"image/png","size_bytes":1024}`
	call(valid, "", http.StatusUnauthorized)
	call(valid, token, http.StatusForbidden)
	require.NoError(t, db.Create(&models.AccountEmailVerification{
		UserID: int(user.ID), Email: user.Email, LastVerifiedAt: time.Now().UTC(),
	}).Error)
	call(`{"content_type":"image/png","size_bytes":2097153}`, token, http.StatusBadRequest)
	call(`{"content_type":"image/svg+xml","size_bytes":1024}`, token, http.StatusBadRequest)
	for range 5 {
		call(valid, token, http.StatusOK)
	}
	call(valid, token, http.StatusTooManyRequests)
	require.Equal(t, 5, calls)
	var intents []models.UploadIntent
	require.NoError(t, db.Find(&intents).Error)
	require.Len(t, intents, 5)
	for _, intent := range intents {
		require.Equal(t, int(user.ID), intent.UserID)
		require.NotEmpty(t, intent.ID)
		require.Equal(t, 5*time.Minute, intent.ExpiresAt.Sub(intent.CreatedAt))
	}
}
