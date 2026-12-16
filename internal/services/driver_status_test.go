package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"mride-backend/internal/testutils"
	"mride-backend/internal/verification"

	"github.com/stretchr/testify/require"
)

func TestDriverDocumentStatuses(t *testing.T) {
	db := testutils.SetupTestDB(t, &driverDocument{}, &driverDocumentDecision{}, &driverReview{})
	raw, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	require.NoError(t, db.Exec(`CREATE TABLE vehicles (id integer PRIMARY KEY, driver_user_id integer, registration_plate text, model text);
		INSERT INTO vehicles VALUES (14, 1, 'HR51AB1234', 'Fixture car')`).Error)
	now := time.Date(2031, 5, 14, 20, 0, 0, 0, time.UTC) // Already May 15 in India.
	db.NowFunc = func() time.Time { return now }
	numbers, err := NewDriverDocumentNumbers(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	require.NoError(t, err)
	svc := NewDriverSvc(db)
	read := func(owner int, required bool) DriverDocumentsStatus {
		t.Helper()
		result, err := svc.Documents(context.Background(), owner, required, numbers)
		require.NoError(t, err)
		return result
	}
	empty := read(1, true)
	require.True(t, empty.Required)
	require.False(t, empty.CanOfferRides)
	for _, doc := range empty.Documents {
		require.Equal(t, "not_submitted", doc.Status)
		require.Nil(t, doc.SubmittedAt)
		require.Nil(t, doc.MaskedNumber)
	}
	require.True(t, read(1, false).CanOfferRides)

	vehicleID := uint(14)
	insert := func(id uint, kind verification.DocumentKind, number string, vehicle *uint) {
		t.Helper()
		require.NoError(t, numbers.store(db, driverDocument{ID: id, DriverUserID: 1, VehicleID: vehicle,
			Kind: string(kind), ObjectKey: "private-fixture-object-" + string(kind), CreatedAt: now}, number))
	}
	insert(1, verification.DrivingLicence, "PRIVATE-NUMBER-1234", nil)
	insert(2, verification.Registration, "HR51AB1234", &vehicleID)
	insert(3, verification.Insurance, "PRIVATE-NUMBER-5678", &vehicleID)
	require.NoError(t, db.Create(&driverReview{DocumentID: 2, ReviewedAt: &now, Findings: "[]"}).Error)
	require.NoError(t, db.Create(&driverDocumentDecision{DocumentID: 3, Decision: "rejected", DecidedAt: now}).Error)
	review := read(1, true)
	require.Equal(t, "processing", review.Documents[0].Status)
	require.Equal(t, "needs_review", review.Documents[1].Status)
	require.Equal(t, "rejected", review.Documents[2].Status)
	require.Equal(t, "manual_rejection", *review.Documents[2].RejectionReasonCode)
	require.Equal(t, "****1234", *review.Documents[0].MaskedNumber)
	require.Equal(t, now, *review.Documents[0].SubmittedAt)
	require.Equal(t, "not_submitted", read(2, true).Documents[0].Status)
	body, err := json.Marshal(review)
	require.NoError(t, err)
	require.NotContains(t, string(body), "PRIVATE-NUMBER")
	require.NotContains(t, string(body), "private-fixture-object")

	yesterday := time.Date(2031, 5, 14, 0, 0, 0, 0, time.UTC)
	today := yesterday.AddDate(0, 0, 1)
	require.NoError(t, db.Create(&driverDocumentDecision{DocumentID: 1, Decision: "approved", ExpiresOn: &yesterday, DecidedAt: now}).Error)
	require.Equal(t, "expired", read(1, true).Documents[0].Status)
	require.NoError(t, db.Model(&driverDocumentDecision{}).Where("document_id IN ?", []uint{1, 3}).
		Updates(map[string]any{"decision": "approved", "expires_on": today}).Error)
	require.NoError(t, db.Create(&driverDocumentDecision{DocumentID: 2, Decision: "approved", ExpiresOn: &today, DecidedAt: now}).Error)
	approved := read(1, true)
	require.True(t, approved.Verified)
	require.True(t, approved.CanOfferRides)
	require.Equal(t, "approved", approved.Documents[0].Status)
	require.Equal(t, today.Format(time.DateOnly), *approved.Documents[0].ExpiryDate)

	insert(4, verification.DrivingLicence, "1234", nil)
	replaced := read(1, true)
	require.False(t, replaced.Verified)
	require.False(t, replaced.CanOfferRides)
	require.Equal(t, "processing", replaced.Documents[0].Status)
	require.Nil(t, replaced.Documents[0].MaskedNumber)
}
