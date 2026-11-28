# Contract: Publishing Ports (Go)

**Location**: `internal/publishing/ports/`. The new file `media.go` is picked up automatically by the `make mocks` glob (`internal/publishing/ports/*.go`). Generated mocks go to `internal/testkit/mocks/mock_publishing_media.go`, and existing mock files are regenerated in the same commit.

The signatures below are the contract; doc comments and exact parameter names may vary.

## Driven ports (implemented by adapters)

```go
// MediaStorage stores immutable image variant objects under opaque internal keys.
// Implementations: adapters/mediastorage/s3 (minio-go) and adapters/mediastorage/local (os.Root).
type MediaStorage interface {
    // Put stores body under key. size is exact; contentType is image/jpeg or image/png.
    Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error
    // Get opens key for streaming. Returns domain.ErrPostImageNotFound when the object is missing.
    Get(ctx context.Context, key string) (*StoredObject, error)
    // Delete removes keys; missing keys are not an error (idempotent).
    Delete(ctx context.Context, keys ...string) error
}

// StoredObject is an open image object. Callers must Close Body.
type StoredObject struct {
    Body        io.ReadCloser
    Size        int64
    ContentType string
}

// ImageProcessor validates, orients, strips, and resizes one uploaded image.
// Implementation: adapters/imageprocessor (pure Go; bounded by a concurrency semaphore).
type ImageProcessor interface {
    // Process returns one of the domain rejection sentinels (ErrImageUnsupportedFormat,
    // ErrImageAnimated, ErrImageTooManyPixels, ErrImageUnreadable, ErrImageProcessingBusy)
    // or a ProcessedImage whose variants contain no embedded metadata.
    Process(ctx context.Context, data []byte) (*ProcessedImage, error)
}

type ProcessedImage struct {
    ContentType string                               // stored output type
    Width       int                                  // full-variant, orientation-corrected
    Height      int
    Variants    map[domain.ImageVariant][]byte       // thumb, display, full
}

// PostImageRepository manages pending uploads, serving lookups, and cleanup.
// Attaching/removing images on a post goes through PostCommandRepository.Save
// because images are part of the Post aggregate.
type PostImageRepository interface {
    // CreatePending inserts a pending row after taking pg_advisory_xact_lock(uploaderID)
    // and checking the pending cap; returns domain.ErrPendingUploadLimit when full.
    CreatePending(ctx context.Context, image *domain.PostImage, ttl time.Duration) error
    // DeletePendingRow hard-deletes a just-inserted pending row (compensation after a failed Put).
    DeletePendingRow(ctx context.Context, id string) error
    // DiscardPending marks the caller's pending upload removed; domain.ErrPostImageNotFound otherwise.
    DiscardPending(ctx context.Context, uploaderID int, id string) error
    // FindServable returns an attached, non-removed image of a non-deleted post.
    FindServable(ctx context.Context, id string) (*domain.PostImage, error)
    // ClaimCleanupBatch runs fn inside one transaction over up to limit rows selected
    // FOR UPDATE SKIP LOCKED by the cleanup predicate; rows are deleted only if fn returns nil.
    ClaimCleanupBatch(ctx context.Context, ttl time.Duration, limit int, fn func(ctx context.Context, images []domain.PostImage) error) (int, error)
}

// MediaMetrics records bounded, identity-free image measurements.
// Implementation: adapters/metrics (registers on the operations Prometheus registry).
type MediaMetrics interface {
    ObserveUpload(result domain.UploadResult, reason domain.UploadReason)
    ObserveAttachRejection(reason domain.AttachRejectionReason)
    ObserveStorageFailure(operation domain.StorageOperation)
    ObserveCleanup(kind domain.CleanupKind, count int)
    ObserveProcessingDuration(seconds float64)
}
```

`UploadResult`, `UploadReason`, `AttachRejectionReason`, `StorageOperation`, and `CleanupKind` are closed string enums in `publishing/domain`. The adapter rejects any value outside the enum and maps it to `other`, which keeps label cardinality bounded even if a programming error passes a bad value.

## Changed existing ports

```go
type PostCommandRepository interface {
    // Load returns the aggregate including its active Images ordered by position.
    // When ctx carries a transaction, the posts row is locked FOR UPDATE.
    Load(ctx context.Context, id int) (*domain.Post, error)
    // Save persists the post and diff-syncs Images in the caller's transaction:
    // attaches new uploads (conditional UPDATE, 1 row each, else ErrImageUploadUnavailable),
    // updates position/alt_text of kept images, sets removed_at on dropped images.
    Save(ctx context.Context, post *domain.Post) error
    // Delete soft-deletes the post and sets removed_at on all its active images.
    Delete(ctx context.Context, post *domain.Post) error
}

// PostQueryRepository: GetByID / GetUserPosts / GetFeed now populate Post.Images
// with one batched, LIMITed query per call (see data-model.md "Query patterns").

type PostCommandUseCase interface {
    CreatePost(ctx context.Context, user *auth.Principal, input domain.NewPostInput) (*domain.Post, error)
    UpdatePost(ctx context.Context, user *auth.Principal, postID int, input domain.PostUpdateInput) (*domain.Post, error)
    DeletePost(ctx context.Context, userID int, postID int) error
    // LikePost / UnlikePost unchanged
}
```

- `NewPostInput` has the fields `Title`, `Content`, `Tags`, and `Images []ImageSlot`.
- `PostUpdateInput` has `Title`, `Content`, and `Images *[]ImageSlot`, where `nil` means unchanged.
- `UpdatePost` now takes the principal instead of a bare `userID`, because flag evaluation needs the username. The handler call site and its tests change accordingly.

## New driving port

```go
// PostImageUseCase is the driving port for upload, discard, and serving.
type PostImageUseCase interface {
    // Upload processes data and stores a pending image for the principal.
    Upload(ctx context.Context, user *auth.Principal, data []byte) (*domain.PostImage, time.Time /*expiresAt*/, error)
    // Discard removes the principal's pending upload.
    Discard(ctx context.Context, user *auth.Principal, id string) error
    // Open returns the servable image and an open variant object.
    Open(ctx context.Context, id string, variant domain.ImageVariant) (*domain.PostImage, *StoredObject, error)
}
```

## Background job

The `MediaJanitor` in `internal/publishing/adapters/mediajanitor` is modelled on `outbox.Dispatcher`:

- `NewMediaJanitor(repo PostImageRepository, storage MediaStorage, metrics MediaMetrics, log pkgports.Logger, opts ...Option)`
- `Start(ctx)` launches the ticker goroutine and stops when `ctx` is done.
- `CleanupOnce(ctx) (removed int, err error)` runs batches until one is short.
- Options: `WithEvery(d)`, `WithUnattachedTTL(d)`, `WithBatchSize(n)`.

`cmd/main.go` constructs it and calls `Start(ctx)` next to `outboxDispatcher.Start(ctx)`.

## Cross-context wiring (composition root only)

```go
// operations/adapters/metrics: additive accessor beside Gatherer().
func (p *Prometheus) Registerer() prometheus.Registerer

// social/adapters/timeline_reader.go: maps publishing domain Images -> social TimelineImage
// using PostImage.Path(variant). No new depguard exception is needed (reader adapters may
// already import publishing/domain).
```
