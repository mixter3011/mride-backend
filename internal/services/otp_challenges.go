package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	OTPEmail         = "email"
	OTPPhone         = "phone"
	OTPPhoneChange   = "phone_change"
	OTPPasswordReset = "password_reset"
	otpLifetime      = 10 * time.Minute
	otpResendDelay   = time.Minute
	otpMaxAttempts   = 5
)

var (
	ErrOTPRateLimited = errors.New("please wait before requesting another OTP")
	ErrOTPInvalid     = errors.New("invalid OTP")
	ErrOTPExpired     = errors.New("OTP expired")
	ErrOTPLocked      = errors.New("OTP locked")
)

type OTPResendError struct {
	RetryAfter time.Duration
}

func (e *OTPResendError) Error() string { return ErrOTPRateLimited.Error() }
func (e *OTPResendError) Unwrap() error { return ErrOTPRateLimited }

func (o *OTPSvc) SaveChallenge(userID int, purpose, destination, code string) error {
	if len(code) != 6 || len(o.challengeKey) == 0 {
		return ErrOTPInvalid
	}
	return o.withOTPAccount(userID, func(tx *gorm.DB) error {
		now := o.now().UTC()
		var recent []models.OTPChallenge
		channel, recovery := challengeScope(purpose)
		if err := tx.Select("created_at").Where("user_id = ? AND purpose = ? AND is_recovery = ? AND created_at > ?", userID, channel, recovery, now.Add(-otpLifetime)).
			Order("created_at DESC").Limit(otpMaxAttempts).Find(&recent).Error; err != nil {
			return err
		}
		var wait time.Duration
		if len(recent) > 0 {
			wait = recent[0].CreatedAt.Add(otpResendDelay).Sub(now)
		}
		if len(recent) >= otpMaxAttempts {
			wait = max(wait, recent[otpMaxAttempts-1].CreatedAt.Add(otpLifetime).Sub(now))
		}
		if wait > 0 {
			return &OTPResendError{RetryAfter: wait}
		}
		scope := o.otpDigest(userID, purpose, destination, "")
		return tx.Create(&models.OTPChallenge{
			UserID: userID, Purpose: channel, IsRecovery: recovery, DestinationDigest: scope,
			CodeDigest: o.otpDigest(userID, purpose, destination, code),
			CreatedAt:  now, ExpiresAt: now.Add(otpLifetime),
		}).Error
	})
}

func (o *OTPSvc) VerifyChallenge(userID int, purpose, destination, code string) error {
	return o.verifyChallenge(userID, purpose, destination, code, nil)
}

func (o *OTPSvc) verifyChallenge(userID int, purpose, destination, code string, apply func(*gorm.DB, time.Time) error) error {
	outcome := ErrOTPInvalid
	err := o.withOTPAccount(userID, func(tx *gorm.DB) error {
		var challenge models.OTPChallenge
		channel, recovery := challengeScope(purpose)
		err := tx.Where("user_id = ? AND purpose = ? AND is_recovery = ?", userID, channel, recovery).
			Order("created_at DESC, id DESC").Take(&challenge).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if challenge.UsedAt != nil ||
			!hmac.Equal(challenge.DestinationDigest, o.otpDigest(userID, purpose, destination, "")) {
			return nil
		}
		if challenge.Attempts >= otpMaxAttempts {
			if channel == OTPEmail {
				outcome = ErrOTPLocked
			}
			return nil
		}
		now := o.now().UTC()
		if !now.Before(challenge.ExpiresAt) {
			outcome = ErrOTPExpired
			return nil
		}
		row := tx.Model(&challenge)
		if !hmac.Equal(challenge.CodeDigest, o.otpDigest(userID, purpose, destination, code)) {
			return row.Update("attempts", challenge.Attempts+1).Error
		}
		if purpose == OTPEmail {
			if err := storeEmailVerification(tx, userID, destination, now); err != nil {
				return err
			}
		}
		if apply != nil {
			if err := apply(tx, now); err != nil {
				return err
			}
		}
		outcome = nil
		return row.Update("used_at", now).Error
	})
	if err != nil {
		return err
	}
	return outcome
}

func challengeScope(purpose string) (string, bool) {
	if purpose == OTPPasswordReset {
		return OTPEmail, true
	}
	return purpose, false
}

func (o *OTPSvc) withOTPAccount(userID int, apply func(*gorm.DB) error) error {
	return o.db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("account_deleted_at IS NULL").First(&user, userID).Error; err != nil {
			return err
		}
		return apply(tx)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

func (o *OTPSvc) otpDigest(userID int, purpose, destination, code string) []byte {
	if purpose == OTPEmail || purpose == OTPPasswordReset {
		destination = strings.ToLower(destination)
	}
	digest := hmac.New(sha256.New, o.challengeKey)
	fmt.Fprintf(digest, "mride:otp:v1\x00%d\x00%s\x00%s\x00%s", userID, purpose, destination, code)
	return digest.Sum(nil)
}
