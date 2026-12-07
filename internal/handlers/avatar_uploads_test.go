package handlers

import (
	"context"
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
	"github.com/stretchr/testify/require"
)

type avatarSignerFunc func(context.Context, string, string, int64, time.Duration) (string, map[string]string, error)

func (s avatarSignerFunc) SignUpload(ctx context.Context, key, media string, size int64, ttl time.Duration) (string, map[string]string, error) {
	return s(ctx, key, media, size, ttl)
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
