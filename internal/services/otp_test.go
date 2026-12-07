package services_test

import (
	"testing"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupOTPService(t *testing.T) *services.OTPSvc {
	db := testutils.SetupTestDB(t, &models.OTP{})
	return services.NewOTPSvc(db, "testSID", "testToken", "+10000000000", "fixture-key")
}

func TestGenCodeFormat(t *testing.T) {
	otpSvc := setupOTPService(t)
	code := otpSvc.GenCode()
	assert.Len(t, code, 6)
	for _, char := range code {
		assert.True(t, char >= '0' && char <= '9', "Code should contain only digits")
	}
}

func TestOTPChallengePolicy(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.OTPChallenge{}, &models.AccountEmailVerification{})
	now := time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)
	otp := services.NewOTPSvc(db.Session(&gorm.Session{NowFunc: func() time.Time { return now }}), "testSID", "testToken", "+10000000000", "fixture-key")
	for _, email := range []string{"first@example.test", "second@example.test"} {
		require.NoError(t, db.Create(&models.User{Email: email}).Error)
	}
	const destination = "first@example.test"
	const code = "123456"
	issue := func() error { return otp.SaveChallenge(1, services.OTPEmail, destination, code) }
	verify := func(value string) error { return otp.VerifyChallenge(1, services.OTPEmail, destination, value) }
	require.NoError(t, issue())
	var row models.OTPChallenge
	require.NoError(t, db.First(&row).Error)
	require.Len(t, row.CodeDigest, 32)
	require.NotEqual(t, code, string(row.CodeDigest))
	require.ErrorIs(t, issue(), services.ErrOTPRateLimited)
	require.Error(t, otp.VerifyChallenge(2, services.OTPEmail, destination, code))
	require.Error(t, otp.VerifyChallenge(1, services.OTPPhone, destination, code))
	require.Error(t, otp.VerifyChallenge(1, services.OTPEmail, "second@example.test", code))
	for range 5 {
		require.Error(t, verify("000000"))
	}
	require.Error(t, verify(code))

	now = now.Add(time.Minute)
	const replacement = "654321"
	require.NoError(t, otp.SaveChallenge(1, services.OTPEmail, destination, replacement))
	require.Error(t, verify(code))
	require.NoError(t, verify(replacement))
	require.Error(t, verify(replacement))
	for range 3 {
		now = now.Add(time.Minute)
		require.NoError(t, issue())
	}
	now = now.Add(time.Minute)
	require.ErrorIs(t, issue(), services.ErrOTPRateLimited)
	now = now.Add(9 * time.Minute)
	require.EqualError(t, verify(code), "OTP expired")
}

func TestSendOTPDryRun(t *testing.T) {
	t.Skip("Skipping actual Twilio SendOTP test (requires valid credentials)")

	db := testutils.SetupTestDB(t, &models.OTP{})
	otpSvc := services.NewOTPSvc(db, "testSID", "testToken", "+10000000000", "fixture-key")

	code := "654321"
	err := otpSvc.SendOTP("+19998880000", code)
	assert.NoError(t, err)
}

func TestSendEmailOTPDryRun(t *testing.T) {
	t.Skip("Skipping actual Resend SendEmailOTP test (requires valid API key)")

	db := testutils.SetupTestDB(t, &models.OTP{})
	otpSvc := services.NewOTPSvc(db, "testSID", "testToken", "+10000000000", "fixture-key")

	code := "654321"
	err := otpSvc.SendEmailOTP("test@example.com", code)
	assert.NoError(t, err)
}

func TestGenCryptoCode(t *testing.T) {
	otpSvc := setupOTPService(t)

	code, err := otpSvc.GenCryptoCode()
	assert.NoError(t, err)
	assert.Len(t, code, 6)

	for _, char := range code {
		assert.True(t, char >= '0' && char <= '9', "Code should contain only digits")
	}
}
