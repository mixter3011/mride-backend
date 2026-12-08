package services

import (
	"context"
	"errors"
	"fmt"

	"mride-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxDriverDocumentBytes = 10 * 1024 * 1024
const driverDocumentIntentPrefix = "driver_document/"

var ErrInvalidDriverDocumentUpload = errors.New("provide a document kind and a JPEG, PNG, or PDF of 1 to 10485760 bytes")

type DriverDocumentUploads struct {
	db     *gorm.DB
	signer UploadSigner
}

func NewDriverDocumentUploads(db *gorm.DB, signer UploadSigner) *DriverDocumentUploads {
	return &DriverDocumentUploads{db: db, signer: signer}
}

func (s *DriverDocumentUploads) Authorize(ctx context.Context, userID int, kind, contentType string, size int64) (UploadAuthorization, error) {
	if !validDriverDocumentKind(kind) || !validDriverDocumentMedia(contentType) || size < 1 || size > maxDriverDocumentBytes {
		return UploadAuthorization{}, ErrInvalidDriverDocumentUpload
	}
	now := s.db.NowFunc().UTC()
	id := uuid.NewString()
	intent := models.UploadIntent{
		ID: id, UserID: userID, Kind: driverDocumentIntentPrefix + kind,
		ObjectKey:   driverDocumentUploadKey(userID, id),
		ContentType: contentType, SizeBytes: size, CreatedAt: now, ExpiresAt: now.Add(uploadTTL),
	}
	url, fields, err := s.signer.SignUpload(ctx, intent.ObjectKey, contentType, size, uploadTTL)
	if err != nil {
		return UploadAuthorization{}, err
	}
	if err := s.db.WithContext(ctx).Create(&intent).Error; err != nil {
		return UploadAuthorization{}, err
	}
	return UploadAuthorization{UploadID: id, URL: url, Fields: fields, ExpiresAt: intent.ExpiresAt}, nil
}

func validDriverDocumentKind(kind string) bool {
	switch kind {
	case "driving_licence", "registration", "insurance":
		return true
	default:
		return false
	}
}

func validDriverDocumentMedia(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "application/pdf":
		return true
	default:
		return false
	}
}

func driverDocumentUploadKey(userID int, id string) string {
	return fmt.Sprintf("driver-document-uploads/%d/%s", userID, id)
}
