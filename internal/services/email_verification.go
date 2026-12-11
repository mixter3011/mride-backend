package services

import (
	"context"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/utils"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func storeEmailVerification(tx *gorm.DB, userID int, email string, now time.Time) error {
	return tx.Model(&models.AccountEmailVerification{}).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "email"}},
		DoUpdates: clause.AssignmentColumns([]string{"last_verified_at"}),
	}).Create(map[string]interface{}{
		"user_id": userID, "email": gorm.Expr("lower(trim(?))", email), "last_verified_at": now,
	}).Error
}

// HasRecentEmailVerification checks the current account email. A zero cutoff
// accepts a verification of any age.
func (a *AuthSvc) HasRecentEmailVerification(ctx context.Context, userID int, cutoff time.Time) (bool, error) {
	return hasEmailVerification(a.db.WithContext(ctx), userID, cutoff)
}

func hasEmailVerification(db *gorm.DB, userID int, cutoff time.Time) (bool, error) {
	query := db.Model(&models.AccountEmailVerification{}).
		Joins("JOIN users ON users.id = account_email_verifications.user_id").
		Where("users.id = ? AND account_email_verifications.email = lower(trim(users.email))", userID)
	if !cutoff.IsZero() {
		query = query.Where("last_verified_at > ?", cutoff)
	}
	var count int64
	err := query.Count(&count).Error
	return count > 0, err
}

func (a *AuthSvc) FindUserByEmail(email string) (models.User, error) {
	var user models.User
	err := a.db.Select("id", "email").Where("email = ? AND account_deleted_at IS NULL", email).Take(&user).Error
	return user, err
}

func (o *OTPSvc) ResetPassword(userID int, email, code, password string) error {
	hash, err := utils.HashPwd(password)
	if err != nil {
		return err
	}
	return o.verifyChallenge(userID, OTPPasswordReset, email, code, func(tx *gorm.DB, now time.Time) error {
		result := tx.Model(&models.User{}).Where("id = ? AND email = ?", userID, email).
			Update("password_hash", hash)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrOTPInvalid
		}
		if err := tx.Model(&models.AuthRefreshFamily{}).Where("user_id = ? AND revoked_at IS NULL", userID).
			Update("revoked_at", now).Error; err != nil {
			return err
		}
		if err := clearLegacyRefresh(tx, uint(userID)); err != nil {
			return err
		}
		return storeEmailVerification(tx, userID, email, now)
	})
}
