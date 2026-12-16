package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mride-backend/internal/verification"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrDriverAdminTarget       = errors.New("driver review target not found")
	ErrDriverAdminStale        = errors.New("a newer document has superseded this submission")
	ErrDriverAdminExpiry       = errors.New("provide a valid expiry date in YYYY-MM-DD on or after today in India")
	ErrDriverAvatarUnavailable = errors.New("avatar storage is unavailable")
	ErrDriverAdminReason       = errors.New("reason_code is invalid for this decision")
)

const latestDriverDocument = `NOT EXISTS (
	SELECT 1 FROM driver_documents newer
	WHERE newer.driver_user_id = d.driver_user_id AND newer.kind = d.kind
	AND (newer.vehicle_id = d.vehicle_id OR (newer.vehicle_id IS NULL AND d.vehicle_id IS NULL))
	AND newer.id > d.id
)`

type driverDocumentDecision struct {
	DocumentID uint `gorm:"primaryKey"`
	Decision   string
	ExpiresOn  *time.Time
	DecidedAt  time.Time
	ReasonCode *string
}

type driverAdminAction struct {
	ID           uint
	ActorUserID  int
	TargetUserID int
	DocumentID   *uint
	Action       string
	ExpiresOn    *time.Time
	CreatedAt    time.Time
	ReasonCode   *string
}

type DriverAdminDocument struct {
	ID           uint       `json:"id"`
	DriverUserID int        `json:"driver_user_id"`
	VehicleID    *uint      `json:"vehicle_id,omitempty"`
	Kind         string     `json:"kind"`
	SubmittedAt  time.Time  `json:"submitted_at"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	OCRExpiry    string     `json:"ocr_expires_on,omitempty"`
	Expiry       string     `json:"expires_on,omitempty"`
	Decision     string     `json:"decision,omitempty"`
	ReasonCode   *string    `json:"reason_code,omitempty"`
	Findings     []string   `json:"findings" gorm:"-"`
	RawFindings  string     `json:"-"`
}

type DriverAdmin struct {
	db        *gorm.DB
	avatars   *AvatarPublisher
	documents *S3Uploads
}

func NewDriverAdmin(db *gorm.DB, avatars *AvatarPublisher, documents *S3Uploads) *DriverAdmin {
	return &DriverAdmin{db: db, avatars: avatars, documents: documents}
}

func (s *DriverAdmin) List(ctx context.Context, before uint, needsReview bool) ([]DriverAdminDocument, error) {
	query := s.db.WithContext(ctx).Table("driver_documents d").
		Select("d.id, d.driver_user_id, d.vehicle_id, d.kind, d.created_at AS submitted_at, r.reviewed_at, " +
			"CAST(r.expires_on AS text) AS ocr_expiry, CAST(a.expires_on AS text) AS expiry, a.decision, a.reason_code, " +
			"COALESCE(r.findings, '[]') AS raw_findings").
		Joins("LEFT JOIN driver_document_reviews r ON r.document_id = d.id").
		Joins("LEFT JOIN driver_document_decisions a ON a.document_id = d.id").
		Where(latestDriverDocument).Order("d.id DESC").Limit(50)
	if before != 0 {
		query = query.Where("d.id < ?", before)
	}
	if needsReview {
		query = query.Where("r.reviewed_at IS NOT NULL AND a.document_id IS NULL")
	}
	documents := make([]DriverAdminDocument, 0)
	if err := query.Find(&documents).Error; err != nil {
		return nil, err
	}
	for i := range documents {
		doc := &documents[i]
		doc.SubmittedAt = doc.SubmittedAt.UTC()
		if doc.ReviewedAt != nil {
			stamp := doc.ReviewedAt.UTC()
			doc.ReviewedAt = &stamp
		}
		if err := json.Unmarshal([]byte(doc.RawFindings), &doc.Findings); err != nil {
			return nil, err
		}
	}
	return documents, nil
}

type DriverReviewDownload struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *DriverAdmin) ReviewDownload(ctx context.Context, documentID uint) (DriverReviewDownload, error) {
	if s.documents == nil {
		return DriverReviewDownload{}, errors.New("driver review storage is unavailable")
	}
	var document driverDocument
	if err := s.db.WithContext(ctx).Table("driver_documents d").Select("d.object_key").Where("d.id = ?", documentID).
		Where(latestDriverDocument).
		Where("EXISTS (SELECT 1 FROM driver_document_reviews r WHERE r.document_id = d.id AND r.reviewed_at IS NOT NULL)").
		Where("NOT EXISTS (SELECT 1 FROM driver_document_decisions a WHERE a.document_id = d.id)").
		Take(&document).Error; err != nil {
		return DriverReviewDownload{}, driverAdminLookupError(err)
	}
	if !strings.HasPrefix(document.ObjectKey, "driver-documents/") {
		return DriverReviewDownload{}, ErrDriverAdminTarget
	}
	const ttl = 2 * time.Minute
	expires := time.Now().UTC().Add(ttl)
	link, err := s.documents.SignDriverReviewDownload(ctx, document.ObjectKey, ttl)
	if err != nil {
		return DriverReviewDownload{}, err
	}
	return DriverReviewDownload{URL: link, ExpiresAt: expires}, nil
}

// Decide serializes decisions for one driver and records the actor and outcome
// in the same transaction as the decision and profile status.
func (s *DriverAdmin) Decide(ctx context.Context, actor int, documentID uint, approve bool, expiry, reason string) error {
	if !validDriverAdminReason(approve, reason) {
		return ErrDriverAdminReason
	}
	var reasonCode *string
	if reason != "" {
		reasonCode = &reason
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var document driverDocument
		if err := tx.Select("id", "driver_user_id").Take(&document, documentID).Error; err != nil {
			return driverAdminLookupError(err)
		}
		if err := lockDriverProfile(tx, document.DriverUserID); err != nil {
			return err
		}
		var latest int64
		if err := tx.Table("driver_documents d").Where("d.id = ?", documentID).
			Where(latestDriverDocument).Count(&latest).Error; err != nil {
			return err
		}
		if latest == 0 {
			return ErrDriverAdminStale
		}

		now := tx.NowFunc().UTC()
		row := driverDocumentDecision{DocumentID: documentID, Decision: "rejected", DecidedAt: now, ReasonCode: reasonCode}
		if approve {
			date, err := approvedDriverExpiry(tx, documentID, expiry, driverReviewDay(now))
			if err != nil {
				return err
			}
			row.Decision, row.ExpiresOn = "approved", date
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "document_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"decision", "expires_on", "decided_at", "reason_code"})}).Create(&row).Error; err != nil {
			return err
		}
		status, err := driverDecisionStatus(tx, document.DriverUserID, driverReviewDay(now))
		if err != nil {
			return err
		}
		if err := tx.Table("driver_profiles").Where("user_id = ?", document.DriverUserID).
			Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Create(&driverAdminAction{ActorUserID: actor, TargetUserID: document.DriverUserID,
			DocumentID: &documentID, Action: "document_" + row.Decision, ExpiresOn: row.ExpiresOn, CreatedAt: now, ReasonCode: row.ReasonCode}).Error
	})
}

func validDriverAdminReason(approve bool, reason string) bool {
	if reason == "" {
		return true // Legacy operator clients may omit the reason.
	}
	if approve {
		return reason == "verified"
	}
	switch reason {
	case "unreadable", "expired", "mismatch", "duplicate", "invalid_document", "other":
		return true
	}
	return false
}

func approvedDriverExpiry(tx *gorm.DB, documentID uint, input string, today time.Time) (*time.Time, error) {
	if input == "" {
		var review driverReview
		if err := tx.Select("expires_on").Take(&review, "document_id = ?", documentID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if review.ExpiresOn != nil {
			input = review.ExpiresOn.Format(time.DateOnly)
		}
	}
	date, err := time.Parse(time.DateOnly, input)
	if err != nil || date.Before(today) {
		return nil, ErrDriverAdminExpiry
	}
	return &date, nil
}

const driverIndiaOffset = 330 * time.Minute

func driverReviewDay(now time.Time) time.Time {
	y, m, d := now.In(time.FixedZone("IST", int(driverIndiaOffset/time.Second))).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func lockDriverProfile(tx *gorm.DB, owner int) error {
	var profile struct{ UserID int }
	return driverAdminLookupError(tx.Table("driver_profiles").Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("user_id").Where("user_id = ?", owner).Take(&profile).Error)
}

func driverDecisionStatus(tx *gorm.DB, owner int, day time.Time) (string, error) {
	var decisions []struct {
		VehicleID *uint
		Kind      string
		Decision  string
		ExpiresOn *time.Time
	}
	if err := tx.Table("driver_documents d").Select("d.vehicle_id, d.kind, a.decision, a.expires_on").
		Joins("JOIN driver_document_decisions a ON a.document_id = d.id").
		Where("d.driver_user_id = ?", owner).Where(latestDriverDocument).Find(&decisions).Error; err != nil {
		return "", err
	}
	hasLicence := false
	registrations, insurance := make(map[uint]bool), make(map[uint]bool)
	status := "submitted"
	for _, row := range decisions {
		if row.Decision == "rejected" {
			status = "rejected"
		}
		if row.Decision != "approved" || row.ExpiresOn == nil || row.ExpiresOn.Format(time.DateOnly) < day.Format(time.DateOnly) {
			continue
		}
		if row.Kind == string(verification.DrivingLicence) {
			hasLicence = true
		} else if row.VehicleID != nil {
			switch row.Kind {
			case string(verification.Registration):
				registrations[*row.VehicleID] = true
			case string(verification.Insurance):
				insurance[*row.VehicleID] = true
			}
		}
	}
	if hasLicence {
		for id := range registrations {
			if insurance[id] {
				return "verified", nil
			}
		}
	}
	return status, nil
}

func (s *DriverAdmin) RemoveAvatar(ctx context.Context, actor, target int) error {
	if s.avatars == nil {
		return ErrDriverAvatarUnavailable
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.avatars.deleteAvatar(tx, target); err != nil {
			return driverAdminLookupError(err)
		}
		return tx.Create(&driverAdminAction{ActorUserID: actor, TargetUserID: target, Action: "avatar_removed", CreatedAt: tx.NowFunc().UTC()}).Error
	})
}

func driverAdminLookupError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrDriverAdminTarget
	}
	return err
}
