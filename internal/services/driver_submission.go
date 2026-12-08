package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"mride-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidDriverSubmission     = errors.New("provide one to three distinct document uploads and the applicable vehicle details")
	ErrDriverUploadNotFound        = errors.New("one or more document uploads were not found or are no longer available")
	ErrDriverVehicleNotFound       = errors.New("vehicle not found")
	ErrInvalidDriverDocumentObject = errors.New("an uploaded file is missing or does not match the authorized type and size")
)

type DriverDocumentStore interface {
	ReadDriverDocumentUpload(ctx context.Context, key string, max int64) ([]byte, string, error)
	SaveDriverDocument(ctx context.Context, key, contentType string, body []byte) error
	DeleteDriverDocument(ctx context.Context, key string) error
}

type DriverSubmissionInput struct {
	Documents []DriverSubmissionDocument `json:"documents"`
	VehicleID *uint                      `json:"vehicle_id"`
	Vehicle   *DriverSubmissionVehicle   `json:"vehicle"`
}

type DriverSubmissionDocument struct {
	UploadID string `json:"upload_id"`
	Number   string `json:"number"`
}

type DriverSubmissionVehicle struct {
	RegistrationPlate string `json:"registration_plate"`
	Model             string `json:"model"`
}

type DriverSubmissionResult struct {
	SubmissionID string `json:"submission_id"`
	Status       string `json:"status"`
	VehicleID    *uint  `json:"vehicle_id,omitempty"`
}

type DriverSubmissions struct {
	db      *gorm.DB
	objects DriverDocumentStore
	numbers *DriverDocumentNumbers
}

func NewDriverSubmissions(db *gorm.DB, objects DriverDocumentStore, numbers *DriverDocumentNumbers) *DriverSubmissions {
	return &DriverSubmissions{db: db, objects: objects, numbers: numbers}
}

func (s *DriverSubmissions) Submit(ctx context.Context, userID int, input DriverSubmissionInput) (DriverSubmissionResult, error) {
	ids, numbers, err := submissionDocuments(input.Documents)
	if err != nil {
		return DriverSubmissionResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	result := DriverSubmissionResult{SubmissionID: uuid.NewString(), Status: "submitted", VehicleID: input.VehicleID}
	var attemptedCopies []string
	readyToCommit := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var intents []models.UploadIntent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND id IN ? AND consumed_at IS NULL", userID, ids).
			Order("id").Find(&intents).Error; err != nil {
			return err
		}
		if len(intents) != len(ids) {
			return ErrDriverUploadNotFound
		}
		now := tx.NowFunc().UTC()
		kinds := make(map[string]bool, len(intents))
		needsVehicle := false
		for _, intent := range intents {
			kind, ok := strings.CutPrefix(intent.Kind, driverDocumentIntentPrefix)
			if !ok || !validDriverDocumentKind(kind) || !now.Before(intent.ExpiresAt) ||
				intent.ObjectKey != driverDocumentUploadKey(userID, intent.ID) ||
				!validDriverDocumentMedia(intent.ContentType) || intent.SizeBytes < 1 || intent.SizeBytes > maxDriverDocumentBytes {
				return ErrDriverUploadNotFound
			}
			if kinds[kind] {
				return ErrInvalidDriverSubmission
			}
			kinds[kind] = true
			needsVehicle = needsVehicle || kind != "driving_licence"
		}
		if err := validateSubmissionVehicle(input, needsVehicle); err != nil {
			return err
		}
		if input.VehicleID != nil {
			var owned int64
			if err := tx.Table("vehicles").Where("id = ? AND driver_user_id = ?", *input.VehicleID, userID).Count(&owned).Error; err != nil {
				return err
			}
			if owned != 1 {
				return ErrDriverVehicleNotFound
			}
		}

		if err := tx.Table("driver_profiles").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, DoNothing: true}).
			Create(map[string]any{"user_id": userID, "status": "not_started", "created_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if input.Vehicle != nil {
			vehicle := struct {
				ID                uint `gorm:"primaryKey"`
				DriverUserID      int
				RegistrationPlate string
				Model             string
				CreatedAt         time.Time
				UpdatedAt         time.Time
			}{DriverUserID: userID, RegistrationPlate: strings.TrimSpace(input.Vehicle.RegistrationPlate),
				Model: strings.TrimSpace(input.Vehicle.Model), CreatedAt: now, UpdatedAt: now}
			if err := tx.Table("vehicles").Create(&vehicle).Error; err != nil {
				return err
			}
			result.VehicleID = &vehicle.ID
		}

		for _, intent := range intents {
			data, mediaType, err := s.objects.ReadDriverDocumentUpload(ctx, intent.ObjectKey, intent.SizeBytes)
			if err != nil {
				return err
			}
			if int64(len(data)) != intent.SizeBytes || mediaType != intent.ContentType || http.DetectContentType(data) != mediaType {
				return ErrInvalidDriverDocumentObject
			}

			// Only the staging key is writable through the signed form. A unique
			// destination also isolates retries from partial or timed-out writes.
			key := fmt.Sprintf("driver-documents/%d/%s/%s", userID, result.SubmissionID, intent.ID)
			attemptedCopies = append(attemptedCopies, key)
			if err := s.objects.SaveDriverDocument(ctx, key, mediaType, data); err != nil {
				return err
			}
			kind := strings.TrimPrefix(intent.Kind, driverDocumentIntentPrefix)
			doc := driverDocument{DriverUserID: userID, Kind: kind, ObjectKey: key, CreatedAt: now}
			if kind != "driving_licence" {
				doc.VehicleID = result.VehicleID
			}
			if err := s.numbers.store(tx, doc, numbers[intent.ID]); err != nil {
				return err
			}
		}
		if err := tx.Model(&models.UploadIntent{}).Where("user_id = ? AND id IN ?", userID, ids).
			Update("consumed_at", now).Error; err != nil {
			return err
		}
		if err := tx.Create(&driverSubmissionAudit{ID: result.SubmissionID, DriverUserID: userID,
			DocumentCount: len(intents), CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Table("driver_profiles").Where("user_id = ?", userID).
			Updates(map[string]any{"status": result.Status, "updated_at": now}).Error; err != nil {
			return err
		}
		readyToCommit = true
		return nil
	})
	if err != nil {
		// A commit error can be ambiguous. Preserve copies when the transaction
		// may have committed, so an accepted document never points to a removed file.
		if !readyToCommit && len(attemptedCopies) > 0 {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			for _, key := range attemptedCopies {
				_ = s.objects.DeleteDriverDocument(cleanup, key)
			}
		}
		return DriverSubmissionResult{}, err
	}
	return result, nil
}

func submissionDocuments(documents []DriverSubmissionDocument) ([]string, map[string]string, error) {
	if len(documents) < 1 || len(documents) > 3 {
		return nil, nil, ErrInvalidDriverSubmission
	}
	ids := make([]string, 0, len(documents))
	numbers := make(map[string]string, len(documents))
	for _, doc := range documents {
		id, err := uuid.Parse(doc.UploadID)
		number := strings.TrimSpace(doc.Number)
		if err != nil || id == uuid.Nil || !validSubmissionText(number, 128) || numbers[id.String()] != "" {
			return nil, nil, ErrInvalidDriverSubmission
		}
		ids = append(ids, id.String())
		numbers[id.String()] = number
	}
	return ids, numbers, nil
}

func validateSubmissionVehicle(input DriverSubmissionInput, required bool) error {
	hasID, hasNew := input.VehicleID != nil, input.Vehicle != nil
	if (hasID || hasNew) != required || (hasID && hasNew) {
		return ErrInvalidDriverSubmission
	}
	if hasID && (*input.VehicleID == 0 || uint64(*input.VehicleID) > (1<<63)-1) {
		return ErrInvalidDriverSubmission
	}
	if hasNew && (!validSubmissionText(strings.TrimSpace(input.Vehicle.RegistrationPlate), 32) ||
		!validSubmissionText(strings.TrimSpace(input.Vehicle.Model), 100)) {
		return ErrInvalidDriverSubmission
	}
	return nil
}

func validSubmissionText(value string, maxBytes int) bool {
	return value != "" && len(value) <= maxBytes && strings.IndexFunc(value, unicode.IsControl) == -1
}
