package handlers

import (
	"context"
	"encoding/json"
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

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDriverStatus(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.Exec("CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text NOT NULL)").Error)

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	tokenFor := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	ownerID, ownerToken := tokenFor("driver@example.test")
	_, passengerToken := tokenFor("passenger@example.test")
	require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, status) VALUES (?, ?)", ownerID, "submitted").Error)

	router := gin.New()
	router.Group("/", middleware.AuthMiddleware(jwt)).
		GET("/driver/status", NewDriverStatusHandler(services.NewDriverSvc(db)))
	request := func(path, token string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, code, response.Code, response.Body.String())
		return response
	}

	unauthorized := request("/driver/status", "", http.StatusUnauthorized)
	require.JSONEq(t, `{"error":{"code":"token_invalid","message":"Authorization header required"}}`, unauthorized.Body.String())

	owner := request("/driver/status", ownerToken, http.StatusOK)
	require.Equal(t, "no-store", owner.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"message":"Driver status retrieved successfully","data":{"status":"submitted"}}`, owner.Body.String())

	passenger := request(fmt.Sprintf("/driver/status?user_id=%d", ownerID), passengerToken, http.StatusOK)
	require.JSONEq(t, `{"message":"Driver status retrieved successfully","data":{"status":"not_started"}}`, passenger.Body.String())

	require.NoError(t, sqlDB.Close())
	failed := request("/driver/status", ownerToken, http.StatusInternalServerError)
	require.JSONEq(t, `{"error":{"code":"driver_status_failed","message":"Could not retrieve driver status"}}`, failed.Body.String())
}

func TestDriverDocumentUploadAuthorization(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.UploadIntent{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	user := models.User{Email: "member@example.test"}
	require.NoError(t, db.Create(&user).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)

	var signedKeys []string
	signer := avatarSignerFunc(func(_ context.Context, key, contentType string, size int64, ttl time.Duration) (string, map[string]string, error) {
		signedKeys = append(signedKeys, key)
		require.Equal(t, 5*time.Minute, ttl)
		require.Equal(t, int64(10485760), size)
		return "https://uploads.example.test", map[string]string{"key": key, "Content-Type": contentType}, nil
	})
	router := gin.New()
	router.POST("/driver/documents/upload-url", middleware.AuthMiddleware(jwt),
		NewDriverDocumentUploadHandler(services.NewDriverDocumentUploads(db, signer)))
	call := func(bearer, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/driver/documents/upload-url", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		if status == http.StatusOK {
			require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		}
		return res.Body.Bytes()
	}
	call("", `{"kind":"driving_licence","content_type":"image/jpeg","size_bytes":10485760}`, http.StatusUnauthorized)
	for _, bad := range []string{
		`{"kind":"driving_licence","content_type":"image/jpeg","size_bytes":10485761}`,
		`{"kind":"registration","content_type":"image/png","size_bytes":0}`,
		`{"kind":"insurance","content_type":"image/svg+xml","size_bytes":1024}`,
		`{"kind":"avatar","content_type":"image/png","size_bytes":1024}`,
	} {
		require.Contains(t, string(call(token, bad, http.StatusBadRequest)), "invalid_driver_document_upload")
	}
	require.Empty(t, signedKeys)
	for _, input := range []struct{ kind, media string }{
		{"driving_licence", "image/jpeg"}, {"registration", "image/png"}, {"insurance", "application/pdf"},
	} {
		var result struct{ Data services.UploadAuthorization }
		body := fmt.Sprintf(`{"kind":%q,"content_type":%q,"size_bytes":10485760,"user_id":999,"key":"other-user"}`, input.kind, input.media)
		require.NoError(t, json.Unmarshal(call(token, body, http.StatusOK), &result))
		var intent models.UploadIntent
		require.NoError(t, db.First(&intent, "id = ?", result.Data.UploadID).Error)
		require.Equal(t, int(user.ID), intent.UserID)
		require.Equal(t, "driver_document/"+input.kind, intent.Kind)
		require.Equal(t, fmt.Sprintf("driver-document-uploads/%d/%s", user.ID, intent.ID), intent.ObjectKey)
		require.Equal(t, intent.ObjectKey, result.Data.Fields["key"])
		require.Equal(t, intent.ExpiresAt, result.Data.ExpiresAt)
		require.Equal(t, 5*time.Minute, intent.ExpiresAt.Sub(intent.CreatedAt))
		require.Equal(t, input.media, result.Data.Fields["Content-Type"])
	}
	require.Len(t, signedKeys, 3)
}

func TestDriverDocumentsCallerScope(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	setupRideApprovals(t, db)
	require.NoError(t, db.Exec("CREATE TABLE driver_document_reviews (document_id integer PRIMARY KEY, reviewed_at datetime, expires_on date)").Error)
	jwt := services.NewJWTSvc("fixture-driver-document-status", db)
	caller := models.User{Email: "caller@example.test"}
	other := models.User{Email: "other@example.test"}
	for _, user := range []*models.User{&caller, &other} {
		require.NoError(t, db.Create(user).Error)
	}
	require.NoError(t, db.Exec(`INSERT INTO driver_documents
		(id, driver_user_id, kind, object_key, created_at) VALUES (11, ?, 'driving_licence', 'other-private-key', ?)`,
		other.ID, time.Now().UTC()).Error)
	token, err := jwt.GenToken(int(caller.ID), caller.Email)
	require.NoError(t, err)
	router := gin.New()
	router.Group("/", middleware.AuthMiddleware(jwt)).
		GET("/driver/documents", NewDriverDocumentsHandler(services.NewDriverSvc(db), false, nil))
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/driver/documents?user_id=%d", other.ID), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	reply := httptest.NewRecorder()
	router.ServeHTTP(reply, req)
	require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
	require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
	require.NotContains(t, reply.Body.String(), "other-private-key")
	var payload struct {
		Data services.DriverDocumentsStatus
	}
	require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &payload))
	require.True(t, payload.Data.CanOfferRides)
	require.False(t, payload.Data.Verified)
	for _, doc := range payload.Data.Documents {
		require.Equal(t, "not_submitted", doc.Status)
	}
}
