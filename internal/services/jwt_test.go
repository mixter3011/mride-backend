package services_test

import (
	"testing"
	"time"

	"mride-backend/internal/services"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupJWTService(t *testing.T) *services.JWTSvc {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	assert.NoError(t, err)

	return services.NewJWTSvc("testsecretkey", db)
}

func TestGenAndValidateToken(t *testing.T) {
	jwtSvc := setupJWTService(t)

	token, err := jwtSvc.GenToken(123, "test@example.com")
	assert.NoError(t, err)
	assert.NotEmpty(t, token)

	claims, err := jwtSvc.ValidToken(token)
	assert.NoError(t, err)
	assert.Equal(t, 123, claims.UserID)
	assert.Equal(t, "test@example.com", claims.Email)
}

func TestInvalidToken(t *testing.T) {
	jwtSvc := setupJWTService(t)

	_, err := jwtSvc.ValidToken("invalid.token.value")
	assert.Error(t, err)
}

func TestExpiredToken(t *testing.T) {
	jwtSvc := setupJWTService(t)

	expiredClaims := &services.Claims{
		UserID: 123,
		Email:  "test@example.com",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims)
	tokenStr, err := token.SignedString([]byte("testsecretkey"))
	assert.NoError(t, err)

	_, err = jwtSvc.ValidToken(tokenStr)
	assert.Error(t, err)
	assert.ErrorIs(t, err, services.ErrTokenExpired)
}

func TestGenRefreshToken(t *testing.T) {
	jwtSvc := setupJWTService(t)

	token, err := jwtSvc.GenRefreshToken(456)
	assert.NoError(t, err)
	assert.NotEmpty(t, token)

	claims, err := jwtSvc.ValidRefreshToken(token)
	assert.NoError(t, err)
	assert.Equal(t, 456, claims.UserID)

	diff := time.Until(claims.ExpiresAt.Time)
	assert.GreaterOrEqual(t, int(diff.Hours()), 167)
	assert.LessOrEqual(t, int(diff.Hours()), 169)
}

func TestTokenValidationRejectsInvalidCredentials(t *testing.T) {
	jwtSvc := setupJWTService(t)
	now := time.Now()
	sign := func(userID int, expiry *jwt.NumericDate, algorithm jwt.SigningMethod, secret string) string {
		t.Helper()
		token, err := jwt.NewWithClaims(algorithm, &services.Claims{
			UserID:           userID,
			TokenUse:         "access",
			Email:            "member@example.test",
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: expiry},
		}).SignedString([]byte(secret))
		require.NoError(t, err)
		return token
	}
	expiry := jwt.NewNumericDate(now.Add(time.Hour))
	tests := map[string]string{
		"missing expiration": sign(1, nil, jwt.SigningMethodHS256, "testsecretkey"),
		"missing subject":    sign(0, expiry, jwt.SigningMethodHS256, "testsecretkey"),
		"other algorithm":    sign(1, expiry, jwt.SigningMethodHS384, "testsecretkey"),
		"expired with wrong signature": sign(1,
			jwt.NewNumericDate(now.Add(-time.Hour)), jwt.SigningMethodHS256, "wrong-key"),
		"malformed": "invalid.token.value",
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := jwtSvc.ValidToken(token)
			require.ErrorIs(t, err, services.ErrTokenInvalid)
		})
	}
}

func TestTokenPurposeWithLegacyAndCurrentClaims(t *testing.T) {
	issuer := services.NewJWTSvc("persistent-fixture-key", nil)
	validator := services.NewJWTSvc("persistent-fixture-key", nil)
	signLegacy := func(email string) string {
		t.Helper()
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &services.Claims{
			UserID:           1,
			Email:            email,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
		}).SignedString([]byte("persistent-fixture-key"))
		require.NoError(t, err)
		return token
	}
	access, err := issuer.GenToken(1, "member@example.test")
	require.NoError(t, err)
	refresh, err := issuer.GenRefreshToken(1)
	require.NoError(t, err)

	for _, token := range []string{access, signLegacy("member@example.test")} {
		_, err := validator.ValidToken(token)
		require.NoError(t, err)
		_, err = validator.ValidRefreshToken(token)
		require.ErrorIs(t, err, services.ErrTokenInvalid)
	}
	for _, token := range []string{refresh, signLegacy("")} {
		_, err := validator.ValidRefreshToken(token)
		require.NoError(t, err)
		_, err = validator.ValidToken(token)
		require.ErrorIs(t, err, services.ErrTokenInvalid)
	}
}
