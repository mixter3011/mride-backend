package main

import (
	"bytes"
	"context"
	"testing"

	"mride-backend/internal/testutils"
	"mride-backend/internal/utils"

	"github.com/stretchr/testify/require"
)

func TestReportReturnsOnlyAffectedIDs(t *testing.T) {
	db := testutils.SetupTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	_, err = sqlDB.Exec(`CREATE TABLE users (id integer, email text);
		INSERT INTO users VALUES (1, 'Legacy@example.com'), (2, 'legacy@example.com'),
		(3, 'other@unlisted.test'), (4, 'valid@example.com')`)
	require.NoError(t, err)
	policy, err := utils.NewEmailPolicy("example.com", "production", "")
	require.NoError(t, err)
	tx, err := sqlDB.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var reportOutput bytes.Buffer
	require.NoError(t, report(context.Background(), tx, policy, &reportOutput))
	require.Equal(t, "{\"user_id\":1,\"normalized_email_conflict\":true}\n"+
		"{\"user_id\":2,\"normalized_email_conflict\":true}\n"+
		"{\"user_id\":3,\"invalid_email\":true}\n", reportOutput.String())
}
