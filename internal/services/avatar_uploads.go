package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"mride-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxAvatarBytes     = 2 * 1024 * 1024
	avatarUpload       = "avatar"
	uploadTTL          = 5 * time.Minute
	avatarUploadWindow = 15 * time.Minute
)

var (
	ErrInvalidAvatarUpload     = errors.New("provide a JPEG, PNG, or WebP image of 1 to 2097152 bytes")
	ErrUploadNeedsVerification = errors.New("verify your institute email before uploading")
	ErrUploadRateLimited       = errors.New("avatar upload limit reached")
)

type UploadSigner interface {
	SignUpload(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, map[string]string, error)
}

type UploadAuthorization struct {
	UploadID  string            `json:"upload_id"`
	URL       string            `json:"url"`
	Fields    map[string]string `json:"fields"`
	ExpiresAt time.Time         `json:"expires_at"`
}

type AvatarUploads struct {
	db     *gorm.DB
	signer UploadSigner
}

func NewAvatarUploads(db *gorm.DB, signer UploadSigner) *AvatarUploads {
	return &AvatarUploads{db: db, signer: signer}
}

func (a *AvatarUploads) Authorize(ctx context.Context, userID int, contentType string, size int64) (UploadAuthorization, error) {
	if size < 1 || size > maxAvatarBytes || !validAvatarType(contentType) {
		return UploadAuthorization{}, ErrInvalidAvatarUpload
	}
	var authorization UploadAuthorization
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "email").First(&user, userID).Error; err != nil {
			return err
		}
		var verified int64
		if err := tx.Model(&models.AccountEmailVerification{}).
			Where("user_id = ? AND email = lower(trim(?))", userID, user.Email).Count(&verified).Error; err != nil {
			return err
		}
		if verified == 0 {
			return ErrUploadNeedsVerification
		}
		now := a.db.NowFunc().UTC()
		var issued int64
		if err := tx.Model(&models.UploadIntent{}).
			Where("user_id = ? AND kind = ? AND created_at > ?", userID, avatarUpload, now.Add(-avatarUploadWindow)).Count(&issued).Error; err != nil {
			return err
		}
		if issued >= 5 {
			return ErrUploadRateLimited
		}
		intent := models.UploadIntent{
			ID: uuid.NewString(), UserID: userID, Kind: avatarUpload, ContentType: contentType, SizeBytes: size,
			CreatedAt: now, ExpiresAt: now.Add(uploadTTL),
		}
		intent.ObjectKey = fmt.Sprintf("avatar-uploads/%d/%s", userID, intent.ID)
		url, fields, err := a.signer.SignUpload(ctx, intent.ObjectKey, contentType, size, uploadTTL)
		if err != nil {
			return err
		}
		if err := tx.Create(&intent).Error; err != nil {
			return err
		}
		authorization = UploadAuthorization{UploadID: intent.ID, URL: url, Fields: fields, ExpiresAt: intent.ExpiresAt}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return UploadAuthorization{}, err
	}
	return authorization, nil
}

func validAvatarType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}
