package handlers

import (
	"context"
	"encoding/json"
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
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestEmailVerificationGate(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AccountEmailVerification{},
		&models.AuthRefreshFamily{}, &models.AuthRefreshToken{}, &models.OTPChallenge{}, &models.UploadIntent{})
	require.NoError(t, db.Table("users").AutoMigrate(&models.UserProfile{}))
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	hash, err := bcrypt.GenerateFromPassword([]byte("fixture-password"), bcrypt.MinCost)
	require.NoError(t, err)
	user := models.User{Email: "member@example.test", PasswordHash: string(hash)}
	require.NoError(t, db.Create(&user).Error)
	policy, err := utils.NewEmailPolicy("example.test", "production", "")
	require.NoError(t, err)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	auth := services.NewAuthSvc(db, jwt)
	otp := services.NewOTPSvc(db, "", "", "", "fixture-signing-key")
	authHandler := NewAuthHandler(auth, otp, policy, services.AvatarURLs{})
	otpHandler := NewOTPHandler(otp, auth, policy)
	rides := new(MockRideService)
	rides.On("CreateRide", user.ID, mock.Anything).Return(&models.RideResp{}, nil)
	rides.On("JoinRide", user.ID, uint(12)).Return(nil)
	rideHandler := NewRideHandler(rides)
	signer := avatarSignerFunc(func(_ context.Context, key, _ string, _ int64, _ time.Duration) (string, map[string]string, error) {
		return "https://uploads.example.test", map[string]string{"key": key}, nil
	})
	router := gin.New()
	router.POST("/auth/signin", authHandler.SignIn)
	protected := router.Group("/", middleware.AuthMiddleware(jwt), middleware.RequireRecentEmailVerification(auth, 0))
	protected.GET("/me", authHandler.GetProfile)
	protected.POST("/auth/verify-email-otp", otpHandler.VerifyEmailOTP)
	protected.POST("/ride/create", rideHandler.CreateRide)
	protected.POST("/ride/:id/join", rideHandler.JoinRide)
	protected.POST("/me/avatar/upload-url", NewAvatarUploadHandler(services.NewAvatarUploads(db, signer)))
	RegisterAvatarPublication(protected, services.NewAvatarPublisher(db, avatarFixtureStore{}, services.AvatarURLs{}))

	var token string
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	res := call("POST", "/auth/signin", `{"email":"member@example.test","password":"fixture-password","phone":"+15550100100"}`)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var session struct{ Data models.AuthResp }
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &session))
	require.NotEmpty(t, session.Data.RefreshToken)
	token = session.Data.Token
	require.NotEmpty(t, token)

	checkProfile := func(t *testing.T, verified bool) {
		t.Helper()
		res := call("GET", "/me", "")
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var profile struct {
			Data struct {
				EmailVerified *bool `json:"email_verified"`
			}
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &profile))
		require.NotNil(t, profile.Data.EmailVerified)
		require.Equal(t, verified, *profile.Data.EmailVerified)
	}
	actions := []struct {
		path, body string
		allowed    int
	}{
		{"/ride/create", `{"car_number":"ABC123","car_model":"Fixture","passenger_count":1,"from_location":"Campus","to_location":"Station","departure_time":"2030-01-01T12:00:00Z"}`, http.StatusOK},
		{"/ride/12/join", "", http.StatusOK},
		{"/me/avatar/upload-url", `{"content_type":"image/png","size_bytes":100}`, http.StatusOK},
		{"/me/avatar/confirm", `{"upload_id":"61f9f350-9b4c-4c53-981a-7ed8374c5786"}`, http.StatusNotFound},
	}
	checkActions := func(t *testing.T, verified bool) {
		t.Helper()
		for _, action := range actions {
			t.Run(action.path, func(t *testing.T) {
				res := call("POST", action.path, action.body)
				if verified {
					require.Equal(t, action.allowed, res.Code, res.Body.String())
					return
				}
				require.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
				require.Contains(t, res.Body.String(), `"code":"email_verification_required"`)
			})
		}
	}
	t.Run("before OTP", func(t *testing.T) { checkActions(t, false) })
	t.Run("unverified profile", func(t *testing.T) { checkProfile(t, false) })
	require.NoError(t, otp.SaveChallenge(int(user.ID), services.OTPEmail, user.Email, "123456"))
	res = call("POST", "/auth/verify-email-otp", `{"email":"member@example.test","code":"123456"}`)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	t.Run("verified profile", func(t *testing.T) { checkProfile(t, true) })
	t.Run("after OTP", func(t *testing.T) { checkActions(t, true) })
	rides.AssertNumberOfCalls(t, "CreateRide", 1)
	rides.AssertNumberOfCalls(t, "JoinRide", 1)

	require.NoError(t, db.Model(&user).Update("email", "changed@example.test").Error)
	t.Run("changed email", func(t *testing.T) { checkActions(t, false) })
	t.Run("changed profile", func(t *testing.T) { checkProfile(t, false) })
	res = call("DELETE", "/me/avatar", "")
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
}
