package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/handlers"
	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestProfileAvatarURL(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	for _, statement := range []string{
		"ALTER TABLE users ADD COLUMN avatar_key text",
		"ALTER TABLE users ADD COLUMN avatar_source text NOT NULL DEFAULT 'none'",
		"ALTER TABLE users ADD COLUMN avatar_updated_at datetime",
	} {
		require.NoError(t, db.Exec(statement).Error)
	}
	user := models.User{Email: "member@example.test", FullName: "Fixture Member"}
	require.NoError(t, db.Create(&user).Error)
	avatars, err := services.NewAvatarURLs("https://cdn.example.test/photos")
	require.NoError(t, err)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	handler := handlers.NewAuthHandler(services.NewAuthSvc(db, jwt), nil, testEmailPolicy(t), avatars)
	router := gin.New()
	router.GET("/me", middleware.AuthMiddleware(jwt), handler.GetProfile)
	router.GET("/auth/profile", middleware.AuthMiddleware(jwt), handler.GetProfile)
	token, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)

	fetch := func(path string) map[string]json.RawMessage {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code)
		var payload struct{ Data map[string]json.RawMessage }
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
		require.JSONEq(t, `"Fixture Member"`, string(payload.Data["full_name"]))
		for _, field := range []string{"avatar_key", "avatar_source", "avatar_updated_at", "password_hash"} {
			require.NotContains(t, payload.Data, field)
		}
		return payload.Data
	}
	for _, path := range []string{"/me", "/auth/profile"} {
		require.Equal(t, "null", string(fetch(path)["avatar_url"]))
	}

	key := fmt.Sprintf("avatars/%d/1765022400000000000.webp", user.ID)
	require.NoError(t, db.Table("users").Where("id = ?", user.ID).Updates(map[string]any{
		"avatar_key": key, "avatar_source": "upload", "avatar_updated_at": time.Now().UTC(),
	}).Error)
	require.NoError(t, db.Save(&user).Error)
	for _, path := range []string{"/me", "/auth/profile"} {
		require.JSONEq(t, fmt.Sprintf("%q", "https://cdn.example.test/photos/"+key), string(fetch(path)["avatar_url"]))
	}
}

func TestSessionRotationAndRevocation(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{})
	password, err := bcrypt.GenerateFromPassword([]byte("fixture-password"), bcrypt.MinCost)
	require.NoError(t, err)
	for _, email := range []string{"member@example.test", "other@example.test"} {
		require.NoError(t, db.Create(&models.User{Email: email, PasswordHash: string(password)}).Error)
	}
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	handler := handlers.NewAuthHandler(services.NewAuthSvc(db, jwt), nil, testEmailPolicy(t), services.AvatarURLs{})
	router := gin.New()
	router.POST("/auth/signin", handler.SignIn)
	router.POST("/auth/refresh", handler.RefreshToken)
	secured := router.Group("/auth", middleware.AuthMiddleware(jwt))
	secured.POST("/logout", handler.Logout)
	secured.POST("/logout-all", handler.LogoutAll)

	request := func(path string, data map[string]string, access string, rotate bool) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(data)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/auth/"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if access != "" {
			req.Header.Set("Authorization", "Bearer "+access)
		}
		if rotate {
			req.Header.Set("X-Refresh-Rotation", "1")
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	tokens := func(resp *httptest.ResponseRecorder) models.RefreshResp {
		t.Helper()
		require.Equal(t, http.StatusOK, resp.Code)
		var body struct{ Data models.RefreshResp }
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		require.NotEmpty(t, body.Data.Token)
		return body.Data
	}
	signIn := func(email string, rotate bool) models.RefreshResp {
		return tokens(request("signin", map[string]string{
			"email": email, "password": "fixture-password", "phone": "1234567890",
		}, "", rotate))
	}
	refresh := func(token string) *httptest.ResponseRecorder {
		return request("refresh", map[string]string{"refresh_token": token}, "", false)
	}

	first := signIn("member@example.test", true)
	legacy := signIn("member@example.test", false)
	other := signIn("other@example.test", false)
	claims, err := jwt.ValidToken(first.Token)
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, claims.ExpiresAt.Sub(claims.IssuedAt.Time))
	claims, err = jwt.ValidToken(legacy.Token)
	require.NoError(t, err)
	require.Equal(t, 24*time.Hour, claims.ExpiresAt.Sub(claims.IssuedAt.Time))
	require.NotEqual(t, first.RefreshToken, legacy.RefreshToken)
	replacement := tokens(refresh(first.RefreshToken))
	require.NotEmpty(t, replacement.RefreshToken)
	require.NotEqual(t, first.RefreshToken, replacement.RefreshToken)
	require.Equal(t, http.StatusUnauthorized, refresh(first.RefreshToken).Code)
	require.Equal(t, http.StatusUnauthorized, refresh(replacement.RefreshToken).Code)
	require.Empty(t, tokens(refresh(legacy.RefreshToken)).RefreshToken)
	require.Empty(t, tokens(refresh(legacy.RefreshToken)).RefreshToken)

	active := signIn("member@example.test", true)
	require.Equal(t, http.StatusOK, request("logout", nil, active.Token, false).Code)
	require.Equal(t, http.StatusUnauthorized, request("logout", nil, active.Token, false).Code)
	require.Equal(t, http.StatusUnauthorized, refresh(active.RefreshToken).Code)
	require.Equal(t, http.StatusOK, request("logout-all", nil, legacy.Token, false).Code)
	require.Equal(t, http.StatusUnauthorized, refresh(legacy.RefreshToken).Code)
	require.Equal(t, http.StatusOK, refresh(other.RefreshToken).Code)
}

func TestMeAndAuthenticationCodes(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{})
	user := models.User{Email: "me@example.test", FullName: "Fixture Member"}
	require.NoError(t, db.Create(&user).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	handler := handlers.NewAuthHandler(services.NewAuthSvc(db, jwt), nil, testEmailPolicy(t), services.AvatarURLs{})
	router := gin.New()
	router.GET("/me", middleware.AuthMiddleware(jwt), handler.GetProfile)
	router.GET("/auth/profile", middleware.AuthMiddleware(jwt), handler.GetProfile)
	router.POST("/auth/refresh", handler.RefreshToken)
	access, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)
	expired, err := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, services.Claims{
		UserID: int(user.ID), Email: user.Email, TokenUse: "access",
		RegisteredClaims: jwtlib.RegisteredClaims{ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(-time.Minute))},
	}).SignedString([]byte("fixture-signing-key"))
	require.NoError(t, err)
	expiredRefresh, err := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, services.Claims{
		UserID: int(user.ID), TokenUse: "refresh",
		RegisteredClaims: jwtlib.RegisteredClaims{ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(-time.Minute))},
	}).SignedString([]byte("fixture-signing-key"))
	require.NoError(t, err)
	get := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	profile := get("/me", access)
	require.Equal(t, http.StatusOK, profile.Code)
	require.Contains(t, profile.Body.String(), user.Email)
	for _, tt := range []struct{ token, code string }{{expired, "token_expired"}, {"malformed", "token_invalid"}} {
		resp := get("/me", tt.token)
		require.Equal(t, http.StatusUnauthorized, resp.Code)
		require.JSONEq(t, `{"error":{"code":"`+tt.code+`","message":"Invalid token"}}`, resp.Body.String())
		legacy := get("/auth/profile", tt.token)
		require.Equal(t, http.StatusUnauthorized, legacy.Code)
		require.Equal(t, tt.code, legacy.Header().Get("X-Auth-Error-Code"))
		require.JSONEq(t, `{"error":"Invalid token","code":"`+tt.code+`"}`, legacy.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"`+expiredRefresh+`"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusUnauthorized, resp.Code)
	require.Equal(t, "token_expired", resp.Header().Get("X-Auth-Error-Code"))
}

func TestRefreshCredentialCannotAccessProfile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&models.User{}))
	user := models.User{Email: "member@example.test"}
	require.NoError(t, db.Create(&user).Error)
	jwt := services.NewJWTSvc("fixture-signing-key", db)
	handler := handlers.NewAuthHandler(services.NewAuthSvc(db, jwt), nil, testEmailPolicy(t), services.AvatarURLs{})
	router := gin.New()
	router.GET("/auth/profile", middleware.AuthMiddleware(jwt), handler.GetProfile)

	refresh, err := jwt.GenRefreshToken(int(user.ID))
	require.NoError(t, err)
	access, err := jwt.GenToken(int(user.ID), user.Email)
	require.NoError(t, err)
	for _, tt := range []struct {
		token string
		code  int
	}{
		{refresh, http.StatusUnauthorized},
		{access, http.StatusOK},
	} {
		request := httptest.NewRequest(http.MethodGet, "/auth/profile", nil)
		request.Header.Set("Authorization", "Bearer "+tt.token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, tt.code, response.Code)
	}
}

func setupRouterAndHandler(t *testing.T) (*gin.Engine, *services.AuthSvc) {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	assert.NoError(t, err)
	err = db.AutoMigrate(&models.User{}, &models.PendingPhoneUpdate{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{})
	assert.NoError(t, err)

	jwtSvc := services.NewJWTSvc("test-secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)

	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()
	r.POST("/auth/signup", authHandler.SignUp)
	r.POST("/auth/signin", authHandler.SignIn)

	protected := r.Group("/auth")
	protected.Use(func(c *gin.Context) {

		c.Set("user_id", 1)
		c.Next()
	})
	protected.POST("/logout", authHandler.Logout)

	return r, authSvc
}

func TestSignUpAndSignInEndpoints(t *testing.T) {
	router, _ := setupRouterAndHandler(t)

	signupBody := models.SignUpReq{
		FullName:        "Test User",
		Email:           "test@example.com",
		Password:        "password123",
		ConfirmPassword: "password123",
		Phone:           "9999999999",
	}
	jsonBody, _ := json.Marshal(signupBody)
	req, _ := http.NewRequest("POST", "/auth/signup", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()

	router.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusOK, resp.Code)

	signinBody := models.SignInReq{
		Email:    "test@example.com",
		Password: "password123",
		Phone:    "9999999999",
	}
	jsonBody, _ = json.Marshal(signinBody)
	req, _ = http.NewRequest("POST", "/auth/signin", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()

	router.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusOK, resp.Code)

	signinBody.Password = "wrong"
	jsonBody, _ = json.Marshal(signinBody)
	req, _ = http.NewRequest("POST", "/auth/signin", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()

	router.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusUnauthorized, resp.Code)
}

func TestNormalizedEmailConflicts(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	existing := models.User{Email: "Legacy@Example.com"}
	conflicting := models.User{Email: "legacy@example.com"}
	other := models.User{Email: "other@example.com"}
	for _, user := range []*models.User{&existing, &conflicting, &other} {
		require.NoError(t, db.Create(user).Error)
	}
	jwtSvc := services.NewJWTSvc("fixture-signing-key", db)
	handler := handlers.NewAuthHandler(services.NewAuthSvc(db, jwtSvc), nil, testEmailPolicy(t), services.AvatarURLs{})
	router := gin.New()
	router.POST("/auth/signup", handler.SignUp)
	router.PUT("/update/profile", middleware.AuthMiddleware(jwtSvc), handler.UpdateProfile)

	request := func(method, path, body string, user *models.User) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != nil {
			token, err := jwtSvc.GenToken(int(user.ID), user.Email)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	signup := request("POST", "/auth/signup",
		`{"full_name":"New User","email":"LEGACY@example.com","password":"password123","confirm_password":"password123","phone":"9999991111"}`, nil)
	update := request("PUT", "/update/profile", `{"email":"LEGACY@example.com"}`, &other)
	for _, rejected := range []*httptest.ResponseRecorder{signup, update} {
		require.Equal(t, http.StatusBadRequest, rejected.Code)
		require.JSONEq(t, `{"error":"email already registered"}`, rejected.Body.String())
	}
	unchanged := request("PUT", "/update/profile", `{"full_name":"Legacy User","email":"Legacy@Example.com"}`, &existing)
	require.Equal(t, http.StatusOK, unchanged.Code, unchanged.Body.String())
}

func TestLogoutEndpoint(t *testing.T) {
	router, authSvc := setupRouterAndHandler(t)

	if _, err := authSvc.SignUp(models.SignUpReq{
		FullName:        "Logout User",
		Email:           "logout@example.com",
		Password:        "logout123",
		ConfirmPassword: "logout123",
	}); err != nil {
		t.Errorf("Signup failed %v", err)
	}

	req, _ := http.NewRequest("POST", "/auth/logout", nil)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
}

func TestProfileEndpoints(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	user := models.User{
		FullName:     "John Profile",
		Email:        "profile@example.com",
		PasswordHash: "hashed",
	}
	db.Create(&user)

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()

	r.GET("/auth/profile", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.GetProfile(c)
	})

	r.PUT("/auth/profile", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.UpdateProfile(c)
	})

	req, _ := http.NewRequest("GET", "/auth/profile", nil)
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusOK, resp.Code)

	update := models.UpdateProfileReq{
		FullName: "Updated Name",
		Email:    "newprofile@example.com",
	}
	body, _ := json.Marshal(update)
	req, _ = http.NewRequest("PUT", "/auth/profile", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusOK, resp.Code)
}

func TestUpdatePasswordHandler(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	hashed, _ := utils.HashPwd("old123")
	user := models.User{
		FullName:     "Test Pwd",
		Email:        "pwd@example.com",
		PasswordHash: hashed,
	}
	db.Create(&user)

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()
	r.PUT("/auth/password", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.UpdatePassword(c)
	})

	body := models.UpdatePasswordReq{
		CurrentPassword: "old123",
		NewPassword:     "new12345",
		ConfirmPassword: "new12345",
	}
	jsonBody, _ := json.Marshal(body)

	req, _ := http.NewRequest("PUT", "/auth/password", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
}

func TestRefreshTokenHandler(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}, &models.AuthRefreshFamily{}, &models.AuthRefreshToken{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	user := models.User{
		FullName:     "Refresher",
		Email:        "refresh@example.com",
		PasswordHash: "hash",
	}
	db.Create(&user)

	refreshToken, _ := jwtSvc.GenRefreshToken(int(user.ID))
	user.RefreshToken = refreshToken
	user.RefreshTokenExpiry = time.Now().Add(5 * time.Minute)
	db.Save(&user)

	r := gin.Default()
	r.POST("/auth/refresh", authHandler.RefreshToken)

	body := map[string]string{"refresh_token": refreshToken}
	jsonBody, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", "/auth/refresh", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 200, resp.Code)

	body["refresh_token"] = "invalid.token"
	jsonBody, _ = json.Marshal(body)
	req, _ = http.NewRequest("POST", "/auth/refresh", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 401, resp.Code)

	expiredToken, _ := jwtSvc.GenRefreshToken(int(user.ID))
	user.RefreshToken = expiredToken
	user.RefreshTokenExpiry = time.Now().Add(-5 * time.Minute)
	db.Save(&user)

	body["refresh_token"] = expiredToken
	jsonBody, _ = json.Marshal(body)
	req, _ = http.NewRequest("POST", "/auth/refresh", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 401, resp.Code)
}

func TestPhoneUpdateFlow(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}, &models.OTP{}, &models.PendingPhoneUpdate{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	user := models.User{
		FullName:     "PhoneUser",
		Email:        "phone@example.com",
		PasswordHash: "hash",
	}
	db.Create(&user)

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	otpSvc := &MockOTPSvc{}
	authHandler := handlers.NewAuthHandler(authSvc, otpSvc, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()

	r.POST("/auth/request-phone-update", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.RequestPhoneUpdate(c)
	})
	r.POST("/auth/confirm-phone-update", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.ConfirmPhoneUpdate(c)
	})

	reqBody := models.UpdatePhoneReq{Phone: "1111111111"}
	jsonReq, _ := json.Marshal(reqBody)
	req, _ := http.NewRequest("POST", "/auth/request-phone-update", bytes.NewBuffer(jsonReq))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	if resp.Code != 200 {
		t.Logf("Request phone update failed with status %d, body: %s", resp.Code, resp.Body.String())
	}
	assert.Equal(t, 200, resp.Code)

	confirmReq := models.ConfirmPhoneUpdateReq{OTP: "123456"}
	jsonConfirm, _ := json.Marshal(confirmReq)
	req, _ = http.NewRequest("POST", "/auth/confirm-phone-update", bytes.NewBuffer(jsonConfirm))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 200, resp.Code)
}

func TestUpdatePhoneAndVerifyPhone(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	user := models.User{
		FullName:     "DirectUser",
		Email:        "direct@example.com",
		PasswordHash: "hash",
	}
	db.Create(&user)

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()
	r.POST("/auth/update-phone", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.UpdatePhone(c)
	})
	r.POST("/auth/verify-phone", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.VerifyPhone(c)
	})

	updatePhone := models.UpdatePhoneReq{Phone: "1234567890"}
	jsonPhone, _ := json.Marshal(updatePhone)
	req, _ := http.NewRequest("POST", "/auth/update-phone", bytes.NewBuffer(jsonPhone))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 200, resp.Code)

	req, _ = http.NewRequest("POST", "/auth/verify-phone", nil)
	resp = httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 200, resp.Code)
}

func TestUpdateLocation(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Errorf("AutoMigrate failed: %v", err)
	}

	user := models.User{
		FullName:     "LocationUser",
		Email:        "loc@example.com",
		PasswordHash: "hash",
	}
	db.Create(&user)

	jwtSvc := services.NewJWTSvc("secret", db)
	authSvc := services.NewAuthSvc(db, jwtSvc)
	authHandler := handlers.NewAuthHandler(authSvc, nil, testEmailPolicy(t), services.AvatarURLs{})

	r := gin.Default()
	r.POST("/auth/update-location", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		authHandler.UpdateLocation(c)
	})

	loc := models.UpdateLocationReq{
		Latitude:  22.57,
		Longitude: 88.36,
	}
	jsonLoc, _ := json.Marshal(loc)
	req, _ := http.NewRequest("POST", "/auth/update-location", bytes.NewBuffer(jsonLoc))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	assert.Equal(t, 200, resp.Code)
}

type MockOTPSvc struct {
	mock.Mock
}

func (m *MockOTPSvc) GenCode() string {
	return "123456"
}

func (m *MockOTPSvc) GenCryptoCode() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockOTPSvc) SaveOTP(contact, code string) error {
	return nil
}

func (m *MockOTPSvc) SaveEmailOTP(email, code string) error {
	args := m.Called(email, code)
	return args.Error(0)
}

func (m *MockOTPSvc) SendOTP(phone, code string) error {
	return nil
}

func (m *MockOTPSvc) SendEmailOTP(email, code string) error {
	args := m.Called(email, code)
	return args.Error(0)
}

func (m *MockOTPSvc) VerifyOTP(contact, code string) error {
	if code != "123456" {
		return fmt.Errorf("invalid code")
	}
	return nil
}

func (m *MockOTPSvc) VerifyEmailOTP(email, code string) error {
	args := m.Called(email, code)
	return args.Error(0)
}
