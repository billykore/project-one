package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/billykore/project-one/internal/pkg/auth"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"github.com/google/uuid"
)

// postImageUseCase uploads, discards, and serves post images. Its log lines
// carry only bounded result/reason/operation values: never an identity, image
// ID, storage key, file name, or raw storage error (FR-032).
type postImageUseCase struct {
	repo      ports.PostImageRepository
	storage   ports.MediaStorage
	processor ports.ImageProcessor
	metrics   ports.MediaMetrics
	log       pkgports.Logger
	ttl       time.Duration
	newID     func() string
}

// NewPostImageUseCase builds the post image use case. ttl is how long an
// upload may stay unattached before it expires.
func NewPostImageUseCase(repo ports.PostImageRepository, storage ports.MediaStorage, processor ports.ImageProcessor, metrics ports.MediaMetrics, log pkgports.Logger, ttl time.Duration) ports.PostImageUseCase {
	if repo == nil || storage == nil || processor == nil || metrics == nil || log == nil {
		panic("NewPostImageUseCase: dependencies must not be nil")
	}
	return &postImageUseCase{repo: repo, storage: storage, processor: processor, metrics: metrics, log: log, ttl: ttl, newID: uuid.NewString}
}

// Upload validates and processes data, records a pending row, and stores the
// variants. The row is written before any object so every stored object is
// tracked; if storing fails the row is removed again.
func (uc *postImageUseCase) Upload(ctx context.Context, user *auth.Principal, data []byte) (*domain.PostImage, time.Time, error) {
	started := time.Now()
	processed, err := uc.processor.Process(ctx, data)
	if err != nil {
		uc.RecordRejection(err)
		return nil, time.Time{}, err
	}
	processingSeconds := time.Since(started).Seconds()

	id := uc.newID()
	image := &domain.PostImage{ID: id, UploaderID: user.ID, StorageKey: domain.StorageKeyFor(id), Width: processed.Width, Height: processed.Height, ContentType: processed.ContentType}
	if err := uc.repo.CreatePending(ctx, image, uc.ttl); err != nil {
		uc.RecordRejection(err)
		return nil, time.Time{}, err
	}
	for _, variant := range domain.ImageVariants {
		body := processed.Variants[variant]
		if err := uc.storage.Put(ctx, image.VariantKey(variant), bytes.NewReader(body), int64(len(body)), processed.ContentType); err != nil {
			uc.metrics.ObserveStorageFailure(domain.StoragePut)
			uc.log.Warn(ctx, "post image storage failed", "operation", string(domain.StoragePut))
			uc.compensate(ctx, image)
			// The raw storage error is deliberately dropped: the request error
			// log forwards its error text to Loki, and storage errors can name
			// hosts and keys (FR-032). The failure is counted above instead.
			failure := fmt.Errorf("%w: operation put", domain.ErrMediaStorageUnavailable)
			uc.RecordRejection(failure)
			return nil, time.Time{}, failure
		}
	}
	uc.metrics.ObserveProcessingDuration(processingSeconds)
	uc.metrics.ObserveUpload(domain.UploadAccepted, domain.UploadReasonNone)
	return image, image.CreatedAt.Add(uc.ttl), nil
}

// compensate undoes a half-stored upload. Failures here are left to the
// media janitor, which deletes expired pending rows and their objects.
func (uc *postImageUseCase) compensate(ctx context.Context, image *domain.PostImage) {
	ctx = context.WithoutCancel(ctx)
	if err := uc.storage.Delete(ctx, image.VariantKeys()...); err != nil {
		uc.metrics.ObserveStorageFailure(domain.StorageDelete)
		uc.log.Warn(ctx, "post image storage failed", "operation", string(domain.StorageDelete))
	}
	if err := uc.repo.DeletePendingRow(ctx, image.ID); err != nil {
		uc.log.Warn(ctx, "pending post image row left for cleanup", "result", string(domain.UploadFailed))
	}
}

// RecordRejection counts an upload that did not succeed.
func (uc *postImageUseCase) RecordRejection(err error) {
	result, reason := domain.UploadReasonFor(err)
	uc.metrics.ObserveUpload(result, reason)
}

// Discard marks the user's own pending upload removed; the janitor deletes its bytes.
func (uc *postImageUseCase) Discard(ctx context.Context, user *auth.Principal, id string) error {
	return uc.repo.DiscardPending(ctx, user.ID, id)
}

// Open returns a servable image and its open variant. Pending, removed, and
// deleted-post images are reported as not found.
func (uc *postImageUseCase) Open(ctx context.Context, id string, variant domain.ImageVariant) (*domain.PostImage, *ports.StoredObject, error) {
	image, err := uc.repo.FindServable(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	object, err := uc.storage.Get(ctx, image.VariantKey(variant))
	if errors.Is(err, domain.ErrPostImageNotFound) {
		return nil, nil, err
	}
	if err != nil {
		uc.metrics.ObserveStorageFailure(domain.StorageGet)
		uc.log.Warn(ctx, "post image storage failed", "operation", string(domain.StorageGet))
		return nil, nil, fmt.Errorf("%w: operation get", domain.ErrMediaStorageUnavailable)
	}
	return image, object, nil
}
