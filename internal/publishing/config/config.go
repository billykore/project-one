// Package config owns the publishing context's runtime settings.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Media storage drivers.
const (
	DriverLocal = "local"
	DriverS3    = "s3"
)

// MediaStorageConfig configures where post images are stored and how uploads
// are processed and cleaned up.
type MediaStorageConfig struct {
	Driver                string             `mapstructure:"driver"`
	Local                 LocalStorageConfig `mapstructure:"local"`
	S3                    S3StorageConfig    `mapstructure:"s3"`
	ProcessingConcurrency int                `mapstructure:"processing_concurrency"`
	UnattachedTTL         time.Duration      `mapstructure:"unattached_ttl"`
	CleanupInterval       time.Duration      `mapstructure:"cleanup_interval"`
}

// LocalStorageConfig configures the development filesystem adapter.
type LocalStorageConfig struct {
	RootDir string `mapstructure:"root_dir"`
}

// S3StorageConfig configures an S3-compatible store. The *File fields are
// paths to secret files; credentials are never configured as values.
type S3StorageConfig struct {
	Endpoint      string `mapstructure:"endpoint"`
	Bucket        string `mapstructure:"bucket"`
	Region        string `mapstructure:"region"`
	UseSSL        bool   `mapstructure:"use_ssl"`
	AccessKeyFile string `mapstructure:"access_key_file"`
	SecretKeyFile string `mapstructure:"secret_key_file"`
}

// Validate fails fast on an unusable media configuration. Error messages name
// secret file paths but never their contents.
func (c MediaStorageConfig) Validate(appEnv string) error {
	switch c.Driver {
	case DriverLocal:
		if appEnv == "production" {
			return errors.New("media_storage.driver \"local\" is for development only and is not allowed when app.env is production")
		}
		if strings.TrimSpace(c.Local.RootDir) == "" {
			return errors.New("media_storage.local.root_dir is required for the local driver")
		}
	case DriverS3:
		for _, field := range []struct{ key, value string }{
			{"endpoint", c.S3.Endpoint},
			{"bucket", c.S3.Bucket},
			{"access_key_file", c.S3.AccessKeyFile},
			{"secret_key_file", c.S3.SecretKeyFile},
		} {
			if strings.TrimSpace(field.value) == "" {
				return fmt.Errorf("media_storage.s3.%s is required for the s3 driver", field.key)
			}
		}
		for _, path := range []string{c.S3.AccessKeyFile, c.S3.SecretKeyFile} {
			if _, err := ReadSecretFile(path); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("media_storage.driver must be %q or %q, got %q", DriverLocal, DriverS3, c.Driver)
	}
	if c.ProcessingConcurrency < 1 {
		return errors.New("media_storage.processing_concurrency must be at least 1")
	}
	if c.UnattachedTTL < time.Hour {
		return errors.New("media_storage.unattached_ttl must be at least 1h")
	}
	if c.CleanupInterval < time.Minute {
		return errors.New("media_storage.cleanup_interval must be at least 1m")
	}
	return nil
}

// ReadSecretFile returns the trimmed contents of a non-empty secret file. Its
// errors name the path only.
func ReadSecretFile(path string) (string, error) {
	secret, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read media storage secret file %s", path)
	}
	value := strings.TrimSpace(string(secret))
	if value == "" {
		return "", fmt.Errorf("media storage secret file %s is empty", path)
	}
	return value, nil
}
