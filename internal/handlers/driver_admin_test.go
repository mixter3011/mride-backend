package handlers

import (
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
	"gorm.io/gorm"
)

func TestDriverAdminRoutes(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.Exec(`
		CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text, created_at datetime, updated_at datetime);
		CREATE TABLE driver_documents (id integer PRIMARY KEY, driver_user_id integer, vehicle_id integer, kind text, object_key text, number_ciphertext blob, created_at datetime);
		CREATE TABLE driver_document_reviews (document_id integer PRIMARY KEY, reviewed_at datetime, expires_on date, findings text);
		CREATE TABLE driver_document_decisions (document_id integer PRIMARY KEY, decision text, expires_on date, decided_at datetime);
		CREATE TABLE driver_admin_actions (id integer PRIMARY KEY, actor_user_id integer, target_user_id integer, document_id integer, action text, expires_on date, created_at datetime);
		CREATE TABLE avatar_cleanup_jobs (object_key text PRIMARY KEY, delete_after datetime);
	`).Error)
	now := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	db = db.Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	admin := models.User{Email: "operator@example.test"}
	owner := models.User{Email: "driver@example.test"}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Exec("INSERT INTO driver_profiles VALUES (?, 'submitted', ?, ?)", owner.ID, now, now).Error)
	key := fmt.Sprintf("avatars/%d/123.webp", owner.ID)
	require.NoError(t, db.Table("users").Where("id = ?", owner.ID).Updates(map[string]any{
		"avatar_key": key, "avatar_source": "upload", "avatar_updated_at": now,
	}).Error)
	for i, kind := range []string{"driving_licence", "registration", "insurance", "registration"} {
		var vehicle any
		if i > 0 {
			vehicle = 7
		}
		if i == 3 {
			vehicle = 8
		}
		require.NoError(t, db.Exec("INSERT INTO driver_documents VALUES (?, ?, ?, ?, ?, ?, ?)", i+1, owner.ID, vehicle,
			kind, fmt.Sprintf("private-key-%d", i+1), []byte("private-number"), now).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO driver_document_reviews VALUES (1, ?, '2031-05-15', ?)", now, `["possible_blur"]`).Error)
	avatars := services.NewAvatarPublisher(db, avatarFixtureStore{}, services.AvatarURLs{})
	adminService := services.NewDriverAdmin(db, avatars)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	adminToken, err := jwt.GenToken(int(admin.ID), admin.Email)
	require.NoError(t, err)
	ownerToken, err := jwt.GenToken(int(owner.ID), owner.Email)
	require.NoError(t, err)
	register := func(enabled bool, ids string) (*gin.Engine, error) {
		router := gin.New()
		protected := router.Group("/", middleware.AuthMiddleware(jwt))
		protected.GET("/driver/status", NewDriverStatusHandler(services.NewDriverSvc(db)))
		return router, RegisterDriverAdmin(protected, adminService, enabled, ids)
	}
	call := func(router *gin.Engine, method, path, token, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, want, res.Code, res.Body.String())
		return res.Body.String()
	}
	const list = "/admin/driver-documents"
	const avatar = "/admin/users/%d/avatar"
	disabled, err := register(false, "")
	require.NoError(t, err)
	call(disabled, "GET", list, adminToken, "", http.StatusNotFound)
	call(disabled, "POST", list+"/1/approve", adminToken, "", http.StatusNotFound)
	call(disabled, "POST", list+"/1/reject", adminToken, "", http.StatusNotFound)
	call(disabled, "DELETE", fmt.Sprintf(avatar, owner.ID), adminToken, "", http.StatusNotFound)
	_, err = register(true, "")
	require.Error(t, err)
	router, err := register(true, fmt.Sprint(admin.ID))
	require.NoError(t, err)
	unauth := call(router, "GET", list, "", "", http.StatusUnauthorized)
	require.Contains(t, unauth, `"error":{"code":"token_invalid"`)
	call(router, "GET", list, ownerToken, "", http.StatusForbidden)
	call(router, "POST", list+"/1/approve", ownerToken, "", http.StatusForbidden)
	call(router, "POST", list+"/1/reject", ownerToken, "", http.StatusForbidden)
	call(router, "DELETE", fmt.Sprintf(avatar, owner.ID), ownerToken, "", http.StatusForbidden)

	body := call(router, "GET", list+"?before=2", adminToken, "", http.StatusOK)
	var response struct {
		Data []services.DriverAdminDocument
	}
	require.NoError(t, json.Unmarshal([]byte(body), &response))
	require.Len(t, response.Data, 1)
	require.Equal(t, []string{"possible_blur"}, response.Data[0].Findings)
	require.Equal(t, "2031-05-15", response.Data[0].OCRExpiry)
	require.NotContains(t, body, "private-key")
	require.NotContains(t, body, "private-number")
	require.NotContains(t, body, "raw_findings")

	call(router, "POST", list+"/0/approve", adminToken, "", http.StatusBadRequest)
	call(router, "POST", list+"/99/reject", adminToken, "", http.StatusNotFound)
	call(router, "POST", list+"/1/approve", adminToken, `{"expires_on":"2029-01-01"}`, http.StatusBadRequest)
	call(router, "POST", list+"/1/approve", adminToken, "", http.StatusNoContent)
	const expiry = `{"expires_on":"2031-06-30"}`
	call(router, "POST", list+"/4/approve", adminToken, expiry, http.StatusNoContent)
	call(router, "POST", list+"/3/approve", adminToken, expiry, http.StatusNoContent)
	require.Contains(t, call(router, "GET", "/driver/status", ownerToken, "", http.StatusOK), `"status":"submitted"`)
	call(router, "POST", list+"/2/approve", adminToken, expiry, http.StatusNoContent)
	require.Contains(t, call(router, "GET", "/driver/status", ownerToken, "", http.StatusOK), `"status":"verified"`)
	call(router, "POST", list+"/2/reject", adminToken, "", http.StatusNoContent)
	require.Contains(t, call(router, "GET", "/driver/status", ownerToken, "", http.StatusOK), `"status":"rejected"`)

	call(router, "DELETE", fmt.Sprintf(avatar, 999), adminToken, "", http.StatusNotFound)
	call(router, "DELETE", fmt.Sprintf(avatar, owner.ID), adminToken, "", http.StatusNoContent)
	var cleanup int64
	require.NoError(t, db.Table("avatar_cleanup_jobs").Where("object_key = ?", key).Count(&cleanup).Error)
	require.EqualValues(t, 1, cleanup)
	var source string
	require.NoError(t, db.Table("users").Select("avatar_source").Where("id = ?", owner.ID).Row().Scan(&source))
	require.Equal(t, "none", source)
	var audit int64
	require.NoError(t, db.Table("driver_admin_actions").Where("actor_user_id = ? AND target_user_id = ?", admin.ID, owner.ID).Count(&audit).Error)
	require.EqualValues(t, 6, audit)
}
