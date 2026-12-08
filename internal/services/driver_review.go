package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"mride-backend/internal/verification"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type driverReview struct {
	DocumentID    uint `gorm:"primaryKey"`
	NextAttemptAt time.Time
	ReviewedAt    *time.Time
	ExpiresOn     *time.Time
	ContentSHA256 []byte
	Findings      string
}

func (driverReview) TableName() string { return "driver_document_reviews" }

type driverReviewCandidate struct {
	Document     driverDocument `gorm:"embedded"`
	FullName     string
	VehiclePlate string
}

type driverReviewReader interface {
	ReadDriverDocumentUpload(context.Context, string, int64) ([]byte, string, error)
}

type DriverReviews struct {
	db       *gorm.DB
	objects  driverReviewReader
	provider verification.VerificationProvider
	numbers  *DriverDocumentNumbers
}

func NewDriverReviews(db *gorm.DB, objects driverReviewReader, provider verification.VerificationProvider, numbers *DriverDocumentNumbers) *DriverReviews {
	return &DriverReviews{db: db, objects: objects, provider: provider, numbers: numbers}
}

// Sweep processes a limited batch. Failures are rescheduled so they cannot
// starve newer submissions. The profile status is owned by the submission and
// manual-decision paths.
func (s *DriverReviews) Sweep(ctx context.Context, now time.Time) error {
	for range 3 {
		itemCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		found, err := s.reviewOne(itemCtx, now.UTC())
		cancel()
		if err != nil || !found {
			return err
		}
	}
	return nil
}

func (s *DriverReviews) reviewOne(ctx context.Context, now time.Time) (bool, error) {
	found := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var candidate driverReviewCandidate
		err := tx.Table("driver_documents").
			Select("driver_documents.*, users.full_name, COALESCE(vehicles.registration_plate, '') AS vehicle_plate").
			Joins("JOIN users ON users.id = driver_documents.driver_user_id").
			Joins("LEFT JOIN vehicles ON vehicles.id = driver_documents.vehicle_id AND vehicles.driver_user_id = driver_documents.driver_user_id").
			Joins("LEFT JOIN driver_document_reviews r ON r.document_id = driver_documents.id").
			Where("r.reviewed_at IS NULL AND (r.next_attempt_at IS NULL OR r.next_attempt_at <= ?)", now).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED", Table: clause.Table{Name: "driver_documents"}}).
			Order("driver_documents.id").Take(&candidate).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		result := driverReview{DocumentID: candidate.Document.ID, NextAttemptAt: now.Add(5 * time.Minute), Findings: "[]"}
		// Leave a few seconds in the transaction deadline for a retry checkpoint
		// if the storage or inference deadline fires.
		readCtx, cancel := context.WithTimeout(ctx, 24*time.Second)
		defer cancel()
		data, media, err := s.objects.ReadDriverDocumentUpload(readCtx, candidate.Document.ObjectKey, maxDriverDocumentBytes)
		switch {
		case errors.Is(err, ErrInvalidDriverDocumentObject):
			result.ReviewedAt = &now
			result.Findings = `["object_unreadable"]`
		case err != nil:
			// Retry with the original document and discard upstream error text.
		default:
			if err := s.assess(readCtx, tx, now, candidate, data, media, &result); err != nil {
				return err
			}
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "document_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"next_attempt_at", "reviewed_at", "expires_on", "content_sha256", "findings"}),
		}).Create(&result).Error
	})
	return found, err
}

func (s *DriverReviews) assess(ctx context.Context, tx *gorm.DB, now time.Time, candidate driverReviewCandidate, data []byte, media string, result *driverReview) error {
	kind := verification.DocumentKind(candidate.Document.Kind)
	findings := make([]verification.ReviewReason, 0)
	if !validDriverDocumentMedia(media) || http.DetectContentType(data) != media {
		findings = append(findings, "invalid_document_format")
	} else {
		evidence, err := s.provider.Extract(ctx, verification.Document{Kind: kind, MediaType: media, Content: bytes.NewReader(data)})
		if err != nil {
			return nil // The unreviewed row stays eligible on its retry timestamp.
		}
		findings = append(findings, verification.AssessEvidence(kind, evidence, candidate.VehiclePlate, now).Reasons...)
		if expiry, err := time.Parse(time.DateOnly, evidence.ExpiryDate); err == nil && expiry.Year() > 0 {
			result.ExpiresOn = &expiry
		}
		number, _ := s.numbers.open(candidate.Document.NumberCiphertext, candidate.Document.ObjectKey)
		findings = append(findings, checkDriverIdentity(candidate.FullName, number, evidence)...)
		findings = append(findings, inspectDriverImage(media, data)...)
	}

	digest := sha256.Sum256(data)
	if tx.Dialector.Name() == "postgres" {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", int64(binary.BigEndian.Uint64(digest[:8]))).Error; err != nil {
			return err
		}
	}
	var matches int64
	if err := tx.Table("driver_document_reviews r").
		Joins("JOIN driver_documents d ON d.id = r.document_id").
		Where("r.content_sha256 = ? AND d.driver_user_id <> ?", digest[:], candidate.Document.DriverUserID).
		Count(&matches).Error; err != nil {
		return err
	}
	if matches > 0 {
		findings = append(findings, "duplicate_document")
	}
	raw, err := json.Marshal(findings)
	if err != nil {
		return err
	}
	result.Findings = string(raw)
	result.ContentSHA256 = digest[:]
	result.ReviewedAt = &now
	return nil
}

var documentNumberFormat = regexp.MustCompile(`^[A-Z0-9]{4,40}$`)
var documentNumberDigit = regexp.MustCompile(`[0-9]`)

func checkDriverIdentity(profileName, submittedNumber string, evidence verification.Evidence) []verification.ReviewReason {
	var findings []verification.ReviewReason
	observed := normalizeDocumentNumber(evidence.Number)
	switch {
	case observed == "":
		findings = append(findings, "document_number_unreadable")
	case !documentNumberFormat.MatchString(observed) || !documentNumberDigit.MatchString(observed):
		findings = append(findings, "document_number_format")
	case observed != normalizeDocumentNumber(submittedNumber):
		findings = append(findings, "document_number_mismatch")
	}
	switch {
	case evidence.Name == "":
		findings = append(findings, "name_unreadable")
	case !similarDriverNames(profileName, evidence.Name):
		findings = append(findings, "name_mismatch")
	}
	return findings
}

func normalizeDocumentNumber(number string) string {
	return strings.NewReplacer(" ", "", "/", "", "-", "").Replace(strings.ToUpper(strings.TrimSpace(number)))
}

func similarDriverNames(left, right string) bool {
	normalize := func(value string) []rune {
		return []rune(strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, value))
	}
	a, b := normalize(left), normalize(right)
	if len(a) == 0 || len(b) == 0 || len(a) > 128 || len(b) > 128 {
		return false
	}
	// Levenshtein distance with a 20 percent difference allowance.
	row := make([]int, len(b)+1)
	for i := range row {
		row[i] = i
	}
	for i, leftRune := range a {
		diagonal := row[0]
		row[0] = i + 1
		for j, rightRune := range b {
			cost := 0
			if leftRune != rightRune {
				cost = 1
			}
			next := min(row[j+1]+1, row[j]+1, diagonal+cost)
			diagonal, row[j+1] = row[j+1], next
		}
	}
	return row[len(b)]*5 <= max(len(a), len(b))
}

func inspectDriverImage(media string, data []byte) []verification.ReviewReason {
	if media == "application/pdf" {
		return []verification.ReviewReason{"image_quality_requires_review"}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 3 || config.Height < 3 || config.Width > 16_000_000/config.Height {
		return []verification.ReviewReason{"image_quality_requires_review"}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return []verification.ReviewReason{"invalid_document_format"}
	}
	var findings []verification.ReviewReason
	if driverImageEdgeEnergy(img) < 45 {
		findings = append(findings, "possible_blur")
	}
	short, long := min(config.Width, config.Height), max(config.Width, config.Height)
	if (short == 1080 || short == 1170 || short == 1290 || short == 1440) && long*5 >= short*9 {
		findings = append(findings, "possible_screenshot")
	}
	return findings
}

func driverImageEdgeEnergy(img image.Image) int64 {
	b := img.Bounds()
	stepX, stepY := max(1, b.Dx()/160), max(1, b.Dy()/160)
	gray := func(x, y int) int64 { return int64(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y) }
	var sum, sampled int64
	for y := b.Min.Y + 1; y < b.Max.Y-1; y += stepY {
		for x := b.Min.X + 1; x < b.Max.X-1; x += stepX {
			edge := 4*gray(x, y) - gray(x-1, y) - gray(x+1, y) - gray(x, y-1) - gray(x, y+1)
			sum += edge * edge
			sampled++
		}
	}
	return sum / max(1, sampled)
}
