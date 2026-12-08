package services

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"

	"mride-backend/internal/testutils"

	"github.com/stretchr/testify/require"
)

func TestDriverDocumentNumberEncryption(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32))
	numbers, err := NewDriverDocumentNumbers(key)
	require.NoError(t, err)
	for _, invalid := range []string{"", "invalid key", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		_, err := NewDriverDocumentNumbers(invalid)
		require.Error(t, err)
	}
	const number = "SYNTHETIC-NUMBER-032"
	doc := driverDocument{
		DriverUserID: 10, Kind: "driving_licence",
		ObjectKey: "driver-documents/10/fake-upload", CreatedAt: time.Now().UTC(),
	}
	db := testutils.SetupTestDB(t, &driverDocument{}, &driverSubmissionAudit{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, numbers.store(db, doc, number))
	var persisted driverDocument
	require.NoError(t, db.First(&persisted).Error)
	require.NotEmpty(t, persisted.NumberCiphertext)
	require.False(t, bytes.Contains(persisted.NumberCiphertext, []byte(number)))
	require.NotEqual(t, persisted.NumberCiphertext, numbers.seal(number, doc.ObjectKey))

	decoded, err := numbers.open(persisted.NumberCiphertext, doc.ObjectKey)
	require.NoError(t, err)
	require.Equal(t, number, decoded)
	_, err = numbers.open(persisted.NumberCiphertext, "driver-documents/20/other-upload")
	require.ErrorIs(t, err, errDriverDocumentCiphertext)
	tampered := bytes.Clone(persisted.NumberCiphertext)
	tampered[len(tampered)-1] ^= 1
	_, err = numbers.open(tampered, doc.ObjectKey)
	require.ErrorIs(t, err, errDriverDocumentCiphertext)
	_, err = numbers.open(tampered[:12], doc.ObjectKey)
	require.ErrorIs(t, err, errDriverDocumentCiphertext)

	audit := driverSubmissionAudit{
		ID: "74ee5ea5-b46f-4bb8-b3e1-8f4e605156c0", DriverUserID: doc.DriverUserID,
		DocumentCount: 1, CreatedAt: doc.CreatedAt,
	}
	require.NoError(t, db.Create(&audit).Error)
	var storedAudit map[string]any
	require.NoError(t, db.Model(&driverSubmissionAudit{}).Take(&storedAudit).Error)
	require.Len(t, storedAudit, 4)
	for _, field := range []string{"id", "driver_user_id", "document_count", "created_at"} {
		require.Contains(t, storedAudit, field)
	}
}
