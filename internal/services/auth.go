package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mride-backend/internal/models"
	"mride-backend/internal/utils"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrEmailAlreadyRegistered = errors.New("email already registered")
	ErrPhoneAlreadyRegistered = errors.New("phone number already registered")
)

func emailWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "users_normalized_email_uidx", "idx_users_email":
			return ErrEmailAlreadyRegistered
		case "idx_users_phone", "users_phone_key":
			return ErrPhoneAlreadyRegistered
		}
	}
	return err
}

type AuthSvc struct {
	db           *gorm.DB
	jwtSvc       *JWTSvc
	deviceLogout bool
}

func (a *AuthSvc) EnableDeviceLogout() {
	a.deviceLogout = true
}

func NewAuthSvc(db *gorm.DB, jwtSvc *JWTSvc) *AuthSvc {
	return &AuthSvc{
		db:     db,
		jwtSvc: jwtSvc,
	}
}

func (a *AuthSvc) SignUp(req models.SignUpReq) (*models.AuthResp, error) {
	if req.Password != req.ConfirmPassword {
		return nil, fmt.Errorf("passwords don't match")
	}

	var count int64
	if err := a.db.Model(&models.User{}).Where("lower(trim(email)) = lower(trim(?))", req.Email).Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrEmailAlreadyRegistered
	}

	var phone *string
	if supplied := strings.TrimSpace(req.Phone); supplied != "" {
		exists, err := a.PhoneExists(supplied)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrPhoneAlreadyRegistered
		}
		phone = &supplied
	}

	pwdHash, err := utils.HashPwd(req.Password)
	if err != nil {
		return nil, err
	}

	user := models.User{
		FullName:     req.FullName,
		Email:        req.Email,
		PasswordHash: pwdHash,
		Phone:        phone,
	}

	var response *models.AuthResp
	err = a.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return emailWriteError(err)
		}
		var err error
		response, err = a.issueSession(tx, user, req.RotateRefresh)
		return err
	})
	return response, err
}

func (a *AuthSvc) SignIn(req models.SignInReq) (*models.AuthResp, error) {
	var user models.User
	if err := a.db.Where("email = ? AND account_deleted_at IS NULL", req.Email).First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("invalid credentials")
		}
		return nil, err
	}

	if !utils.CheckPwd(req.Password, user.PasswordHash) {
		return nil, fmt.Errorf("invalid credentials")
	}

	var response *models.AuthResp
	err := a.db.Transaction(func(tx *gorm.DB) error {
		var lockedUser models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedUser, user.ID).Error; err != nil {
			return err
		}
		if lockedUser.PasswordHash != user.PasswordHash || lockedUser.Email != user.Email {
			return fmt.Errorf("invalid credentials")
		}
		var err error
		response, err = a.issueSession(tx, lockedUser, req.RotateRefresh)
		return err
	})
	return response, err
}

func (a *AuthSvc) RequireActiveAccount(ctx context.Context, userID uint) error {
	var user models.User
	return a.db.WithContext(ctx).Select("id").Where("account_deleted_at IS NULL").Take(&user, userID).Error
}

func (a *AuthSvc) GetUserByID(id int) (*models.User, error) {
	var user models.User
	if err := a.db.Where("id = ? AND account_deleted_at IS NULL", id).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (a *AuthSvc) GetUserProfile(id int) (*models.UserProfile, error) {
	var profile models.UserProfile
	if err := a.db.Model(&models.User{}).Select("*").Where("id = ? AND account_deleted_at IS NULL", id).Take(&profile).Error; err != nil {
		return nil, err
	}
	return &profile, nil
}

func (a *AuthSvc) UpdateProfile(userID int, req models.UpdateProfileReq) error {
	if req.Email != "" {
		var count int64
		if err := a.db.Model(&models.User{}).
			Where("lower(trim(email)) = lower(trim(?)) AND id != ?", req.Email, userID).
			Where("? <> (SELECT email FROM users WHERE id = ?)", req.Email, userID).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrEmailAlreadyRegistered
		}
	}

	updates := make(map[string]interface{})

	if req.FullName != "" {
		updates["full_name"] = req.FullName
	}

	if req.Email != "" {
		updates["email"] = req.Email
	}

	if len(updates) == 0 {
		return fmt.Errorf("no fields to update")
	}

	return emailWriteError(a.db.Model(&models.User{}).Where("id = ?", userID).Updates(updates).Error)
}

func (a *AuthSvc) UpdatePassword(userID int, currentPassword, newPassword string) error {
	var user models.User
	if err := a.db.Where("id = ?", userID).First(&user).Error; err != nil {
		return err
	}

	if !utils.CheckPwd(currentPassword, user.PasswordHash) {
		return fmt.Errorf("current password is incorrect")
	}

	newHash, err := utils.HashPwd(newPassword)
	if err != nil {
		return err
	}

	return a.db.Model(&models.User{}).Where("id = ?", userID).Update("password_hash", newHash).Error
}

func (a *AuthSvc) PhoneExists(phone string) (bool, error) {
	var count int64
	if err := a.db.Model(&models.User{}).Where("phone = ?", phone).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (a *AuthSvc) PhoneExistsForOtherUser(userID int, phone string) (bool, error) {
	var count int64
	err := a.db.Model(&models.User{}).Where("phone = ? AND id <> ?", phone, userID).Count(&count).Error
	return count > 0, err
}

func (a *AuthSvc) StorePendingPhoneUpdate(userID int, phone string) error {
	pendingUpdate := models.PendingPhoneUpdate{
		UserID:   uint(userID),
		NewPhone: phone,
	}

	return a.db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error; err != nil {
			return err
		}
		result := tx.Model(&models.PendingPhoneUpdate{}).Where("user_id = ?", userID).Update("new_phone", phone)
		if result.Error != nil || result.RowsAffected > 0 {
			return result.Error
		}
		return tx.Create(&pendingUpdate).Error
	})
}

func (a *AuthSvc) GetPendingPhoneUpdate(userID int) (string, error) {
	var pendingUpdate models.PendingPhoneUpdate
	if err := a.db.Where("user_id = ?", userID).First(&pendingUpdate).Error; err != nil {
		return "", err
	}
	return pendingUpdate.NewPhone, nil
}

func (a *AuthSvc) UpdatePhoneVerified(userID int, phone string) error {
	return a.db.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"phone":          phone,
		"phone_verified": true,
	}).Error
}

func (a *AuthSvc) ClearPendingPhoneUpdate(userID int) {
	a.db.Where("user_id = ?", userID).Delete(&models.PendingPhoneUpdate{})
}

func (a *AuthSvc) UpdateLocation(userID int, latitude, longitude float64) error {
	return a.db.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"latitude":  latitude,
		"longitude": longitude,
	}).Error
}

func (a *AuthSvc) UpdatePhone(userID int, phone string) error {
	return a.db.Model(&models.User{}).Where("id = ? AND (phone IS NULL OR phone <> ?)", userID, phone).
		Updates(map[string]interface{}{"phone": phone, "phone_verified": false}).Error
}

func (a *AuthSvc) VerifyCurrentPhone(userID int, phone string) error {
	result := a.db.Model(&models.User{}).Where("id = ? AND phone = ?", userID, phone).Update("phone_verified", true)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (a *AuthSvc) VerifyPhone(userID int) error {
	return a.db.Model(&models.User{}).Where("id = ?", userID).Update("phone_verified", true).Error
}

func (a *AuthSvc) GetDB() *gorm.DB {
	return a.db
}
