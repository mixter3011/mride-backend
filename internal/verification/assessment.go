package verification

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

type DocumentKind string

const (
	DrivingLicence DocumentKind = "driving_licence"
	Registration   DocumentKind = "registration"
	Insurance      DocumentKind = "insurance"
)

// Document contains an authorized upload and its validated media type.
type Document struct {
	Kind      DocumentKind
	MediaType string
	Content   io.Reader `json:"-"`
}

// Evidence is sensitive input to the review rules. ExpiryDate is an ISO civil
// date (YYYY-MM-DD). Unknown or unreadable fields are left empty.
type Evidence struct {
	Name       string `json:"-"`
	Number     string `json:"-"`
	ExpiryDate string `json:"-"`
	Plate      string `json:"-"`
}

// VerificationProvider extracts evidence from a document made available by the caller.
type VerificationProvider interface {
	Extract(ctx context.Context, document Document) (Evidence, error)
}

type ReviewStatus string

const (
	Submitted   ReviewStatus = "submitted"
	NeedsReview ReviewStatus = "needs_review"
)

type ReviewReason string

const (
	ExpiryUnreadable ReviewReason = "expiry_unreadable"
	DocumentExpired  ReviewReason = "document_expired"
	PlateUnreadable  ReviewReason = "registration_plate_unreadable"
	PlateMismatch    ReviewReason = "registration_plate_mismatch"
)

// Assessment describes internal routing for manual review.
type Assessment struct {
	Status  ReviewStatus
	Reasons []ReviewReason
}

var ErrProviderUnavailable = errors.New("verification provider unavailable")

var indiaTime = time.FixedZone("IST", 5*60*60+30*60)

func Assess(ctx context.Context, provider VerificationProvider, document Document, vehiclePlate string, now time.Time) (Assessment, error) {
	evidence, err := provider.Extract(ctx, document)
	if err != nil {
		// Upstream errors may contain OCR text or upload credentials.
		return Assessment{Status: Submitted}, ErrProviderUnavailable
	}

	return AssessEvidence(document.Kind, evidence, vehiclePlate, now), nil
}

// AssessEvidence derives review findings from already extracted evidence.
func AssessEvidence(kind DocumentKind, evidence Evidence, vehiclePlate string, now time.Time) Assessment {
	result := Assessment{Status: NeedsReview}
	expiry, err := time.Parse(time.DateOnly, evidence.ExpiryDate)
	year, month, day := now.In(indiaTime).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	switch {
	case err != nil:
		result.Reasons = append(result.Reasons, ExpiryUnreadable)
	case expiry.Before(today):
		result.Reasons = append(result.Reasons, DocumentExpired)
	}

	if kind == Registration {
		plate := NormalizePlate(evidence.Plate)
		switch {
		case plate == "":
			result.Reasons = append(result.Reasons, PlateUnreadable)
		case plate != NormalizePlate(vehiclePlate):
			result.Reasons = append(result.Reasons, PlateMismatch)
		}
	}
	return result
}

// NormalizePlate folds ASCII letters to uppercase and removes spaces and
// hyphens. Unsupported characters yield an empty string.
func NormalizePlate(plate string) string {
	var normalized strings.Builder
	for _, char := range strings.TrimSpace(plate) {
		switch {
		case char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
			normalized.WriteRune(char)
		case char >= 'a' && char <= 'z':
			normalized.WriteRune(char - 'a' + 'A')
		case char == ' ', char == '-':
			continue
		default:
			return ""
		}
	}
	return normalized.String()
}
