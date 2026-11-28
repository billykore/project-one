package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validLocal() MediaStorageConfig {
	return MediaStorageConfig{Driver: DriverLocal, Local: LocalStorageConfig{RootDir: "./data/media"}, ProcessingConcurrency: 2, UnattachedTTL: 24 * time.Hour, CleanupInterval: 5 * time.Minute}
}

func secretFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func validS3(t *testing.T) MediaStorageConfig {
	c := validLocal()
	c.Driver = DriverS3
	c.S3 = S3StorageConfig{Endpoint: "minio:9000", Bucket: "post-images", AccessKeyFile: secretFile(t, "access\n"), SecretKeyFile: secretFile(t, "super-secret-value")}
	return c
}

func TestMediaStorageConfigValidate(t *testing.T) {
	assert.NoError(t, validLocal().Validate("development"))
	assert.NoError(t, validS3(t).Validate("production"))

	cases := map[string]struct {
		mutate func(*MediaStorageConfig)
		env    string
		want   string
	}{
		"unknown driver":         {func(c *MediaStorageConfig) { c.Driver = "ftp" }, "development", "media_storage.driver"},
		"local in production":    {func(*MediaStorageConfig) {}, "production", "not allowed"},
		"local without root":     {func(c *MediaStorageConfig) { c.Local.RootDir = " " }, "development", "root_dir"},
		"zero concurrency":       {func(c *MediaStorageConfig) { c.ProcessingConcurrency = 0 }, "development", "processing_concurrency"},
		"ttl below an hour":      {func(c *MediaStorageConfig) { c.UnattachedTTL = time.Minute }, "development", "unattached_ttl"},
		"cleanup below a minute": {func(c *MediaStorageConfig) { c.CleanupInterval = time.Second }, "development", "cleanup_interval"},
		"s3 without endpoint":    {func(c *MediaStorageConfig) { c.Driver = DriverS3; c.S3.Bucket = "b" }, "development", "endpoint"},
		"s3 without key files":   {func(c *MediaStorageConfig) { c.Driver = DriverS3; c.S3.Endpoint, c.S3.Bucket = "e", "b" }, "development", "_key_file"},
		"s3 missing key file": {func(c *MediaStorageConfig) {
			c.Driver = DriverS3
			c.S3 = S3StorageConfig{Endpoint: "e", Bucket: "b", AccessKeyFile: "/nonexistent/a", SecretKeyFile: "/nonexistent/b"}
		}, "development", "/nonexistent/"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := validLocal()
			tc.mutate(&c)
			err := c.Validate(tc.env)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestEmptySecretFileErrorNamesPathNotContents(t *testing.T) {
	c := validS3(t)
	c.S3.SecretKeyFile = secretFile(t, "  \n")
	err := c.Validate("development")
	require.Error(t, err)
	assert.Contains(t, err.Error(), c.S3.SecretKeyFile)
	assert.Contains(t, err.Error(), "empty")

	value, err := ReadSecretFile(validS3(t).S3.SecretKeyFile)
	require.NoError(t, err)
	assert.Equal(t, "super-secret-value", value)

	err = validS3(t).Validate("development")
	require.NoError(t, err)
	bad := validS3(t)
	bad.ProcessingConcurrency = 0
	assert.False(t, strings.Contains(bad.Validate("development").Error(), "super-secret-value"))
}
