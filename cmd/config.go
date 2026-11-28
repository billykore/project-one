package main

import (
	"fmt"
	"strings"

	featureflagsconfig "github.com/billykore/project-one/internal/featureflags/config"
	identityconfig "github.com/billykore/project-one/internal/identity/config"
	operationsconfig "github.com/billykore/project-one/internal/operations/config"
	pkgconfig "github.com/billykore/project-one/internal/pkg/config"
	publishingconfig "github.com/billykore/project-one/internal/publishing/config"
	"github.com/spf13/viper"
)

// Config holds all application configuration.
type Config struct {
	App            pkgconfig.AppConfig                   `mapstructure:"app"`
	Database       pkgconfig.DatabaseConfig              `mapstructure:"database"`
	JWT            identityconfig.JWTConfig              `mapstructure:"jwt"`
	LoginRateLimit identityconfig.LoginRateLimitConfig   `mapstructure:"login_rate_limit"`
	MessageBroker  pkgconfig.MessageBrokerConfig         `mapstructure:"message_broker"`
	FeatureFlags   featureflagsconfig.FeatureFlagsConfig `mapstructure:"feature_flags"`
	Monitoring     operationsconfig.MonitoringConfig     `mapstructure:"monitoring"`
	MediaStorage   publishingconfig.MediaStorageConfig   `mapstructure:"media_storage"`
}

// ponytail: uses viper (already-installed dep). BindEnv needed so AutomaticEnv
// knows which keys to check (it only looks up env vars for registered keys).
func loadConfig(path string) (*Config, error) {
	v := viper.New()
	v.AddConfigPath(path)
	v.SetConfigName("config")
	v.SetConfigType("yaml")

	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetDefault("app.port", 8080)
	v.SetDefault("feature_flags.environment", "local")
	v.SetDefault("feature_flags.refresh_interval", "30s")
	v.SetDefault("feature_flags.operators", []string{})
	v.SetDefault("login_rate_limit.max_attempts", 5)
	v.SetDefault("login_rate_limit.window", "1m")
	v.SetDefault("media_storage.driver", publishingconfig.DriverLocal)
	v.SetDefault("media_storage.local.root_dir", "./data/media")
	v.SetDefault("media_storage.s3.region", "us-east-1")
	v.SetDefault("media_storage.processing_concurrency", 2)
	v.SetDefault("media_storage.unattached_ttl", "24h")
	v.SetDefault("media_storage.cleanup_interval", "5m")
	for _, key := range []string{
		"app.port",
		"app.env",
		"database.host",
		"database.port",
		"database.user",
		"database.password",
		"database.dbname",
		"database.sslmode",
		"app.error_type_base_url",
		"jwt.private_key_path",
		"jwt.public_key_path",
		"jwt.expiration_time",
		"login_rate_limit.max_attempts",
		"login_rate_limit.window",
		"message_broker.type",
		"message_broker.kafka.brokers",
		"message_broker.kafka.topic_prefix",
		"message_broker.kafka.consumer_group",
		"message_broker.kafka.tls_enabled",
		"message_broker.rabbitmq.url",
		"message_broker.rabbitmq.exchange",
		"message_broker.rabbitmq.queue",
		"feature_flags.environment",
		"feature_flags.refresh_interval",
		"feature_flags.operators",
		"monitoring.username",
		"monitoring.password_file",
		"media_storage.driver",
		"media_storage.local.root_dir",
		"media_storage.s3.endpoint",
		"media_storage.s3.bucket",
		"media_storage.s3.region",
		"media_storage.s3.use_ssl",
		"media_storage.s3.access_key_file",
		"media_storage.s3.secret_key_file",
		"media_storage.processing_concurrency",
		"media_storage.unattached_ttl",
		"media_storage.cleanup_interval",
	} {
		_ = v.BindEnv(key)
	}

	err := v.ReadInConfig()
	if err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	if err := cfg.JWT.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.LoginRateLimit.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.Database.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.MessageBroker.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.FeatureFlags.Normalize(); err != nil {
		return nil, err
	}
	if err := cfg.Monitoring.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.MediaStorage.Validate(cfg.App.Env); err != nil {
		return nil, err
	}

	return &cfg, nil
}
