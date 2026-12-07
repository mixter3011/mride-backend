package services

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestS3UploadPolicyBindsObjectMediaAndSize(t *testing.T) {
	signer, err := NewS3Uploads("us-east-1", "fixture-avatars", "fixture-access", "fixture-secret")
	require.NoError(t, err)
	url, fields, err := signer.SignUpload(context.Background(), "avatar-uploads/1/fixture", "image/webp", 1024, time.Minute)
	require.NoError(t, err)
	require.Equal(t, "https://fixture-avatars.s3.us-east-1.amazonaws.com", url)
	require.Equal(t, "image/webp", fields["Content-Type"])
	content, err := base64.StdEncoding.DecodeString(fields["policy"])
	require.NoError(t, err)
	require.Contains(t, string(content), `{"key":"avatar-uploads/1/fixture"}`)
	require.Contains(t, string(content), `{"Content-Type":"image/webp"}`)
	require.Contains(t, string(content), `["content-length-range",1024,1024]`)
}
