package services

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type S3Uploads struct {
	bucket    string
	client    *s3.Client
	presigner *s3.PresignClient
}

func (s *S3Uploads) ReadUpload(ctx context.Context, key string, max int64) ([]byte, string, error) {
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, "", ErrInvalidAvatarObject
		}
		return nil, "", err
	}
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, max+1))
	if int64(len(body)) > max {
		return nil, "", ErrInvalidAvatarObject
	}
	return body, aws.ToString(result.ContentType), err
}

func (s *S3Uploads) PutAvatar(ctx context.Context, key string, body io.Reader) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), Body: body,
		ContentType: aws.String("image/webp"), CacheControl: aws.String("public, max-age=300"),
	})
	return err
}

func (s *S3Uploads) DeleteAvatarObject(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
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
