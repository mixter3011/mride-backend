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
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type recoveryFixture struct {
	*services.OTPSvc
	sent    []string
	sentSMS []string
}

func (f *recoveryFixture) SendOTP(phone, _ string) error {
	f.sentSMS = append(f.sentSMS, phone)
	return nil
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

	const reset = `{"email":"member@mriu.edu.in","code":"123456","password":"New-password1","confirm_password":"New-password1"}`
	call("POST", "/auth/recovery/confirm", reset, http.StatusOK)
	call("POST", "/auth/recovery/confirm", reset, http.StatusBadRequest)
	require.NoError(t, db.First(&user, user.ID).Error)
	require.True(t, utils.CheckPwd("New-password1", user.PasswordHash))
	require.NoError(t, db.First(&family, "id = ?", family.ID).Error)
	require.NotNil(t, family.RevokedAt)
	call("GET", "/fixture", "", http.StatusNoContent)
	require.NoError(t, db.Model(&user).Update("email", "changed@mriu.edu.in").Error)
	call("GET", "/fixture", "", http.StatusForbidden)
}

func TestT23AuthRequests(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{},
		&models.OTPChallenge{}, &models.AccountEmailVerification{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	now := time.Now().UTC()
	db.NowFunc = func() time.Time { return now }
	policy, err := utils.NewEmailPolicy("example.test", "production", "")
	require.NoError(t, err)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	auth := services.NewAuthSvc(db, jwt)
	otp := &recoveryFixture{OTPSvc: services.NewOTPSvc(db, "", "", "", "fixture-signing-key")}
	authHandler := NewAuthHandler(auth, otp, policy, services.AvatarURLs{})
	otpHandler := NewOTPHandler(otp, auth, policy)
	router := gin.New()
	router.POST("/auth/signup", authHandler.SignUp)
	router.POST("/auth/signin", authHandler.SignIn)
	RegisterPasswordRecovery(router, auth, otp, policy)
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.PUT("/update/password", authHandler.UpdatePassword)
	protected.POST("/auth/send-email-otp", otpHandler.SendEmailOTP)
	protected.POST("/auth/verify-email-otp", otpHandler.VerifyEmailOTP)
	protected.POST("/auth/send-otp", otpHandler.SendOTP)
	protected.POST("/auth/verify-otp", otpHandler.VerifyOTP)
	protected.POST("/update/phone/request-update", authHandler.RequestPhoneUpdate)

	call := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		return res
	}
	post := func(path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return call(http.MethodPost, path, "", body, status)
	}
	signup := func(email, extra string) models.User {
		t.Helper()
		res := post("/auth/signup", fmt.Sprintf(`{"full_name":"Fixture Member","email":%q,"password":"StrongPass1","confirm_password":"StrongPass1"%s}`, email, extra), http.StatusOK)
		var response struct {
			Data models.AuthResp
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
		require.NotEmpty(t, response.Data.Token)
		var saved models.User
		require.NoError(t, db.First(&saved, response.Data.User.ID).Error)
		require.Equal(t, saved.Phone, response.Data.User.Phone)
		return saved
	}
	without := signup("without@example.test", "")
	require.Nil(t, without.Phone)
	require.Nil(t, signup("blank@example.test", `,"phone":"  "`).Phone)
	require.Nil(t, signup("null@example.test", `,"phone":null`).Phone)
	with := signup("with@example.test", `,"phone":"+12025550123"`)
	require.NotNil(t, with.Phone)
	require.Equal(t, "+12025550123", *with.Phone)

	for _, email := range []string{with.Email, without.Email} {
		post("/auth/signin", fmt.Sprintf(`{"email":%q,"password":"StrongPass1"}`, email), http.StatusOK)
	}
	post("/auth/signin", `{"email":"with@example.test","password":"StrongPass1","phone":"+12025550199"}`, http.StatusOK)
	post("/auth/signin", `{"email":"with@example.test","password":"StrongPass1","phone":123}`, http.StatusOK)
	validation := post("/auth/signin", `{"email":"with@example.test"}`, http.StatusBadRequest)
	require.JSONEq(t, `{"error":{"code":"validation_failed","message":"Check the request fields.","fields":{"password":"This field is required."}}}`, validation.Body.String())
	malformed := post("/auth/signup", `{"full_name":1}`, http.StatusBadRequest)
	require.Contains(t, malformed.Body.String(), "validation_failed")
	require.NotContains(t, malformed.Body.String(), "SignUpReq")

	token, err := jwt.GenToken(int(without.ID), without.Email)
	require.NoError(t, err)
	withToken, err := jwt.GenToken(int(with.ID), with.Email)
	require.NoError(t, err)
	call(http.MethodPost, "/auth/send-otp", withToken, `{}`, http.StatusOK)
	require.Equal(t, []string{*with.Phone}, otp.sentSMS)
	smsLimited := call(http.MethodPost, "/auth/send-otp", withToken, `{}`, http.StatusTooManyRequests)
	require.Equal(t, "60", smsLimited.Header().Get("Retry-After"))
	require.Contains(t, smsLimited.Body.String(), "otp_rate_limited")
	call(http.MethodPost, "/auth/verify-otp", withToken, `{"code":"123456"}`, http.StatusOK)
	require.NoError(t, db.First(&with, with.ID).Error)
	require.True(t, with.PhoneVerified)
	noPhone := call(http.MethodPost, "/auth/send-otp", token, `{}`, http.StatusBadRequest)
	require.Contains(t, noPhone.Body.String(), `"phone":"Enter a valid phone number."`)
	phoneChange := call(http.MethodPost, "/update/phone/request-update", token, `{}`, http.StatusBadRequest)
	require.Contains(t, phoneChange.Body.String(), "validation_failed")
	for _, password := range []string{"Short1", "lowercase1", "UppercaseOnly", strings.Repeat("A", 72) + "1"} {
		signupJSON := fmt.Sprintf(`{"full_name":"Fixture Member","email":"weak@example.test","password":%q,"confirm_password":%q}`, password, password)
		resetJSON := fmt.Sprintf(`{"email":"without@example.test","code":"123456","password":%q,"confirm_password":%q}`, password, password)
		updateJSON := fmt.Sprintf(`{"current_password":"StrongPass1","new_password":%q,"confirm_password":%q}`, password, password)
		for _, res := range []*httptest.ResponseRecorder{
			post("/auth/signup", signupJSON, http.StatusBadRequest),
			post("/auth/recovery/confirm", resetJSON, http.StatusBadRequest),
			call(http.MethodPut, "/update/password", token, updateJSON, http.StatusBadRequest),
		} {
			require.Contains(t, res.Body.String(), "weak_password")
			require.Contains(t, res.Body.String(), "uppercase letter")
			require.Contains(t, res.Body.String(), "number")
		}
	}

	send := func(status int) *httptest.ResponseRecorder {
		return call(http.MethodPost, "/auth/send-email-otp", token, `{"email":"without@example.test"}`, status)
	}
	verify := func(code string) string {
		return call(http.MethodPost, "/auth/verify-email-otp", token,
			fmt.Sprintf(`{"email":"without@example.test","code":%q}`, code), http.StatusBadRequest).Body.String()
	}
	require.Contains(t, verify("000000"), "otp_invalid")
	send(http.StatusOK)
	require.Equal(t, "60", send(http.StatusTooManyRequests).Header().Get("Retry-After"))
	require.Contains(t, verify("000000"), "otp_invalid")
	for range 4 {
		verify("000000")
	}
	require.Contains(t, verify("123456"), "otp_locked")
	now = now.Add(time.Minute)
	send(http.StatusOK)
	now = now.Add(10 * time.Minute)
	require.Contains(t, verify("123456"), "otp_expired")

	require.NoError(t, otp.SaveChallenge(int(without.ID), services.OTPPasswordReset, without.Email, "123456"))
	now = now.Add(10 * time.Minute)
	reset := post("/auth/recovery/confirm", `{"email":"without@example.test","code":"123456","password":"NewStrong2","confirm_password":"NewStrong2"}`, http.StatusBadRequest)
	require.Contains(t, reset.Body.String(), "otp_expired")
}
