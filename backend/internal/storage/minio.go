package storage

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type MinIO struct {
	client *minio.Client
	bucket string
}

func NewMinIO(endpoint, bucket, accessKey, secretKey string, useSSL bool) (*MinIO, error) {
	if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(bucket) == "" {
		return nil, fmt.Errorf("storage: endpoint and bucket required")
	}
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: useSSL})
	if err != nil {
		return nil, fmt.Errorf("storage: client: %w", err)
	}
	return &MinIO{client: c, bucket: bucket}, nil
}
func (s *MinIO) PutImmutable(ctx context.Context, key string, body io.Reader, size int64, contentType string) (Object, error) {
	opts := minio.PutObjectOptions{ContentType: contentType}
	// This turns the write into an atomic create: MinIO rejects it if the key
	// already exists, so a concurrent worker cannot replace an immutable asset.
	opts.SetMatchETagExcept("*")
	info, err := s.client.PutObject(ctx, s.bucket, key, body, size, opts)
	if err != nil {
		response := minio.ToErrorResponse(err)
		if response.Code == "PreconditionFailed" {
			return Object{}, fmt.Errorf("%w: %s", ErrImmutableObjectExists, key)
		}
		return Object{}, fmt.Errorf("storage: put object: %w", err)
	}
	return Object{Key: key, ETag: info.ETag, ContentType: contentType, Size: info.Size}, nil
}
func (s *MinIO) Delete(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("storage: delete object: %w", err)
	}
	return nil
}

// Open returns a read-only immutable object body and its metadata.
func (s *MinIO) Open(ctx context.Context, key string) (io.ReadCloser, Object, error) {
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return nil, Object{}, fmt.Errorf("storage: stat object: %w", err)
	}
	body, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, Object{}, fmt.Errorf("storage: get object: %w", err)
	}
	return body, Object{Key: key, ETag: info.ETag, ContentType: info.ContentType, Size: info.Size}, nil
}
