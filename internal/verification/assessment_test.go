package verification

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type mockProvider func(context.Context, Document) (Evidence, error)

func (mock mockProvider) Extract(ctx context.Context, document Document) (Evidence, error) {
	return mock(ctx, document)
}

func TestAssessRoutesEvidenceToManualReview(t *testing.T) {
	beforeMidnight := time.Date(2026, time.December, 7, 18, 29, 59, 0, time.UTC)
	localMidnight := beforeMidnight.Add(time.Second)
	tests := []struct {
		name         string
		kind         DocumentKind
		expiry       string
		ocrPlate     string
		vehiclePlate string
		now          time.Time
		reasons      []ReviewReason
	}{
		{
			name: "matching plates and expiry date still valid in India",
			kind: Registration, expiry: "2026-12-07", ocrPlate: " hr-51 ab 0123 ", vehiclePlate: "HR51AB0123",
			now: beforeMidnight,
		},
		{
			name: "expired at the start of the following day in India",
			kind: DrivingLicence, expiry: "2026-12-07", now: localMidnight,
			reasons: []ReviewReason{DocumentExpired},
		},
		{
			name: "missing expiry goes to manual review",
			kind: Insurance, now: beforeMidnight,
			reasons: []ReviewReason{ExpiryUnreadable},
		},
		{
			name: "invalid date and mismatched plate are both flagged",
			kind: Registration, expiry: "2027-02-30", ocrPlate: "HR51AB9876", vehiclePlate: "HR51AB0123",
			now: beforeMidnight, reasons: []ReviewReason{ExpiryUnreadable, PlateMismatch},
		},
		{
			name: "non-ASCII plate lookalike goes to manual review",
			kind: Registration, expiry: "2027-02-28", ocrPlate: "HR51АB0123", vehiclePlate: "HR51AB0123",
			now: beforeMidnight, reasons: []ReviewReason{PlateUnreadable},
		},
		{
			name: "unreadable registration plate is flagged",
			kind: Registration, expiry: "2027-02-28", vehiclePlate: "HR51AB0123",
			now: beforeMidnight, reasons: []ReviewReason{PlateUnreadable},
		},
		{
			name: "insurance does not require a registration plate match",
			kind: Insurance, expiry: "2027-02-28", vehiclePlate: "HR51AB0123",
			now: beforeMidnight,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			provider := mockProvider(func(got context.Context, doc Document) (Evidence, error) {
				require.Equal(t, ctx, got)
				require.Equal(t, tc.kind, doc.Kind)
				require.Equal(t, "image/png", doc.MediaType)
				content, err := io.ReadAll(doc.Content)
				require.NoError(t, err)
				require.Equal(t, "synthetic document", string(content))
				return Evidence{
					Name: "Fixture Driver", Number: "FIXTURE-NUMBER", ExpiryDate: tc.expiry, Plate: tc.ocrPlate,
				}, nil
			})
			result, err := Assess(ctx, provider, Document{
				Kind: tc.kind, MediaType: "image/png", Content: strings.NewReader("synthetic document"),
			}, tc.vehiclePlate, tc.now)
			require.NoError(t, err)
			require.Equal(t, Assessment{Status: NeedsReview, Reasons: tc.reasons}, result)
		})
	}
}

func TestAssessLeavesSubmissionPendingOnProviderFailure(t *testing.T) {
	const sensitiveProviderError = "OCR failed after reading FIXTURE-NUMBER"
	provider := mockProvider(func(context.Context, Document) (Evidence, error) {
		return Evidence{Number: "FIXTURE-NUMBER"}, errors.New(sensitiveProviderError)
	})

	result, err := Assess(context.Background(), provider, Document{Kind: Registration}, "HR51AB0123", time.Time{})
	require.ErrorIs(t, err, ErrProviderUnavailable)
	require.NotContains(t, err.Error(), "FIXTURE-NUMBER")
	require.Equal(t, Assessment{Status: Submitted}, result)
}
