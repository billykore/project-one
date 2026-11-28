package ports

import (
	"context"
	"io"
	"time"

	"github.com/billykore/project-one/internal/pkg/auth"
	"github.com/billykore/project-one/internal/publishing/domain"
)

// MediaStorage stores immutable image variant objects under opaque internal keys.
type MediaStorage interface {
	// Put stores body under key. size is exact; contentType is image/jpeg or image/png.
	Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error
	// Get opens key for streaming. It returns domain.ErrPostImageNotFound when the object is missing.
	Get(ctx context.Context, key string) (*StoredObject, error)
	// Delete removes keys. Missing keys are not an error.
	Delete(ctx context.Context, keys ...string) error
}

// StoredObject is an open image object. Callers must close Body.
type StoredObject struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
}

// ImageProcessor validates, orients, strips, and resizes one uploaded image.
type ImageProcessor interface {
	// Process returns a domain rejection sentinel (ErrImageUnsupportedFormat,
	// ErrImageAnimated, ErrImageTooManyPixels, ErrImageUnreadable,
	// ErrImageProcessingBusy) or variants that contain no embedded metadata.
	Process(ctx context.Context, data []byte) (*ProcessedImage, error)
}

// ProcessedImage is the metadata-free output of ImageProcessor.
type ProcessedImage struct {
	// ContentType is the stored output type: image/jpeg or image/png.
	ContentType string
	// Width and Height are the orientation-corrected dimensions of the full variant.
	Width    int
	Height   int
	Variants map[domain.ImageVariant][]byte
}

// PostImageRepository manages pending uploads, serving lookups, and cleanup.
// Attaching and removing images on a post goes through PostCommandRepository.Save
// because images are part of the Post aggregate.
type PostImageRepository interface {
	// CreatePending inserts a pending row after locking the uploader and
	// checking the pending cap; it returns domain.ErrPendingUploadLimit when full.
	CreatePending(ctx context.Context, image *domain.PostImage, ttl time.Duration) error
	// DeletePendingRow hard-deletes a just-inserted pending row after a failed Put.
	DeletePendingRow(ctx context.Context, id string) error
	// DiscardPending marks the uploader's pending upload removed; otherwise domain.ErrPostImageNotFound.
	DiscardPending(ctx context.Context, uploaderID int, id string) error
	// FindServable returns an attached, non-removed image of a non-deleted post.
	FindServable(ctx context.Context, id string) (*domain.PostImage, error)
	// ClaimCleanupBatch runs fn in one transaction over up to limit rows that
	// are removed or expired pending uploads, locked with SKIP LOCKED. The rows
	// are deleted only when fn returns nil. It returns the number of rows claimed.
	ClaimCleanupBatch(ctx context.Context, ttl time.Duration, limit int, fn func(ctx context.Context, images []domain.PostImage) error) (int, error)
}

// MediaMetrics records bounded, identity-free image measurements.
type MediaMetrics interface {
	ObserveUpload(result domain.UploadResult, reason domain.UploadReason)
	ObserveAttachRejection(reason domain.AttachRejectionReason)
	ObserveStorageFailure(operation domain.StorageOperation)
	ObserveCleanup(kind domain.CleanupKind, count int)
	ObserveProcessingDuration(seconds float64)
}

// PostImageUseCase is the driving port for uploading, discarding, and serving images.
type PostImageUseCase interface {
	// Upload processes data and stores it as a pending image of the user.
	// It returns the image and the time it expires if never attached.
	Upload(ctx context.Context, user *auth.Principal, data []byte) (*domain.PostImage, time.Time, error)
	// Discard removes the user's pending upload.
	Discard(ctx context.Context, user *auth.Principal, id string) error
	// Open returns a servable image and an open variant object.
	Open(ctx context.Context, id string, variant domain.ImageVariant) (*domain.PostImage, *StoredObject, error)
	// RecordRejection counts an upload refused before it reached Upload, such as an oversized body.
	RecordRejection(err error)
}
