package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/testutils"
	"mride-backend/internal/verification"

	"github.com/stretchr/testify/require"
)

type reviewProviderFunc func(context.Context, verification.Document) (verification.Evidence, error)

func (f reviewProviderFunc) Extract(ctx context.Context, doc verification.Document) (verification.Evidence, error) {
	return f(ctx, doc)
}

type reviewDocumentReader []byte

func (r reviewDocumentReader) ReadDriverDocumentUpload(_ context.Context, _ string, _ int64) ([]byte, string, error) {
	return r, "image/png", nil
}

func TestDriverReviewRetryAndDuplicate(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &driverDocument{}, &driverReview{})
	require.NoError(t, db.Exec("CREATE TABLE vehicles (id integer PRIMARY KEY, driver_user_id integer, registration_plate text)").Error)
	require.NoError(t, db.Exec("CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text)").Error)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	numbers, err := NewDriverDocumentNumbers(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{33}, 32)))
	require.NoError(t, err)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for i, email := range []string{"first@example.test", "second@example.test"} {
		user := models.User{Email: email, FullName: "Synthetic Driver"}
		require.NoError(t, db.Create(&user).Error)
		require.NoError(t, db.Exec("INSERT INTO driver_profiles VALUES (?, 'submitted')", user.ID).Error)
		require.NoError(t, numbers.store(db, driverDocument{DriverUserID: int(user.ID), Kind: "driving_licence",
			ObjectKey: email + "/fixture", CreatedAt: now}, "DL-123456"))
		if i == 0 {
			require.NoError(t, numbers.store(db, driverDocument{DriverUserID: int(user.ID), Kind: "driving_licence",
				ObjectKey: "same-owner-repeat", CreatedAt: now}, "DL-123456"))
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 1080, 2400))))
	var calls int
	provider := reviewProviderFunc(func(_ context.Context, doc verification.Document) (verification.Evidence, error) {
		require.Equal(t, "image/png", doc.MediaType)
		calls++
		if calls == 1 {
			return verification.Evidence{}, errors.New("private provider detail")
		}
		return verification.Evidence{Name: "Synthtic Driver", Number: "DL123456", ExpiryDate: "2032-12-31"}, nil
	})
	worker := NewDriverReviews(db, reviewDocumentReader(encoded.Bytes()), provider, numbers)
	require.NoError(t, worker.Sweep(context.Background(), now))
	var reviews []driverReview
	require.NoError(t, db.Order("document_id").Find(&reviews).Error)
	require.Len(t, reviews, 3)
	require.Nil(t, reviews[0].ReviewedAt)
	require.Equal(t, now.Add(5*time.Minute), reviews[0].NextAttemptAt)
	require.NotContains(t, reviews[1].Findings, "duplicate_document")
	require.Contains(t, reviews[2].Findings, "duplicate_document")
	require.Contains(t, reviews[2].Findings, "possible_blur")
	require.Contains(t, reviews[2].Findings, "possible_screenshot")
	require.NotContains(t, reviews[2].Findings, "name_mismatch")
	require.NotContains(t, reviews[2].Findings, "DL123456")
	require.Equal(t, "2032-12-31", reviews[2].ExpiresOn.Format(time.DateOnly))
	require.NoError(t, worker.Sweep(context.Background(), now.Add(time.Minute)))
	require.Equal(t, 3, calls)
	require.NoError(t, worker.Sweep(context.Background(), now.Add(5*time.Minute)))
	require.Equal(t, 4, calls)
	var retried driverReview
	require.NoError(t, db.First(&retried, "document_id = ?", reviews[0].DocumentID).Error)
	require.NotNil(t, retried.ReviewedAt)
	var reasons []string
	require.NoError(t, json.Unmarshal([]byte(retried.Findings), &reasons))
	require.Contains(t, reasons, "duplicate_document")
	status, err := NewDriverSvc(db).Status(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, "submitted", status)
}

func TestDriverIdentityAndQualityFindings(t *testing.T) {
	require.True(t, similarDriverNames("  Example A. Driver ", "Example A Drivr"))
	require.False(t, similarDriverNames("Example Driver", "Other Person"))
	require.Equal(t, []verification.ReviewReason{"document_number_format", "name_mismatch"},
		checkDriverIdentity("Example Driver", "DL123456", verification.Evidence{Name: "Other Person", Number: "ABC@"}))
	require.Equal(t, []verification.ReviewReason{"document_number_mismatch", "name_unreadable"},
		checkDriverIdentity("Example Driver", "DL123456", verification.Evidence{Number: "RC2468"}))
	require.Equal(t, []verification.ReviewReason{"image_quality_requires_review"},
		inspectDriverImage("application/pdf", []byte("%PDF")))
	require.False(t, similarDriverNames(strings.Repeat("a", 129), "a"))
}
