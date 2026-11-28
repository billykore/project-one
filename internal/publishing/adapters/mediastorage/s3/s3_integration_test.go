package s3

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
	"time"

	publishingconfig "github.com/billykore/project-one/internal/publishing/config"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestS3StorageAgainstS3Compatible runs only when an S3-compatible store (SeaweedFS in
// Compose, or MinIO) is configured, matching the repository's *_TEST_DSN pattern:
//
//	MEDIA_STORAGE_S3_TEST_ENDPOINT=127.0.0.1:8333
//	MEDIA_STORAGE_S3_TEST_BUCKET=post-images
//	MEDIA_STORAGE_S3_TEST_ACCESS_KEY_FILE=/path/to/access-key
//	MEDIA_STORAGE_S3_TEST_SECRET_KEY_FILE=/path/to/secret-key
func TestS3StorageAgainstS3Compatible(t *testing.T) {
	cfg := publishingconfig.S3StorageConfig{
		Endpoint:      os.Getenv("MEDIA_STORAGE_S3_TEST_ENDPOINT"),
		Bucket:        os.Getenv("MEDIA_STORAGE_S3_TEST_BUCKET"),
		AccessKeyFile: os.Getenv("MEDIA_STORAGE_S3_TEST_ACCESS_KEY_FILE"),
		SecretKeyFile: os.Getenv("MEDIA_STORAGE_S3_TEST_SECRET_KEY_FILE"),
		Region:        "us-east-1",
	}
	if cfg.Endpoint == "" || cfg.Bucket == "" || cfg.AccessKeyFile == "" || cfg.SecretKeyFile == "" {
		t.Skip("MEDIA_STORAGE_S3_TEST_* is not configured")
	}
	storage, err := New(cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, storage.CheckBucket(ctx))

	key := "post-images/" + uuid.NewString() + "/thumb"
	data := []byte("integration image bytes")
	require.NoError(t, storage.Put(ctx, key, bytes.NewReader(data), int64(len(data)), domain.ContentTypePNG))
	t.Cleanup(func() { _ = storage.Delete(context.Background(), key) })

	obj, err := storage.Get(ctx, key)
	require.NoError(t, err)
	got, err := io.ReadAll(obj.Body)
	require.NoError(t, err)
	require.NoError(t, obj.Body.Close())
	assert.Equal(t, data, got)
	assert.Equal(t, domain.ContentTypePNG, obj.ContentType)

	require.NoError(t, storage.Delete(ctx, key, "post-images/never-stored/full"))
	_, err = storage.Get(ctx, key)
	assert.ErrorIs(t, err, domain.ErrPostImageNotFound)
}

func TestNewReadsCredentialsFromFilesOnly(t *testing.T) {
	_, err := New(publishingconfig.S3StorageConfig{Endpoint: "localhost:9000", Bucket: "b", AccessKeyFile: "/nonexistent/access", SecretKeyFile: "/nonexistent/secret"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "/nonexistent/access")
}
