package main

import (
	"context"
	"crypto/rsa"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/billykore/project-one/api/swagger"
	featureflagaevaluator "github.com/billykore/project-one/internal/featureflags/adapters/evaluator"
	featureflagrepository "github.com/billykore/project-one/internal/featureflags/adapters/repository"
	featureflagsapi "github.com/billykore/project-one/internal/featureflags/api"
	featureflaghandler "github.com/billykore/project-one/internal/featureflags/api/handler"
	featureflagdomain "github.com/billykore/project-one/internal/featureflags/domain"
	featureflagusecase "github.com/billykore/project-one/internal/featureflags/usecase"
	identityhasher "github.com/billykore/project-one/internal/identity/adapters/hasher"
	identityratelimit "github.com/billykore/project-one/internal/identity/adapters/ratelimit"
	identityrepository "github.com/billykore/project-one/internal/identity/adapters/repository"
	"github.com/billykore/project-one/internal/identity/adapters/token"
	identityapi "github.com/billykore/project-one/internal/identity/api"
	identityhandler "github.com/billykore/project-one/internal/identity/api/handler"
	identityusecase "github.com/billykore/project-one/internal/identity/usecase"
	notificationconsumer "github.com/billykore/project-one/internal/notifications/adapters/consumer"
	notificationrepository "github.com/billykore/project-one/internal/notifications/adapters/repository"
	sseadapter "github.com/billykore/project-one/internal/notifications/adapters/sse"
	notificationsapi "github.com/billykore/project-one/internal/notifications/api"
	notificationhandler "github.com/billykore/project-one/internal/notifications/api/handler"
	notificationusecase "github.com/billykore/project-one/internal/notifications/usecase"
	deliveryadapter "github.com/billykore/project-one/internal/operations/adapters/delivery"
	healthadapter "github.com/billykore/project-one/internal/operations/adapters/health"
	metricsadapter "github.com/billykore/project-one/internal/operations/adapters/metrics"
	operationsapi "github.com/billykore/project-one/internal/operations/api"
	operationshandler "github.com/billykore/project-one/internal/operations/api/handler"
	operationsmiddleware "github.com/billykore/project-one/internal/operations/api/middleware"
	operationsports "github.com/billykore/project-one/internal/operations/ports"
	operationsusecase "github.com/billykore/project-one/internal/operations/usecase"
	"github.com/billykore/project-one/internal/pkg/adapters/logger"
	"github.com/billykore/project-one/internal/pkg/adapters/pubsub"
	"github.com/billykore/project-one/internal/pkg/adapters/validator"
	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	"github.com/billykore/project-one/internal/pkg/config"
	"github.com/billykore/project-one/internal/pkg/outbox"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	publishingrepository "github.com/billykore/project-one/internal/publishing/adapters"
	publishingimageprocessor "github.com/billykore/project-one/internal/publishing/adapters/imageprocessor"
	"github.com/billykore/project-one/internal/publishing/adapters/mediajanitor"
	publishinglocalstorage "github.com/billykore/project-one/internal/publishing/adapters/mediastorage/local"
	publishings3storage "github.com/billykore/project-one/internal/publishing/adapters/mediastorage/s3"
	publishingmetrics "github.com/billykore/project-one/internal/publishing/adapters/metrics"
	publishingapi "github.com/billykore/project-one/internal/publishing/api"
	publishinghandler "github.com/billykore/project-one/internal/publishing/api/handler"
	publishingconfig "github.com/billykore/project-one/internal/publishing/config"
	publishingports "github.com/billykore/project-one/internal/publishing/ports"
	publishingusecase "github.com/billykore/project-one/internal/publishing/usecase"
	socialrepository "github.com/billykore/project-one/internal/social/adapters"
	socialapi "github.com/billykore/project-one/internal/social/api"
	socialhandler "github.com/billykore/project-one/internal/social/api/handler"
	socialusecase "github.com/billykore/project-one/internal/social/usecase"
	"github.com/labstack/echo/v4"
	echomiddleware "github.com/labstack/echo/v4/middleware"

	echoSwagger "github.com/swaggo/echo-swagger"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// @title						User Service API
// @version					1.0
// @description				This is the API server for the User Service.
// @host						localhost:8080
// @BasePath					/
// @securityDefinitions.apikey	BearerAuth
// @in							header
// @name						Authorization
type application struct {
	echo                 *echo.Echo
	db                   *gorm.DB
	publisher            pkgports.Publisher
	subscriber           pkgports.Subscriber
	sseManager           *sseadapter.Manager
	notificationConsumer *notificationconsumer.Consumer
}

func main() {
	configPath := flag.String("config", "./configs", "path to config directory")
	healthcheck := flag.Bool("healthcheck", false, "run HTTP health check against /status and exit")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck(os.Getenv("APP_PORT"), os.Stderr))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	lgr := logger.New()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		lgr.Fatal(ctx, "failed to load config", "error", err)
	}

	privateKey, publicKey, err := loadRSAKeyPair(cfg.JWT.PrivateKeyPath, cfg.JWT.PublicKeyPath)
	if err != nil {
		lgr.Fatal(ctx, "failed to load jwt keys", "error", err)
	}

	swagger.SwaggerInfo.Host = fmt.Sprintf("localhost:%d", cfg.App.Port)

	app, err := newApplication(ctx, cfg, privateKey, publicKey, lgr)
	if err != nil {
		lgr.Fatal(ctx, "failed to initialize application", "error", err)
	}

	lgr.Info(ctx, "starting server", "port", cfg.App.Port)

	go func() {
		if err := app.notificationConsumer.Run(ctx); err != nil {
			lgr.Fatal(ctx, "failed to start notification consumer", "error", err)
		}
	}()

	go func() {
		err := app.echo.Start(fmt.Sprintf(":%d", cfg.App.Port))
		if err != nil && err != http.ErrServerClosed {
			lgr.Fatal(ctx, "failed to start server", "error", err)
		}
	}()

	<-ctx.Done()

	lgr.Info(ctx, "shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := app.shutdown(shutdownCtx, lgr); err != nil {
		lgr.Fatal(ctx, "server forced to shutdown", "error", err)
	}
}

func newApplication(ctx context.Context, cfg *Config, privateKey *rsa.PrivateKey, publicKey *rsa.PublicKey, lgr *logger.Logger) (*application, error) {
	db, err := setupDB(cfg.Database)
	if err != nil {
		return nil, err
	}
	publisher, err := pubsub.NewRabbitMQPublisher(cfg.MessageBroker.RabbitMQ, lgr)
	if err != nil {
		return nil, err
	}
	subscriber, err := pubsub.NewRabbitMQSubscriber(cfg.MessageBroker.RabbitMQ, lgr)
	if err != nil {
		return nil, err
	}

	sseManager := sseadapter.NewManager()

	val := validator.New()

	// The metrics recorder is created early so contexts can register their own
	// bounded collectors on its registry; it is installed as middleware below.
	metricsRecorder := metricsadapter.NewPrometheus()
	mediaMetrics := publishingmetrics.NewMediaMetrics(metricsRecorder.Registerer())
	mediaStorage, err := newMediaStorage(ctx, cfg.MediaStorage, lgr)
	if err != nil {
		return nil, err
	}

	userRepo := identityrepository.NewUserRepository(db)
	publishingUsers := publishingrepository.NewUserLookup(userRepo)
	socialAccounts := socialrepository.NewAccountLookup(userRepo)
	notificationActors := notificationrepository.NewActorLookup(userRepo)
	userSearchRepo := identityrepository.NewUserSearchRepository(db)
	userTokenRepo := identityrepository.NewUserTokenRepository(db)
	postCommandRepo := publishingrepository.NewPostCommandRepository(db, cfg.MediaStorage.UnattachedTTL)
	postQueryRepo := publishingrepository.NewPostQueryRepository(db)
	featureFlagRepo := featureflagrepository.NewFeatureFlagRepository(db)
	followRepo := socialrepository.NewFollowRepository(db)
	commentRepo := publishingrepository.NewCommentRepository(db)
	likeRepo := publishingrepository.NewLikeRepository(db)
	notificationRepo := notificationrepository.NewNotificationRepository(db)
	outboxPublisher := outbox.NewPublisher(db)
	outboxDispatcher := outbox.NewDispatcher(db, publisher, lgr, time.Second, 100)
	outboxDispatcher.Start(ctx)

	tokenSvc := token.NewJWTTokenService(privateKey, publicKey, cfg.JWT.ExpirationTime)
	hasherSvc := identityhasher.NewArgon2idHasher()
	authenticator := identityusecase.NewAuthenticationUseCase(tokenSvc, userTokenRepo, userRepo)

	loginLimiter := identityratelimit.NewFixedWindowLimiter(cfg.LoginRateLimit.MaxAttempts, cfg.LoginRateLimit.Window)
	loginUc := identityusecase.NewLoginUseCase(userRepo, tokenSvc, userTokenRepo, hasherSvc, loginLimiter, lgr)
	userUc := identityusecase.NewUserUseCase(userRepo, hasherSvc, userSearchRepo)
	featureFlagEvaluator, err := featureflagaevaluator.NewEvaluator(
		featureFlagRepo,
		lgr,
		featureflagdomain.Environment(cfg.FeatureFlags.Environment),
		cfg.FeatureFlags.RefreshInterval,
	)
	if err != nil {
		return nil, err
	}
	featureFlagEvaluator.StartRefreshLoop(ctx)
	featureFlagUc := featureflagusecase.NewFeatureFlagUseCase(featureFlagRepo, featureFlagEvaluator, lgr)
	postCommandUc := publishingusecase.NewPostCommandUseCase(postCommandRepo, likeRepo, publishingUsers, outboxPublisher, lgr, featureFlagEvaluator, mediaMetrics)
	postImageRepo := publishingrepository.NewPostImageRepository(db)
	postImageUc := publishingusecase.NewPostImageUseCase(postImageRepo, mediaStorage, publishingimageprocessor.New(cfg.MediaStorage.ProcessingConcurrency), mediaMetrics, lgr, cfg.MediaStorage.UnattachedTTL)
	mediajanitor.NewMediaJanitor(postImageRepo, mediaStorage, mediaMetrics, lgr,
		mediajanitor.WithEvery(cfg.MediaStorage.CleanupInterval),
		mediajanitor.WithUnattachedTTL(cfg.MediaStorage.UnattachedTTL),
	).Start(ctx)
	postQueryUc := publishingusecase.NewPostQueryUseCase(postQueryRepo, likeRepo, lgr)
	followUc := socialusecase.NewFollowUseCase(followRepo, socialAccounts, outboxPublisher, lgr)
	commentUc := publishingusecase.NewCommentUseCase(commentRepo, postCommandRepo, publishingUsers, outboxPublisher)
	notificationUc := notificationusecase.NewNotificationUseCase(notificationRepo, notificationActors, sseadapter.NewNotifier(sseManager), lgr)
	feedUc := socialusecase.NewFeedUseCase(socialrepository.NewTimelineReader(postQueryRepo), followRepo, lgr)

	userHdl := identityhandler.NewUserHandler(userUc, loginUc, val, lgr, cfg.App.Env == "production")
	postCommandHdl := publishinghandler.NewPostCommandHandler(postCommandUc, commentUc, val, lgr)
	postQueryHdl := publishinghandler.NewPostQueryHandler(postQueryUc, commentUc, lgr)
	userPostsHdl := publishinghandler.NewUserPostsHandler(postQueryUc, publishingUsers, lgr)
	commentHdl := publishinghandler.NewCommentHandler(commentUc, val, lgr)
	postImageHdl := publishinghandler.NewPostImageHandler(postImageUc, val, lgr)
	notificationHdl := notificationhandler.NewNotificationHandler(lgr, notificationUc, sseManager)
	notificationConsumer := notificationconsumer.NewConsumer(subscriber, notificationUc, lgr)
	feedHdl := socialhandler.NewFeedHandler(feedUc, lgr)
	followHdl := socialhandler.NewFollowHandler(followUc, val, lgr)
	featureFlagHdl := featureflaghandler.NewFeatureFlagHandler(featureFlagUc, val, cfg.FeatureFlags.Environment)

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to access database connection for health checks: %w", err)
	}
	// ponytail: the notification component reports the subscriber connection
	// state, not the lazily-connecting publisher, so readiness is meaningful
	// before the first publish.
	healthCheckers := []operationsports.DependencyChecker{
		healthadapter.NewDatabaseChecker(sqlDB),
	}
	if reporter, ok := subscriber.(pkgports.HealthReporter); ok {
		healthCheckers = append(healthCheckers, healthadapter.NewNotificationChecker(cfg.MessageBroker.Type, reporter))
	} else {
		lgr.Warn(context.Background(), "message broker does not report connection health", "type", cfg.MessageBroker.Type)
	}

	// The metrics recorder is the health observer, so every readiness
	// assessment keeps the readiness and dependency gauges current.
	metricsRecorder.RegisterDeliveryBacklog(deliveryadapter.NewOutboxBacklog(outbox.NewStatsReader(db)), metricsadapter.DefaultBacklogTimeout)

	monitoringCredential, err := metricsadapter.LoadCredential(cfg.Monitoring.Username, cfg.Monitoring.PasswordFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load monitoring credentials: %w", err)
	}
	if monitoringCredential == nil {
		lgr.Warn(context.Background(), "monitoring credentials are not configured; /metrics rejects every scrape")
	}

	healthUc := operationsusecase.NewHealthUseCase(healthCheckers, metricsRecorder, 0, lgr)
	healthHdl := operationshandler.NewHealthHandler(healthUc, lgr)

	e := echo.New()
	// Registered first so every completed request, including recovered panics,
	// is observed with the status the error handler will write.
	e.Use(operationsmiddleware.Metrics(metricsRecorder))
	e.Use(echomiddleware.Recover())
	e.Use(echomiddleware.RequestID())
	e.Use(pkgmiddleware.RequestLogging(lgr))
	e.HTTPErrorHandler = pkgmiddleware.ErrorHandler(lgr, cfg.App.ErrorTypeBaseURL, cfg.App.Env == "debug")

	if cfg.App.Env != "production" {
		e.GET("/swagger/*", echoSwagger.WrapHandler)
	}

	identityapi.RegisterRoutes(e, authenticator, userHdl)
	featureflagsapi.RegisterRoutes(e, authenticator, featureFlagHdl, cfg.FeatureFlags.Operators)
	publishingapi.RegisterRoutes(e, authenticator, postCommandHdl, postQueryHdl, userPostsHdl, commentHdl, postImageHdl, featureFlagEvaluator)
	notificationsapi.RegisterRoutes(e, authenticator, notificationHdl)
	socialapi.RegisterRoutes(e, authenticator, feedHdl, followHdl)
	operationsapi.RegisterRoutes(e, healthHdl, metricsRecorder.Handler(monitoringCredential))

	return &application{
		echo:                 e,
		db:                   db,
		publisher:            publisher,
		subscriber:           subscriber,
		sseManager:           sseManager,
		notificationConsumer: notificationConsumer,
	}, nil
}

func (a *application) shutdown(ctx context.Context, lgr *logger.Logger) error {
	var shutdownErr error

	if err := a.echo.Shutdown(ctx); err != nil {
		lgr.Error(ctx, "failed to shutdown server", "error", err)
		shutdownErr = err
	}

	if err := a.subscriber.Close(); err != nil {
		lgr.Error(ctx, "failed to close subscriber", "error", err)
		if shutdownErr == nil {
			shutdownErr = err
		}
	}

	if err := a.publisher.Close(); err != nil {
		lgr.Error(ctx, "failed to close publisher", "error", err)
		if shutdownErr == nil {
			shutdownErr = err
		}
	}

	if err := a.sseManager.Close(); err != nil {
		lgr.Error(ctx, "failed to close sse manager", "error", err)
		if shutdownErr == nil {
			shutdownErr = err
		}
	}

	if sqlDB, err := a.db.DB(); err == nil {
		if err := sqlDB.Close(); err != nil {
			lgr.Error(ctx, "failed to close database connection", "error", err)
			if shutdownErr == nil {
				shutdownErr = err
			}
		}
	} else {
		lgr.Error(ctx, "failed to get sql.DB for closing", "error", err)
		if shutdownErr == nil {
			shutdownErr = err
		}
	}

	return shutdownErr
}

// newMediaStorage builds the configured post-image store. An unreachable S3
// bucket is logged rather than fatal: media storage is not a readiness
// dependency, and text posts must keep working without it.
func newMediaStorage(ctx context.Context, cfg publishingconfig.MediaStorageConfig, lgr *logger.Logger) (publishingports.MediaStorage, error) {
	if cfg.Driver == publishingconfig.DriverLocal {
		storage, err := publishinglocalstorage.New(cfg.Local.RootDir)
		if err != nil {
			return nil, fmt.Errorf("failed to open local media storage: %w", err)
		}
		lgr.Warn(ctx, "using local filesystem media storage; for development only")
		return storage, nil
	}
	storage, err := publishings3storage.New(cfg.S3)
	if err != nil {
		return nil, err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := storage.CheckBucket(checkCtx); err != nil {
		lgr.Warn(ctx, "media storage bucket is not reachable; image uploads and image reads will fail until it is", "operation", "check")
	}
	return storage, nil
}

// setupDB initializes the database connection using GORM and configures connection pooling.
func setupDB(dbConfig config.DatabaseConfig) (*gorm.DB, error) {
	// Construct DSN from config.
	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		dbConfig.Host, dbConfig.Port, dbConfig.User,
		dbConfig.Password, dbConfig.DBName, dbConfig.SSLMode)

	// Open the database connection using GORM.
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		TranslateError: true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// Configure DB connection pool tuning.
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to configure connection pool: %w", err)
	}

	sqlDB.SetMaxIdleConns(dbConfig.MaxIdleConns)
	sqlDB.SetMaxOpenConns(dbConfig.MaxOpenConns)
	sqlDB.SetConnMaxLifetime(dbConfig.ConnMaxLifetime)

	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return db, nil
}

// runHealthcheck probes the local /status endpoint and returns an exit code
// for container health checks without requiring shell or wget in distroless.
func runHealthcheck(port string, stderr io.Writer) int {
	if port == "" {
		port = "8080"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := checkStatus(ctx, fmt.Sprintf("http://127.0.0.1:%s/status", port)); err != nil {
		_, _ = fmt.Fprintf(stderr, "healthcheck failed: %v\n", err)
		return 1
	}
	return 0
}

func checkStatus(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}
	return nil
}
