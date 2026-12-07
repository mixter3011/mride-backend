package services

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type S3Uploads struct {
	bucket    string
	client    *s3.Client
	presigner *s3.PresignClient
}

func NewS3Uploads(region, bucket, accessKey, secretKey string) (*S3Uploads, error) {
	if bucket == "" {
		return nil, nil
	}
	if region == "" || accessKey == "" || secretKey == "" {
		return nil, errors.New("S3 uploads require AWS_REGION, AWS_ACCESS_KEY_ID, and AWS_SECRET_ACCESS_KEY")
	}
	client := s3.New(s3.Options{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
	})
	return &S3Uploads{bucket: bucket, client: client, presigner: s3.NewPresignClient(client)}, nil
}

func (s *S3Uploads) SignUpload(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, map[string]string, error) {
	form, err := s.presigner.PresignPostObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, func(options *s3.PresignPostOptions) {
		options.Expires = ttl
		options.Conditions = []any{
			map[string]string{"Content-Type": contentType},
			[]any{"content-length-range", size, size},
		}
	})
	if err != nil {
		return "", nil, err
	}
	form.Values["Content-Type"] = contentType
	return form.URL, form.Values, nil
}
