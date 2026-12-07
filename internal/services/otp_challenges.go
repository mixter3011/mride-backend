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
	OTPEmail       = "email"
	OTPPhone       = "phone"
	OTPPhoneChange = "phone_change"
	otpLifetime    = 10 * time.Minute
	otpResendDelay = time.Minute
	otpMaxAttempts = 5
)

var (
	ErrOTPRateLimited = errors.New("please wait before requesting another OTP")
	errInvalidOTP     = errors.New("invalid OTP")
	errExpiredOTP     = errors.New("OTP expired")
)

func (o *OTPSvc) SaveChallenge(userID int, purpose, destination, code string) error {
	if len(code) != 6 || len(o.challengeKey) == 0 {
		return errInvalidOTP
	}
	return o.withOTPAccount(userID, func(tx *gorm.DB) error {
		now := o.now().UTC()
		var recent []models.OTPChallenge
		if err := tx.Select("created_at").Where("user_id = ? AND purpose = ? AND created_at > ?", userID, purpose, now.Add(-otpLifetime)).
			Order("created_at DESC").Limit(otpMaxAttempts).Find(&recent).Error; err != nil {
			return err
		}
		if len(recent) >= otpMaxAttempts || (len(recent) > 0 && now.Before(recent[0].CreatedAt.Add(otpResendDelay))) {
			return ErrOTPRateLimited
		}
		scope := o.otpDigest(userID, purpose, destination, "")
		return tx.Create(&models.OTPChallenge{
			UserID: userID, Purpose: purpose, DestinationDigest: scope,
			CodeDigest: o.otpDigest(userID, purpose, destination, code),
			CreatedAt:  now, ExpiresAt: now.Add(otpLifetime),
		}).Error
	})
}

func (o *OTPSvc) VerifyChallenge(userID int, purpose, destination, code string) error {
	outcome := errInvalidOTP
	err := o.withOTPAccount(userID, func(tx *gorm.DB) error {
		var challenge models.OTPChallenge
		err := tx.Where("user_id = ? AND purpose = ?", userID, purpose).
			Order("created_at DESC, id DESC").Take(&challenge).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if challenge.UsedAt != nil || challenge.Attempts >= otpMaxAttempts ||
			!hmac.Equal(challenge.DestinationDigest, o.otpDigest(userID, purpose, destination, "")) {
			return nil
		}
		now := o.now().UTC()
		if !now.Before(challenge.ExpiresAt) {
			outcome = errExpiredOTP
			return nil
		}
		row := tx.Model(&challenge)
		if !hmac.Equal(challenge.CodeDigest, o.otpDigest(userID, purpose, destination, code)) {
			return row.Update("attempts", challenge.Attempts+1).Error
		}
		outcome = nil
		return row.Update("used_at", now).Error
	})
	if err != nil {
		return err
	}
	return outcome
}

func (o *OTPSvc) withOTPAccount(userID int, apply func(*gorm.DB) error) error {
	return o.db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error; err != nil {
			return err
		}
		return apply(tx)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

func (o *OTPSvc) otpDigest(userID int, purpose, destination, code string) []byte {
	if purpose == OTPEmail {
		destination = strings.ToLower(destination)
	}
	digest := hmac.New(sha256.New, o.challengeKey)
	fmt.Fprintf(digest, "mride:otp:v1\x00%d\x00%s\x00%s\x00%s", userID, purpose, destination, code)
	return digest.Sum(nil)
}
