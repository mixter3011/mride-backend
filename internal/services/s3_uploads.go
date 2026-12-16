package services

import (
	"bytes"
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

func (s *S3Uploads) SignDriverReviewDownload(ctx context.Context, key string, ttl time.Duration) (string, error) {
	signed, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.bucket),
		Key:                        aws.String(key),
		ResponseCacheControl:       aws.String("private, no-store"),
		ResponseContentDisposition: aws.String("attachment"),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return signed.URL, nil
}

func (s *S3Uploads) ReadUpload(ctx context.Context, key string, max int64) ([]byte, string, error) {
	return s.readBoundedUpload(ctx, key, max, ErrInvalidAvatarObject)
}

func (s *S3Uploads) ReadDriverDocumentUpload(ctx context.Context, key string, max int64) ([]byte, string, error) {
	return s.readBoundedUpload(ctx, key, max, ErrInvalidDriverDocumentObject)
}

func (s *S3Uploads) readBoundedUpload(ctx context.Context, key string, max int64, invalid error) ([]byte, string, error) {
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, "", invalid
		}
		return nil, "", err
	}
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, max+1))
	if int64(len(body)) > max {
		return nil, "", invalid
	}
	return body, aws.ToString(result.ContentType), err
}

func (s *S3Uploads) SaveDriverDocument(ctx context.Context, key, contentType string, body []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), Body: bytes.NewReader(body),
		ContentType: aws.String(contentType), CacheControl: aws.String("private, no-store"),
	})
	return err
}

func (s *S3Uploads) DeleteDriverDocument(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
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
