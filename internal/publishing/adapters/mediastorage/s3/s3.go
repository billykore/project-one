// Package s3 stores post images in an S3-compatible bucket (SeaweedFS in the
// Compose stack). Credentials are read from secret files only.
package s3

import (
	"context"
	"errors"
	"fmt"
	"io"

	publishingconfig "github.com/billykore/project-one/internal/publishing/config"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Storage is an S3-compatible MediaStorage.
type Storage struct {
	client *minio.Client
	bucket string
}

var _ ports.MediaStorage = (*Storage)(nil)

// New builds a client from cfg, reading the access and secret keys from
// their secret files. It performs no network call.
func New(cfg publishingconfig.S3StorageConfig) (*Storage, error) {
	accessKey, err := publishingconfig.ReadSecretFile(cfg.AccessKeyFile)
	if err != nil {
		return nil, err
	}
	secretKey, err := publishingconfig.ReadSecretFile(cfg.SecretKeyFile)
	if err != nil {
		return nil, err
	}
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: cfg.UseSSL,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("create media storage client: %w", err)
	}
	return &Storage{client: client, bucket: cfg.Bucket}, nil
}

// CheckBucket reports whether the configured bucket exists and is reachable.
func (s *Storage) CheckBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("check media bucket: %w", err)
	}
	if !exists {
		return errors.New("media bucket does not exist")
	}
	return nil
}

// Put uploads body under key.
func (s *Storage) Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	if _, err := s.client.PutObject(ctx, s.bucket, key, body, size, minio.PutObjectOptions{ContentType: contentType}); err != nil {
		return fmt.Errorf("put media object: %w", err)
	}
	return nil
}

// Get opens key for streaming. A missing object is domain.ErrPostImageNotFound.
func (s *Storage) Get(ctx context.Context, key string) (*ports.StoredObject, error) {
	object, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("get media object: %w", err)
	}
	info, err := object.Stat()
	if err != nil {
		_ = object.Close()
		if isNotFound(err) {
			return nil, domain.ErrPostImageNotFound
		}
		return nil, fmt.Errorf("stat media object: %w", err)
	}
	return &ports.StoredObject{Body: object, Size: info.Size, ContentType: info.ContentType}, nil
}

// Delete removes keys in one batched request. Missing keys are not an error.
func (s *Storage) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	objects := make(chan minio.ObjectInfo, len(keys))
	for _, key := range keys {
		objects <- minio.ObjectInfo{Key: key}
	}
	close(objects)
	var errs []error
	for result := range s.client.RemoveObjects(ctx, s.bucket, objects, minio.RemoveObjectsOptions{}) {
		if result.Err != nil && !isNotFound(result.Err) {
			errs = append(errs, result.Err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("delete media objects: %w", errors.Join(errs...))
	}
	return nil
}

func isNotFound(err error) bool {
	code := minio.ToErrorResponse(err).Code
	return code == "NoSuchKey" || code == "NotFound"
}
