package services

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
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
	UserID   int    `json:"user_id"`
	Email    string `json:"email"`
	TokenUse string `json:"token_use,omitempty"`
	jwt.RegisteredClaims
}

func NewJWTSvc(secret string, db *gorm.DB) *JWTSvc {
	return &JWTSvc{
		secret: []byte(secret),
		db:     db,
	}
}

func (j *JWTSvc) GenToken(userID int, email string) (string, error) {
	return j.signToken(userID, email, tokenUseAccess, 24*time.Hour)
}

func (j *JWTSvc) GenRefreshToken(userID int) (string, error) {
	return j.signToken(userID, "", tokenUseRefresh, 7*24*time.Hour)
}

func (j *JWTSvc) signToken(userID int, email, tokenUse string, lifetime time.Duration) (string, error) {
	now := time.Now()
	claims := &Claims{
		UserID:   userID,
		Email:    email,
		TokenUse: tokenUse,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(lifetime)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.secret)
}

func (j *JWTSvc) ValidToken(tokenStr string) (*Claims, error) {
	return j.validateToken(tokenStr, tokenUseAccess)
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
