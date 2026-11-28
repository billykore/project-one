// Package mediajanitor deletes the stored bytes of post images nobody can see
// any more: expired and discarded uploads, and images removed from posts or
// whose post was deleted. It follows the outbox dispatcher's pattern: a
// ticker-driven loop with bounded batches that is safe to run on several API
// instances (rows are claimed with FOR UPDATE SKIP LOCKED).
package mediajanitor

import (
	"context"
	"time"

	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
)

const (
	// DefaultEvery is how often the janitor runs.
	DefaultEvery = 5 * time.Minute
	// DefaultUnattachedTTL is how long an upload may stay unattached.
	DefaultUnattachedTTL = 24 * time.Hour
	// DefaultBatchSize bounds the rows claimed by one transaction.
	DefaultBatchSize = 100
)

// Option configures a Janitor.
type Option func(*Janitor)

// WithEvery sets the cleanup interval; non-positive values are ignored.
func WithEvery(every time.Duration) Option {
	return func(j *Janitor) {
		if every > 0 {
			j.every = every
		}
	}
}

// WithUnattachedTTL sets how long uploads may stay unattached; non-positive values are ignored.
func WithUnattachedTTL(ttl time.Duration) Option {
	return func(j *Janitor) {
		if ttl > 0 {
			j.ttl = ttl
		}
	}
}

// WithBatchSize sets the rows claimed per transaction; non-positive values are ignored.
func WithBatchSize(size int) Option {
	return func(j *Janitor) {
		if size > 0 {
			j.batchSize = size
		}
	}
}

// Janitor reclaims storage for images that are no longer servable. Its logs
// carry only operation and count: never image IDs or storage keys.
type Janitor struct {
	repo      ports.PostImageRepository
	storage   ports.MediaStorage
	metrics   ports.MediaMetrics
	log       pkgports.Logger
	every     time.Duration
	ttl       time.Duration
	batchSize int
}

// NewMediaJanitor builds a janitor.
func NewMediaJanitor(repo ports.PostImageRepository, storage ports.MediaStorage, metrics ports.MediaMetrics, log pkgports.Logger, opts ...Option) *Janitor {
	j := &Janitor{repo: repo, storage: storage, metrics: metrics, log: log, every: DefaultEvery, ttl: DefaultUnattachedTTL, batchSize: DefaultBatchSize}
	for _, opt := range opts {
		opt(j)
	}
	return j
}

// Start runs CleanupOnce immediately and then every interval until ctx ends.
func (j *Janitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(j.every)
		defer ticker.Stop()
		for {
			if removed, err := j.CleanupOnce(ctx); err != nil {
				if ctx.Err() != nil {
					return
				}
				j.log.Warn(ctx, "post image cleanup failed", "operation", string(domain.StorageDelete))
			} else if removed > 0 {
				j.log.Info(ctx, "post image cleanup removed images", "count", removed)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// CleanupOnce processes batches until one comes back short. Objects are
// deleted before their rows; if storage fails the batch's rows are kept and
// retried on the next run.
func (j *Janitor) CleanupOnce(ctx context.Context) (int, error) {
	total := 0
	for {
		claimed, err := j.repo.ClaimCleanupBatch(ctx, j.ttl, j.batchSize, j.deleteObjects)
		total += claimed
		if err != nil {
			return total, err
		}
		if claimed < j.batchSize {
			return total, nil
		}
	}
}

func (j *Janitor) deleteObjects(ctx context.Context, images []domain.PostImage) error {
	keys := make([]string, 0, len(images)*len(domain.ImageVariants))
	for _, image := range images {
		keys = append(keys, image.VariantKeys()...)
	}
	if err := j.storage.Delete(ctx, keys...); err != nil {
		j.metrics.ObserveStorageFailure(domain.StorageDelete)
		return err
	}
	counts := map[domain.CleanupKind]int{}
	for _, image := range images {
		counts[kindOf(image)]++
	}
	for kind, count := range counts {
		j.metrics.ObserveCleanup(kind, count)
	}
	return nil
}

func kindOf(image domain.PostImage) domain.CleanupKind {
	switch {
	case image.PostID != 0:
		return domain.CleanupRemovedImage
	case image.RemovedAt != nil:
		return domain.CleanupDiscardedUpload
	default:
		return domain.CleanupExpiredUpload
	}
}
