package handlers

import (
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
)

type recoveryFixture struct {
	*services.OTPSvc
	sent []string
}

func (*recoveryFixture) GenCode() string { return "123456" }

func (f *recoveryFixture) SendEmailOTP(email, _ string) error {
	f.sent = append(f.sent, email)
	return nil
}

func TestPasswordRecoveryAndEmailReverification(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{},
		&models.OTPChallenge{}, &models.AccountEmailVerification{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	user := models.User{Email: "member@mriu.edu.in"}
	require.NoError(t, db.Create(&user).Error)
	family := models.AuthRefreshFamily{ID: "63cc2cdf-3fd8-4a1d-839d-10564498f758", UserID: user.ID}
	require.NoError(t, db.Create(&family).Error)
	require.NoError(t, db.Create(&models.AccountEmailVerification{
		UserID: int(user.ID), Email: user.Email, LastVerifiedAt: time.Now().UTC().Add(-48 * time.Hour),
	}).Error)
	policy, err := utils.NewEmailPolicy("mriu.edu.in", "production", "outside@example.test")
	require.NoError(t, err)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	token, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)
	auth := services.NewAuthSvc(db, jwt)
	otp := &recoveryFixture{OTPSvc: services.NewOTPSvc(db, "", "", "", "fixture-signing-key")}
	router := gin.New()
	RegisterPasswordRecovery(router, auth, otp, policy)
	router.GET("/fixture", middleware.AuthMiddleware(jwt),
		middleware.RequireRecentEmailVerification(auth, 24*time.Hour),
		func(c *gin.Context) { c.Status(http.StatusNoContent) })

	call := func(method, path, body string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, code, res.Code, res.Body.String())
		return res
	}
	call("GET", "/fixture", "", http.StatusForbidden)
	call("POST", "/auth/recovery/request", `{"email":"outside@example.test"}`, http.StatusForbidden)
	unknown := call("POST", "/auth/recovery/request", `{"email":"unknown@mriu.edu.in"}`, http.StatusOK)
	known := call("POST", "/auth/recovery/request", `{"email":"member@mriu.edu.in"}`, http.StatusOK)
	require.JSONEq(t, unknown.Body.String(), known.Body.String())
	require.Equal(t, []string{"member@mriu.edu.in"}, otp.sent)
	require.Error(t, otp.VerifyChallenge(int(user.ID), services.OTPEmail, user.Email, "123456"))

	const reset = `{"email":"member@mriu.edu.in","code":"123456","password":"new-password","confirm_password":"new-password"}`
	call("POST", "/auth/recovery/confirm", reset, http.StatusOK)
	call("POST", "/auth/recovery/confirm", reset, http.StatusBadRequest)
	require.NoError(t, db.First(&user, user.ID).Error)
	require.True(t, utils.CheckPwd("new-password", user.PasswordHash))
	require.NoError(t, db.First(&family, "id = ?", family.ID).Error)
	require.NotNil(t, family.RevokedAt)
	call("GET", "/fixture", "", http.StatusNoContent)
	require.NoError(t, db.Model(&user).Update("email", "changed@mriu.edu.in").Error)
	call("GET", "/fixture", "", http.StatusForbidden)
}
