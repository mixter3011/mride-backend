package services

import (
	"context"
	"errors"
	"time"

	"mride-backend/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	tokenUseAccess  = "access"
	tokenUseRefresh = "refresh"
)

var (
	ErrTokenInvalid = errors.New("invalid token")
	ErrTokenExpired = jwt.ErrTokenExpired
)

type JWTSvc struct {
	secret []byte
	db     *gorm.DB
}

type Claims struct {
	UserID    int    `json:"user_id"`
	Email     string `json:"email"`
	TokenUse  string `json:"token_use,omitempty"`
	SessionID string `json:"sid,omitempty"`
	jwt.RegisteredClaims
}

func NewJWTSvc(secret string, db *gorm.DB) *JWTSvc {
	return &JWTSvc{
		secret: []byte(secret),
		db:     db,
	}
}

func (j *JWTSvc) GenToken(userID int, email string) (string, error) {
	return j.genSessionAccess(userID, email, "", 24*time.Hour)
}

func (j *JWTSvc) GenRefreshToken(userID int) (string, error) {
	return j.genSessionRefresh(userID, "", time.Now().Add(7*24*time.Hour))
}

func (j *JWTSvc) genSessionAccess(userID int, email, sessionID string, lifetime time.Duration) (string, error) {
	now := time.Now()
	return j.signToken(&Claims{
		UserID: userID, Email: email, TokenUse: tokenUseAccess, SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(lifetime)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	})
}

func (j *JWTSvc) genSessionRefresh(userID int, sessionID string, expiry time.Time) (string, error) {
	return j.signToken(&Claims{
		UserID: userID, TokenUse: tokenUseRefresh, SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiry),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ID:        uuid.NewString(),
		},
	})
}

func (j *JWTSvc) signToken(claims *Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.secret)
}

func (j *JWTSvc) ValidToken(tokenStr string) (*Claims, error) {
	return j.validateToken(tokenStr, tokenUseAccess)
}

// ValidateAccess also checks revocation for access tokens with a session ID.
func (j *JWTSvc) ValidateAccess(ctx context.Context, token string) (*Claims, error) {
	claims, err := j.ValidToken(token)
	if err != nil || claims.SessionID == "" {
		return claims, err
	}
	err = j.db.WithContext(ctx).Select("id").
		Take(&models.AuthRefreshFamily{}, "id = ? AND user_id = ? AND revoked_at IS NULL",
			claims.SessionID, claims.UserID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTokenInvalid
	}
	if err != nil {
		return nil, err
	}
	return claims, nil
}

func (j *JWTSvc) ValidRefreshToken(tokenStr string) (*Claims, error) {
	return j.validateToken(tokenStr, tokenUseRefresh)
}

func (j *JWTSvc) validateToken(tokenStr, expectedUse string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(_ *jwt.Token) (interface{}, error) {
		return j.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	// The JWT parser checks the signature before evaluating the expiration.
	if err != nil && (!errors.Is(err, jwt.ErrTokenExpired) || errors.Is(err, jwt.ErrTokenNotValidYet)) {
		return nil, ErrTokenInvalid
	}
	use := claims.TokenUse
	if use == "" {
		// Existing access tokens carry an email, while existing refresh tokens do not.
		use = tokenUseRefresh
		if claims.Email != "" {
			use = tokenUseAccess
		}
	}
	if claims.UserID <= 0 || use != expectedUse {
		return nil, ErrTokenInvalid
	}
	if err != nil {
		return nil, ErrTokenExpired
	}
	return claims, nil
}
