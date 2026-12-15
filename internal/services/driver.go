package services

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mride-backend/internal/verification"

	"gorm.io/gorm"
)

type DriverSvc struct {
	db *gorm.DB
}

func NewDriverSvc(db *gorm.DB) *DriverSvc {
	return &DriverSvc{db: db}
}

func (s *DriverSvc) Status(ctx context.Context, userID int) (string, error) {
	var status string
	err := s.db.WithContext(ctx).Table("driver_profiles").Select("status").
		Where("user_id = ?", userID).Row().Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "not_started", nil
	}
	return status, err
}

type DriverDocumentStatus struct {
	Kind                string     `json:"kind"`
	Status              string     `json:"status"`
	MaskedNumber        *string    `json:"masked_number"`
	ExpiryDate          *string    `json:"expiry_date"`
	RejectionReasonCode *string    `json:"rejection_reason_code"`
	SubmittedAt         *time.Time `json:"submitted_at"`
}

type DriverDocumentsStatus struct {
	Documents     [3]DriverDocumentStatus `json:"documents"`
	Required      bool                    `json:"required"`
	Verified      bool                    `json:"verified"`
	CanOfferRides bool                    `json:"can_offer_rides"`
}

func (s *DriverSvc) Documents(ctx context.Context, userID int, required bool, numbers *DriverDocumentNumbers) (DriverDocumentsStatus, error) {
	result := DriverDocumentsStatus{Required: required}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []struct {
			Kind             verification.DocumentKind
			ObjectKey        string
			NumberCiphertext []byte
			SubmittedAt      time.Time
			Decision         string
			ReasonCode       *string
			Reviewed         bool
			ApprovedExpiry   *time.Time
			ReviewExpiry     *time.Time
		}
		err := tx.Table("driver_documents d").
			Select("d.kind, d.object_key, d.number_ciphertext, d.created_at AS submitted_at, a.decision, a.reason_code, "+
				"r.reviewed_at IS NOT NULL AS reviewed, a.expires_on AS approved_expiry, r.expires_on AS review_expiry").
			Joins("LEFT JOIN driver_document_decisions a ON a.document_id = d.id").
			Joins("LEFT JOIN driver_document_reviews r ON r.document_id = d.id").
			Where("d.driver_user_id = ?", userID).
			Where(`NOT EXISTS (SELECT 1 FROM driver_documents newer
				WHERE newer.driver_user_id = d.driver_user_id AND newer.kind = d.kind AND newer.id > d.id)`).
			Find(&rows).Error
		if err != nil {
			return err
		}
		today := driverReviewDay(tx.NowFunc()).Format(time.DateOnly)
		for i, kind := range []verification.DocumentKind{verification.DrivingLicence, verification.Registration, verification.Insurance} {
			entry := DriverDocumentStatus{Kind: [...]string{"dl", "rc", "insurance"}[i], Status: "not_submitted"}
			for _, row := range rows {
				if row.Kind != kind {
					continue
				}
				at := row.SubmittedAt.UTC()
				entry.SubmittedAt = &at
				if row.ReviewExpiry != nil {
					expiry := row.ReviewExpiry.Format(time.DateOnly)
					entry.ExpiryDate = &expiry
				}
				switch {
				case row.Decision == "rejected":
					entry.Status = "rejected"
					code := "manual_rejection"
					entry.RejectionReasonCode = &code
					if row.ReasonCode != nil {
						entry.RejectionReasonCode = row.ReasonCode
					}
				case row.Decision == "approved" && row.ApprovedExpiry != nil:
					expiry := row.ApprovedExpiry.Format(time.DateOnly)
					entry.ExpiryDate = &expiry
					entry.Status = "approved"
					if expiry < today {
						entry.Status = "expired"
					}
				case row.Reviewed:
					entry.Status = "needs_review"
				default:
					entry.Status = "processing"
				}
				entry.MaskedNumber = maskedDriverNumber(numbers, row.NumberCiphertext, row.ObjectKey)
				break
			}
			result.Documents[i] = entry
		}
		licence, vehicles, err := currentDriverApprovals(tx, uint(userID))
		if err != nil {
			return err
		}
		for _, vehicle := range vehicles {
			if vehicle.complete(licence) {
				result.Verified = true
				break
			}
		}
		result.CanOfferRides = !required || result.Verified
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return result, err
}

func maskedDriverNumber(numbers *DriverDocumentNumbers, ciphertext []byte, objectKey string) *string {
	if numbers == nil {
		return nil
	}
	number, err := numbers.open(ciphertext, objectKey)
	characters := []rune(number)
	if err != nil || len(characters) <= 4 {
		return nil
	}
	masked := "****" + string(characters[len(characters)-4:])
	return &masked
}
