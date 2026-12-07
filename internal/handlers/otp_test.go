package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mride-backend/internal/handlers"
	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testEmailPolicy(t *testing.T) utils.EmailPolicy {
	t.Helper()
	policy, err := utils.NewEmailPolicy("example.com,example.test", "production", "member@example.com.evil.test")
	require.NoError(t, err)
	return policy
}

func TestEmailGuardOnAuthRoutes(t *testing.T) {
	auth := setupAuthSvcForOTP(t)
	db := auth.GetDB()
	member := models.User{Email: "member@example.com"}
	legacy := models.User{Email: "legacy@outside.test"}
	require.NoError(t, db.Create(&member).Error)
	require.NoError(t, db.Create(&legacy).Error)
	jwt := services.NewJWTSvc("secret", db)
	memberToken, err := jwt.GenToken(int(member.ID), member.Email)
	require.NoError(t, err)
	legacyToken, err := jwt.GenToken(int(legacy.ID), "legacy@example.com")
	require.NoError(t, err)

	fake := new(MockOTPService)
	policy := testEmailPolicy(t)
	account := handlers.NewAuthHandler(auth, fake, policy, services.AvatarURLs{})
	otp := handlers.NewOTPHandler(fake, auth, policy)
	router := gin.New()
	router.POST("/auth/signup", account.SignUp)
	router.POST("/auth/signin", account.SignIn)
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.POST("/auth/send-email-otp", otp.SendEmailOTP)
	protected.POST("/auth/verify-email-otp", otp.VerifyEmailOTP)
	protected.POST("/auth/send-otp", otp.SendOTP)
	protected.PUT("/update/profile", account.UpdateProfile)
	protected.POST("/update/phone/request-update", account.RequestPhoneUpdate)

	for _, tt := range []struct{ name, method, path, token, body string }{
		{"signup", "POST", "/auth/signup", "", `{"email":"member@example.com.evil.test","full_name":"Fixture Member","password":"fixture-password","confirm_password":"fixture-password","phone":"+1234567890"}`},
		{"signin", "POST", "/auth/signin", "", `{"email":"member@sub.example.com","password":"fixture-password","phone":"+1234567890"}`},
		{"profile update", "PUT", "/update/profile", memberToken, `{"email":"member@outside.test"}`},
		{"email recipient", "POST", "/auth/send-email-otp", memberToken, `{"email":"member@example.com.evil.test"}`},
		{"email verification", "POST", "/auth/verify-email-otp", memberToken, `{"email":"member@sub.example.com","code":"123456"}`},
		{"email sender eligibility", "POST", "/auth/send-email-otp", legacyToken, `{"email":"member@example.com"}`},
		{"SMS sender eligibility", "POST", "/auth/send-otp", legacyToken, `{"phone":"+1234567890"}`},
		{"phone update sender eligibility", "POST", "/update/phone/request-update", legacyToken, `{"phone":"+1234567890"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			request.Header.Set("Content-Type", "application/json")
			if tt.token != "" {
				request.Header.Set("Authorization", "Bearer "+tt.token)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
			require.JSONEq(t, `{"error":"Email domain is not allowed","code":"email_domain_not_allowed"}`, response.Body.String())
		})
	}
	var stored models.User
	require.NoError(t, db.First(&stored, member.ID).Error)
	require.Equal(t, member.Email, stored.Email)
	var storedLegacy models.User
	require.NoError(t, db.First(&storedLegacy, legacy.ID).Error)
	require.Nil(t, storedLegacy.Phone)
	require.Empty(t, fake.Calls)
}

type MockOTPService struct {
	mock.Mock
}

func (m *MockOTPService) GenCode() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockOTPService) GenCryptoCode() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockOTPService) SaveChallenge(userID int, purpose, destination, code string) error {
	return m.Called(userID, purpose, destination, code).Error(0)
}

func (m *MockOTPService) VerifyChallenge(userID int, purpose, destination, code string) error {
	return m.Called(userID, purpose, destination, code).Error(0)
}

func (m *MockOTPService) SendOTP(phone, code string) error {
	args := m.Called(phone, code)
	return args.Error(0)
}

func (m *MockOTPService) SendEmailOTP(email, code string) error {
	args := m.Called(email, code)
	return args.Error(0)
}

func setupAuthSvcForOTP(t *testing.T) *services.AuthSvc {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	assert.NoError(t, err)

	err = db.AutoMigrate(&models.User{}, &models.OTP{})
	assert.NoError(t, err)

	jwtSvc := services.NewJWTSvc("secret", db)
	return services.NewAuthSvc(db, jwtSvc)
}

func TestEmailOTPRejectsLookalikeDomain(t *testing.T) {
	auth := setupAuthSvcForOTP(t)
	account := models.User{Email: "member@example.com"}
	assert.NoError(t, auth.GetDB().Create(&account).Error)
	fake := new(MockOTPService)
	fake.On("GenCode").Return("123456").Maybe()
	fake.On("SaveChallenge", mock.Anything, services.OTPEmail, "member@example.com.evil.test", "123456").Return(nil).Maybe()
	fake.On("SendEmailOTP", "member@example.com.evil.test", "123456").Return(nil).Maybe()
	handler := handlers.NewOTPHandler(fake, auth, testEmailPolicy(t))
	router := gin.New()
	router.POST("/auth/send-email-otp", func(c *gin.Context) {
		c.Set("user_id", int(account.ID))
		handler.SendEmailOTP(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/auth/send-email-otp",
		bytes.NewBufferString(`{"email":"member@example.com.evil.test"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	assert.Equal(t, http.StatusForbidden, response.Code)
	fake.AssertNotCalled(t, "GenCode")
}

func TestSendOTPHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	user := models.User{
		FullName: "OTP User",
		Email:    "otp@example.com",
		Phone:    nil,
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	mockOTP.On("GenCode").Return("123456")
	mockOTP.On("SaveChallenge", mock.Anything, services.OTPPhone, "+1234567890", "123456").Return(nil)
	mockOTP.On("SendOTP", "+1234567890", "123456").Return(nil)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/send-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.SendOTP(c)
	})

	payload := map[string]string{"phone": "+1234567890"}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/send-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	mockOTP.AssertExpectations(t)
}

func TestVerifyOTPHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	phone := "+1234567890"
	user := models.User{
		FullName: "Verify User",
		Email:    "verify@example.com",
		Phone:    &phone,
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	mockOTP.On("VerifyChallenge", mock.Anything, services.OTPPhone, "+1234567890", "123456").Return(nil)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/verify-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.VerifyOTP(c)
	})

	payload := map[string]string{
		"phone": "+1234567890",
		"code":  "123456",
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/verify-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	mockOTP.AssertExpectations(t)
}

func TestSendOTPHandlerPhoneAlreadyExists(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	existingPhone := "+1234567890"
	existingUser := models.User{
		FullName: "Existing User",
		Email:    "existing@example.com",
		Phone:    &existingPhone,
	}
	newUser := models.User{
		FullName: "New User",
		Email:    "new@example.com",
		Phone:    nil,
	}

	db := authSvc.GetDB()
	err := db.Create(&existingUser).Error
	assert.NoError(t, err)
	err = db.Create(&newUser).Error
	assert.NoError(t, err)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/send-otp", func(c *gin.Context) {
		c.Set("user_id", int(newUser.ID))
		handler.SendOTP(c)
	})

	payload := map[string]string{"phone": "+1234567890"}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/send-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusBadRequest, resp.Code)

	var response map[string]interface{}
	err = json.Unmarshal(resp.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Contains(t, response["error"], "already registered")
}

func TestSendOTPHandlerInvalidPhone(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	user := models.User{
		FullName: "Test User",
		Email:    "test@example.com",
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/send-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.SendOTP(c)
	})

	payload := map[string]string{"phone": "invalid-phone"}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/send-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusBadRequest, resp.Code)

	var response map[string]interface{}
	err = json.Unmarshal(resp.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Contains(t, response["error"], "Invalid phone format")
}

func TestSendEmailOTPHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	user := models.User{
		FullName: "Email OTP User",
		Email:    "original@example.com",
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	mockOTP.On("GenCode").Return("123456")
	mockOTP.On("SaveChallenge", mock.Anything, services.OTPEmail, "newemail@example.com", "123456").Return(nil)
	mockOTP.On("SendEmailOTP", "newemail@example.com", "123456").Return(nil)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/send-email-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.SendEmailOTP(c)
	})

	payload := map[string]string{"email": "newemail@example.com"}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/send-email-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	mockOTP.AssertExpectations(t)
}

func TestVerifyEmailOTPHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	user := models.User{
		FullName: "Verify Email User",
		Email:    "verify@example.com",
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	mockOTP.On("VerifyChallenge", mock.Anything, services.OTPEmail, "verify@example.com", "123456").Return(nil)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/verify-email-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.VerifyEmailOTP(c)
	})

	payload := map[string]string{
		"email": "verify@example.com",
		"code":  "123456",
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/verify-email-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	mockOTP.AssertExpectations(t)
}

func TestSendEmailOTPHandlerInvalidEmail(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockOTP := new(MockOTPService)
	authSvc := setupAuthSvcForOTP(t)

	user := models.User{
		FullName: "Test User",
		Email:    "test@example.com",
	}
	db := authSvc.GetDB()
	err := db.Create(&user).Error
	assert.NoError(t, err)

	handler := handlers.NewOTPHandler(mockOTP, authSvc, testEmailPolicy(t))

	router := gin.Default()
	router.POST("/send-email-otp", func(c *gin.Context) {
		c.Set("user_id", int(user.ID))
		handler.SendEmailOTP(c)
	})

	payload := map[string]string{"email": "invalid-email-format"}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, "/send-email-otp", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusBadRequest, resp.Code)

	var response map[string]interface{}
	err = json.Unmarshal(resp.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Contains(t, response["error"], "Invalid email format")
}
